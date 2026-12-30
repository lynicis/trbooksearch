package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/lynicis/trbooksearch/internal/engine"
	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func listing(site, id, title string, price int64) offer.Offer {
	return offer.Offer{
		Site: site, ListingID: id, Title: title, Author: "Frank Herbert",
		URL: "https://" + site + "/" + id, Price: price,
		Format: "physical", Condition: "new", Collectible: "ordinary", Availability: "in-stock",
		CheckedAt: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC),
		Evidence:  map[string]string{"isbn": "isbn"},
	}
}

// result builds a compared row; the engine normally produces these.
func result(site, id, title string, price, total int64, eligible bool) offer.Result {
	t := total
	return offer.Result{
		Offer: listing(site, id, title, price), ID: site + "|" + id, Group: "g1",
		Match: "exact", Eligible: eligible, Total: &t,
	}
}

func newTestModel(events chan engine.Event, total int, flat bool, skipped ...string) Model {
	m := NewModel(events, total, flat, skipped...)
	m.width, m.height = 80, 24
	m.viewport = viewport.New(viewport.WithWidth(80), viewport.WithHeight(10))
	m.viewportReady = true
	return m
}

func TestNewModel(t *testing.T) {
	m := newTestModel(nil, 3, false, "a.com: izin yok")
	if !m.searching || m.total != 3 || m.flat {
		t.Errorf("initial state: %+v", m)
	}
	if len(m.skipped) != 1 || m.filterColumn != -1 || m.sortColumn != -1 {
		t.Errorf("filter/sort defaults: %+v", m)
	}
	if m.openURL == nil {
		t.Error("default opener missing")
	}
	m.SetOpenURL(func(string) error { return nil })
	if m.openURL == nil {
		t.Error("SetOpenURL did not replace the opener")
	}
	cmd := m.Init()
	if cmd == nil {
		t.Error("Init should return a command")
	}
}

func TestOutcomeName(t *testing.T) {
	cases := map[scraper.Outcome]string{
		scraper.Offers: "sonuç", scraper.ConfirmedEmpty: "boş doğrulandı", scraper.NoMatch: "eşleşme yok",
		scraper.Timeout: "zaman aşımı", scraper.Denied: "erişim reddedildi", scraper.RateLimited: "istek sınırı aşıldı",
		scraper.LayoutChanged: "sayfa yapısı değişti", scraper.Unverifiable: "doğrulanamadı",
		scraper.MissingConfig: "yapılandırma eksik", scraper.Failed: "başarısız",
	}
	for outcome, want := range cases {
		if got := OutcomeName(outcome); got != want {
			t.Errorf("OutcomeName(%s) = %q, want %q", outcome, got, want)
		}
	}
	if got := OutcomeName(scraper.Outcome("nonsense")); got != "bilinmiyor" {
		t.Errorf("unknown outcome = %q", got)
	}
}

func TestCacheLabel(t *testing.T) {
	cases := map[string]string{"fresh": "taze", "partial": "kısmi", "stale": "eski", "": "canlı", "weird": "canlı"}
	for c, want := range cases {
		if got := cacheLabel(c); got != want {
			t.Errorf("cacheLabel(%q) = %q, want %q", c, got, want)
		}
	}
}

// TestStreamingSelection is the Task 13 contract: a late cheaper offer must not
// change which listing Enter opens, and filtering removes rows from the panel too.
func TestStreamingSelection(t *testing.T) {
	events := make(chan engine.Event, 4)
	m := newTestModel(events, 3, false)
	var opened string
	m.SetOpenURL(func(u string) error { opened = u; return nil })

	b := result("siteb.com", "B", "Dune", 60000, 60000, true)
	m.applyEvent(engine.Event{Site: "siteb.com", Outcome: scraper.Offers, Complete: true, Results: []offer.Result{b}})

	a := result("sitea.com", "A", "Dune", 50000, 50000, true)
	m.applyEvent(engine.Event{Site: "sitea.com", Outcome: scraper.Offers, Complete: true, Results: []offer.Result{a}})

	if got := m.visible[m.cursor].ID; got != b.ID {
		t.Fatalf("selection moved to %q after cheaper offer arrived", got)
	}
	m.Enter()
	if opened != b.Offer.URL {
		t.Fatalf("Enter opened %q, want the still-selected %q", opened, b.Offer.URL)
	}
	if len(m.leaders) == 0 || m.leaders[0].ID != a.ID {
		t.Fatalf("leaders should rank the cheaper offer first: %+v", m.leaders)
	}

	// Filtering A out removes it from both the table and the panel.
	m.filterColumn = colIdxSite
	m.filterInput.SetValue("siteb")
	m.refreshViewport()
	if len(m.visible) != 1 || m.visible[0].ID != b.ID {
		t.Fatalf("filter kept the wrong rows: %+v", m.visible)
	}
	for _, ld := range m.leaders {
		if ld.ID == a.ID {
			t.Fatal("filtered-out offer still leads the panel")
		}
	}
	m.Enter()
	if opened != b.Offer.URL {
		t.Fatalf("Enter after filter opened %q", opened)
	}
}

