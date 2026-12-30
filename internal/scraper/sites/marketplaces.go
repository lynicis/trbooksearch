package sites

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/relevance"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

type marketplaceAdapter struct {
	domain, search, cards, empty string
	membership, badge            string
	sellerKeys, tracking         []string
	bookVertical                 bool
	readCard                     func(*goquery.Selection) marketplaceCard
}

type marketplaceCard struct {
	title, author, publisher, href, listing, price string
	skip, offerVariants                            bool
}

type marketplaceIdentity struct {
	listing, variant, sellerID, sellerName string
}

func (a marketplaceAdapter) Source() scraper.Source { return sourceFor(a.domain) }

func (a marketplaceAdapter) Find(ctx context.Context, q offer.Query, fetch scraper.FetchFunc) (offer.Batch, error) {
	batch := offer.Batch{CheckedAt: time.Now()}
	source := a.Source()
	search := strings.Replace(a.search, "{query}", url.QueryEscape(queryText(q)), 1)
	req := scraper.Request{Source: source, URL: search, Render: !source.HTTP && source.Render, WaitFor: a.cards + ", " + a.empty}
	indices := make(map[marketplaceIdentity]int)
	incomplete := false
	for page := range 2 {
		doc, err := marketplaceDocument(ctx, req, fetch)
		if err != nil {
			return batch, err
		}
		cards := doc.Find(a.cards).FilterFunction(func(_ int, card *goquery.Selection) bool {
			return marketplaceVisible(card)
		})
		next := doc.Find(`[rel~="next"][href]`).FilterFunction(func(_ int, link *goquery.Selection) bool {
			return marketplaceVisible(link)
		}).First()
		if cards.Length() == 0 {
			if page == 0 && next.Length() == 0 && marketplaceEmpty(doc.Find(a.empty)) {
				batch.ConfirmedEmpty, batch.Complete = true, true
				return batch, nil
			}
			return batch, &scraper.FetchError{Outcome: scraper.LayoutChanged}
		}
		truncated := false
		for _, card := range cards.EachIter() {
			if err := ctx.Err(); err != nil {
				return batch, err
			}
			legacy := a.readCard(card)
			if legacy.skip || marketplaceNonBook(card) {
				continue
			}
			terms := marketplaceFields(card, "offers")
			if terms.Length() == 0 {
				terms = card
			} else {
				terms = terms.FilterFunction(func(_ int, term *goquery.Selection) bool {
					return marketplaceType(term) == "Offer"
				})
				if terms.Length() == 0 {
					incomplete = true
				}
				legacy.offerVariants = marketplaceVariantOffers(card, terms)
			}
			for _, term := range terms.EachIter() {
				o, ok := a.readOffer(card, term, legacy)
				if !ok {
					incomplete = true
					continue
				}
				o.CheckedAt = batch.CheckedAt
				id := marketplaceIdentity{
					listing: marketplaceFirst(o.ListingID, o.URL), variant: o.VariantID, sellerID: o.SellerID,
				}
				if id.sellerID == "" {
					id.sellerName = o.Seller
				}
				if previous, exists := indices[id]; exists {
					if previous >= 0 && !marketplaceReconcile(&batch, indices, id, previous, &o) {
						incomplete = true
					}
					continue
				}
				if q.Limit > 0 && len(batch.Offers) == q.Limit {
					truncated = true
					break
				}
				indices[id] = len(batch.Offers)
				batch.Offers = append(batch.Offers, o)
			}
			if truncated {
				break
			}
		}
		if truncated {
			return batch, nil
		}
		if next.Length() == 0 {
			break
		}
		nextURL := marketplaceNext(req, next.AttrOr("href", ""))
		if page == 1 || !marketplaceSameSearch(search, nextURL) ||
			(q.Limit > 0 && len(batch.Offers) >= q.Limit) {
			incomplete = true
			break
		}
		req.URL = nextURL
	}
	if incomplete && len(batch.Offers) == 0 {
		return batch, &scraper.FetchError{Outcome: scraper.Unverifiable}
	}
	batch.Complete = !incomplete
	return batch, nil
}

