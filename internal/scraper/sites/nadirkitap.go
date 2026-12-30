package sites

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/PuerkitoBio/goquery"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/relevance"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

const (
	nadirDomain    = "nadirkitap.com"
	nadirSearchURL = "https://www.nadirkitap.com/kitapara_sonuc.php?kelime={query}&kategori=kitap"
	nadirCards     = ".productsListHover"
)

var (
	nadirIDRe    = regexp.MustCompile(`(\d+)\.html(?:[?#]|$)`)
	nadirISBNRe  = regexp.MustCompile(`(?i)ISBN\s*:?\s*([0-9][0-9Xx \-]{8,16}[0-9Xx])`)
	nadirCargoRe = regexp.MustCompile(`(?i)kargo[^0-9]{0,40}(\d+(?:[.,]\d{1,2})?)\s*(?:tl|try|₺)`)
	nadirFreeRe  = regexp.MustCompile(`(?i)(ücretsiz\s*kargo|kargo\s*bedava)`)
	nadirPayerRe = regexp.MustCompile(`(?i)alıcıya\s+ait`)
)

type nadirkitapAdapter struct{}

func NewNadirkitap() scraper.Adapter { return nadirkitapAdapter{} }

func (nadirkitapAdapter) Source() scraper.Source { return sourceFor(nadirDomain) }

func (a nadirkitapAdapter) Find(ctx context.Context, q offer.Query, fetch scraper.FetchFunc) (offer.Batch, error) {
	batch := offer.Batch{CheckedAt: time.Now()}
	req := scraper.Request{
		Source: a.Source(),
		URL:    strings.Replace(nadirSearchURL, "{query}", url.QueryEscape(queryText(q)), 1),
	}
	doc, err := nadirDocument(ctx, req, fetch)
	if err != nil {
		return batch, err
	}
	seen := map[string]bool{}
	anyCard := false
	for _, card := range doc.Find(nadirCards).EachIter() {
		if err := ctx.Err(); err != nil {
			return batch, err
		}
		if !nadirVisible(card) {
			continue
		}
		anyCard = true
		o, ok := nadirCopy(card, q)
		if !ok {
			continue
		}
		id := o.ListingID
		if id == "" {
			id = o.URL
		}
		if seen[id] {
			continue
		}
		if q.Limit > 0 && len(batch.Offers) >= q.Limit {
			break
		}
		seen[id] = true
		o.CheckedAt = batch.CheckedAt
		batch.Offers = append(batch.Offers, o)
	}
	if len(batch.Offers) == 0 {
		if !anyCard && nadirEmpty(doc) {
			batch.ConfirmedEmpty, batch.Complete = true, true
			return batch, nil
		}
		if !anyCard {
			return batch, &scraper.FetchError{Outcome: scraper.LayoutChanged}
		}
	}
	return batch, nil
}

func nadirDocument(ctx context.Context, req scraper.Request, fetch scraper.FetchFunc) (*goquery.Document, error) {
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
	if nadirBlocked(doc) {
		return nil, &scraper.FetchError{Outcome: scraper.Denied}
	}
	return doc, nil
}

func nadirBlocked(doc *goquery.Document) bool {
	title := strings.ToLower(strings.TrimSpace(doc.Find("title").First().Text()))
	for _, prefix := range []string{"just a moment", "attention required", "access denied", "request blocked", "robot check", "verify you are human"} {
		if strings.HasPrefix(title, prefix) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(doc.Find("h1").First().Text()), "make sure you're not a robot")
}

func nadirEmpty(doc *goquery.Document) bool {
	for _, node := range doc.Find("*").EachIter() {
		if !nadirVisible(node) {
			continue
		}
		switch relevance.NormalizeTurkish(nadirText(node)) {
		case "aramaniza uygun sonuc bulunamadi", "aramaniza uygun ilan bulunamadi", "aramaniza uygun urun bulunamadi",
			"aramaniza uygun kitap bulunamadi", "hicbir sonuc bulunamadi", "sonuc bulunamadi", "ilan bulunamadi":
			return true
		}
	}
	return false
}

// nadirText returns the element's own text only, so an invisible descendant
// never leaks through a visible wrapper.
func nadirText(s *goquery.Selection) string {
	var b strings.Builder
	for _, child := range s.Contents().Nodes {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		}
	}
	return b.String()
}

func nadirVisible(s *goquery.Selection) bool {
	for node := s.Get(0); node != nil; node = node.Parent {
		if node.Data == "template" || node.Data == "noscript" {
			return false
		}
		for _, attr := range node.Attr {
			switch attr.Key {
			case "hidden":
				return false
			case "aria-hidden":
				if strings.EqualFold(attr.Val, "true") {
					return false
				}
			case "class":
				for _, class := range strings.Fields(attr.Val) {
					if class == "hidden" || class == "d-none" {
						return false
					}
				}
			case "style":
				if strings.Contains(strings.ToLower(strings.Join(strings.Fields(attr.Val), "")), "display:none") {
					return false
				}
			}
		}
	}
	return true
}