// Unknown totals, stale, unverified and ineligible rows can never win a group;
// with no eligible row there is no winner instead of a misleading zero.
func TestLeadersEligibility(t *testing.T) {
	unknown := result("x.com", "unknown", "Dune", 100, 0, true)
	unknown.Total = nil
	stale := result("x.com", "stale", "Dune", 100, 100, false)
	stale.Stale = true
	unverified := result("x.com", "unverified", "Dune", 100, 100, false)
	unverified.Match, unverified.Reason = "unverified", "Baskı doğrulanmadı"
	sold := result("x.com", "sold", "Dune", 100, 100, false)
	sold.Reason = "Satın alınabilirlik doğrulanmadı"
	winner := result("y.com", "winner", "Dune", 300, 300, true)

	events := make(chan engine.Event, 1)
	m := newTestModel(events, 1, true)
	m.applyEvent(engine.Event{Site: "x.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{unknown, stale, unverified, sold}})
	m.applyEvent(engine.Event{Site: "y.com", Outcome: scraper.Offers, Complete: true, Results: []offer.Result{winner}})
	if len(m.leaders) != 1 || m.leaders[0].ID != winner.ID {
		t.Fatalf("leaders = %+v", m.leaders)
	}

	// A cheaper offer from another comparability group cannot win this group.
	other := result("z.com", "other", "Dune", 50, 50, true)
	other.Group = "g2"
	m.applyEvent(engine.Event{Site: "z.com", Outcome: scraper.Offers, Complete: true, Results: []offer.Result{other}})
	if len(m.leaders) != 1 || m.leaders[0].ID != winner.ID {
		t.Fatalf("cross-group leader: %+v", m.leaders)
	}
}

func TestNoWinnerShown(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 1), 1, true)
	bad := result("x.com", "bad", "Dune", 100, 100, false)
	bad.Total = nil
	m.applyEvent(engine.Event{Site: "x.com", Outcome: scraper.Offers, Complete: true, Results: []offer.Result{bad}})
	m.searching = false
	if len(m.leaders) != 0 {
		t.Fatalf("expected no leaders, got %+v", m.leaders)
	}
	var b strings.Builder
	m.renderLeaders(&b)
	if b.String() != "" {
		t.Fatalf("panel rendered without a winner: %q", b.String())
	}
}

// An event is a per-site replacement, not a delta.
func TestEventReplacement(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 4), 2, true)
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{result("s.com", "1", "Dune", 100, 100, true), result("s.com", "2", "Dune", 200, 200, true)}})
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{result("s.com", "3", "Dune", 300, 300, true)}})
	if m.rowCount != 1 || len(m.visible) != 1 || m.visible[0].ID != "s.com|3" {
		t.Fatalf("site rows were appended, not replaced: %+v", m.visible)
	}
	if m.received != 2 {
		t.Fatalf("received = %d", m.received)
	}
}

// The browser prompt appears exactly once and persists even when the cloud succeeded.
func TestBrowserMissingPrompt(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 4), 2, true)
	ev := engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true, BrowserMissing: true,
		Results: []offer.Result{result("s.com", "1", "Dune", 100, 100, true)}}
	m.applyEvent(ev)
	m.applyEvent(ev)
	done, _ := m.Update(streamEndMsg{})
	view := done.(Model).View().Content
	if n := strings.Count(view, BloodBrowserInstallURL); n != 1 {
		t.Fatalf("install link shown %d times, want 1", n)
	}
	if !strings.Contains(view, "Blood Browser bulunamadı") {
		t.Error("missing Turkish browser prompt")
	}
	if !strings.Contains(view, "Dune") {
		t.Error("cloud-delivered rows not rendered alongside the prompt")
	}
}