func marketplaceReconcile(batch *offer.Batch, indices map[marketplaceIdentity]int, id marketplaceIdentity, index int, o *offer.Offer) bool {
	prior := &batch.Offers[index]
	if prior.Price != o.Price || marketplaceAmountsConflict(prior.Shipping, o.Shipping) || marketplaceAmountsConflict(prior.Fees, o.Fees) {
		// With conflicting terms, neither snapshot establishes a price.
		batch.Offers = slices.Delete(batch.Offers, index, index+1)
		for key, i := range indices {
			if i > index {
				indices[key] = i - 1
			}
		}
		indices[id] = -1
		return false
	}
	// Keep a whole observation, preferring explicit stockouts to uncertain availability.
	if o.Availability == "out-of-stock" || prior.Availability == "" && o.Availability != "" {
		*prior = *o
	}
	return true
}

func marketplaceAmountsConflict(a, b *int64) bool {
	return a != nil && b != nil && *a != *b
}

func marketplaceNext(req scraper.Request, href string) string {
	base, err := url.Parse(req.URL)
	if err != nil {
		return ""
	}
	next, err := base.Parse(href)
	if err != nil || base.Query().Encode() == next.Query().Encode() {
		return ""
	}
	return productURL(req.Source.Domain, next.String())
}

func marketplaceDocument(ctx context.Context, req scraper.Request, fetch scraper.FetchFunc) (*goquery.Document, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	page, err := fetch(ctx, req)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(page.HTML))
	if err != nil {
		return nil, &scraper.FetchError{Outcome: scraper.LayoutChanged, Err: err}
	}
	if marketplaceBlocked(doc) {
		return nil, &scraper.FetchError{Outcome: scraper.Denied}
	}
	if page.FinalURL != "" && !marketplaceSameSearch(req.URL, productURL(req.Source.Domain, page.FinalURL)) {
		return nil, &scraper.FetchError{Outcome: scraper.LayoutChanged}
	}
	return doc, nil
}

func marketplaceSameSearch(search, candidate string) bool {
	a, err := url.Parse(search)
	if err != nil {
		return false
	}
	b, err := url.Parse(candidate)
	if err != nil || b.Host == "" || a.Path != b.Path {
		return false
	}
	qa, qb := a.Query(), b.Query()
	for _, key := range []string{"q", "k", "i", "wc"} {
		if qa.Get(key) != qb.Get(key) {
			return false
		}
	}
	return true
}

func marketplaceBlocked(doc *goquery.Document) bool {
	if doc.Find(`form#challenge-form, form[action*="/errors/validateCaptcha"], form input#captcha`).Length() != 0 {
		return true
	}
	title := strings.ToLower(strings.TrimSpace(doc.Find("title").First().Text()))
	for _, prefix := range []string{"just a moment", "attention required", "access denied", "request blocked", "robot check", "verify you are human"} {
		if strings.HasPrefix(title, prefix) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(doc.Find("h1").First().Text()), "make sure you're not a robot")
}

func marketplaceEmpty(nodes *goquery.Selection) bool {
	for _, node := range nodes.EachIter() {
		if !marketplaceVisible(node) {
			continue
		}
		switch relevance.NormalizeTurkish(node.Text()) {
		case "aramaniza uygun sonuc bulunamadi", "aramaniza uygun urun bulunamadi", "hicbir sonuc bulunamadi":
			return true
		}
	}
	return false
}

func marketplaceVisible(s *goquery.Selection) bool {
	for node := s.Get(0); node != nil; node = node.Parent {
		if node.Data == "template" || node.Data == "noscript" {
			return false
		}
		for _, attr := range node.Attr {
			switch attr.Key {
			case "hidden":
				return false
			case "class":
				for _, class := range strings.Fields(attr.Val) {
					switch class {
					case "hidden", "d-none", "aok-hidden", "ng-hide":
						return false
					}
				}
			case "aria-hidden":
				if strings.EqualFold(attr.Val, "true") {
					return false
				}
			case "style":
				style := strings.ToLower(strings.Join(strings.Fields(attr.Val), ""))
				if strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden") {
					return false
				}
			}
		}
	}
	return true
}

