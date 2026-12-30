package sites

import (
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/relevance"
)

func bookstoreDocument(page string) (*goquery.Document, error) {
	var r io.Reader = strings.NewReader(page)
	// Router pages are already decoded. Offline legacy pages can still carry their original charset.
	if !utf8.ValidString(page) {
		decoded, err := charset.NewReader(r, "")
		if err != nil {
			return nil, err
		}
		r = decoded
	}
	return goquery.NewDocumentFromReader(r)
}

func bookstoreRecord(o *offer.Offer, field, value string) {
	if value == "" {
		return
	}
	if o.Evidence == nil {
		o.Evidence = make(map[string]string)
	}
	o.Evidence[field] = value
}

func bookstoreText(root *goquery.Selection, selector string) string {
	return strings.TrimSpace(root.Find(selector).First().Text())
}

func bookstoreCard(o offer.Offer, s *goquery.Selection, price string) (offer.Offer, bool) {
	if !bookstoreVisible(s) || o.Title == "" || o.URL == "" {
		return offer.Offer{}, false
	}
	if currency := bookstoreFact(s, "priceCurrency", "data-price-currency"); currency != "" && currency != "TRY" {
		return offer.Offer{}, false
	}
	amount, err := offer.ParseTRY(price)
	if err != nil || amount <= 0 {
		return offer.Offer{}, false
	}
	o.Price = amount
	bookstoreRecord(&o, "price", price)
	bookstoreReadFacts(&o, s)
	return o, true
}

func bookstoreValue(s *goquery.Selection) string {
	for _, attr := range [...]string{"content", "href", "value"} {
		if value, ok := s.Attr(attr); ok {
			return strings.TrimSpace(value)
		}
	}
	return strings.TrimSpace(s.Text())
}

func bookstoreFact(s *goquery.Selection, property, attribute string) string {
	if raw := strings.TrimSpace(s.AttrOr(attribute, "")); raw != "" {
		return raw
	}
	field := s.Find(`[itemprop~="` + property + `"]`).First()
	if field.Length() == 0 || !bookstoreVisible(field) {
		return ""
	}
	switch property {
	case "author", "publisher", "seller":
		if name := bookstoreText(field, `[itemprop~=name]`); name != "" {
			return name
		}
		if name := strings.TrimSpace(field.Text()); name != "" {
			return name
		}
		return strings.TrimSpace(field.AttrOr("content", ""))
	}
	return bookstoreValue(field)
}

func bookstoreReadFacts(o *offer.Offer, s *goquery.Selection) {
	bookstoreISBN(o, bookstoreLabeledISBN(s))
	bookstoreFormat(o, bookstoreFact(s, "bookFormat", "data-book-format"))
	bookstoreCondition(o, bookstoreFact(s, "itemCondition", "data-condition"))
	bookstoreAvailability(o, bookstoreFact(s, "availability", "data-availability"))
	bookstoreDispatch(o, s)
	if o.Author == "" {
		o.Author = bookstoreFact(s, "author", "data-author-name")
	}
	if o.Publisher == "" {
		o.Publisher = bookstoreFact(s, "publisher", "data-publisher-name")
	}
	o.Seller = bookstoreFact(s, "seller", "data-seller-name")
	bookstoreRecord(o, "seller", o.Seller)
}

func bookstoreLabeledISBN(s *goquery.Selection) string {
	values := []string{}
	if raw := strings.TrimSpace(s.AttrOr("data-isbn", "")); raw != "" {
		values = append(values, raw)
	}
	for _, field := range s.Find(`[itemprop~=isbn]`).EachIter() {
		if raw := bookstoreValue(field); raw != "" && bookstoreVisible(field) {
			values = append(values, raw)
		}
	}
	for _, label := range s.Find("th, td:first-child, dt").EachIter() {
		if !bookstoreVisible(label) {
			continue
		}
		switch relevance.NormalizeTurkish(label.Text()) {
		case "isbn", "isbn10", "isbn13", "isbn 10", "isbn 13", "isbn barkod", "barkod", "barkod no", "barkod numarasi":
			if raw := bookstoreValue(label.NextFiltered("td,dd")); raw != "" {
				values = append(values, raw)
			}
		}
	}
	if len(values) == 0 {
		return ""
	}
	first, _ := offer.NormalizeISBN(values[0])
	for _, raw := range values[1:] {
		isbn, _ := offer.NormalizeISBN(raw)
		if raw != values[0] && (isbn == "" || isbn != first) {
			return strings.Join(slices.Compact(values), " / ")
		}
	}
	return values[0]
}

func bookstoreISBN(o *offer.Offer, raw string) {
	if raw != "" {
		o.DeclaredISBN = strings.TrimSpace(raw)
		o.ISBN, _ = offer.NormalizeISBN(o.DeclaredISBN)
		bookstoreRecord(o, "isbn", o.DeclaredISBN)
	}
}