func TestSkippedCoveragePersistent(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 1), 1, true, "a.com: robots.txt izin vermiyor", "b.com: yapılandırma yok")
	m.applyEvent(engine.Event{Site: "c.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{result("c.com", "1", "Dune", 100, 100, true)}})
	view := m.View().Content
	if !strings.Contains(view, "2 kaynak atlandı") {
		t.Fatalf("partial coverage not shown: %q", view)
	}
	if strings.Contains(view, "robots.txt") {
		t.Fatal("skipped reasons leaked before they were requested")
	}

	m2, _ := m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	m = m2.(Model)
	view = m.View().Content
	if !strings.Contains(view, "robots.txt izin vermiyor") || !strings.Contains(view, "yapılandırma yok") {
		t.Fatalf("skipped reasons not revealed: %q", view)
	}
	if !strings.Contains(view, "2 kaynak atlandı") {
		t.Fatal("coverage summary disappeared while reasons were shown")
	}
}

func TestCoverageWarningsWhileSearching(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 4), 3, true)
	m.applyEvent(engine.Event{Site: "bad.com", Outcome: scraper.Denied, Reason: "Erişim reddedildi."})
	m.applyEvent(engine.Event{Site: "part.com", Outcome: scraper.Offers, Complete: false,
		Results: []offer.Result{result("part.com", "1", "Dune", 100, 100, true)}})
	m.applyEvent(engine.Event{Site: "warn.com", Outcome: scraper.Offers, Complete: true, Warning: "Önbellek okunamadı; canlı arama yapılıyor.",
		Results: []offer.Result{result("warn.com", "1", "Dune", 100, 100, true)}})
	view := m.View().Content
	for _, want := range []string{"bad.com: erişim reddedildi", "part.com: kapsam tamamlanmadı", "warn.com: Önbellek okunamadı"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q", want)
		}
	}
	if !strings.Contains(view, "Dune") {
		t.Error("arriving rows not rendered alongside progress")
	}
	if !strings.Contains(view, "3 kaynak") {
		t.Error("progress counts missing")
	}
}

func TestEmptyStates(t *testing.T) {
	// Filtered to nothing while rows exist.
	m := newTestModel(make(chan engine.Event, 1), 1, true)
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{result("s.com", "1", "Dune", 100, 100, true)}})
	m.filterColumn = colIdxTitle
	m.filterInput.SetValue("found nothing")
	m.refreshViewport()
	if !strings.Contains(m.View().Content, "Filtreye uygun sonuç bulunamadı") {
		t.Fatal("filtered-empty message missing")
	}

	// Covered search with zero offers is not a coverage failure.
	m2 := newTestModel(make(chan engine.Event, 1), 1, true)
	m2.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.NoMatch, Complete: true, Reason: "Arama ölçütlerine uyan teklif yok."})
	done, _ := m2.Update(streamEndMsg{})
	view := done.(Model).View().Content
	if !strings.Contains(view, "Arama ölçütlerine uyan teklif bulunamadı") {
		t.Fatalf("no-results message missing: %q", view)
	}

	// Zero offers with failed sites is a coverage failure.
	m3 := newTestModel(make(chan engine.Event, 1), 1, true)
	m3.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Timeout, Reason: "Zaman aşımı."})
	done, _ = m3.Update(streamEndMsg{})
	view = done.(Model).View().Content
	if !strings.Contains(view, "Kapsam eksik") {
		t.Fatalf("no-coverage message missing: %q", view)
	}

	// Zero offers with only skipped sources is also a coverage failure.
	m4 := newTestModel(make(chan engine.Event, 1), 1, true, "s.com: izin yok")
	done, _ = m4.Update(streamEndMsg{})
	if !strings.Contains(done.(Model).View().Content, "Kapsam eksik") {
		t.Fatalf("skipped-only message missing: %q", done.(Model).View().Content)
	}
}

