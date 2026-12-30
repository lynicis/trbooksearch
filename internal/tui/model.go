// Package tui renders one streaming search in the terminal.
package tui

import (
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/lynicis/trbooksearch/internal/engine"
	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
)

// BloodBrowserInstallURL is the official install page shown when Blood Browser is missing.
const BloodBrowserInstallURL = "https://bloodbrowser.context.dev/docs/install"

// Model is the Bubble Tea model for one streaming search.
type Model struct {
	events  <-chan engine.Event
	total   int      // attempted sites
	flat    bool     // true = no group headings
	skipped []string // "site: reason" coverage notes from selection

	searching bool
	received  int
	rowCount  int
	start     time.Time
	elapsed   time.Duration

	// Filter state
	filterActive bool
	filterInput  textinput.Model
	filterColumn int // -1 = all columns

	sortColumn    int // -1 = default ranking
	sortDirection int // 0 = asc, 1 = desc, 2 = none

	viewport      viewport.Model
	viewportReady bool
	width, height int

	spinner  spinner.Model
	Quitting bool

	openURL func(string) error
}

// NewModel creates a new TUI model ready for tea.NewProgram.
func NewModel(eng *engine.Engine, opts engine.SearchOptions, grouped bool, ctx context.Context) Model {
	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(lipgloss.Color("205"))

// SetOpenURL replaces the listing opener so Enter can be exercised without launching a browser.
func (m *Model) SetOpenURL(fn func(string) error) { m.openURL = fn }

// Enter opens the selected listing's verified product link.
func (m *Model) Enter() {
	r := m.selected()
	if r == nil {
		return
	}
	link, ok := productLink(r.Offer.URL)
	if !ok {
		m.notice = "Bağlantı doğrulanamadı; satıcı sayfası açılmadı."
		return
	}
	m.notice = ""
	if err := m.openURL(link); err != nil {
		m.notice = "Satıcı sayfası açılamadı."
	}
}

// OutcomeName is the shared Turkish name of a retrieval outcome; doctor uses the same names.
func OutcomeName(o scraper.Outcome) string {
	switch o {
	case scraper.Offers:
		return "sonuç"
	case scraper.ConfirmedEmpty:
		return "boş doğrulandı"
	case scraper.NoMatch:
		return "eşleşme yok"
	case scraper.Timeout:
		return "zaman aşımı"
	case scraper.Denied:
		return "erişim reddedildi"
	case scraper.RateLimited:
		return "istek sınırı aşıldı"
	case scraper.LayoutChanged:
		return "sayfa yapısı değişti"
	case scraper.Unverifiable:
		return "doğrulanamadı"
	case scraper.MissingConfig:
		return "yapılandırma eksik"
	case scraper.Failed:
		return "başarısız"
	default:
		return "bilinmiyor"
	}
}

// cacheLabel names a cache state in Turkish; empty or unknown values mean this run went live.
func cacheLabel(c string) string {
	switch c {
	case "fresh":
		return "taze"
	case "partial":
		return "kısmi"
	case "stale":
		return "eski"
	}
	return "canlı"
}

func (m *Model) selected() *offer.Result {
	if m.cursor < 0 || m.cursor >= len(m.visible) {
		return nil
	}
	return &m.visible[m.cursor]
}

func (m *Model) selectedGroup() string {
	if r := m.selected(); r != nil {
		return r.Group
	}
	if len(m.visible) > 0 {
		return m.visible[0].Group
	}
	return ""
}

func (m *Model) allRows() []offer.Result {
	n := 0
	for _, site := range m.order {
		n += len(m.rows[site])
	}
	out := make([]offer.Result, 0, n)
	for _, site := range m.order {
		out = append(out, m.rows[site]...)
	}
	return out
}

// applyEvent replaces one site's rows; an event is a snapshot, never a delta.
func (m *Model) applyEvent(ev engine.Event) {
	if _, seen := m.status[ev.Site]; !seen {
		m.order = append(m.order, ev.Site)
	}
	m.status[ev.Site] = ev
	m.rows[ev.Site] = ev.Results
	m.received++
	m.browserMissing = m.browserMissing || ev.BrowserMissing
	m.refreshViewport()
}

// productLink validates and cleans a listing URL; only absolute HTTPS links open.
func productLink(raw string) (string, bool) {
	s := clean(raw)
	if s == "" {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", false
	}
	if strings.ContainsAny(u.Host, "[]%{}|\\^`<>\"' ") {
		return "", false
	}
	return s, true
}

func openListing(link string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", link)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", link)
	default:
		cmd = exec.Command("xdg-open", link)
	}
	return cmd.Start()
}

// clean strips untrusted terminal control sequences from source text.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return -1
		}
		return r
	}, s)
}
