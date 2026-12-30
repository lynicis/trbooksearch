package offer_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/lynicis/trbooksearch/internal/offer"
)

func TestOfferEvidence(t *testing.T) {
	t.Parallel()

	t.Run("isbn", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			input string
			want  string
		}{
			{name: "isbn-10 with x", input: "0-8044-2957-X", want: "9780804429573"},
			{name: "isbn-10 with spaces and lowercase x", input: "0\u00a08044 2957 x", want: "9780804429573"},
			{name: "isbn-10 with digit", input: "0-306-40615-2", want: "9780306406157"},
			{name: "equivalent isbn-13", input: "978-0-8044-2957-3", want: "9780804429573"},
			{name: "isbn-13 with 979 prefix", input: "9791234567896", want: "9791234567896"},
			{name: "changed isbn-10 check digit", input: "0-8044-2957-9"},
			{name: "changed isbn-13 check digit", input: "9780804429574"},
			{name: "x in isbn-13", input: "978080442957X"},
			{name: "valid retail ean", input: "4006381333931"},
			{name: "valid music identifier", input: "9790000000001"},
			{name: "too many digits", input: "97808044295733"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, err := offer.NormalizeISBN(tc.input)
				if tc.want == "" {
					if err == nil {
						t.Fatalf("NormalizeISBN(%q) = %q, want error", tc.input, got)
					}
					return
				}
				if err != nil || got != tc.want {
					t.Fatalf("NormalizeISBN(%q) = (%q, %v), want (%q, nil)", tc.input, got, err, tc.want)
				}
			})
		}
	})

	t.Run("exact kuruş", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			input string
			want  int64
		}{
			{name: "turkish amount with grouping", input: "1.234,50 TL", want: 123450},
			{name: "machine decimal", input: "516.00", want: 51600},
			{name: "zero", input: "0,00", want: 0},
			{name: "currency prefix and one decimal digit", input: "₺\u00a016,5", want: 1650},
			{name: "whole lira", input: "92 TRY", want: 9200},
			{name: "western grouping with decimal", input: "1,234.50", want: 123450},
			{name: "largest kuruş amount", input: "92233720368547758,07", want: math.MaxInt64},
			{name: "negative", input: "-2,50", want: -1},
			{name: "ambiguous dot", input: "1.234", want: -1},
			{name: "ambiguous comma", input: "1,234", want: -1},
			{name: "malformed thousands grouping", input: "12.34,56", want: -1},
			{name: "overflowing fraction", input: "92233720368547758,08", want: -1},
			{name: "overflowing whole lira", input: "92233720368547759", want: -1},
			{name: "overflowing digits", input: "184467440737095516160", want: -1},
			{name: "missing amount", input: " TL ", want: -1},
			{name: "multiple offers", input: "10 TL / 20 TL", want: -1},
			{name: "foreign currency", input: "10 USD", want: -1},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, err := offer.ParseTRY(tc.input)
				if tc.want < 0 {
					if err == nil {
						t.Fatalf("ParseTRY(%q) = %d, want error", tc.input, got)
					}
					return
				}
				if err != nil || got != tc.want {
					t.Fatalf("ParseTRY(%q) = (%d, %v), want (%d, nil)", tc.input, got, err, tc.want)
				}
			})
		}
	})

	t.Run("batch flags", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			batch   offer.Batch
			wantErr bool
		}{
			{name: "verified empty", batch: offer.Batch{ConfirmedEmpty: true, Complete: true}},
			{name: "limited search", batch: offer.Batch{Offers: []offer.Offer{{Title: "İnce Memed"}}}},
			{name: "unverified empty", batch: offer.Batch{}},
			{name: "empty but incomplete", batch: offer.Batch{ConfirmedEmpty: true}, wantErr: true},
			{
				name:    "empty with a listing",
				batch:   offer.Batch{ConfirmedEmpty: true, Complete: true, Offers: []offer.Offer{{Title: "İnce Memed"}}},
				wantErr: true,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if err := tc.batch.Validate(); (err != nil) != tc.wantErr {
					t.Fatalf("Validate() = %v, want error: %v", err, tc.wantErr)
				}
			})
		}
	})

	t.Run("serialized evidence", func(t *testing.T) {
		const originalISBN = "0-8044-2957-X"
		const originalCondition = "Çok İyi — kapakta iz var"
		isbn, err := offer.NormalizeISBN(originalISBN)
		if err != nil {
			t.Fatal(err)
		}
		free := int64(0)
		data, err := json.Marshal(offer.Offer{
			Title:        "İnce Memed",
			DeclaredISBN: originalISBN,
			ISBN:         isbn,
			RawCondition: originalCondition,
			Condition:    "very-good",
			Shipping:     &free,
			FeesReason:   "calculated at checkout",
			Evidence:     map[string]string{"isbn": "labeled ISBN field"},
		})
		if err != nil {
			t.Fatal(err)
		}
		var got offer.Offer
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if got.Shipping == nil || *got.Shipping != 0 || got.Fees != nil {
			t.Fatalf("shipping = %v, fees = %v; want known free shipping and unknown fees", got.Shipping, got.Fees)
		}
		if got.DeclaredISBN != originalISBN || got.ISBN != "9780804429573" || got.Evidence["isbn"] != "labeled ISBN field" {
			t.Errorf("ISBN observation lost: raw %q, canonical %q, evidence %q", got.DeclaredISBN, got.ISBN, got.Evidence["isbn"])
		}
		if got.Title != "İnce Memed" || got.RawCondition != originalCondition || got.Condition != "very-good" {
			t.Errorf("display values were changed: title %q, raw condition %q, normalized %q", got.Title, got.RawCondition, got.Condition)
		}
		if got.Availability != "" || got.FeesReason != "calculated at checkout" {
			t.Errorf("missing evidence lost: availability %q, fees reason %q", got.Availability, got.FeesReason)
		}
	})
}
