package offer

import (
	"math"
	"slices"
	"testing"
	"time"
)

const duneISBN = "9786053754794"

func comparisonOffer() Offer {
	return Offer{
		Site: "amazon.com.tr", SellerID: "seller-a", ListingID: "listing", VariantID: "copy-1",
		Title: "Dune", Author: "Frank Herbert", Publisher: "İthaki", ISBN: duneISBN,
		Format: "physical", Collectible: "ordinary", Condition: "new", Availability: "in-stock",
		Price: 10_000, Shipping: new(int64(3_500)), Fees: new(int64(1_500)),
	}
}

func TestCompare(t *testing.T) {
	t.Parallel()

	t.Run("rank a verified edition without merging sellers or copies", func(t *testing.T) {
		t.Parallel()
		a := comparisonOffer()
		b := a
		b.SellerID, b.Price, b.Shipping = "seller-b", 2_000, nil
		copy2 := a
		copy2.VariantID, copy2.Price = "copy-2", 11_000
		sequel := a
		sequel.ListingID, sequel.Title, sequel.ISBN = "sequel", "Dune Mesihi", ""
		set := a
		set.ListingID, set.Set = "set", true
		conflict := a
		conflict.ListingID, conflict.ISBN = "other-edition", "9780804429573"
		rows := Compare(Query{ISBN: duneISBN, ISBNMetadata: &ISBNMetadata{
			ISBN: duneISBN, Title: a.Title, Author: a.Author, Publisher: a.Publisher,
		}}, Buyer{}, []Offer{a, b, a, copy2, sequel, set, conflict})
		if len(rows) != 3 {
			t.Fatalf("want two sellers and two copies with no duplicates, got %+v", rows)
		}
		ids := map[string]bool{}
		for _, row := range rows {
			if row.ID == "" || ids[row.ID] || row.Match != "exact" || row.Group != rows[0].Group {
				t.Fatalf("want distinct IDs in one verified edition, got %+v", rows)
			}
			ids[row.ID] = true
			if row.Offer.SellerID == "seller-b" && (row.Total != nil || row.Reason == "") {
				t.Errorf("unknown shipping must leave the total unknown: %+v", row)
			}
		}
		cheapest := Cheapest(rows, rows[0].Group, 3)
		if len(cheapest) != 2 || cheapest[0].Offer.VariantID != "copy-1" || *cheapest[0].Total != 15_000 {
			t.Fatalf("want the complete 15000-kuruş offer first, got %+v", cheapest)
		}
	})

	t.Run("only separately verified metadata supports ISBN-less candidates", func(t *testing.T) {
		t.Parallel()
		base := comparisonOffer()
		sku := base
		sku.ListingID, sku.ISBN = duneISBN, ""
		work := sku
		work.ListingID, work.Publisher = "unknown-publisher", ""
		wrongAuthor := sku
		wrongAuthor.ListingID, wrongAuthor.Author = "wrong-author", "Brian Herbert"
		wrongPublisher := sku
		wrongPublisher.ListingID, wrongPublisher.Publisher = "wrong-publisher", "Other"
		titleOnly := sku
		titleOnly.ListingID, titleOnly.Author = "title-only", ""
		conflictingDeclaration := sku
		conflictingDeclaration.ListingID, conflictingDeclaration.DeclaredISBN = "conflicting-isbn", "0-8044-2957-X"
		input := []Offer{base, sku, work, wrongAuthor, wrongPublisher, titleOnly, conflictingDeclaration}
		for _, tc := range []struct {
			name string
			meta *ISBNMetadata
			want []string
		}{
			{name: "no inherited ISBN from another offer", want: []string{"exact"}},
			{name: "wrong metadata ISBN", meta: &ISBNMetadata{
				ISBN: "9780804429573", Title: "Dune", Author: "Frank Herbert",
			}, want: []string{"exact"}},
			{name: "independent evidence", meta: &ISBNMetadata{
				ISBN: duneISBN, Title: "DUNE", Author: "FRANK HERBERT", Publisher: "Ithaki",
			}, want: []string{"exact", "probable", "work"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rows := Compare(Query{ISBN: duneISBN, ISBNMetadata: tc.meta}, Buyer{}, input)
				var matches []string
				for _, row := range rows {
					matches = append(matches, row.Match)
					if row.Match != "exact" && (row.Offer.ISBN != "" || row.Eligible || row.Group == rows[0].Group) {
						t.Errorf("context cannot confer ISBN or exact comparability: %+v", row)
					}
				}
				if !slices.Equal(matches, tc.want) {
					t.Fatalf("matches %v, want %v", matches, tc.want)
				}
			})
		}
	})

	t.Run("recognize ISBN-10 without relevance matching its digits", func(t *testing.T) {
		t.Parallel()
		row := comparisonOffer()
		row.Title, row.ISBN = "An unrelated display title without metadata", "0-8044-2957-X"
		rows := Compare(Query{ISBN: "9780804429573", Text: "9780804429573", MinRelevance: 1}, Buyer{}, []Offer{row})
		if len(rows) != 1 || rows[0].Match != "exact" || !rows[0].Eligible {
			t.Fatalf("valid equivalent ISBN did not match: %+v", rows)
		}
	})

	t.Run("do not turn title overlap into exact edition", func(t *testing.T) {
		t.Parallel()
		a := comparisonOffer()
		b := a
		b.ListingID, b.ISBN = "second-edition", "9780804429573"
		c := a
		c.ListingID, c.Title, c.ISBN = "sequel", "Dune Mesihi", "9780804429573"
		d := a
		d.ListingID, d.ISBN = "no-isbn", ""
		e := a
		e.ListingID, e.ISBN, e.Publisher = "unknown-publisher", "", ""
		rows := Compare(Query{Text: "Dune"}, Buyer{}, []Offer{a, b, c, d})
		if len(rows) != 4 || rows[0].Match != "exact" || rows[1].Match != "exact" || rows[0].Group == rows[1].Group {
			t.Fatalf("want separate verified editions: %+v", rows)
		}
		for _, row := range rows[2:] {
			if row.Match != "unverified" || row.Eligible || row.Group == rows[0].Group || row.Group == rows[1].Group {
				t.Errorf("title-only overlap cannot join an exact group: %+v", row)
			}
		}
		rows = Compare(Query{Text: "Dune", Author: "HERBERT", Publisher: "ithaki"}, Buyer{}, []Offer{d, e, c})
		if len(rows) != 2 || rows[0].Match != "probable" || rows[1].Match != "unverified" {
			t.Fatalf("filters must not promote uncertain matches or admit missing publisher: %+v", rows)
		}
	})

	t.Run("keep URL identities and replace older observations", func(t *testing.T) {
		t.Parallel()
		a := comparisonOffer()
		a.ListingID, a.VariantID, a.URL = "", "", "https://example.test/book?copy=1"
		b := a
		b.URL = "https://example.test/book?copy=2"
		old := a
		old.CheckedAt = time.Unix(1, 0)
		a.CheckedAt = time.Unix(2, 0)
		q := Query{ISBN: duneISBN}
		rows := Compare(q, Buyer{}, []Offer{old, b, a})
		if len(rows) != 2 || rows[0].ID == rows[1].ID || !rows[0].Offer.CheckedAt.Equal(a.CheckedAt) {
			t.Fatalf("want distinct URLs and the newest timestamp: %+v", rows)
		}
		a.Availability = "sold"
		current := Compare(q, Buyer{}, []Offer{a, b, old})
		if len(current) != 1 || current[0].ID != rows[1].ID {
			t.Fatalf("a newer sale must not resurrect or change another copy's ID: %+v", current)
		}
	})
}

