package sites

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/relevance"
	"github.com/lynicis/trbooksearch/internal/scraper"
)

type bookstoreAdapter struct {
	domain, search, wait, empty string
	emptyScope                  string
	parse                       func(*goquery.Document) bookstoreRows
	detail                      func(*goquery.Document, string) (offer.Offer, bool)
	requireCount                bool
}

type bookstoreRows struct {
	offers      []offer.Offer
	seen, total int
}

type bookstorePage struct {
	bookstoreRows
	url, next  string
	continuing bool
	empty      bool
}

func (a bookstoreAdapter) Source() scraper.Source { return sourceFor(a.domain) }

func (a bookstoreAdapter) Find(ctx context.Context, q offer.Query, fetch scraper.FetchFunc) (offer.Batch, error) {
	batch := offer.Batch{CheckedAt: time.Now()}
	if err := ctx.Err(); err != nil {
		return batch, err
	}
	source := a.Source()
	searchURL := strings.Replace(a.search, "{query}", url.QueryEscape(queryText(q)), 1)
	req := scraper.Request{Source: source, URL: searchURL, Render: !source.HTTP && source.Render, WaitFor: a.wait}
	first, err := a.read(ctx, req, searchURL, fetch)
	if err != nil {
		return batch, err
	}
	if source.Render && !req.Render && first.seen == 0 && !first.empty {
		// A raw HTML template is not evidence of a visible empty state.
		req.Render = true
		first, err = a.read(ctx, req, searchURL, fetch)
		if err != nil {
			return batch, err
		}
	}
	if first.empty {
		batch.ConfirmedEmpty, batch.Complete = true, true
		return batch, nil
	}
	if len(first.offers) == 0 {
		return batch, bookstorePageFailure(first.seen)
	}

	batch.Offers = first.offers
	fullyRead := first.seen == len(first.offers)
	if q.Limit > 0 && len(batch.Offers) > q.Limit {
		batch.Offers = batch.Offers[:q.Limit]
		fullyRead = false
	}
	last := first
	if first.next != "" && (q.Limit <= 0 || len(batch.Offers) < q.Limit) {
		visited := map[string]bool{productURL(a.domain, searchURL): true, first.url: true}
		for last.next != "" && (q.Limit <= 0 || len(batch.Offers) < q.Limit) {
			req.URL = last.next
			if visited[req.URL] {
				break
			}
			var next bookstorePage
			next, err = a.read(ctx, req, searchURL, fetch)
			if err != nil {
				break
			}
			if visited[next.url] {
				break
			}
			visited[req.URL], visited[next.url] = true, true
			if len(next.offers) == 0 {
				err = bookstorePageFailure(next.seen)
				break
			}
			count := len(batch.Offers)
			pageComplete := bookstoreAppendPage(&batch, next, q.Limit)
			fullyRead = fullyRead && pageComplete
			if count == len(batch.Offers) {
				break
			}
			last = next
		}
	}
	batch.Complete = err == nil && fullyRead && !last.continuing &&
		(first.total == 0 && !a.requireCount || first.total == len(batch.Offers))
	if err == nil && !first.continuing {
		err = a.enrich(ctx, req, q, fetch, &batch)
	}
	for i := range batch.Offers {
		batch.Offers[i].CheckedAt = batch.CheckedAt
	}
	return batch, err
}

func (a bookstoreAdapter) read(
	ctx context.Context, req scraper.Request, searchURL string, fetch scraper.FetchFunc,
) (bookstorePage, error) {
	if err := ctx.Err(); err != nil {
		return bookstorePage{}, err
	}
	page, err := fetch(ctx, req)
	if err != nil {
		return bookstorePage{}, err
	}
	if err := ctx.Err(); err != nil {
		return bookstorePage{}, err
	}
	doc, err := bookstoreDocument(page.HTML)
	if err != nil {
		return bookstorePage{}, &scraper.FetchError{Outcome: scraper.LayoutChanged, Err: err}
	}
	actualURL := req.URL
	if page.FinalURL != "" {
		actualURL = page.FinalURL
	}
	canonical := productURL(a.domain, actualURL)
	if canonical == "" || !bookstoreSameSearch(searchURL, canonical) {
		return bookstorePage{}, &scraper.FetchError{Outcome: scraper.Unverifiable}
	}
	rows := a.parse(doc)
	next, continuing := bookstorePagination(doc, searchURL, actualURL, a.domain)
	result := bookstorePage{bookstoreRows: rows, url: canonical, next: next, continuing: continuing}
	rendered := page.Method == "blood" || page.Method == "blood-proxy" || page.Method == "firecrawl" ||
		page.Method == "" && req.Render
	if rows.seen == 0 && !continuing && (!a.requireCount || rendered) {
		root := doc.Find("body")
		if a.emptyScope != "" {
			root = root.Find(a.emptyScope)
		}
		result.empty = bookstoreVisibleText(root, a.empty)
	}
	return result, nil
}

