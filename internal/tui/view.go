package tui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/lynicis/trbooksearch/internal/offer"
	"github.com/lynicis/trbooksearch/internal/scraper"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// Styles
var (
	titleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("15"))

	usedSectionStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("214"))
	newSectionStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("86"))

	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("250")).
			Background(lipgloss.Color("236"))

	priceStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("82"))
	freeCargoStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("48"))
	errorStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	warningStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	dimStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("242"))
	helpStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))

	scrollTrackStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("238"))
	scrollThumbStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("248"))

	goldStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("11"))
	silverStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("14"))
	bronzeStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("208"))
)

// Column index constants for filter/sort; columnNames mirrors the table header.
const (
	colIdxSite      = 0
	colIdxTitle     = 1
	colIdxAuthor    = 2
	colIdxSeller    = 3
	colIdxPrice     = 4
	colIdxCargo     = 5
	colIdxTotal     = 6
	colIdxRelevance = 7
)

var columnNames = []string{"Site", "Başlık", "Yazar", "Satıcı", "Fiyat", "Kargo", "Toplam", "Alaka"}

// cols is the visible column layout, adapted to the terminal width.
type cols struct {
	site, title, author, seller, price, cargo, total, rel, note int
	hasAuthor, hasSeller, hasCargo, hasRel, hasNote             bool
}

func (c cols) width() int {
	w := c.site + c.title + c.price + c.total + 3
	if c.hasAuthor {
		w += c.author + 1
	}
	if c.hasSeller {
		w += c.seller + 1
	}
	if c.hasCargo {
		w += c.cargo + 1
	}
	if c.hasRel {
		w += c.rel + 1
	}
	if c.hasNote {
		w += c.note + 1
	}
	return w
}

// tableCols drops the least important columns until the table fits the width.
func tableCols(width int) cols {
	c := cols{site: 14, title: 40, author: 16, seller: 14, price: 10, cargo: 10, total: 10, rel: 6, note: 20,
		hasAuthor: true, hasSeller: true, hasCargo: true, hasRel: true, hasNote: true}
	budget := width - 4 // indent + selection marker; leaves room for the scrollbar
	for c.width() > budget {
		switch {
		case c.hasNote:
			c.hasNote = false
		case c.hasRel:
			c.hasRel = false
		case c.hasAuthor:
			c.hasAuthor = false
		case c.title > 12:
			c.title--
		case c.hasCargo:
			c.hasCargo = false
		case c.hasSeller:
			c.hasSeller = false
		case c.site > 10:
			c.site--
		case c.price > 8:
			c.price--
		case c.total > 8:
			c.total--
		case c.title > 4:
			c.title--
		default:
			return c // nothing left to drop; very narrow terminals may wrap
		}
	}
	return c
}

// View renders the TUI.
func (m Model) View() tea.View {
	if m.Quitting {
		return tea.NewView("")
	}

	var b strings.Builder
	var panels strings.Builder
	m.renderPanels(&panels)
	if s := panels.String(); s != "" {
		b.WriteString(s)
		b.WriteString("\n")
	}
	if m.viewportReady {
		vp := m.viewport.View()
		if m.viewport.TotalLineCount() > m.viewport.Height() {
			b.WriteString(renderWithScrollbar(strings.Split(vp, "\n"), m.viewport.Height(), m.viewport.ScrollPercent()))
		} else {
			b.WriteString(vp)
		}
	}
	b.WriteString("\n")
	b.WriteString(helpStyle.Render(truncate(m.footerText(), max(m.width, 20))))

	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}

func (m Model) footerText() string {
	s := " ↑↓ seçim • enter aç • d ayrıntı • k kapsam • / filtre • 1-8 sütun • s sırala • q çıkış"
	if !m.searching && m.viewportReady && m.viewport.TotalLineCount() > m.viewport.Height() {
		s += fmt.Sprintf(" • %%%d", int(m.viewport.ScrollPercent()*100))
	}
	return s
}