func TestIncompleteNoMatchShowsCoverage(t *testing.T) {
	m := newTestModel(nil, 2, true)
	m.applyEvent(engine.Event{Site: "complete.com", Outcome: scraper.NoMatch, Complete: true})
	m.applyEvent(engine.Event{Site: "partial.com", Outcome: scraper.NoMatch})
	if view := m.View().Content; !strings.Contains(view, "partial.com: kapsam tamamlanmadı") {
		t.Fatalf("incomplete coverage missing during search: %q", view)
	}
	done, _ := m.Update(streamEndMsg{})
	view := done.(Model).View().Content
	if !strings.Contains(view, "Kapsam eksik") || strings.Contains(view, "Arama ölçütlerine uyan teklif bulunamadı") {
		t.Fatalf("incomplete search looked like a definitive no-match: %q", view)
	}
}

func TestSelectionStability(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 4), 3, true)
	rows := []offer.Result{
		result("s1.com", "1", "Beta", 300, 300, true),
		result("s2.com", "2", "Alpha", 200, 200, true),
		result("s3.com", "3", "Gamma", 100, 100, true),
	}
	m.applyEvent(engine.Event{Site: "s1.com", Outcome: scraper.Offers, Complete: true, Results: rows[:1]})
	m.applyEvent(engine.Event{Site: "s2.com", Outcome: scraper.Offers, Complete: true, Results: rows[1:2]})
	m.applyEvent(engine.Event{Site: "s3.com", Outcome: scraper.Offers, Complete: true, Results: rows[2:3]})
	m.moveCursor(1) // select Alpha (s2), index 1 of [Beta, Alpha, Gamma]
	if m.selectionID != "s2.com|2" {
		t.Fatalf("selected %q", m.selectionID)
	}

	// A disappeared row selects the nearest visible row, here still index 1.
	m.applyEvent(engine.Event{Site: "s2.com", Outcome: scraper.NoMatch, Reason: "Arama ölçütlerine uyan teklif yok."})
	if m.selectionID == "s2.com|2" || m.cursor >= len(m.visible) {
		t.Fatalf("disappeared row still selected: %q cursor=%d", m.selectionID, m.cursor)
	}
	if m.visible[m.cursor].ID != "s3.com|3" {
		t.Fatalf("nearest row not selected: %q", m.visible[m.cursor].ID)
	}

	// Re-adding the site keeps the selection on the still-visible row.
	m.applyEvent(engine.Event{Site: "s2.com", Outcome: scraper.Offers, Complete: true, Results: rows[1:2]})
	if m.visible[m.cursor].ID != "s3.com|3" {
		t.Fatalf("re-added site moved selection: %q", m.visible[m.cursor].ID)
	}
	m.sortColumn, m.sortDirection = colIdxTitle, 0
	m.refreshViewport()
	if m.visible[m.cursor].ID != "s3.com|3" {
		t.Fatalf("sort lost selection: %d %+v", m.cursor, ids(m.visible))
	}
	resized, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = resized.(Model)
	if m.visible[m.cursor].ID != "s3.com|3" {
		t.Fatal("resize lost selection")
	}
}

func TestEnterValidatesLinks(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 1), 1, true)
	var opened string
	m.SetOpenURL(func(u string) error { opened = u; return nil })

	bad := result("s.com", "1", "Dune", 100, 100, true)
	for _, url := range []string{"", "http://s.com/x", "javascript:alert(1)", "https://" + strings.Repeat("a", 5) + "\x1b]8;;evil", "/relative"} {
		bad.Offer.URL = url
		m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true, Results: []offer.Result{bad}})
		m.Enter()
		if opened != "" {
			t.Fatalf("opened untrusted link %q", url)
		}
		if m.notice == "" {
			t.Fatalf("no Turkish notice for rejected link %q", url)
		}
	}

	good := result("s.com", "2", "Dune", 100, 100, true)
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true, Results: []offer.Result{good}})
	m.Enter()
	if opened != good.Offer.URL {
		t.Fatalf("valid link not opened: %q", opened)
	}
}

func TestSanitizeControls(t *testing.T) {
	if got := clean("a\x1b]8;;x\x1b\\b\x07"); got != "a]8;;x\\b" {
		t.Fatalf("clean = %q", got)
	}
	dirty := result("s.com", "1", "Dune\x1b]8;;http://evil", 100, 100, true)
	m := newTestModel(make(chan engine.Event, 1), 1, true)
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true, Results: []offer.Result{dirty}})
	m.searching = false
	view := m.View().Content
	if strings.Contains(view, "\x1b]8;;http://evil") {
		t.Fatal("untrusted escape sequence reached the terminal")
	}
	// The trusted hyperlink is still emitted for the validated listing URL.
	if !strings.Contains(view, "\x1b]8;;https://s.com/1") {
		t.Fatal("trusted hyperlink missing")
	}
}