func bookstorePageFailure(seen int) error {
	outcome := scraper.LayoutChanged
	if seen > 0 {
		outcome = scraper.Unverifiable
	}
	return &scraper.FetchError{Outcome: outcome}
}

func bookstoreAppendPage(batch *offer.Batch, next bookstorePage, limit int) bool {
	fullyRead := next.seen == len(next.offers)
	for i := range next.offers {
		row := &next.offers[i]
		duplicate := false
		for j := range batch.Offers {
			prior := &batch.Offers[j]
			if prior.URL == row.URL && strings.EqualFold(prior.Seller, row.Seller) {
				duplicate = true
				break
			}
		}
		if duplicate {
			fullyRead = false
			continue
		}
		if limit > 0 && len(batch.Offers) == limit {
			fullyRead = false
			break
		}
		batch.Offers = append(batch.Offers, *row)
	}
	return fullyRead
}

// A pagination target must keep the search path and all active search filters.
func bookstoreSameSearch(initial, other string) bool {
	a, err := url.Parse(initial)
	if err != nil {
		return false
	}
	b, err := url.Parse(other)
	if err != nil || a.Scheme != b.Scheme || a.Host != b.Host || a.Path != b.Path {
		return false
	}
	params, err := url.ParseQuery(b.RawQuery)
	if err != nil {
		return false
	}
	for key, values := range a.Query() {
		if !slices.Equal(values, params[key]) {
			return false
		}
	}
	return true
}

func bookstorePagination(doc *goquery.Document, initial, current, domain string) (next string, continuing bool) {
	base, err := url.Parse(current)
	if err != nil {
		return "", false
	}
	controls := `a[rel~=next],head link[rel~=next],a[aria-label="Sonraki"],button[aria-label="Sonraki"],button[data-page]`
	var ambiguous bool
	for _, control := range doc.Find(controls).EachIter() {
		if !bookstoreVisible(control) || control.Is(`[disabled],[aria-disabled="true"],[aria-current=page]`) {
			continue
		}
		continuing = true
		href, _ := control.Attr("href")
		if href == "" || strings.HasPrefix(strings.TrimSpace(href), "#") {
			continue
		}
		link, err := base.Parse(href)
		if err != nil {
			continue
		}
		candidate := productURL(domain, link.String())
		if candidate == "" || !bookstoreSameSearch(initial, candidate) {
			continue
		}
		ambiguous = ambiguous || next != "" && next != candidate
		next = candidate
	}
	if ambiguous {
		next = ""
	}
	return next, continuing
}

func (a bookstoreAdapter) enrich(
	ctx context.Context, req scraper.Request, q offer.Query, fetch scraper.FetchFunc, batch *offer.Batch,
) error {
	best, bestScore := -1, 0.0
	for i := range batch.Offers {
		o := &batch.Offers[i]
		if score := bookstoreDetailScore(q, o); score > bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		batch.Complete = false
		return err
	}
	listing := &batch.Offers[best]
	req.URL, req.WaitFor = listing.URL, "h1"
	page, err := fetch(ctx, req)
	if err != nil {
		batch.Complete = false
		return err
	}
	if err := ctx.Err(); err != nil {
		batch.Complete = false
		return err
	}
	doc, err := bookstoreDocument(page.HTML)
	if err != nil || (page.FinalURL != "" && productURL(a.domain, page.FinalURL) != listing.URL) {
		batch.Complete = false
		return nil
	}
	var detail offer.Offer
	var found bool
	if a.detail != nil {
		detail, found = a.detail(doc, listing.URL)
	} else {
		detail, found = a.bookDetail(doc, listing.URL)
	}
	if !found || !strings.EqualFold(detail.Seller, listing.Seller) ||
		relevance.NormalizeTurkish(detail.Title) != relevance.NormalizeTurkish(listing.Title) {
		return nil
	}
	if detail.ISBN != "" && listing.ISBN != "" && detail.ISBN != listing.ISBN {
		bookstoreRecord(listing, "isbn-conflict", listing.DeclaredISBN+" / "+detail.DeclaredISBN)
		listing.DeclaredISBN, listing.ISBN = "", ""
		batch.Complete = false
		return nil
	}
	if detail.DeclaredISBN != "" && (listing.ISBN == "" || detail.ISBN == listing.ISBN) {
		listing.DeclaredISBN, listing.ISBN = detail.DeclaredISBN, detail.ISBN
		bookstoreRecord(listing, "isbn", detail.DeclaredISBN)
	}
	if listing.Author == "" {
		listing.Author = detail.Author
	}
	if listing.Publisher == "" {
		listing.Publisher = detail.Publisher
	}
	if listing.Format == "" {
		listing.Format, listing.Set = detail.Format, detail.Set
		bookstoreRecord(listing, "format", detail.Evidence["format"])
	}
	if detail.Availability != "" {
		listing.Availability = detail.Availability
		bookstoreRecord(listing, "availability", detail.Evidence["availability"])
	}
	if detail.Dispatch != "" {
		listing.Dispatch = detail.Dispatch
		bookstoreRecord(listing, "dispatch", detail.Dispatch)
	}
	if detail.Condition != "" {
		listing.Condition, listing.RawCondition = detail.Condition, detail.RawCondition
		bookstoreRecord(listing, "condition", detail.RawCondition)
	}
	if detail.Price > 0 && detail.Price != listing.Price {
		listing.Price = detail.Price
		bookstoreRecord(listing, "price", detail.Evidence["price"])
	}
	return nil
}