func marketplaceVariantOffers(card, terms *goquery.Selection) bool {
	edition := marketplaceField(card, "sku")
	for _, term := range terms.EachIter() {
		if sku := marketplaceField(term, "sku"); sku != "" && sku != edition {
			return true
		}
		if marketplaceFields(term, "itemOffered").Length() != 0 {
			return true
		}
		href := marketplaceField(term, "url")
		if strings.Contains(href, "variantId=") || strings.Contains(href, "sku=") {
			return true
		}
	}
	return false
}

func (a marketplaceAdapter) readOffer(card, terms *goquery.Selection, legacy marketplaceCard) (offer.Offer, bool) {
	layoutOffer := card.Get(0) == terms.Get(0)
	for _, qualifier := range []string{"validForMemberTier", "eligibleTransactionVolume", "eligibleQuantity"} {
		if marketplaceFields(terms, qualifier).Length() != 0 {
			return offer.Offer{}, false
		}
	}
	item := marketplaceFields(terms, "itemOffered").First()
	if item.Length() > 0 && marketplaceNonBook(item) {
		return offer.Offer{}, false
	}
	if !a.bookVertical && !marketplaceBookEvidence(card) && !marketplaceBookEvidence(item) &&
		!marketplaceBookCategory(legacy.title) {
		return offer.Offer{}, false
	}

	href := marketplaceField(terms, "url")
	if href == "" {
		href = legacy.href
	}
	u := a.canonicalURL(href)
	if u == nil {
		return offer.Offer{}, false
	}
	listing := marketplaceFirst(legacy.listing, marketplaceListing(u.Path))
	params := u.Query()
	variant := marketplaceFirst(
		marketplaceField(terms, "sku"),
		marketplaceField(item, "sku"),
		params.Get("variantId"),
		params.Get("sku"),
	)
	if variant == "" {
		variant = marketplaceField(card, "sku")
	}
	declaredISBN := marketplaceFirst(marketplaceField(item, "isbn"), marketplaceField(terms, "isbn"))
	format := marketplaceFirst(marketplaceField(item, "bookFormat"), marketplaceField(terms, "bookFormat"))
	if !legacy.offerVariants || variant != "" && variant == marketplaceField(card, "sku") {
		declaredISBN = marketplaceFirst(declaredISBN, marketplaceField(card, "isbn"))
		format = marketplaceFirst(format, marketplaceField(card, "bookFormat"))
	}
	title := marketplaceFirst(marketplaceField(item, "name"), legacy.title, marketplaceField(card, "name"))
	if title == "" {
		return offer.Offer{}, false
	}

	currency := marketplaceField(terms, "priceCurrency")
	prices := marketplaceFields(terms, "price")
	if prices.Length() > 1 {
		return offer.Offer{}, false
	}
	priceText := marketplaceValue(prices)
	if prices.Length() == 0 && layoutOffer {
		priceText = legacy.price
	} else if currency == "" && !marketplaceTRYMarked(priceText) {
		return offer.Offer{}, false
	}
	price, ok := marketplaceMoney(priceText, currency)
	if !ok || price == 0 {
		return offer.Offer{}, false
	}
	if layoutOffer && prices.Length() != 0 && legacy.price != "" {
		if displayed, valid := marketplaceMoney(legacy.price, ""); valid && displayed != price {
			return offer.Offer{}, false
		}
	}

	seller := marketplaceFields(terms, "seller").First()
	sellerID := marketplaceField(seller, "identifier")
	for _, key := range a.sellerKeys {
		if sellerID == "" {
			sellerID = params.Get(key)
		}
	}
	isbn, isbnErr := offer.NormalizeISBN(declaredISBN)
	if isbnErr != nil {
		isbn = ""
	}
	condition := marketplaceField(terms, "itemCondition")
	o := offer.Offer{
		Site: a.domain, ListingID: listing, VariantID: variant, URL: u.String(),
		SellerID: sellerID, Seller: marketplaceName(seller), Title: title,
		Author:       marketplaceFirst(marketplacePerson(item, "author"), marketplacePerson(card, "author"), legacy.author),
		Publisher:    marketplaceFirst(marketplacePerson(item, "publisher"), marketplacePerson(card, "publisher"), legacy.publisher),
		DeclaredISBN: declaredISBN, ISBN: isbn, Format: marketplaceFormat(format),
		Availability: marketplaceAvailability(marketplaceField(terms, "availability")),
		RawCondition: condition, Price: price,
		Evidence: map[string]string{"price": priceText, "currency": "TRY"},
	}
	if marketplaceEnum(condition) == "NewCondition" {
		o.Condition = "new"
	}
	if declaredISBN != "" {
		o.Evidence["isbn"] = declaredISBN
	}
	if sellerID != "" {
		o.Evidence["seller"] = sellerID
	}
	if variant != "" {
		o.Evidence["variant"] = variant
	}
	a.readCharges(&o, terms)
	if badge := terms.Find(a.badge).First(); badge.Length() != 0 {
		label := marketplaceFirst(
			badge.Text(),
			badge.AttrOr("aria-label", ""),
			badge.AttrOr("title", ""),
			a.membership,
		)
		o.Benefits = append(o.Benefits, offer.Benefit{
			Label: label, Membership: a.membership,
			FreeShipping: strings.Contains(relevance.NormalizeTurkish(label), "ucretsiz kargo"),
		})
	}
	return o, true
}

