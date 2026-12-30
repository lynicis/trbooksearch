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
	letgoDomain    = "letgo.com"
	letgoSearchURL = "https://www.letgo.com/arama?q={query}&category=Kitap%2C+Dergi+%26+Film"
	letgoCards     = `[data-testid="item-card"]`
)

var (
	letgoListingRe = regexp.MustCompile(`iid-(\d+)|-(\d+)(?:[/?#]|$)`)
	letgoPriceRe   = regexp.MustCompile(`\bTL\b`)
)

type letgoAdapter struct{}

func NewLetgo() scraper.Adapter { return letgoAdapter{} }

func (letgoAdapter) Source() scraper.Source { return sourceFor(letgoDomain) }

func (a letgoAdapter) Find(ctx context.Context, q offer.Query, fetch scraper.FetchFunc) (offer.Batch, error) {
	batch := offer.Batch{CheckedAt: time.Now()}
	req := scraper.Request{
		Source:  a.Source(),
		URL:     strings.Replace(letgoSearchURL, "{query}", url.QueryEscape(queryText(q)), 1),
		Render:  true,
		WaitFor: letgoCards,
	}
	doc, err := letgoDocument(ctx, req, fetch)
	if err != nil {
		return batch, err
	}
	seen := map[string]bool{}
	anyCard := false
	for _, card := range doc.Find(letgoCards).EachIter() {
		if err := ctx.Err(); err != nil {
			return batch, err
		}
		if !letgoVisible(card) {
			continue
		}
		anyCard = true
		o, ok := letgoCopy(card)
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
		if !anyCard && letgoEmpty(doc) {
			batch.ConfirmedEmpty, batch.Complete = true, true
			return batch, nil
		}
		if !anyCard {
			return batch, &scraper.FetchError{Outcome: scraper.LayoutChanged}
		}
	}
	return batch, nil
}

func letgoDocument(ctx context.Context, req scraper.Request, fetch scraper.FetchFunc) (*goquery.Document, error) {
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
	if letgoBlocked(doc) {
		return nil, &scraper.FetchError{Outcome: scraper.Denied}
	}
	return doc, nil
}

func letgoBlocked(doc *goquery.Document) bool {
	title := strings.ToLower(strings.TrimSpace(doc.Find("title").First().Text()))
	for _, prefix := range []string{"just a moment", "attention required", "access denied", "request blocked", "robot check", "verify you are human"} {
		if strings.HasPrefix(title, prefix) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(doc.Find("h1").First().Text()), "make sure you're not a robot")
}

func letgoEmpty(doc *goquery.Document) bool {
	for _, node := range doc.Find("*").EachIter() {
		if !letgoVisible(node) {
			continue
		}
		switch relevance.NormalizeTurkish(letgoText(node)) {
		case "aramaniza uygun sonuc bulunamadi", "aramaniza uygun ilan bulunamadi", "aramaniza uygun urun bulunamadi",
			"aramaniza uygun kitap bulunamadi", "hicbir sonuc bulunamadi", "sonuc bulunamadi", "ilan bulunamadi":
			return true
		}
	}
	return false
}

// letgoText returns the element's own text only, so an invisible descendant
// never leaks through a visible wrapper.
func letgoText(s *goquery.Selection) string {
	var b strings.Builder
	for _, child := range s.Contents().Nodes {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		}
	}
	return b.String()
}

func letgoVisible(s *goquery.Selection) bool {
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

// letgoCopy keeps the card's own evidence. A location is not a merchant, so
// the seller stays unknown, and shipping is always buyer-arranged on this page.
func letgoCopy(card *goquery.Selection) (offer.Offer, bool) {
	href := strings.TrimSpace(card.Find("a").First().AttrOr("href", ""))
	o := offer.Offer{
		Site:      letgoDomain,
		URL:       productURL(letgoDomain, href),
		ListingID: letgoListingID(href),
	}
	if o.URL == "" {
		return offer.Offer{}, false
	}
	body := card.Find(`[data-slot="item-card-body"]`)
	o.Title = strings.TrimSpace(body.Find("div.line-clamp-1").First().Text())
	if o.Title == "" {
		o.Title = strings.TrimSpace(card.Find(`[data-slot="item-card-image"] img`).First().AttrOr("alt", ""))
	}
	if o.Title == "" {
		return offer.Offer{}, false
	}
	for _, p := range body.Find("p").EachIter() {
		text := strings.TrimSpace(p.Text())
		if !letgoPriceRe.MatchString(text) {
			continue
		}
		amount, err := offer.ParseTRY(text)
		if err == nil && amount > 0 {
			o.Price = amount
			break
		}
	}
	if o.Price <= 0 {
		return offer.Offer{}, false
	}
	return o, true
}

func letgoListingID(href string) string {
	if m := letgoListingRe.FindStringSubmatch(href); m != nil {
		for _, group := range m[1:] {
			if group != "" {
				return group
			}
		}
	}
	return ""
}