// renderPanels draws every block above the viewport; each block is one or more
// complete lines, and the viewport height is derived from what is actually shown.
func (m Model) renderPanels(b *strings.Builder) {
	blocks := []func(*strings.Builder){
		m.renderHeader, m.renderBrowserPrompt, m.renderSkipped, m.renderCoverage,
		m.renderFilterBar, m.renderSortLine, m.renderLeaders, m.renderNotice, m.renderDetailsPanel,
	}
	first := true
	for _, block := range blocks {
		var sb strings.Builder
		block(&sb)
		if sb.Len() == 0 {
			continue
		}
		if !first {
			b.WriteString("\n")
		}
		first = false
		b.WriteString(sb.String())
	}
}

func (m Model) renderHeader(b *strings.Builder) {
	elapsed := dimStyle.Render(fmt.Sprintf("(%.1fs)", m.elapsed.Seconds()))
	if m.searching {
		fmt.Fprintf(b, "%s Aranıyor: %s %s",
			m.spinner.View(),
			titleStyle.Render(fmt.Sprintf("%d/%d kaynak • %d sonuç", m.received, m.total, m.rowCount)),
			elapsed)
		return
	}
	fmt.Fprintf(b, "📖 %s %s",
		titleStyle.Render(fmt.Sprintf("%d kaynak • %d sonuç", m.total, m.rowCount)),
		elapsed)
}

// renderBrowserPrompt shows one persistent Turkish prompt, even when other
// sources succeeded. The install URL is never truncated.
func (m Model) renderBrowserPrompt(b *strings.Builder) {
	if !m.browserMissing {
		return
	}
	b.WriteString(warningStyle.Render(truncate("⚠ Blood Browser bulunamadı; bazı sayfalar açılamadı. Yükleyin:", max(m.width, 30))))
	b.WriteString("\n")
	b.WriteString("  " + warningStyle.Render(BloodBrowserInstallURL))
}

// renderSkipped keeps partial coverage visible; "k" reveals the reasons.
func (m Model) renderSkipped(b *strings.Builder) {
	if len(m.skipped) == 0 {
		return
	}
	if !m.showSkipped {
		fmt.Fprintf(b, "%s", warningStyle.Render(fmt.Sprintf("⚠ Kapsam: %d kaynak atlandı (k: nedenleri göster)", len(m.skipped))))
		return
	}
	lines := []string{warningStyle.Render(fmt.Sprintf("⚠ Kapsam: %d kaynak atlandı:", len(m.skipped)))}
	for _, s := range m.skipped {
		lines = append(lines, "  "+dimStyle.Render(truncate(s, max(m.width-4, 10))))
	}
	b.WriteString(strings.Join(lines, "\n"))
}

// renderCoverage reports sites that could not be fully covered, while searching and after.
func (m Model) renderCoverage(b *strings.Builder) {
	var lines []string
	for _, site := range m.order {
		ev := m.status[site]
		switch ev.Outcome {
		case scraper.Offers:
			if !ev.Complete {
				lines = append(lines, warningStyle.Render(truncate(fmt.Sprintf("⚠ %s: kapsam tamamlanmadı", site), max(m.width, 20))))
			}
		case scraper.ConfirmedEmpty, scraper.NoMatch:
		default:
			reason := ev.Reason
			if reason == "" {
				reason = OutcomeName(ev.Outcome)
			}
			lines = append(lines, warningStyle.Render(truncate(fmt.Sprintf("⚠ %s: %s — %s", site, OutcomeName(ev.Outcome), reason), max(m.width, 20))))
		}
		if ev.Warning != "" {
			lines = append(lines, warningStyle.Render(truncate(fmt.Sprintf("⚠ %s: %s", site, ev.Warning), max(m.width, 20))))
		}
	}
	b.WriteString(strings.Join(lines, "\n"))
}

func (m Model) renderFilterBar(b *strings.Builder) {
	if m.filterActive {
		colLabel := "Tümü"
		if m.filterColumn >= 0 && m.filterColumn < len(columnNames) {
			colLabel = columnNames[m.filterColumn]
		}
		fmt.Fprintf(b, " 🔍 [%s] %s", colLabel, m.filterInput.View())
	} else if m.filterInput.Value() != "" {
		colLabel := "Tümü"
		if m.filterColumn >= 0 && m.filterColumn < len(columnNames) {
			colLabel = columnNames[m.filterColumn]
		}
		b.WriteString(dimStyle.Render(fmt.Sprintf(" 🔍 [%s] %q  (/ düzenle • esc temizle)", colLabel, m.filterInput.Value())))
	}
}