func marketplaceListing(path string) string {
	for _, marker := range []string{"-p-", "-pm-"} {
		if at := strings.LastIndex(path, marker); at >= 0 {
			if id := path[at+len(marker):]; !strings.Contains(id, "/") {
				return id
			}
		}
	}
	return ""
}

func (a marketplaceAdapter) canonicalURL(href string) *url.URL {
	if a.domain == "hepsiburada.com" {
		u, err := url.Parse(strings.TrimSpace(href))
		if err == nil && u.Scheme == "https" && u.Host == "adservice.hepsiburada.com" && u.User == nil {
			href = u.Query().Get("redirect")
		}
	}
	u, err := url.Parse(productURL(a.domain, href))
	if err != nil || u.Host == "" {
		return nil
	}
	u.Host = "www." + a.domain
	if a.domain == "amazon.com.tr" {
		if path, _, tracked := strings.Cut(u.Path, "/ref="); tracked {
			u.Path, u.RawPath = path, ""
		}
	}
	q := u.Query()
	for key := range q {
		switch strings.ToLower(key) {
		case "trackingid", "ref":
			q.Del(key)
		}
		for _, tracking := range a.tracking {
			if strings.EqualFold(key, tracking) {
				q.Del(key)
				break
			}
		}
	}
	u.RawQuery = q.Encode()
	return u
}

func (a marketplaceAdapter) readCharges(o *offer.Offer, terms *goquery.Selection) {
	details := marketplaceFields(terms, "shippingDetails")
	if details.Length() == 1 && details.Find(`[itemprop~="doesNotShip"], [itemprop~="eligibleTransactionVolume"],
		[itemprop~="freeShippingThreshold"], [itemprop~="addressRegion"], [itemprop~="postalCode"],
		[itemprop~="postalCodePrefix"], [itemprop~="postalCodeRange"], [itemprop~="weight"]`).Length() == 0 {
		dest := marketplaceFields(details, "shippingDestination")
		if dest.Length() == 0 || dest.Length() == 1 && marketplaceField(dest, "addressCountry") == "TR" {
			rate := marketplaceFields(details, "shippingRate")
			if rate.Length() == 1 {
				value := marketplaceField(rate, "value")
				currency := marketplaceField(rate, "currency")
				if shipping, ok := marketplaceMoney(value, currency); ok && (currency != "" || marketplaceTRYMarked(value)) {
					o.Shipping, o.Evidence["shipping"] = &shipping, value
				}
			}
		}
	}

	var feesSeen bool
	specs := marketplaceFields(terms, "priceSpecification")
	for _, spec := range specs.EachIter() {
		label := marketplaceField(spec, "name")
		text := marketplaceField(spec, "price")
		currency := marketplaceField(spec, "priceCurrency")
		amount, ok := marketplaceMoney(text, currency)
		if !ok || currency == "" && !marketplaceTRYMarked(text) {
			continue
		}
		name := relevance.NormalizeTurkish(label)
		tier := marketplacePerson(spec, "validForMemberTier")
		conditional := tier != "" || spec.Find(`[itemprop~="eligibleTransactionVolume"], [itemprop~="eligibleQuantity"],
			[itemprop~="validFrom"], [itemprop~="validThrough"]`).Length() > 0
		if name == "zorunlu ucretler" && !conditional {
			switch {
			case !feesSeen:
				o.Fees, o.Evidence["fees"] = &amount, text
			case o.Fees != nil && *o.Fees != amount:
				o.Fees = nil
				delete(o.Evidence, "fees")
			}
			feesSeen = true
			continue
		}
		if amount >= o.Price || (!conditional && !strings.Contains(name, "sepette") && !strings.Contains(name, "kupon")) {
			continue
		}
		benefit := offer.Benefit{Label: marketplaceFirst(label, tier), Discount: o.Price - amount}
		if tier != "" && strings.EqualFold(strings.ReplaceAll(tier, " ", ""), a.membership) {
			benefit.Membership = a.membership
		}
		if benefit.Label != "" {
			o.Benefits = append(o.Benefits, benefit)
		}
	}
}

