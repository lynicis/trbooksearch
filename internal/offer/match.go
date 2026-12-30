package offer

import "github.com/lynicis/trbooksearch/internal/relevance"

const (
	matchExact      = "exact"
	matchProbable   = "probable"
	matchWork       = "work"
	matchUnverified = "unverified"
)

type matcher struct {
	query    Query
	isbn     string
	title    string
	metadata ISBNMetadata
}

type editionMatch struct {
	kind      string
	edition   string
	relevance float64
}

func newMatcher(q Query) (matcher, bool) {
	m := matcher{query: q}
	if q.ISBN == "" {
		m.title = relevance.NormalizeTurkish(q.Text)
		return m, m.title != ""
	}
	isbn, err := NormalizeISBN(q.ISBN)
	if err != nil {
		return matcher{}, false
	}
	m.isbn = isbn
	if meta := q.ISBNMetadata; meta != nil {
		if metaISBN, err := NormalizeISBN(meta.ISBN); err == nil && metaISBN == isbn {
			m.metadata = ISBNMetadata{
				Title:      relevance.NormalizeTurkish(meta.Title),
				Author:     relevance.NormalizeTurkish(meta.Author),
				Publisher:  relevance.NormalizeTurkish(meta.Publisher),
				Translator: relevance.NormalizeTurkish(meta.Translator),
				Format:     meta.Format,
			}
		}
	}
	return m, true
}

func (m *matcher) match(o *Offer, format string) editionMatch {
	q := &m.query
	authorMatches := q.Author == "" || relevance.FieldMatchScore(o.Author, q.Author) > 0
	publisherMatches := q.Publisher == "" || relevance.FieldMatchScore(o.Publisher, q.Publisher) > 0
	if !authorMatches || !publisherMatches {
		return editionMatch{}
	}

	var isbn string
	if o.ISBN != "" {
		isbn, _ = NormalizeISBN(o.ISBN)
	}
	if o.DeclaredISBN != "" {
		declared, err := NormalizeISBN(o.DeclaredISBN)
		if err == nil && (conflicts(declared, isbn) || conflicts(declared, m.isbn)) {
			return editionMatch{}
		}
	}
	if m.isbn != "" {
		return m.matchISBN(o, isbn, format)
	}

	score := relevance.ComputeRelevance(o.Title, "", "", q.Text, "", "")
	if score <= 0 || score < q.MinRelevance {
		return editionMatch{}
	}
	title := relevance.NormalizeTurkish(o.Title)
	kind := matchUnverified
	if title == m.title {
		switch {
		case isbn != "":
			return editionMatch{kind: matchExact, edition: isbn, relevance: score}
		case q.Author != "" && q.Publisher != "":
			kind = matchProbable
		case q.Author != "":
			kind = matchWork
		}
	}
	return unverifiedEdition(o, title, kind, score)
}

func (m *matcher) matchISBN(o *Offer, isbn, format string) editionMatch {
	if isbn != "" && isbn != m.isbn {
		return editionMatch{}
	}
	meta := &m.metadata
	title := relevance.NormalizeTurkish(o.Title)
	author := relevance.NormalizeTurkish(o.Author)
	publisher := relevance.NormalizeTurkish(o.Publisher)
	translator := relevance.NormalizeTurkish(o.Translator)
	if conflicts(meta.Title, title) || conflicts(meta.Author, author) || conflicts(meta.Publisher, publisher) ||
		conflicts(meta.Translator, translator) || conflicts(meta.Format, format) {
		return editionMatch{}
	}
	if isbn == m.isbn {
		return editionMatch{kind: matchExact, edition: isbn, relevance: 1}
	}
	// A listing or another seller's ISBN never supplies missing work evidence.
	if title == "" || author == "" || title != meta.Title || author != meta.Author {
		return editionMatch{}
	}
	kind := matchWork
	if publisher != "" && publisher == meta.Publisher {
		kind = matchProbable
	}
	return unverifiedEdition(o, title, kind, 1)
}

func unverifiedEdition(o *Offer, title, kind string, score float64) editionMatch {
	edition := identity(title,
		relevance.NormalizeTurkish(o.Author),
		relevance.NormalizeTurkish(o.Publisher),
		relevance.NormalizeTurkish(o.Translator),
	)
	return editionMatch{kind: kind, edition: edition, relevance: score}
}

func conflicts(a, b string) bool {
	return a != "" && b != "" && a != b
}