func (m Model) renderSortLine(b *strings.Builder) {
	if m.sortColumn == -1 || m.sortDirection == 2 || m.sortColumn >= len(columnNames) {
		return
	}
	arrow := "↑"
	if m.sortDirection == 1 {
		arrow = "↓"
	}
	b.WriteString(dimStyle.Render(fmt.Sprintf(" Sıralama: %s %s", columnNames[m.sortColumn], arrow)))
}

// renderLeaders shows up to three eligible leaders of the selected group,
// provisional while the search is still running.
func (m Model) renderLeaders(b *strings.Builder) {
	if len(m.leaders) == 0 {
		return
	}
	title := "🏆 En uygun 3"
	if r := m.selected(); r != nil {
		if h := groupHeading(*r); h != "" {
			title += " — " + h
		}
	}
	if m.searching {
		title += " (geçici)"
	}
	lines := []string{titleStyle.Render(title)}
	rankStyles := []lipgloss.Style{goldStyle, silverStyle, bronzeStyle}
	rankLabels := []string{"1.", "2.", "3."}
	for i, ld := range m.leaders {
		site := truncate(ld.Offer.Site, 18)
		total := fmtTRY(*ld.Total)
		titleW := m.width - 11 - len([]rune(site)) - len([]rune(total))
		if m.width >= 70 && ld.Offer.Seller != "" {
			titleW -= len([]rune(truncate(ld.Offer.Seller, 12))) + 3
		}
		if titleW < 4 {
			titleW = 4
		}
		titleText := padRight(truncate(ld.Offer.Title, titleW), titleW)
		if link, ok := productLink(ld.Offer.URL); ok {
			titleText = hyperlink(link, titleText)
		}
		card := fmt.Sprintf("  %s %s — %s — %s", rankStyles[i].Render(rankLabels[i]), titleText, dimStyle.Render(site), priceStyle.Render(total))
		if m.width >= 70 && ld.Offer.Seller != "" {
			card += " — " + dimStyle.Render(truncate(ld.Offer.Seller, 12))
		}
		lines = append(lines, card)
	}
	b.WriteString(strings.Join(lines, "\n"))
}

func (m Model) renderNotice(b *strings.Builder) {
	if m.notice != "" {
		b.WriteString(errorStyle.Render(truncate("⚠ "+m.notice, max(m.width, 20))))
	}
}

func (m Model) renderDetailsPanel(b *strings.Builder) {
	r := m.selected()
	if r == nil || !m.showDetails {
		return
	}
	lines := []string{titleStyle.Render("── Ayrıntı ──")}
	for _, line := range detailsLines(*r, m.status[r.Offer.Site].Cache) {
		lines = append(lines, "  "+dimStyle.Render(truncate(line, max(m.width-2, 12))))
	}
	b.WriteString(strings.Join(lines, "\n"))
}

