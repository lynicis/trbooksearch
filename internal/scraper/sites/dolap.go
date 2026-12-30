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
	dolapDomain    = "dolap.com"
	dolapSearchURL = "https://dolap.com/ara?q={query}"
	dolapCards     = "div.col-xs-6.col-md-4"
)

var dolapListingRe = regexp.MustCompile(`-(\d+)(?:[/?#]|$)`)

type dolapAdapter struct{}

func NewDolap() scraper.Adapter { return dolapAdapter{} }

func (dolapAdapter) Source() scraper.Source { return sourceFor(dolapDomain) }

func (a dolapAdapter) Find(ctx context.Context, q offer.Query, fetch scraper.FetchFunc) (offer.Batch, error) {
	batch := offer.Batch{CheckedAt: time.Now()}
	req := scraper.Request{
		Source:  a.Source(),
		URL:     strings.Replace(dolapSearchURL, "{query}", url.QueryEscape(queryText(q)), 1),
		Render:  true,
		WaitFor: dolapCards,
	}
	doc, err := dolapDocument(ctx, req, fetch)
	if err != nil {
		return batch, err
	}
	seen := map[string]bool{}
	anyCard := false
	for _, card := range doc.Find(dolapCards).EachIter() {
		if err := ctx.Err(); err != nil {
			return batch, err
		}
		if !dolapVisible(card) {
			continue
		}
		anyCard = true
		o, ok := dolapCopy(card)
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
		if !anyCard && dolapEmpty(doc) {
			batch.ConfirmedEmpty, batch.Complete = true, true
			return batch, nil
		}
		if !anyCard {
			return batch, &scraper.FetchError{Outcome: scraper.LayoutChanged}
		}
	}
	return batch, nil
}

func dolapDocument(ctx context.Context, req scraper.Request, fetch scraper.FetchFunc) (*goquery.Document, error) {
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
	if dolapBlocked(doc) {
		return nil, &scraper.FetchError{Outcome: scraper.Denied}
	}
	return doc, nil
}

func dolapBlocked(doc *goquery.Document) bool {
	title := strings.ToLower(strings.TrimSpace(doc.Find("title").First().Text()))
	for _, prefix := range []string{"just a moment", "attention required", "access denied", "request blocked", "robot check", "verify you are human"} {
		if strings.HasPrefix(title, prefix) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(doc.Find("h1").First().Text()), "make sure you're not a robot")
}

func dolapEmpty(doc *goquery.Document) bool {
	for _, node := range doc.Find("*").EachIter() {
		if !dolapVisible(node) {
			continue
		}
		switch relevance.NormalizeTurkish(dolapText(node)) {
		case "aramaniza uygun sonuc bulunamadi", "aramaniza uygun ilan bulunamadi", "aramaniza uygun urun bulunamadi",
			"aramaniza uygun kitap bulunamadi", "hicbir sonuc bulunamadi", "sonuc bulunamadi", "ilan bulunamadi":
			return true
		}
	}
	return false
}

// dolapText returns the element's own text only, so an invisible descendant
// never leaks through a visible wrapper.
func dolapText(s *goquery.Selection) string {
	var b strings.Builder
	for _, child := range s.Contents().Nodes {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		}
	}
	return b.String()
}

func dolapVisible(s *goquery.Selection) bool {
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

// dolapCopy keeps only cards whose declared detail names a book category; the
// marketplace also lists fashion, and a bundle price must not reach the list.
func dolapCopy(card *goquery.Selection) (offer.Offer, bool) {
	detail := strings.TrimSpace(card.Find(".detail-footer .title-info-block .detail").First().Text())
	if detail != "" && !dolapBookDetail(detail) {
		return offer.Offer{}, false
	}
	href := strings.TrimSpace(card.Find(".img-block a").First().AttrOr("href", ""))
	o := offer.Offer{
		Site:      dolapDomain,
		Title:     strings.TrimSpace(card.Find(".detail-footer .title-info-block .title").First().Text()),
		URL:       productURL(dolapDomain, href),
		ListingID: dolapListingID(href),
		Seller:    strings.TrimSpace(card.Find(".detail-head .title-stars-block .title").First().Text()),
	}
	if o.Title == "" || o.URL == "" {
		return offer.Offer{}, false
	}
	amount, err := offer.ParseTRY(strings.TrimSpace(card.Find(".price-detail .price").First().Text()))
	if err != nil || amount <= 0 {
		return offer.Offer{}, false
	}
	o.Price = amount
	o.RawCondition = strings.TrimSpace(card.Find(".label-block span").First().Text())
	if strings.Contains(relevance.NormalizeTurkish(o.RawCondition), "yeni") {
		o.Condition = "new"
	}
	return o, true
}

func dolapListingID(href string) string {
	if id := dolapListingRe.FindStringSubmatch(href); id != nil {
		return id[1]
	}
	return ""
}

func dolapBookDetail(detail string) bool {
	for _, word := range relevance.Tokenize(detail) {
		switch word {
		case "kitap", "kitaplar", "edebiyat", "roman", "dergi":
			return true
		}
	}
	return false
}