const bookstoreBookScope = `[itemscope][itemtype~="https://schema.org/Book"]`
const bookstoreProductScope = `[itemscope][itemtype~="https://schema.org/Product"]`

func (a bookstoreAdapter) bookDetail(doc *goquery.Document, link string) (offer.Offer, bool) {
	var match *goquery.Selection
	for _, book := range doc.Find(bookstoreBookScope).EachIter() {
		// Do not borrow fields from embedded product or recommendation scopes.
		if !bookstoreVisible(book) || book.Find(bookstoreBookScope+","+bookstoreProductScope).Length() != 0 {
			continue
		}
		urls := book.Find(`[itemprop~="url"]`).FilterFunction(func(_ int, field *goquery.Selection) bool {
			return field.Closest("[itemscope]").Get(0) == book.Get(0)
		})
		if urls.Length() != 1 || productURL(a.domain, bookstoreValue(urls)) != link {
			continue
		}
		if match != nil {
			return offer.Offer{}, false
		}
		match = book
	}
	if match == nil {
		return offer.Offer{}, false
	}
	o := offer.Offer{Title: bookstoreText(match, "h1")}
	bookstoreReadFacts(&o, match)
	return o, true
}

func bookstoreDetailScore(q offer.Query, o *offer.Offer) float64 {
	incomplete := o.ISBN == "" || o.Format == "" || o.Condition == "" || o.Availability == "" ||
		o.Author == "" || o.Publisher == ""
	if !incomplete || o.Availability == "sold" || o.Availability == "out-of-stock" || o.Availability == "withdrawn" {
		return 0
	}
	if q.Author != "" && o.Author != "" && relevance.FieldMatchScore(o.Author, q.Author) == 0 ||
		q.Publisher != "" && o.Publisher != "" && relevance.FieldMatchScore(o.Publisher, q.Publisher) == 0 ||
		q.Format != "" && o.Format != "" && q.Format != o.Format {
		return 0
	}
	if q.ISBN != "" {
		if o.ISBN == q.ISBN {
			return 2
		}
		if o.ISBN != "" || q.ISBNMetadata == nil {
			return 0
		}
		q.Text = q.ISBNMetadata.Title
	}
	if score := relevance.ComputeRelevance(o.Title, "", "", q.Text, "", ""); score >= q.MinRelevance {
		return score
	}
	return 0
}

func bookstoreProductLink(s *goquery.Selection, domain string, path *regexp.Regexp) string {
	for _, a := range s.EachIter() {
		href, _ := a.Attr("href")
		if link := bookstoreProductURL(domain, href, path); link != "" {
			return link
		}
	}
	return ""
}

func bookstoreProductURL(domain, href string, path *regexp.Regexp) string {
	link := productURL(domain, href)
	u, err := url.Parse(link)
	if err != nil || !path.MatchString(strings.ToLower(u.Path)) {
		return ""
	}
	for key := range u.Query() {
		switch strings.ToLower(key) {
		case "route", "cart", "add_to_cart", "addtocart", "checkout", "sepet", "buy", "quickorder", "redirect":
			return ""
		}
	}
	u.Host = "www." + domain
	return u.String()
}