// detailsLines exposes the Turkish evidence for one result.
func detailsLines(r offer.Result, cache string) []string {
	o := r.Offer
	line := func(format string, args ...any) string { return clean(fmt.Sprintf(format, args...)) }

	seller := o.Seller
	if seller == "" {
		seller = "belirtilmemiş"
	}
	lines := []string{line("Satıcı: %s — %s", o.Site, seller)}

	book := o.Title
	if o.Author != "" {
		book += " — " + o.Author
	}
	if o.Publisher != "" {
		book += " (" + o.Publisher
		if o.Translator != "" {
			book += ", çev. " + o.Translator
		}
		book += ")"
	}
	lines = append(lines, line("Kitap: %s", book))

	condition := conditionLabel(o.Condition)
	if o.RawCondition != "" && o.RawCondition != condition {
		condition += fmt.Sprintf(" (gördüğü: %q)", o.RawCondition)
	}
	lines = append(lines, line("Durum: %s", condition))

	if o.Collectible != "" && o.Collectible != "ordinary" {
		lines = append(lines, line("Nüsha: %s", collectibleLabel(o.Collectible)))
	}
	if format := formatLabel(o); format != "" {
		lines = append(lines, line("Biçim: %s", format))
	}
	lines = append(lines, line("Eşleşme: %s", matchLabel(r.Match)))

	switch {
	case o.ISBN != "" && o.Evidence["isbn"] != "":
		lines = append(lines, line("ISBN: %s (kanıt: %s)", o.ISBN, o.Evidence["isbn"]))
	case o.ISBN != "":
		lines = append(lines, line("ISBN: %s", o.ISBN))
	default:
		lines = append(lines, "ISBN: doğrulanmadı")
	}
	if len(o.Evidence) > 0 {
		keys := make([]string, 0, len(o.Evidence))
		for k := range o.Evidence {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		lines = append(lines, line("Kanıt alanları: %s", strings.Join(keys, ", ")))
	}

	state := cacheLabel(cache)
	if r.Stale {
		state += " — eski kayıt, fiyat doğrulanmadı"
	}
	lines = append(lines, line("Kontrol: %s • %s", o.CheckedAt.Format("02.01.2006 15:04"), state))
	if o.Dispatch != "" {
		lines = append(lines, line("Teslim: %s", o.Dispatch))
	}

	shipping, fees := "doğrulanmadı", "doğrulanmadı"
	if o.Shipping != nil {
		shipping = fmtTRY(*o.Shipping)
		if *o.Shipping == 0 {
			shipping = "ücretsiz"
		}
	}
	if o.Fees != nil {
		fees = fmtTRY(*o.Fees)
	}
	lines = append(lines, line("Fiyat: %s • Kargo: %s • Ücretler: %s", fmtTRY(o.Price), shipping, fees))
	if r.Total != nil {
		lines = append(lines, line("Ödenecek: %s", fmtTRY(*r.Total)))
	} else {
		lines = append(lines, "Ödenecek: doğrulanmadı")
		if r.Reason != "" {
			lines = append(lines, line("Neden: %s", r.Reason))
		}
	}

	for _, ben := range o.Benefits {
		lines = append(lines, line("İndirim koşulu: %s", benefitText(ben)))
	}
	if !r.Eligible && r.Reason != "" {
		lines = append(lines, line("Dışlanma nedeni: %s", r.Reason))
	}
	return lines
}

func benefitText(b offer.Benefit) string {
	parts := []string{b.Label}
	if b.Membership != "" {
		parts = append(parts, "üyelik: "+b.Membership)
	}
	if b.Threshold > 0 {
		parts = append(parts, fmtTRY(b.Threshold)+" üzeri")
	}
	if b.Discount > 0 {
		parts = append(parts, fmtTRY(b.Discount)+" indirim")
	}
	if b.FreeShipping {
		parts = append(parts, "kargo ücretsiz")
	}
	if b.Verified {
		parts = append(parts, "doğrulandı")
	} else {
		parts = append(parts, "doğrulanmadı")
	}
	if b.Applied {
		parts = append(parts, "uygulandı")
	}
	if !b.ExpiresAt.IsZero() {
		parts = append(parts, "süre: "+b.ExpiresAt.Format("02.01.2006"))
	}
	return strings.Join(parts, ", ")
}

func conditionLabel(c string) string {
	switch c {
	case "new":
		return "yeni"
	case "like-new":
		return "neredeyse yeni"
	case "very-good":
		return "çok iyi"
	case "good":
		return "iyi"
	case "acceptable":
		return "kabul edilebilir"
	case "worn":
		return "yıpranmış"
	default:
		return "bilinmiyor"
	}
}

func collectibleLabel(c string) string {
	switch c {
	case "signed":
		return "imzalı"
	case "first-print":
		return "ilk baskı"
	case "collectible":
		return "koleksiyonluk"
	default:
		return c
	}
}

func formatLabel(o offer.Offer) string {
	if o.Set {
		return "takım"
	}
	switch o.Format {
	case "physical":
		return ""
	case "set":
		return "takım"
	case "ebook":
		return "e-kitap"
	case "audio":
		return "sesli kitap"
	default:
		return ""
	}
}

func matchLabel(match string) string {
	switch match {
	case "exact":
		return "baskı doğrulandı"
	case "probable":
		return "olası eşleşme"
	case "work":
		return "aynı eser"
	case "unverified":
		return "doğrulanmamış aday"
	default:
		return "bilinmiyor"
	}
}

// groupHeading names one comparability group in Turkish.
func groupHeading(r offer.Result) string {
	var parts []string
	if c := conditionLabel(r.Offer.Condition); c != "bilinmiyor" || r.Offer.RawCondition == "" {
		parts = append(parts, c)
	} else {
		parts = append(parts, "durumu bilinmiyor")
	}
	switch r.Offer.Availability {
	case "in-stock":
		parts = append(parts, "stokta")
	case "orderable":
		parts = append(parts, "siparişe bağlı")
	case "":
	default:
		parts = append(parts, r.Offer.Availability)
	}
	if r.Offer.Collectible != "" && r.Offer.Collectible != "ordinary" {
		parts = append(parts, collectibleLabel(r.Offer.Collectible))
	}
	if f := formatLabel(r.Offer); f != "" {
		parts = append(parts, f)
	}
	if r.Match != "exact" && r.Match != "" {
		parts = append(parts, matchLabel(r.Match))
	}
	return strings.Join(parts, " • ")
}

// renderRows builds the viewport content and the content line of each visible row.
func (m Model) renderRows() ([]string, []int) {
	if len(m.visible) == 0 {
		return []string{"", "  " + m.emptyMessage()}, nil
	}
	c := tableCols(m.width)
	lines := []string{"", tableHeader(c)}
	var at []int
	if m.flat {
		for i := range m.visible {
			at = append(at, len(lines))
			lines = append(lines, m.renderRow(m.visible[i], i == m.cursor, c))
		}
	} else {
		for _, g := range groupRows(m.visible) {
			lines = append(lines, "", groupHeadingLine(g))
			for _, r := range g.rows {
				at = append(at, len(lines))
				lines = append(lines, m.renderRow(r, r.ID == m.selectionID, c))
			}
		}
	}
	if s := m.summaryLine(); s != "" {
		lines = append(lines, "", s)
	}
	return lines, at
}

func (m Model) emptyMessage() string {
	if m.rowCount > 0 {
		return "Filtreye uygun sonuç bulunamadı"
	}
	if m.searching {
		return "Sonuçlar bekleniyor…"
	}
	for _, site := range m.order {
		switch m.status[site].Outcome {
		case scraper.Offers, scraper.ConfirmedEmpty, scraper.NoMatch:
		default:
			return "Kapsam eksik: hiçbir kaynak doğrulanmış sonuç veremedi"
		}
	}
	if len(m.skipped) > 0 && len(m.order) == 0 {
		return "Kapsam eksik: hiçbir kaynak doğrulanmış sonuç veremedi"
	}
	return "Arama ölçütlerine uyan teklif bulunamadı"
}

func (m Model) summaryLine() string {
	var parts []string
	if m.rowCount > 0 && len(m.visible) < m.rowCount {
		parts = append(parts, fmt.Sprintf("%d/%d sonuç gösteriliyor", len(m.visible), m.rowCount))
	}
	stale := 0
	for _, r := range m.visible {
		if r.Stale {
			stale++
		}
	}
	if stale > 0 {
		parts = append(parts, fmt.Sprintf("%d eski kayıt sıralamaya girmez", stale))
	}
	if len(parts) == 0 {
		return ""
	}
	return dimStyle.Render("  " + strings.Join(parts, " • "))
}

type rowGroup struct {
	key, heading string
	rows         []offer.Result
}

// groupRows partitions the visible rows by comparability group, keeping order.
func groupRows(visible []offer.Result) []rowGroup {
	var out []rowGroup
	index := make(map[string]int)
	for _, r := range visible {
		i, ok := index[r.Group]
		if !ok {
			i = len(out)
			index[r.Group] = i
			out = append(out, rowGroup{key: r.Group, heading: groupHeading(r)})
		}
		out[i].rows = append(out[i].rows, r)
	}
	return out
}

func groupHeadingLine(g rowGroup) string {
	style := usedSectionStyle
	if len(g.rows) > 0 && g.rows[0].Offer.Condition == "new" {
		style = newSectionStyle
	}
	return style.Render("━━━ " + g.heading + " ━━━")
}

func tableHeader(c cols) string {
	parts := []string{padRight("Site", c.site), padRight("Başlık", c.title)}
	if c.hasAuthor {
		parts = append(parts, padRight("Yazar", c.author))
	}
	if c.hasSeller {
		parts = append(parts, padRight("Satıcı", c.seller))
	}
	parts = append(parts, padLeft("Fiyat", c.price))
	if c.hasCargo {
		parts = append(parts, padLeft("Kargo", c.cargo))
	}
	parts = append(parts, padLeft("Toplam", c.total))
	if c.hasRel {
		parts = append(parts, padLeft("Alaka", c.rel))
	}
	if c.hasNote {
		parts = append(parts, padRight("Not", c.note))
	}
	return headerStyle.Render("  " + strings.Join(parts, " "))
}

func (m Model) renderRow(r offer.Result, selected bool, c cols) string {
	o := r.Offer
	marker := "  "
	if selected {
		marker = "▸ "
	}

	title := padRight(truncate(o.Title, c.title), c.title)
	if link, ok := productLink(o.URL); ok {
		title = hyperlink(link, title)
	}
	parts := []string{padRight(truncate(o.Site, c.site), c.site), title}
	if c.hasAuthor {
		parts = append(parts, padRight(truncate(o.Author, c.author), c.author))
	}
	if c.hasSeller {
		seller := o.Seller
		if seller == "" {
			seller = "—"
		}
		parts = append(parts, padRight(truncate(seller, c.seller), c.seller))
	}
	parts = append(parts, padLeft(fmtTRY(o.Price), c.price))
	if c.hasCargo {
		cargo := "?"
		if o.Shipping != nil {
			if *o.Shipping == 0 {
				cargo = "Ücretsiz"
			} else {
				cargo = fmtTRY(*o.Shipping)
			}
		}
		cargo = padLeft(cargo, c.cargo)
		if o.Shipping != nil && *o.Shipping == 0 {
			cargo = freeCargoStyle.Render(cargo)
		}
		parts = append(parts, cargo)
	}

	total := "?"
	if r.Total != nil {
		total = fmtTRY(*r.Total)
	}
	total = padLeft(total, c.total)
	switch {
	case r.Stale:
		total = dimStyle.Render(total)
	case r.Eligible:
		total = priceStyle.Render(total)
	default:
		total = errorStyle.Render(total)
	}
	parts = append(parts, total)

	if c.hasRel {
		rel := fmt.Sprintf("%%%d", int(r.Relevance*100))
		styled := padLeft(rel, c.rel)
		switch {
		case r.Relevance >= 0.8:
			styled = priceStyle.Render(styled)
		case r.Relevance >= 0.5:
			styled = warningStyle.Render(styled)
		default:
			styled = dimStyle.Render(styled)
		}
		parts = append(parts, styled)
	}
	if c.hasNote {
		note := r.Reason
		if r.Stale {
			note = "eski kayıt"
		}
		parts = append(parts, padRight(truncate(note, c.note), c.note))
	}

	line := marker + strings.Join(parts, " ")
	if r.Stale {
		return dimStyle.Render(line)
	}
	return line
}

// hyperlink wraps text in an OSC 8 terminal hyperlink escape sequence.
func hyperlink(url, text string) string {
	return fmt.Sprintf("\x1b]8;;%s\x1b\\%s\x1b]8;;\x1b\\", url, text)
}

// fmtTRY renders a kuruş amount as a Turkish lira string.
func fmtTRY(kurus int64) string {
	sign := ""
	if kurus < 0 {
		sign = "-"
		kurus = -kurus
	}
	return fmt.Sprintf("%s%d,%02d₺", sign, kurus/100, kurus%100)
}

// clean is applied again here so every rendered cell is free of control sequences.
func truncate(s string, maxLen int) string {
	s = clean(s)
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	if maxLen == 1 {
		return "…"
	}
	return string(runes[:maxLen-1]) + "…"
}

func padRight(s string, width int) string {
	s = clean(s)
	runes := []rune(s)
	if len(runes) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(runes))
}