func marketplaceMoney(text, currency string) (int64, bool) {
	if currency != "" && !strings.EqualFold(currency, "TRY") {
		return 0, false
	}
	amount, err := offer.ParseTRY(text)
	return amount, err == nil
}

func marketplaceTRYMarked(text string) bool {
	return strings.Contains(text, "₺") || strings.HasPrefix(text, "TL") || strings.HasSuffix(text, "TL") ||
		strings.HasPrefix(text, "TRY") || strings.HasSuffix(text, "TRY")
}

func marketplaceFields(scope *goquery.Selection, property string) *goquery.Selection {
	if scope.Length() == 0 {
		return scope
	}
	root := scope.Get(0)
	return scope.Find(`[itemprop~="` + property + `"]`).FilterFunction(func(_ int, field *goquery.Selection) bool {
		for parent := field.Get(0).Parent; parent != nil && parent != root; parent = parent.Parent {
			for _, attr := range parent.Attr {
				if attr.Key == "itemscope" {
					return false
				}
			}
		}
		return true
	})
}

func marketplaceField(scope *goquery.Selection, property string) string {
	return marketplaceValue(marketplaceFields(scope, property).First())
}

func marketplaceValue(field *goquery.Selection) string {
	for _, attr := range []string{"content", "href", "value"} {
		if value := strings.TrimSpace(field.AttrOr(attr, "")); value != "" {
			return value
		}
	}
	return strings.TrimSpace(field.Text())
}

func marketplaceFirst(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func marketplacePerson(s *goquery.Selection, property string) string {
	return marketplaceFirst(marketplaceName(marketplaceFields(s, property).First()), marketplaceField(s, property))
}

func marketplaceName(s *goquery.Selection) string {
	return marketplaceFirst(marketplaceField(s, "name"), s.Text())
}

func marketplaceEnum(value string) string {
	value = strings.TrimRight(value, "/")
	return value[strings.LastIndexByte(value, '/')+1:]
}

func marketplaceType(s *goquery.Selection) string {
	return marketplaceEnum(s.AttrOr("itemtype", ""))
}

func marketplaceBookCategory(category string) bool {
	for _, word := range strings.Fields(relevance.NormalizeTurkish(category)) {
		switch word {
		case "kitap", "kitaplar", "book", "books", "roman":
			return true
		}
	}
	return false
}

func marketplaceBookEvidence(s *goquery.Selection) bool {
	if marketplaceType(s) == "Book" || marketplaceBookCategory(marketplaceField(s, "category")) {
		return true
	}
	_, err := offer.NormalizeISBN(marketplaceField(s, "isbn"))
	return err == nil
}

func marketplaceNonBook(s *goquery.Selection) bool {
	category := marketplaceField(s, "category")
	return category != "" && !marketplaceBookCategory(category) && marketplaceType(s) != "Book"
}

func marketplaceFormat(value string) string {
	switch marketplaceEnum(value) {
	case "Hardcover", "Paperback":
		return "physical"
	case "EBook":
		return "ebook"
	case "AudiobookFormat":
		return "audio"
	}
	return ""
}

func marketplaceAvailability(value string) string {
	switch marketplaceEnum(value) {
	case "InStock", "LimitedAvailability":
		return "in-stock"
	case "PreOrder", "BackOrder", "PreSale":
		return "orderable"
	case "OutOfStock", "SoldOut", "Discontinued":
		return "out-of-stock"
	}
	return ""
}