func nadirCopy(card *goquery.Selection, q offer.Query) (offer.Offer, bool) {
	link := card.Find("a.nadirBook").First()
	o := offer.Offer{
		Site:  nadirDomain,
		Title: strings.TrimSpace(link.Text()),
		URL:   productURL(nadirDomain, link.AttrOr("href", "")),
	}
	if o.Title == "" || o.URL == "" {
		return offer.Offer{}, false
	}
	o.ListingID = nadirID(link.AttrOr("href", ""))
	amount, err := offer.ParseTRY(strings.TrimSpace(card.Find("a.price").First().Text()))
	if err != nil || amount <= 0 {
		return offer.Offer{}, false
	}
	o.Price = amount
	if seller := card.Find("a.sellerName").First(); seller.Length() > 0 {
		o.Seller = strings.TrimSpace(seller.Text())
		o.SellerID = nadirID(seller.AttrOr("href", ""))
	}
	o.Publisher = nadirPublisher(card)
	o.RawCondition = strings.TrimSpace(card.Find(".text-nadir").First().Text())
	o.Condition = nadirCondition(o.RawCondition)
	o.Collectible = nadirCollectible(o.Title)
	o.Set = nadirSet(o.Title)
	if o.Set {
		o.Format = "set"
	}
	o.Availability = nadirAvailability(card)
	if o.Availability == "sold" || relevance.NormalizeTurkish(o.RawCondition) == "satildi" {
		return offer.Offer{}, false
	}
	if o.Set != (q.Format == "set") {
		return offer.Offer{}, false
	}
	if declared := nadirISBNRe.FindStringSubmatch(card.Text()); declared != nil {
		o.DeclaredISBN = strings.TrimSpace(declared[1])
		if isbn, err := offer.NormalizeISBN(o.DeclaredISBN); err == nil {
			o.ISBN = isbn
		}
	}
	o.Shipping, o.ShippingReason = nadirShipping(card)
	return o, true
}

func nadirID(href string) string {
	if id := nadirIDRe.FindStringSubmatch(href); id != nil {
		return id[1]
	}
	return ""
}

func nadirPublisher(card *goquery.Selection) string {
	uls := card.Find("ul")
	if uls.Length() < 2 {
		return ""
	}
	var parts []string
	for _, li := range uls.Eq(1).Find("li").EachIter() {
		if text := strings.TrimSpace(li.Text()); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " / ")
}

func nadirCondition(raw string) string {
	switch relevance.NormalizeTurkish(raw) {
	case "yeni":
		return "new"
	case "yeni gibi":
		return "like-new"
	case "cok iyi":
		return "very-good"
	case "iyi":
		return "good"
	case "kabul edilebilir":
		return "acceptable"
	case "yipranmis", "hasarli":
		return "worn"
	}
	return ""
}

func nadirCollectible(title string) string {
	tokens := relevance.Tokenize(title)
	for i, tok := range tokens {
		switch tok {
		case "imzali":
			return "signed"
		case "ilkbaski":
			return "first-print"
		case "ilk":
			if i+1 < len(tokens) && tokens[i+1] == "baski" {
				return "first-print"
			}
		}
	}
	return ""
}

func nadirSet(title string) bool {
	for _, tok := range relevance.Tokenize(title) {
		switch tok {
		case "seti", "set", "takim", "kutu":
			return true
		}
	}
	return false
}

func nadirAvailability(card *goquery.Selection) string {
	href := card.Find(`[itemprop~="availability"]`).First().AttrOr("href", "")
	switch {
	case strings.HasSuffix(href, "InStock"):
		return "in-stock"
	case strings.HasSuffix(href, "OutOfStock"):
		return "out-of-stock"
	case strings.HasSuffix(href, "SoldOut"):
		return "sold"
	}
	return ""
}

// nadirShipping never guesses a freight amount: buyer-paid, conditional and
// unpriced cargo each leave the payable total unknown. Only a free badge or a
// stated kargo amount is evidence.
func nadirShipping(card *goquery.Selection) (*int64, string) {
	var texts []string
	conditional, mentionsCargo := false, false
	for _, node := range card.Find("*").EachIter() {
		if !nadirVisible(node) {
			continue
		}
		for _, text := range []string{strings.TrimSpace(nadirText(node)), strings.TrimSpace(node.AttrOr("title", ""))} {
			if text == "" {
				continue
			}
			texts = append(texts, text)
			if strings.Contains(strings.ToLower(text), "kargo") {
				mentionsCargo = true
			}
			if nadirFreeRe.MatchString(text) {
				if !nadirConditional(text) {
					free := int64(0)
					return &free, "free shipping"
				}
				conditional = true
			}
		}
	}
	joined := strings.Join(texts, " ")
	if nadirPayerRe.MatchString(joined) {
		return nil, "buyer-paid shipping"
	}
	if amount := nadirCargoRe.FindStringSubmatch(joined); amount != nil {
		if fee, err := offer.ParseTRY(amount[1] + " TL"); err == nil && fee > 0 {
			return &fee, "listed"
		}
	}
	if conditional {
		return nil, "conditional free shipping"
	}
	if mentionsCargo {
		return nil, "unspecified"
	}
	return nil, ""
}

func nadirConditional(text string) bool {
	normalized := relevance.NormalizeTurkish(text)
	for _, marker := range []string{"uzeri", "ustu", "uye", "kampanya", "sinir", "mont"} {
		if strings.Contains(normalized, marker) {
			return true
		}
	}
	return false
}