func TestComparePayableTotal(t *testing.T) {
	t.Parallel()
	now := time.Unix(2, 0)
	prime := Benefit{Label: "Prime", Membership: "Amazon Prime", Discount: 500, FreeShipping: true, Verified: true}
	for _, tc := range []struct {
		name     string
		update   func(*Offer)
		member   bool
		want     int64
		unpriced bool
	}{
		{name: "no membership", update: func(o *Offer) { o.Benefits = []Benefit{prime} }, want: 15_000},
		{name: "active membership applies once", update: func(o *Offer) { o.Benefits = []Benefit{prime, prime} }, member: true, want: 11_000},
		{name: "verified membership establishes free shipping", update: func(o *Offer) {
			o.Shipping, o.Benefits = nil, []Benefit{prime}
		}, member: true, want: 11_000},
		{name: "expired at now", update: func(o *Offer) {
			b := prime
			b.ExpiresAt = now
			o.Benefits = []Benefit{b}
		}, member: true, want: 15_000},
		{name: "already applied discount", update: func(o *Offer) {
			b := Benefit{Label: "sale", Verified: true, Applied: true, Discount: 500}
			duplicate := b
			duplicate.Applied = false
			o.Price -= 500
			o.Benefits = []Benefit{b, duplicate}
		}, want: 14_500},
		{name: "already included benefit does not rewrite the quoted charge", update: func(o *Offer) {
			o.Benefits = []Benefit{{Verified: true, Applied: true, FreeShipping: true}}
		}, want: 15_000},
		{name: "exact threshold", update: func(o *Offer) {
			o.Benefits = []Benefit{{Verified: true, Threshold: 10_000, FreeShipping: true}}
		}, want: 11_500},
		{name: "below threshold", update: func(o *Offer) {
			o.Benefits = []Benefit{{Verified: true, Threshold: 10_001, FreeShipping: true}}
		}, want: 15_000},
		{name: "unverified or unsupported conditions", update: func(o *Offer) {
			o.Benefits = []Benefit{{Discount: 5_000}, {Verified: true, Membership: "coupon-code", Discount: 5_000}}
		}, want: 15_000},
		{name: "unknown fees", update: func(o *Offer) { o.Fees = nil }, unpriced: true},
		{name: "explicit free charges", update: func(o *Offer) {
			o.Shipping, o.Fees = new(int64), new(int64)
		}, want: 10_000},
		{name: "overflow", update: func(o *Offer) { o.Price = math.MaxInt64 }, unpriced: true},
		{name: "larger discount than price is not a verified total", update: func(o *Offer) {
			o.Benefits = []Benefit{{Verified: true, Discount: 10_001}}
		}, unpriced: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			o := comparisonOffer()
			tc.update(&o)
			price, shipping, fees := o.Price, o.Shipping, o.Fees
			benefits := slices.Clone(o.Benefits)
			rows := Compare(Query{ISBN: duneISBN}, Buyer{AmazonPrime: tc.member, Now: now}, []Offer{o})
			if len(rows) != 1 || !rows[0].Eligible {
				t.Fatalf("want an exact purchasable offer regardless of pricing completeness: %+v", rows)
			}
			leaders := Cheapest(rows, rows[0].Group, 3)
			if tc.unpriced {
				if rows[0].Total != nil || rows[0].Reason == "" || len(leaders) != 0 {
					t.Fatalf("unknown or invalid total must not rank: %+v", rows[0])
				}
			} else if rows[0].Total == nil || *rows[0].Total != tc.want || len(leaders) != 1 {
				t.Fatalf("want %d kuruş and a ranked offer, got %+v", tc.want, rows[0])
			}
			if rows[0].Offer.Price != price || rows[0].Offer.Shipping != shipping || rows[0].Offer.Fees != fees || !slices.Equal(o.Benefits, benefits) {
				t.Fatalf("buyer pricing mutated the observation: %+v", rows[0].Offer)
			}
		})
	}
}