func padLeft(s string, width int) string {
	s = clean(s)
	runes := []rune(s)
	if len(runes) >= width {
		return s
	}
	return strings.Repeat(" ", width-len(runes)) + s
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

// renderWithScrollbar appends a scrollbar track to the right side of each viewport line.
func renderWithScrollbar(lines []string, viewportHeight int, scrollPercent float64) string {
	thumbSize := viewportHeight
	if viewportHeight > 0 && len(lines) > 0 {
		thumbSize = max(1, (viewportHeight*viewportHeight)/max(len(lines), viewportHeight))
	}
	trackSpace := viewportHeight - thumbSize
	thumbStart := int(float64(trackSpace) * scrollPercent)

	var b strings.Builder
	for i, line := range lines {
		if i >= viewportHeight {
			break
		}
		b.WriteString(line)
		if i >= thumbStart && i < thumbStart+thumbSize {
			b.WriteString(scrollThumbStyle.Render(" ┃"))
		} else {
			b.WriteString(scrollTrackStyle.Render(" │"))
		}
		if i < viewportHeight-1 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// applyFilter returns results matching the filter text.
// column == -1 matches across all fields; 0-7 matches a specific column.
func applyFilter(rows []offer.Result, text string, column int) []offer.Result {
	if text == "" {
		return rows
	}
	text = strings.ToLower(text)
	filtered := make([]offer.Result, 0, len(rows))
	for _, r := range rows {
		if matchesFilter(r, text, column) {
			filtered = append(filtered, r)
		}
	}
	return filtered
}

func matchesFilter(r offer.Result, text string, column int) bool {
	o := r.Offer
	match := func(s string) bool { return strings.Contains(strings.ToLower(s), text) }
	switch column {
	case colIdxSite:
		return match(o.Site)
	case colIdxTitle:
		return match(o.Title)
	case colIdxAuthor:
		return match(o.Author)
	case colIdxSeller:
		return match(o.Seller)
	case colIdxPrice:
		return match(fmtTRY(o.Price))
	case colIdxCargo:
		if o.Shipping == nil {
			return match("?")
		}
		return match(fmtTRY(*o.Shipping))
	case colIdxTotal:
		if r.Total == nil {
			return match("?")
		}
		return match(fmtTRY(*r.Total))
	case colIdxRelevance:
		return match(strconv.Itoa(int(r.Relevance * 100)))
	default:
		return match(o.Site) || match(o.Title) || match(o.Author) || match(o.Seller) || match(r.Reason)
	}
}

// applySort returns a sorted copy; the input order (ranking) is preserved for ties.
func applySort(rows []offer.Result, column, direction int) []offer.Result {
	if direction == 2 || column == -1 || len(rows) < 2 {
		return rows
	}
	sorted := make([]offer.Result, len(rows))
	copy(sorted, rows)
	sort.SliceStable(sorted, func(i, j int) bool {
		cmp := compareResults(sorted[i], sorted[j], column)
		if direction == 1 {
			cmp = -cmp
		}
		return cmp < 0
	})
	return sorted
}

func compareResults(a, b offer.Result, column int) int {
	switch column {
	case colIdxSite:
		return strings.Compare(strings.ToLower(a.Offer.Site), strings.ToLower(b.Offer.Site))
	case colIdxTitle:
		return strings.Compare(strings.ToLower(a.Offer.Title), strings.ToLower(b.Offer.Title))
	case colIdxAuthor:
		return strings.Compare(strings.ToLower(a.Offer.Author), strings.ToLower(b.Offer.Author))
	case colIdxSeller:
		return strings.Compare(strings.ToLower(a.Offer.Seller), strings.ToLower(b.Offer.Seller))
	case colIdxPrice:
		return compareInt64(a.Offer.Price, b.Offer.Price)
	case colIdxCargo:
		x, y := int64(^uint64(0)>>1), int64(^uint64(0)>>1) // unknown cargo sorts last
		if a.Offer.Shipping != nil {
			x = *a.Offer.Shipping
		}
		if b.Offer.Shipping != nil {
			y = *b.Offer.Shipping
		}
		return compareInt64(x, y)
	case colIdxTotal:
		if a.Total == nil || b.Total == nil {
			switch {
			case a.Total != nil:
				return -1
			case b.Total != nil:
				return 1
			default:
				return 0
			}
		}
		return compareInt64(*a.Total, *b.Total)
	case colIdxRelevance:
		return compareFloat(a.Relevance, b.Relevance)
	}
	return 0
}

func compareInt64(a, b int64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func compareFloat(a, b float64) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}
