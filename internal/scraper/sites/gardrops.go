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
	gardropsDomain    = "gardrops.com"
	gardropsSearchURL = "https://www.gardrops.com/search?q={query}"
	gardropsCards     = "div.grid.grid-cols-2 > div.flex.flex-col"
	// The platform charges a buyer protection fee that depends on order amount
	// and package size, so no card ever carries a verified mandatory fee.
	gardropsFeeUnknown = "buyer protection fee depends on order and package"
)

var (
	gardropsSlugRe  = regexp.MustCompile(`^/(.+)-[a-f0-9]{16}-p-(\d+)-(\d+)$`)
	gardropsBadgeRe = regexp.MustCompile(`(?i)(ücretsiz\s*kargo|kargo\s*bedava)`)
)

type gardropsAdapter struct{}

func NewGardrops() scraper.Adapter { return gardropsAdapter{} }

func (gardropsAdapter) Source() scraper.Source { return sourceFor(gardropsDomain) }

func (a gardropsAdapter) Find(ctx context.Context, q offer.Query, fetch scraper.FetchFunc) (offer.Batch, error) {
	batch := offer.Batch{CheckedAt: time.Now()}
	req := scraper.Request{
		Source:  a.Source(),
		URL:     strings.Replace(gardropsSearchURL, "{query}", url.QueryEscape(queryText(q)), 1),
		Render:  true,
		WaitFor: gardropsCards,
	}
	doc, err := gardropsDocument(ctx, req, fetch)
	if err != nil {
		return batch, err
	}
	seen := map[string]bool{}
	anyCard := false
	for _, card := range doc.Find(gardropsCards).EachIter() {
		if err := ctx.Err(); err != nil {
			return batch, err
		}
		if !gardropsVisible(card) {
			continue
		}
		anyCard = true
		o, ok := gardropsCopy(card)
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
		if !anyCard && gardropsEmpty(doc) {
			batch.ConfirmedEmpty, batch.Complete = true, true
			return batch, nil
		}
		if !anyCard {
			return batch, &scraper.FetchError{Outcome: scraper.LayoutChanged}
		}
	}
	return batch, nil
}

func gardropsDocument(ctx context.Context, req scraper.Request, fetch scraper.FetchFunc) (*goquery.Document, error) {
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
	if gardropsBlocked(doc) {
		return nil, &scraper.FetchError{Outcome: scraper.Denied}
	}
	return doc, nil
}

func gardropsBlocked(doc *goquery.Document) bool {
	title := strings.ToLower(strings.TrimSpace(doc.Find("title").First().Text()))
	for _, prefix := range []string{"just a moment", "attention required", "access denied", "request blocked", "robot check", "verify you are human"} {
		if strings.HasPrefix(title, prefix) {
			return true
		}
	}
	return strings.Contains(strings.ToLower(doc.Find("h1").First().Text()), "make sure you're not a robot")
}

func gardropsEmpty(doc *goquery.Document) bool {
	for _, node := range doc.Find("*").EachIter() {
		if !gardropsVisible(node) {
			continue
		}
		switch relevance.NormalizeTurkish(gardropsText(node)) {
		case "aramaniza uygun sonuc bulunamadi", "aramaniza uygun ilan bulunamadi", "aramaniza uygun urun bulunamadi",
			"aramaniza uygun kitap bulunamadi", "hicbir sonuc bulunamadi", "sonuc bulunamadi", "ilan bulunamadi":
			return true
		}
	}
	return false
}

// gardropsText returns the element's own text only, so an invisible descendant
// never leaks through a visible wrapper.
func gardropsText(s *goquery.Selection) string {
	var b strings.Builder
	for _, child := range s.Contents().Nodes {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		}
	}
	return b.String()
}

func gardropsVisible(s *goquery.Selection) bool {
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

// gardropsCopy reads the image description for the title. A URL slug alone
// never identifies the book, so cards whose only description is generic are
// dropped rather than guessed from the link.
func gardropsCopy(card *goquery.Selection) (offer.Offer, bool) {
	link := card.Find("a.relative.block").First()
	href := strings.TrimSpace(link.AttrOr("href", ""))
	o := offer.Offer{
		Site: gardropsDomain,
		URL:  productURL(gardropsDomain, href),
	}
	if o.URL == "" {
		return offer.Offer{}, false
	}
	if m := gardropsSlugRe.FindStringSubmatch(href); m != nil {
		o.ListingID = m[2]
		o.SellerID = m[3]
	}
	o.Title = strings.TrimSpace(link.Find("img").First().AttrOr("alt", ""))
	if o.Title == "" || relevance.NormalizeTurkish(o.Title) == "diger" {
		return offer.Offer{}, false
	}
	amount, err := offer.ParseTRY(strings.TrimSpace(card.Find("p.text-smd.font-medium").First().Text()))
	if err != nil || amount <= 0 {
		return offer.Offer{}, false
	}
	o.Price = amount
	for _, p := range card.Find("div.absolute.inset-x-0.bottom-0 p").EachIter() {
		text := strings.TrimSpace(p.Text())
		if !gardropsVisible(p) {
			continue
		}
		if strings.Contains(strings.ToLower(text), "yeni") {
			o.RawCondition = text
			o.Condition = "new"
		}
		if gardropsBadgeRe.MatchString(text) {
			free := int64(0)
			o.Shipping = &free
			o.ShippingReason = "free shipping"
		}
	}
	o.FeesReason = gardropsFeeUnknown
	return o, true
}