func TestCompareRepricesTheSameObservation(t *testing.T) {
	t.Parallel()
	o := comparisonOffer()
	o.Site = "hepsiburada.com"
	o.Benefits = []Benefit{
		{Label: "Premium kargo", Membership: "Hepsiburada Premium", Verified: true, FreeShipping: true},
	}
	rows := []Offer{o}
	q := Query{ISBN: duneISBN}
	var id string
	for _, tc := range []struct {
		name  string
		buyer Buyer
		want  int64
	}{
		{name: "unrelated membership", buyer: Buyer{TrendyolElite: true}, want: 15_000},
		{name: "matching membership", buyer: Buyer{HepsiburadaPremium: true}, want: 11_500},
		{name: "no membership after discount", want: 15_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Compare(q, tc.buyer, rows)
			if len(got) != 1 || got[0].Total == nil || *got[0].Total != tc.want {
				t.Fatalf("want one offer priced at %d kuruş, got %+v", tc.want, got)
			}
			if id != "" && got[0].ID != id {
				t.Fatalf("buyer pricing changed the offer ID from %q to %q", id, got[0].ID)
			}
			id = got[0].ID
		})
	}
}

func TestCompareGroups(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, format string
		update       func(*Offer)
		visible      bool
		eligible     bool
	}{
		{name: "unknown availability", update: func(o *Offer) { o.Availability = "" }, visible: true},
		{name: "supplier stock", update: func(o *Offer) { o.Availability = "orderable" }, visible: true, eligible: true},
		{name: "sold", update: func(o *Offer) { o.Availability = "sold" }},
		{name: "withdrawn", update: func(o *Offer) { o.Availability = "withdrawn" }},
		{name: "out of stock", update: func(o *Offer) { o.Availability = "out-of-stock" }},
		{name: "used grade", update: func(o *Offer) { o.Condition = "good" }, visible: true, eligible: true},
		{name: "unknown condition", update: func(o *Offer) { o.Condition = "" }, visible: true},
		{name: "signed", update: func(o *Offer) { o.Collectible = "signed" }, visible: true, eligible: true},
		{name: "unknown format", update: func(o *Offer) { o.Format = "" }, visible: true},
		{name: "ebook not included by default", update: func(o *Offer) { o.Format = "ebook" }},
		{name: "ebook filtered", format: "ebook", update: func(o *Offer) { o.Format = "ebook" }, visible: true, eligible: true},
		{name: "audio filtered", format: "audio", update: func(o *Offer) { o.Format = "audio" }, visible: true, eligible: true},
		{name: "set filtered", format: "set", update: func(o *Offer) { o.Set = true }, visible: true, eligible: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := comparisonOffer()
			q := Query{ISBN: duneISBN}
			baseline := Compare(q, Buyer{}, []Offer{a})
			if len(baseline) != 1 {
				t.Fatalf("want the ordinary physical offer for comparison, got %+v", baseline)
			}
			base := baseline[0]
			q.Format = tc.format
			tc.update(&a)
			got := Compare(q, Buyer{}, []Offer{a})
			if !tc.visible {
				if len(got) != 0 {
					t.Fatalf("offer should be excluded: %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Eligible != tc.eligible || got[0].Group == base.Group {
				t.Fatalf("want separate comparable group with eligible=%v, got %+v", tc.eligible, got)
			}
			if len(Cheapest(append(got, base), base.Group, 3)) != 1 {
				t.Fatal("incompatible offer was ranked against immediate ordinary new copies")
			}
		})
	}
}

func TestCheapest(t *testing.T) {
	t.Parallel()
	a := comparisonOffer()
	b := a
	b.SellerID = "seller-b"
	stale := a
	stale.SellerID, stale.Price = "seller-stale", 1
	rows := Compare(Query{ISBN: duneISBN}, Buyer{}, []Offer{b, stale, a})
	rows[1].Stale = true
	group := rows[0].Group
	got := Cheapest(rows, group, 2)
	if len(got) != 2 || got[0].ID >= got[1].ID || got[0].Stale || got[1].Stale {
		t.Fatalf("want fresh equally priced offers ordered by ID, got %+v", got)
	}
	if rows[0].Offer.SellerID != "seller-b" || len(Cheapest(rows, group, 0)) != 0 || len(Cheapest(rows, "other", 1)) != 0 {
		t.Fatal("ranking changed input order or ignored requested group or limit")
	}
}