func bookstoreFormat(o *offer.Offer, raw string) {
	if raw != "" {
		bookstoreRecord(o, "format", raw)
	}
	switch bookstoreSchemaTerm(raw) {
	case "paperback", "hardcover", "physical", "karton kapak", "sert kapak", "ciltli", "ince kapak", "ciltsiz", "basili kitap":
		o.Format = "physical"
	case "ebook", "e book", "e kitap", "ekitap":
		o.Format = "ebook"
	case "audiobook", "audio", "sesli kitap":
		o.Format = "audio"
	case "set", "kitap seti", "kutu set":
		o.Format, o.Set = "set", true
	}
	if o.Format == "" || o.Format == "physical" {
		title := " " + relevance.NormalizeTurkish(o.Title) + " "
		if strings.Contains(title, " kutu set ") || strings.Contains(title, " kitap seti ") {
			o.Format, o.Set = "set", true
			bookstoreRecord(o, "format", o.Title)
		}
	}
}

func bookstoreSchemaTerm(raw string) string {
	if term, ok := strings.CutPrefix(raw, "https://schema.org/"); ok {
		raw = term
	}
	if term, ok := strings.CutPrefix(raw, "http://schema.org/"); ok {
		raw = term
	}
	return relevance.NormalizeTurkish(raw)
}

func bookstoreCondition(o *offer.Offer, raw string) {
	if raw == "" {
		return
	}
	o.RawCondition = raw
	bookstoreRecord(o, "condition", raw)
	switch bookstoreSchemaTerm(raw) {
	case "newcondition", "new", "yeni":
		o.Condition = "new"
	case "like new", "yeni gibi":
		o.Condition = "like-new"
	case "very good", "cok iyi":
		o.Condition = "very-good"
	case "good", "iyi":
		o.Condition = "good"
	}
}

func bookstoreAvailability(o *offer.Offer, raw string) {
	if raw == "" {
		return
	}
	bookstoreRecord(o, "availability", raw)
	switch bookstoreSchemaTerm(raw) {
	case "instock", "in stock", "stokta", "stokta var":
		o.Availability = "in-stock"
	case "preorder", "presale", "backorder", "orderable", "tedarik edilebilir", "on siparis":
		o.Availability = "orderable"
	case "outofstock", "out of stock", "stokta yok", "tukendi":
		o.Availability = "out-of-stock"
	case "soldout", "sold out", "satildi":
		o.Availability = "sold"
	case "discontinued", "withdrawn", "yayindan kaldirildi":
		o.Availability = "withdrawn"
	}
}

func bookstoreDispatch(o *offer.Offer, s *goquery.Selection) {
	for _, p := range s.Find("p, li, td, dd, [itemprop=deliveryLeadTime], [data-dispatch]").EachIter() {
		if !bookstoreVisible(p) {
			continue
		}
		text := strings.TrimSpace(p.AttrOr("data-dispatch", p.Text()))
		normal := relevance.NormalizeTurkish(text)
		supplier := strings.Contains(normal, "tedarikciden temin") || strings.Contains(normal, "tedarikci stok") ||
			strings.Contains(normal, "tedarik suresi")
		if supplier {
			o.Dispatch = text
			bookstoreRecord(o, "dispatch", text)
			if o.Availability == "in-stock" || o.Availability == "" {
				o.Availability = "orderable"
			}
			return
		}
	}
}

func bookstorePrice(s *goquery.Selection) string {
	const struck = "del,s,strike,.old-price,.list-price,.original-price,.line-through"
	for _, p := range s.EachIter() {
		if !bookstoreVisible(p) || p.Closest(struck).Length() != 0 || p.Find(struck).Length() != 0 {
			continue
		}
		text := bookstoreValue(p)
		if price, err := offer.ParseTRY(text); err == nil && price > 0 {
			return text
		}
	}
	return ""
}

func bookstoreVisibleText(doc *goquery.Document, phrases string) bool {
	wanted := strings.Split(phrases, "|")
	for _, s := range doc.Find("body p,body div,body span,body section,body h1,body h2,body h3,body [role]").EachIter() {
		if !bookstoreVisible(s) {
			continue
		}
		var b strings.Builder
		bookstoreVisibleContent(s.Get(0), &b)
		if slices.Contains(wanted, strings.Join(strings.Fields(b.String()), " ")) {
			return true
		}
	}
	return false
}

func bookstoreVisibleContent(n *html.Node, b *strings.Builder) {
	if bookstoreHidden(n) {
		return
	}
	if n.Type == html.TextNode {
		b.WriteString(n.Data)
		return
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		bookstoreVisibleContent(child, b)
	}
}

func bookstoreVisible(s *goquery.Selection) bool {
	for n := s.Get(0); n != nil; n = n.Parent {
		if bookstoreHidden(n) {
			return false
		}
	}
	return true
}

func bookstoreHidden(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return false
	}
	switch n.Data {
	case "template", "script", "noscript", "style":
		return true
	}
	for _, attr := range n.Attr {
		switch attr.Key {
		case "hidden", "inert":
			return true
		case "aria-hidden":
			if strings.EqualFold(attr.Val, "true") {
				return true
			}
		case "class":
			for name := range strings.FieldsSeq(attr.Val) {
				if name == "hidden" || name == "d-none" || name == "invisible" || name == "sr-only" {
					return true
				}
			}
		case "style":
			style := strings.Join(strings.Fields(strings.ToLower(attr.Val)), "")
			if strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden") {
				return true
			}
		}
	}
	return false
}
