package offer

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// Result is a comparison outcome; the original observation remains unchanged.
type Result struct {
	Offer                    Offer
	ID, Group, Match, Reason string
	Relevance                float64
	Total                    *int64
	Eligible, Stale          bool
}

// Compare returns matching offers with stable identities, comparability groups and buyer totals.
func Compare(q Query, buyer Buyer, rows []Offer) []Result {
	m, ok := newMatcher(q)
	if !ok || len(rows) == 0 {
		return nil
	}
	if buyer.Now.IsZero() {
		buyer.Now = time.Now()
	}

	// Choose one whole observation; mixing fields from different checks could invent a total.
	type observation struct {
		offer *Offer
		id    string
	}
	unique := make([]observation, 0, len(rows))
	positions := make(map[string]int, len(rows))
	for i := range rows {
		o := &rows[i]
		id := offerID(o)
		if id == "" {
			continue
		}
		if pos, found := positions[id]; found {
			prior := unique[pos].offer
			newer := o.CheckedAt.After(prior.CheckedAt)
			sameCheck := o.CheckedAt.Equal(prior.CheckedAt)
			if newer || (sameCheck && unavailable(o.Availability)) {
				unique[pos].offer = o
			}
			continue
		}
		positions[id] = len(unique)
		unique = append(unique, observation{offer: o, id: id})
	}

	var results []Result
	for _, obs := range unique {
		o := obs.offer
		if unavailable(o.Availability) {
			continue
		}
		format := o.Format
		if o.Set {
			format = "set"
		}
		if !matchesFormat(q.Format, format) {
			continue
		}
		if q.Collectible != "" && q.Collectible != "any" && q.Collectible != o.Collectible {
			continue
		}
		match := m.match(o, format)
		if match.kind == "" {
			continue
		}
		group := identity(match.kind, match.edition, format, o.Condition, o.Availability, o.Collectible)
		total, pricingReason := payableTotal(o, &buyer)
		reason := ineligibleReason(o, match.kind, format)
		eligible := reason == ""
		if eligible {
			reason = pricingReason
		}
		results = append(results, Result{
			Offer: *o, ID: obs.id, Group: group, Match: match.kind, Relevance: match.relevance,
			Total: total, Eligible: eligible, Reason: reason,
		})
	}
	return results
}

// Cheapest ranks fresh, eligible totals in one group without changing the input order.
func Cheapest(rows []Result, group string, n int) []Result {
	if n <= 0 || group == "" {
		return nil
	}
	var leaders []Result
	for i := range rows {
		r := &rows[i]
		if r.Group != group || !r.Eligible || r.Stale || r.Total == nil {
			continue
		}
		pos := sort.Search(len(leaders), func(i int) bool {
			leader := &leaders[i]
			return *leader.Total > *r.Total || (*leader.Total == *r.Total && leader.ID >= r.ID)
		})
		if pos == n {
			continue
		}
		if len(leaders) < n {
			leaders = append(leaders, Result{})
		}
		copy(leaders[pos+1:], leaders[pos:])
		leaders[pos] = *r
	}
	return leaders
}

func matchesFormat(filter, format string) bool {
	if filter == "" {
		return format == "physical" || format == ""
	}
	return filter == format
}

func unavailable(availability string) bool {
	switch availability {
	case "sold", "withdrawn", "out-of-stock":
		return true
	default:
		return false
	}
}

func ineligibleReason(o *Offer, match, format string) string {
	switch {
	case match != matchExact:
		return "Baskı doğrulanmadı"
	case o.Availability != "in-stock" && o.Availability != "orderable":
		return "Satın alınabilirlik doğrulanmadı"
	case format == "":
		return "Kitap biçimi doğrulanmadı"
	case o.Condition == "":
		return "Kitabın durumu doğrulanmadı"
	default:
		return ""
	}
}

func offerID(o *Offer) string {
	sellerKey, seller := "id", o.SellerID
	if seller == "" {
		sellerKey, seller = "name", o.Seller
	}
	if o.ListingID != "" {
		return identity(o.Site, sellerKey, seller, "listing", o.ListingID, o.VariantID)
	}
	if o.URL != "" {
		return identity(o.Site, sellerKey, seller, "url", o.URL, o.VariantID)
	}
	return ""
}

func identity(fields ...string) string {
	var b strings.Builder
	for _, field := range fields {
		b.WriteString(strconv.Itoa(len(field)))
		b.WriteByte(':')
		b.WriteString(field)
	}
	return b.String()
}