func TestGroupingAndFlat(t *testing.T) {
	new := result("s.com", "1", "Dune", 100, 100, true)
	used := result("s.com", "2", "Dune", 80, 80, true)
	used.Offer.Condition = "good"
	used.Group = "g2"
	orderable := result("s.com", "3", "Dune", 90, 90, true)
	orderable.Offer.Availability = "orderable"
	orderable.Group = "g3"
	signed := result("s.com", "4", "Dune", 900, 900, true)
	signed.Offer.Collectible = "signed"
	signed.Group = "g4"

	m := newTestModel(make(chan engine.Event, 1), 1, false)
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{new, used, orderable, signed}})
	finished, _ := m.Update(streamEndMsg{})
	m = finished.(Model)
	view := m.View().Content
	for _, want := range []string{"yeni • stokta", "iyi • stokta", "siparişe bağlı", "imzalı"} {
		if !strings.Contains(view, want) {
			t.Errorf("grouped view missing %q", want)
		}
	}

	flat := newTestModel(make(chan engine.Event, 1), 1, true)
	flat.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{new, used, orderable, signed}})
	flatFinished, _ := flat.Update(streamEndMsg{})
	flat = flatFinished.(Model)
	flatView := flat.View().Content
	if strings.Contains(flatView, "━━━") {
		t.Error("flat mode still shows group headings")
	}
}

func TestNavigationFollowsGroupedDisplay(t *testing.T) {
	first := result("s.com", "1", "First new", 100, 100, false)
	used := result("s.com", "2", "Used copy", 200, 200, false)
	used.Group, used.Offer.Condition = "g2", "good"
	nextNew := result("s.com", "3", "Next new", 300, 300, false)

	for _, tt := range []struct {
		name string
		flat bool
		want []offer.Result
	}{
		{name: "grouped", want: []offer.Result{first, nextNew, used}},
		{name: "flat", flat: true, want: []offer.Result{first, used, nextNew}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(nil, 1, tt.flat)
			var opened string
			m.SetOpenURL(func(u string) error { opened = u; return nil })
			m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
				Results: []offer.Result{first, used, nextNew}})

			view := m.viewport.View()
			last := -1
			for _, want := range tt.want {
				pos := strings.Index(view, want.Offer.Title)
				if pos <= last {
					t.Errorf("row %q missing or out of order: %q", want.Offer.Title, view)
				}
				last = pos
			}
			// A short viewport must scroll to keep the selected row in sight.
			resized, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 4})
			m = resized.(Model)
			check := func(want offer.Result) {
				t.Helper()
				next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
				m = next.(Model)
				if opened != want.Offer.URL {
					t.Errorf("Enter opened %q, want %q", opened, want.Offer.URL)
				}
				view := m.viewport.View()
				for line := range strings.SplitSeq(view, "\n") {
					if strings.Contains(line, "▸ ") && strings.Contains(line, want.Offer.Title) {
						return
					}
				}
				t.Errorf("viewport does not show selected row %q: %q", want.Offer.Title, view)
			}
			for i, want := range tt.want {
				if i > 0 {
					next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
					m = next.(Model)
				}
				check(want)
			}
			next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
			m = next.(Model)
			check(tt.want[1])
		})
	}
}

func TestProvisionalLeaders(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 1), 2, true)
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{result("s.com", "1", "Dune", 100, 100, true)}})
	if !strings.Contains(m.View().Content, "geçici") {
		t.Fatal("running search does not mark leaders as provisional")
	}
	m.searching = false
	if strings.Contains(m.View().Content, "geçici") {
		t.Fatal("finished search still marks leaders as provisional")
	}
}

