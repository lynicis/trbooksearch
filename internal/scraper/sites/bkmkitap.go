package sites

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

const bkmDomain = "bkmkitap.com"

var bkmProductPath = regexp.MustCompile(`^(?:/kitap)?/[^/]+-[0-9]+/?$`)

func NewBkmkitap() scraper.Adapter {
	return bookstoreAdapter{
		domain: bkmDomain, search: "https://www.bkmkitap.com/arama?q={query}",
		empty: "Arama kriterlerinize uygun ürün bulunamadı.|Arama kriterlerinize uygun ürün bulunamadı. " +
			"Yukarıda yer alan aramanıza benzer tahminlere göz atabilir veya kategori menüsünden ilginizi çekenleri inceleyebilirsiniz.",
		// Only the mounted storefront results widget establishes a rendered empty state.
		emptyScope: ".ai-search-result[data-v-app]",
		parse:      bkmSearch, detail: bkmDetail,
		requireCount: true,
	}
}

type bkmNode struct {
	Type       json.RawMessage   `json:"@type"`
	Graph      []json.RawMessage `json:"@graph"`
	Items      []json.RawMessage `json:"itemListElement"`
	Count      int               `json:"numberOfItems"`
	Name       string            `json:"name"`
	URL        string            `json:"url"`
	ISBN       string            `json:"isbn"`
	BookFormat string            `json:"bookFormat"`
	Author     json.RawMessage   `json:"author"`
	Publisher  json.RawMessage   `json:"publisher"`
	Seller     json.RawMessage   `json:"seller"`
	Offers     json.RawMessage   `json:"offers"`
}

type bkmOffer struct {
	URL          string          `json:"url"`
	Price        json.Number     `json:"price"`
	Currency     string          `json:"priceCurrency"`
	Availability string          `json:"availability"`
	Condition    string          `json:"itemCondition"`
	Seller       json.RawMessage `json:"seller"`
}

func bkmSearch(doc *goquery.Document) bookstoreRows {
	var rows bookstoreRows
	bkmNodes(doc, func(node *bkmNode) {
		if !bkmType(node.Type, "ItemList") {
			return
		}
		rows.total = max(rows.total, node.Count)
		for _, raw := range node.Items {
			rows.seen++
			var item struct {
				Item json.RawMessage `json:"item"`
			}
			if json.Unmarshal(raw, &item) != nil || len(item.Item) == 0 {
				continue
			}
			var book bkmNode
			if json.Unmarshal(item.Item, &book) != nil {
				continue
			}
			if parsed, ok := bkmProduct(&book); ok {
				bkmAdd(&rows, parsed)
			}
		}
	})
	if rows.seen != 0 || rows.total > 0 {
		if rows.seen == 0 {
			rows.seen = rows.total
		}
		rows.offers = bkmVerified(rows.offers)
		return rows
	}
	return bkmCards(doc)
}

func bkmNodes(doc *goquery.Document, visit func(*bkmNode)) {
	for _, script := range doc.Find(`script[type="application/ld+json"]`).EachIter() {
		raw := json.RawMessage(strings.TrimSpace(script.Text()))
		bkmWalk(raw, visit)
	}
}

func bkmWalk(raw json.RawMessage, visit func(*bkmNode)) {
	if len(raw) == 0 {
		return
	}
	if raw[0] == '[' {
		var roots []json.RawMessage
		if json.Unmarshal(raw, &roots) == nil {
			for _, root := range roots {
				bkmWalk(root, visit)
			}
		}
		return
	}
	var node bkmNode
	if json.Unmarshal(raw, &node) != nil {
		return
	}
	visit(&node)
	for _, child := range node.Graph {
		bkmWalk(child, visit)
	}
}

func bkmType(raw json.RawMessage, want string) bool {
	var single string
	if json.Unmarshal(raw, &single) == nil {
		return bookstoreSchemaTerm(single) == strings.ToLower(want)
	}
	var types []string
	if json.Unmarshal(raw, &types) == nil {
		for _, kind := range types {
			if bookstoreSchemaTerm(kind) == strings.ToLower(want) {
				return true
			}
		}
	}
	return false
}

func bkmName(raw json.RawMessage) string {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		return strings.TrimSpace(name)
	}
	var named struct{ Name string }
	if json.Unmarshal(raw, &named) == nil {
		return strings.TrimSpace(named.Name)
	}
	return ""
}

