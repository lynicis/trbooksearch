// Package offer represents what a store has verified about a book listing.
package offer

import (
	"errors"
	"time"
)

// Query preserves the reader's text and uses canonical ISBN-13 for ISBN searches.
type Query struct {
	Text         string        `json:"text"`
	ISBN         string        `json:"isbn,omitempty"`
	ISBNMetadata *ISBNMetadata `json:"isbn_metadata,omitempty"`
	Author       string        `json:"author,omitempty"`
	Publisher    string        `json:"publisher,omitempty"`
	Format       string        `json:"format,omitempty"`
	Collectible  string        `json:"collectible,omitempty"`
	Limit        int           `json:"limit"`
	MinRelevance float64       `json:"min_relevance"`
	Refresh      bool          `json:"refresh"`
}

// ISBNMetadata is edition evidence verified independently of the offers being compared.
type ISBNMetadata struct {
	ISBN       string `json:"isbn"`
	Title      string `json:"title"`
	Author     string `json:"author,omitempty"`
	Publisher  string `json:"publisher,omitempty"`
	Translator string `json:"translator,omitempty"`
	Format     string `json:"format,omitempty"`
}

// Offer is one seller's observed listing. Empty condition, format, collectible
// distinction and availability mean unknown, not new, physical, ordinary or in stock.
type Offer struct {
	Site         string `json:"site"`
	SellerID     string `json:"seller_id,omitempty"`
	Seller       string `json:"seller,omitempty"`
	ListingID    string `json:"listing_id,omitempty"`
	VariantID    string `json:"variant_id,omitempty"`
	URL          string `json:"url"`
	Title        string `json:"title"`
	Author       string `json:"author,omitempty"`
	Publisher    string `json:"publisher,omitempty"`
	Translator   string `json:"translator,omitempty"`
	DeclaredISBN string `json:"declared_isbn,omitempty"` // Original text from an ISBN-labeled field, even if invalid.
	ISBN         string `json:"isbn,omitempty"`          // Validated ISBN-13 from labeled or independently verified evidence, never a SKU.
	Format       string `json:"format,omitempty"`
	Set          bool   `json:"set,omitempty"`
	Collectible  string `json:"collectible,omitempty"`
	RawCondition string `json:"raw_condition,omitempty"`
	Condition    string `json:"condition,omitempty"`
	Availability string `json:"availability,omitempty"`
	Dispatch     string `json:"dispatch,omitempty"`

	Price          int64             `json:"price"` // Observed selling price in kuruş, not list price.
	Shipping       *int64            `json:"shipping"`
	Fees           *int64            `json:"fees"` // For both charges, nil means unknown; a pointer to zero means confirmed free.
	ShippingReason string            `json:"shipping_reason,omitempty"`
	FeesReason     string            `json:"fees_reason,omitempty"`
	Benefits       []Benefit         `json:"benefits,omitempty"`
	CheckedAt      time.Time         `json:"checked_at"`
	Evidence       map[string]string `json:"evidence,omitempty"` // Source evidence keyed by field.
}

// Benefit records the observed terms of a conditional discount or shipping advantage.
// Applied means the quoted price or charges already reflect this benefit.
type Benefit struct {
	Label        string    `json:"label"`
	Membership   string    `json:"membership,omitempty"`
	Discount     int64     `json:"discount,omitempty"`  // Kuruş.
	Threshold    int64     `json:"threshold,omitempty"` // Minimum spend in kuruş.
	FreeShipping bool      `json:"free_shipping,omitempty"`
	Verified     bool      `json:"verified,omitempty"`
	Applied      bool      `json:"applied,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitzero"`
}

// Batch contains observations from one source and records whether search coverage was complete.
type Batch struct {
	Offers         []Offer   `json:"offers"`
	ConfirmedEmpty bool      `json:"confirmed_empty"`
	Complete       bool      `json:"complete"`
	CheckedAt      time.Time `json:"checked_at"`
}

// Validate rejects an empty-search claim that contradicts the observations or coverage.
func (b Batch) Validate() error {
	if !b.ConfirmedEmpty {
		return nil
	}
	if len(b.Offers) != 0 {
		return errors.New("confirmed empty batch contains offers")
	}
	if !b.Complete {
		return errors.New("confirmed empty batch is incomplete")
	}
	return nil
}