func TestDetails(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 1), 1, true)
	shipping, fees := int64(2999), int64(0)
	r := result("s.com", "1", "Dune", 51600, 54599, true)
	r.Offer.Seller = "Kitapçı"
	r.Offer.Publisher = "İthaki"
	r.Offer.RawCondition = "Sıfır"
	r.Offer.ISBN = "9786053754794"
	r.Offer.Shipping, r.Offer.Fees = &shipping, &fees
	r.Offer.Dispatch = "1-2 gün"
	r.Offer.Benefits = []offer.Benefit{{Label: "Kargo bedava", Membership: "prime", Threshold: 15000,
		FreeShipping: true, Verified: true, ExpiresAt: time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)}}
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Cache: "fresh", Complete: true, Results: []offer.Result{r}})
	finished, _ := m.Update(streamEndMsg{})
	m = finished.(Model)
	withDetails, _ := m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	m = withDetails.(Model)
	view := m.View().Content
	for _, want := range []string{
		"Satıcı: s.com — Kitapçı", "Kitap: Dune — Frank Herbert (İthaki)",
		"Durum: yeni (gördüğü: \"Sıfır\")", "Eşleşme: baskı doğrulandı",
		"ISBN: 9786053754794", "Kanıt alanları: isbn",
		"Kontrol: 30.12.2026 12:00 • taze", "Teslim: 1-2 gün",
		"Fiyat: 516,00₺ • Kargo: 29,99₺ • Ücretler: 0,00₺",
		"Ödenecek: 545,99₺",
		"İndirim koşulu: Kargo bedava, üyelik: prime, 150,00₺ üzeri, kargo ücretsiz",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("details missing %q", want)
		}
	}
}

func TestBenefitText(t *testing.T) {
	got := benefitText(offer.Benefit{Label: "Kargo bedava", Membership: "prime", Threshold: 15000,
		FreeShipping: true, Verified: true, ExpiresAt: time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)})
	want := "Kargo bedava, üyelik: prime, 150,00₺ üzeri, kargo ücretsiz, doğrulandı, süre: 31.01.2027"
	if got != want {
		t.Fatalf("benefitText = %q, want %q", got, want)
	}
}

func TestDetailsMissingShippingAndStale(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 1), 1, true)
	r := result("s.com", "1", "Dune", 100, 0, false)
	r.Total = nil
	r.Reason = "Kargo ücreti doğrulanmadı"
	old := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	r.Offer.CheckedAt = old
	r.Stale = true
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Cache: "stale", Complete: true, Results: []offer.Result{r}})
	finished, _ := m.Update(streamEndMsg{})
	m = finished.(Model)
	m.showDetails = true
	m.syncViewport()
	view := m.View().Content
	for _, want := range []string{
		"Kargo: doğrulanmadı", "Ödenecek: doğrulanmadı", "Neden: Kargo ücreti doğrulanmadı",
		"01.12.2026 09:30", "eski kayıt",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("stale details missing %q", want)
		}
	}
	if !strings.Contains(view, "eski kayıt sıralamaya girmez") {
		t.Error("stale rows not marked in the summary")
	}
}

func TestTerminalWidths(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {40, 12}, {120, 40}} {
		w, h := size[0], size[1]
		m := NewModel(make(chan engine.Event, 4), 3, false, "skipped.example: izin yok")
		sized, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m = sized.(Model)
		m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: false, Warning: "uyarı",
			Results: []offer.Result{result("s.com", "1", "Uzun Başlık Deneme Kitabı", 123456, 130555, true)}})
		done, _ := m.Update(streamEndMsg{})
		m = done.(Model)
		m.showDetails = true
		m.showSkipped = true
		m.syncViewport()
		view := m.View().Content
		for i, line := range strings.Split(view, "\n") {
			if got := lipgloss.Width(line); got > w {
				t.Errorf("%dx%d: line %d width %d: %q", w, h, i, got, line)
			}
		}
		// Panels crowd out the viewport on short terminals; only taller
		// terminals must keep the whole view within the screen.
		if h >= 24 {
			if lines := countLines(view); lines > h {
				t.Errorf("%dx%d: view has %d lines, want <= %d", w, h, lines, h)
			}
		}
	}
}

func TestViewportHeightFromPanels(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 1), 1, true)
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{result("s.com", "1", "Dune", 100, 100, true)}})
	base := m.viewport.Height()
	m.showDetails = true
	m.syncViewport()
	withDetails := m.viewport.Height()
	if withDetails >= base {
		t.Fatalf("viewport height not derived from visible panels: %d -> %d", base, withDetails)
	}
}