func bkmProduct(node *bkmNode) (offer.Offer, bool) {
	book := bkmType(node.Type, "Book")
	bookMetadata := node.ISBN != "" || node.BookFormat != "" || len(node.Author) > 0 || len(node.Publisher) > 0
	if !book && (!bkmType(node.Type, "Product") || !bookMetadata) {
		return offer.Offer{}, false
	}
	link := bookstoreProductURL(bkmDomain, node.URL, bkmProductPath)
	title := strings.TrimSpace(node.Name)
	if link == "" || title == "" {
		return offer.Offer{}, false
	}
	var sale bkmOffer
	if json.Unmarshal(node.Offers, &sale) != nil {
		// Several offer objects are ambiguous without a verified seller-specific route.
		var sales []bkmOffer
		if json.Unmarshal(node.Offers, &sales) != nil || len(sales) != 1 {
			return offer.Offer{}, false
		}
		sale = sales[0]
	}
	if sale.URL != "" && bookstoreProductURL(bkmDomain, sale.URL, bkmProductPath) != link {
		return offer.Offer{}, false
	}
	price, err := offer.ParseTRY(sale.Price.String())
	if err != nil || price <= 0 || sale.Currency != "TRY" {
		return offer.Offer{}, false
	}
	seller := bkmName(sale.Seller)
	if productSeller := bkmName(node.Seller); productSeller != "" {
		if seller != "" && !strings.EqualFold(productSeller, seller) {
			return offer.Offer{}, false
		}
		seller = productSeller
	}
	o := offer.Offer{
		Site: bkmDomain, URL: link, Title: title, Seller: seller,
		Author: bkmName(node.Author), Publisher: bkmName(node.Publisher), Price: price,
	}
	bookstoreRecord(&o, "price", sale.Price.String()+" TRY")
	bookstoreRecord(&o, "seller", seller)
	bookstoreISBN(&o, node.ISBN)
	bookstoreFormat(&o, node.BookFormat)
	bookstoreAvailability(&o, sale.Availability)
	bookstoreCondition(&o, sale.Condition)
	return o, true
}

func bkmAdd(rows *bookstoreRows, row offer.Offer) {
	for i := range rows.offers {
		old := &rows.offers[i]
		if old.URL != row.URL {
			continue
		}
		if old.ISBN != row.ISBN || !strings.EqualFold(old.Seller, row.Seller) || old.Price != row.Price ||
			old.Title != row.Title || old.Availability != row.Availability || old.Condition != row.Condition ||
			old.Format != row.Format {
			// Suppress the listing instead of combining conflicting quotes from the page.
			old.Title = ""
		}
		return
	}
	rows.offers = append(rows.offers, row)
}

func bkmVerified(rows []offer.Offer) []offer.Offer {
	return slices.DeleteFunc(rows, func(o offer.Offer) bool { return o.Title == "" })
}

func bkmDetail(doc *goquery.Document, productLink string) (offer.Offer, bool) {
	var matches bookstoreRows
	bkmNodes(doc, func(node *bkmNode) {
		if actual, ok := bkmProduct(node); ok && actual.URL == productLink {
			bkmAdd(&matches, actual)
		}
	})
	if len(matches.offers) == 1 && matches.offers[0].Title != "" {
		return matches.offers[0], true
	}
	return offer.Offer{}, false
}

func bkmCards(doc *goquery.Document) bookstoreRows {
	var rows bookstoreRows
	for _, s := range doc.Find("div.waw-product").EachIter() {
		if !bookstoreVisible(s) {
			continue
		}
		rows.seen++
		price := s.AttrOr("data-price", "")
		if price == "" {
			price = bookstoreText(s, "a.waw-basket")
			price = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(price, "Sepete Ekle"), "Sepete Ekle"))
		}
		metadata := s.Find("p.txt-title")
		card := offer.Offer{
			Site: bkmDomain, Title: bookstoreText(s, "p.product-title"),
			Publisher: strings.TrimSpace(metadata.Eq(0).Text()), Author: strings.TrimSpace(metadata.Eq(1).Text()),
			URL: bookstoreProductLink(s.Find(".waw-product-item-area > a[href]"), bkmDomain, bkmProductPath),
		}
		if o, ok := bookstoreCard(card, s, price); ok {
			bkmAdd(&rows, o)
		}
	}
	rows.offers = bkmVerified(rows.offers)
	return rows
}
