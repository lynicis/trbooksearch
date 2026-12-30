package offer

import (
	"math"
	"strings"
	"time"

	"github.com/lynicis/trbooksearch/internal/relevance"
)

// Buyer carries only the context needed to price an observed offer.
type Buyer struct {
	AmazonPrime, HepsiburadaPremium, TrendyolElite bool
	City, District                                 string
	Now                                            time.Time
}

type benefitKey struct {
	label, membership   string
	discount, threshold int64
	freeShipping        bool
}

func (b *Buyer) qualifies(site, membership string) bool {
	switch membership {
	case "":
		return true
	case "amazonprime":
		return b.AmazonPrime
	case "hepsiburadapremium":
		return b.HepsiburadaPremium
	case "trendyolelite":
		return b.TrendyolElite
	case "prime":
		return site == "amazon.com.tr" && b.AmazonPrime
	case "premium":
		return site == "hepsiburada.com" && b.HepsiburadaPremium
	case "elite":
		return site == "trendyol.com" && b.TrendyolElite
	default:
		return false
	}
}

func payableTotal(o *Offer, buyer *Buyer) (*int64, string) {
	shipping := o.Shipping
	if o.Price < 0 || (shipping != nil && *shipping < 0) || (o.Fees != nil && *o.Fees < 0) {
		return nil, "Fiyat veya ücret geçersiz"
	}

	var benefits map[benefitKey]bool
	for _, b := range o.Benefits {
		if !b.Verified || (!b.ExpiresAt.IsZero() && !buyer.Now.Before(b.ExpiresAt)) {
			continue
		}
		membership := strings.ReplaceAll(relevance.NormalizeTurkish(b.Membership), " ", "")
		if !buyer.qualifies(o.Site, membership) || o.Price < b.Threshold {
			continue
		}
		if b.Discount < 0 || b.Threshold < 0 {
			return nil, "İndirim koşulu geçersiz"
		}
		if benefits == nil {
			benefits = make(map[benefitKey]bool)
		}
		key := benefitKey{
			label: relevance.NormalizeTurkish(b.Label), membership: membership,
			discount: b.Discount, threshold: b.Threshold, freeShipping: b.FreeShipping,
		}
		benefits[key] = benefits[key] || b.Applied
	}

	price := o.Price
	var free int64
	for b, applied := range benefits {
		if applied {
			continue
		}
		if b.freeShipping {
			shipping = &free
		}
		if b.discount > price {
			return nil, "İndirim satış fiyatını aşıyor"
		}
		price -= b.discount
	}

	switch {
	case shipping == nil:
		return nil, "Kargo ücreti doğrulanmadı"
	case o.Fees == nil:
		return nil, "Zorunlu ücretler doğrulanmadı"
	case *shipping > math.MaxInt64-price || *o.Fees > math.MaxInt64-price-*shipping:
		return nil, "Toplam tutar hesaplanamadı"
	}
	total := price + *shipping + *o.Fees
	return &total, ""
}