func TestUpdateKeys(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 1), 1, true)
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{result("s.com", "1", "Dune", 100, 100, true), result("s.com", "2", "Dune", 200, 200, true)}})

	if next, _ := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"}); !next.(Model).Quitting {
		t.Error("q does not quit")
	}
	if next, _ := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); !next.(Model).Quitting {
		t.Error("ctrl+c does not quit")
	}

	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	if m.selectionID != "s.com|2" {
		t.Fatalf("down did not move selection: %q", m.selectionID)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = next.(Model)
	if m.selectionID != "s.com|1" {
		t.Fatalf("up did not move selection: %q", m.selectionID)
	}

	// Filters and sorting work while the search is still running.
	next, _ = m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m = next.(Model)
	if !m.filterActive || m.filterColumn != -1 {
		t.Fatal("/ did not open the all-column filter")
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if m.filterActive {
		t.Fatal("enter did not confirm the filter")
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: '3', Text: "3"})
	m = next.(Model)
	if !m.filterActive || m.filterColumn != colIdxAuthor {
		t.Fatalf("column filter key set column %d", m.filterColumn)
	}
	m.filterInput.SetValue("dune")
	m.refreshViewport()
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(Model)
	if m.filterInput.Value() != "" || m.filterColumn != -1 {
		t.Fatal("esc did not clear the confirmed filter")
	}

	next, _ = m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	m = next.(Model)
	if m.sortColumn != colIdxSite || m.sortDirection != 0 {
		t.Fatalf("s did not cycle sorting: %d/%d", m.sortColumn, m.sortDirection)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'S', Text: "S"})
	m = next.(Model)
	if m.sortDirection != 1 {
		t.Fatalf("S did not flip direction: %d", m.sortDirection)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m = next.(Model)
	if m.sortColumn != -1 || m.sortDirection != 2 {
		t.Fatal("r did not reset sorting")
	}
}

func TestEnterKeyOpensSelection(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 1), 1, true)
	var opened string
	m.SetOpenURL(func(u string) error { opened = u; return nil })
	m.applyEvent(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{result("s.com", "1", "Dune", 100, 100, true)}})
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(Model)
	if opened != "https://s.com/1" {
		t.Fatalf("enter opened %q", opened)
	}
}

func TestStreamEnd(t *testing.T) {
	events := make(chan engine.Event, 1)
	events <- engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{result("s.com", "1", "Dune", 100, 100, true)}}
	close(events)

	m := newTestModel(events, 1, true)
	cmd := listenEvents(events)
	msg := cmd()
	if ev, ok := msg.(eventMsg); !ok || ev.Site != "s.com" {
		t.Fatalf("first message: %#v", msg)
	}
	if msg := cmd(); msg != (streamEndMsg{}) {
		t.Fatalf("closed stream: %#v", msg)
	}

	next, _ := m.Update(eventMsg(engine.Event{Site: "s.com", Outcome: scraper.Offers, Complete: true,
		Results: []offer.Result{result("s.com", "1", "Dune", 100, 100, true)}}))
	m = next.(Model)
	next, _ = m.Update(streamEndMsg{})
	m = next.(Model)
	if m.searching {
		t.Fatal("stream end did not finish the search")
	}
}

func TestTickCmd(t *testing.T) {
	if tickCmd() == nil {
		t.Error("tickCmd should return a command")
	}
}

func TestApplyFilter(t *testing.T) {
	rows := []offer.Result{
		result("kitapyurdu.com", "1", "Dune", 100, 100, true),
		result("hepsiburada.com", "2", "Solaris", 200, 200, true),
		result("idefix.com", "3", "Dune", 300, 300, false),
	}
	rows[2].Reason = "Kargo ücreti doğrulanmadı"

	if got := applyFilter(rows, "", -1); len(got) != 3 {
		t.Errorf("empty filter changed rows: %d", len(got))
	}
	if got := applyFilter(rows, "dune", colIdxTitle); len(got) != 2 {
		t.Errorf("title filter: %d", len(got))
	}
	if got := applyFilter(rows, "hepsiburada", colIdxSite); len(got) != 1 {
		t.Errorf("site filter: %d", len(got))
	}
	if got := applyFilter(rows, "kargo", -1); len(got) != 1 {
		t.Errorf("reason matched in all-column filter: %d", len(got))
	}
	if got := applyFilter(rows, "1,00", colIdxTotal); len(got) != 1 {
		t.Errorf("total filter: %d", len(got))
	}
	if got := applyFilter(rows, "?", colIdxCargo); len(got) != 3 {
		t.Errorf("unknown cargo filter: %d", len(got))
	}
}

func TestApplySort(t *testing.T) {
	cheap := result("b.com", "1", "Beta", 100, 100, true)
	unknown := result("a.com", "2", "Alpha", 500, 0, true)
	unknown.Total = nil
	pricey := result("c.com", "3", "Gamma", 900, 900, true)
	rows := []offer.Result{pricey, unknown, cheap}

	if got := applySort(rows, -1, 2); len(got) != 3 || got[0].ID != pricey.ID {
		t.Error("default sort must keep ranking order")
	}
	byTitle := applySort(rows, colIdxTitle, 0)
	if byTitle[0].ID != unknown.ID || byTitle[2].ID != pricey.ID {
		t.Errorf("title sort: %+v", ids(byTitle))
	}
	byTitleDesc := applySort(rows, colIdxTitle, 1)
	if byTitleDesc[0].ID != pricey.ID {
		t.Errorf("descending sort: %+v", ids(byTitleDesc))
	}
	byTotal := applySort(rows, colIdxTotal, 0)
	if byTotal[0].ID != cheap.ID || byTotal[2].ID != unknown.ID {
		t.Errorf("nil totals must sort last: %+v", ids(byTotal))
	}
	if &rows[0] == &byTitle[0] && len(rows) > 1 {
		t.Error("sort must not reorder the input slice")
	}
}

func ids(rows []offer.Result) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func TestFormatTRY(t *testing.T) {
	cases := map[int64]string{0: "0,00₺", 51600: "516,00₺", 5: "0,05₺", 130555: "1305,55₺", -100: "-1,00₺"}
	for in, want := range cases {
		if got := fmtTRY(in); got != want {
			t.Errorf("fmtTRY(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("Dune", 10); got != "Dune" {
		t.Errorf("short string changed: %q", got)
	}
	if got := truncate("Dune Çöl Savaşı", 8); got != "Dune Çö…" {
		t.Errorf("truncated: %q", got)
	}
	if got := truncate("Dune", 0); got != "" {
		t.Errorf("zero width: %q", got)
	}
}

func TestPadHelpers(t *testing.T) {
	if got := padRight("ab", 4); got != "ab  " {
		t.Errorf("padRight: %q", got)
	}
	if got := padLeft("516,00₺", 9); got != "  516,00₺" {
		t.Errorf("padLeft: %q", got)
	}
	if got := padRight("abcdef", 3); got != "abcdef" {
		t.Errorf("padRight overflow trimmed: %q", got)
	}
}

func TestHyperlink(t *testing.T) {
	got := hyperlink("https://s.com/1", "Dune")
	if !strings.HasPrefix(got, "\x1b]8;;https://s.com/1\x1b\\") || !strings.HasSuffix(got, "Dune\x1b]8;;\x1b\\") {
		t.Errorf("hyperlink = %q", got)
	}
}

func TestRenderWithScrollbar(t *testing.T) {
	lines := []string{"a", "b", "c", "d"}
	got := renderWithScrollbar(lines, 2, 0.5)
	out := strings.Split(got, "\n")
	if len(out) != 2 {
		t.Fatalf("scrollbar output lines = %d", len(out))
	}
	for _, line := range out {
		if !strings.Contains(line, "│") && !strings.Contains(line, "┃") {
			t.Errorf("line without scrollbar: %q", line)
		}
	}
}

func TestTableColsFit(t *testing.T) {
	for _, w := range []int{200, 120, 80, 60, 40} {
		c := tableCols(w)
		if c.width() > w-4 {
			t.Errorf("width %d: columns %d exceed budget", w, c.width())
		}
	}
	full := tableCols(200)
	if !full.hasAuthor || !full.hasNote || !full.hasRel {
		t.Error("wide terminal dropped informative columns")
	}
}

func TestViewQuitting(t *testing.T) {
	m := newTestModel(make(chan engine.Event, 1), 1, true)
	m.Quitting = true
	if m.View().Content != "" {
		t.Fatal("quitting view is not empty")
	}
}
