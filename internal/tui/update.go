package tui

import (
	"sort"
	"strings"
	"time"

	"github.com/lynicis/trbooksearch/internal/engine"
	"github.com/lynicis/trbooksearch/internal/offer"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
)

// Messages

type eventMsg engine.Event

type streamEndMsg struct{}

type tickMsg time.Time

// Init starts the spinner, the event listener and the elapsed timer.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, listenEvents(m.events), tickCmd())
}

// listenEvents returns one event, or the end of the stream.
func listenEvents(ch <-chan engine.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return streamEndMsg{}
		}
		return eventMsg(ev)
	}
}

func tickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

// Update handles all incoming messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.updateKey(msg)

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.filterInput.SetWidth(max(m.width-30, 10))
		vpHeight := m.viewportHeight()
		vpWidth := max(m.width-2, 1) // leave room for the scrollbar
		if !m.viewportReady {
			m.viewport = viewport.New(viewport.WithWidth(vpWidth), viewport.WithHeight(vpHeight))
			m.viewportReady = true
		} else {
			m.viewport.SetWidth(vpWidth)
			m.viewport.SetHeight(vpHeight)
		}
		m.syncViewport()
		return m, nil

	case eventMsg:
		m.applyEvent(engine.Event(msg))
		if m.searching {
			return m, listenEvents(m.events)
		}
		return m, nil

	case streamEndMsg:
		m.searching = false
		m.elapsed = time.Since(m.start)
		m.syncViewport()
		return m, nil

	case tickMsg:
		if m.searching {
			m.elapsed = time.Since(m.start)
			return m, tickCmd()
		}
		return m, nil
	}

	if m.searching {
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	}
	return m, nil
}

// viewportHeight is the space left after the rendered panels and the footer.
func (m Model) viewportHeight() int {
	var panels strings.Builder
	m.renderPanels(&panels)
	h := m.height - countLines(panels.String()) - 1
	if h < 1 {
		return 1
	}
	return h
}

func (m Model) updateKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.filterActive {
		switch msg.String() {
		case "ctrl+c":
			m.Quitting = true
			return m, tea.Quit
		case "esc":
			m.filterActive = false
			m.filterInput.Reset()
			m.filterInput.Blur()
			m.filterColumn = -1
			m.refreshViewport()
			return m, nil
		case "enter":
			m.filterActive = false
			m.filterInput.Blur()
			m.refreshViewport()
			return m, nil
		default:
			var cmd tea.Cmd
			m.filterInput, cmd = m.filterInput.Update(msg)
			m.refreshViewport()
			return m, cmd
		}
	}

	switch msg.String() {
	case "q", "ctrl+c":
		m.Quitting = true
		return m, tea.Quit
	case "up":
		m.moveCursor(-1)
		return m, nil
	case "down":
		m.moveCursor(1)
		return m, nil
	case "enter":
		m.Enter()
		return m, nil
	case "d":
		m.showDetails = !m.showDetails
		m.syncViewport()
		return m, nil
	case "k":
		m.showSkipped = !m.showSkipped
		m.syncViewport()
		return m, nil
	case "esc":
		if m.filterInput.Value() != "" {
			m.filterInput.Reset()
			m.filterColumn = -1
			m.refreshViewport()
		}
		return m, nil
	case "/":
		m.filterActive = true
		m.filterColumn = -1
		m.filterInput.Placeholder = "filtre..."
		m.filterInput.SetValue("")
		m.syncViewport()
		return m, m.filterInput.Focus()
	case "1", "2", "3", "4", "5", "6", "7", "8":
		col := int(msg.String()[0] - '1')
		m.filterActive = true
		m.filterColumn = col
		m.filterInput.Placeholder = columnNames[col] + " filtre..."
		m.filterInput.SetValue("")
		m.syncViewport()
		return m, m.filterInput.Focus()
	case "s":
		sortCols := []int{-1, colIdxSite, colIdxTitle, colIdxAuthor, colIdxSeller, colIdxTotal, colIdxRelevance}
		current := -1
		for i, c := range sortCols {
			if c == m.sortColumn {
				current = i
				break
			}
		}
		m.sortColumn = sortCols[(current+1)%len(sortCols)]
		if m.sortColumn == -1 {
			m.sortDirection = 2
		} else {
			m.sortDirection = 0
		}
		m.refreshViewport()
		return m, nil
	case "S":
		if m.sortColumn != -1 {
			m.sortDirection = (m.sortDirection + 1) % 3
			if m.sortDirection == 2 {
				m.sortColumn = -1
			}
			m.refreshViewport()
		}
		return m, nil
	case "r":
		m.sortColumn = -1
		m.sortDirection = 2
		m.refreshViewport()
		return m, nil
	case "pgdown":
		m.viewport.PageDown()
		return m, nil
	case "pgup":
		m.viewport.PageUp()
		return m, nil
	}
	return m, nil
}

func (m *Model) moveCursor(delta int) {
	if len(m.visible) == 0 {
		return
	}
	m.cursor += delta
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= len(m.visible) {
		m.cursor = len(m.visible) - 1
	}
	m.selectionID = m.visible[m.cursor].ID
	m.syncViewport()
}

// refreshViewport derives the visible rows and leaders from one filtered snapshot.
// Selection follows the stable offer ID; a disappeared row selects the nearest visible row.
func (m *Model) refreshViewport() {
	rows := m.allRows()
	m.rowCount = len(rows)
	m.visible = applySort(applyFilter(rows, m.filterInput.Value(), m.filterColumn), m.sortColumn, m.sortDirection)
	if !m.flat && len(m.visible) > 1 {
		groupRows(m.visible)
	}
	if n := len(m.visible); n > 0 {
		at := m.cursor
		if at >= n {
			at = n - 1
		}
		if id := m.selectionID; id != "" {
			for i := range m.visible {
				if m.visible[i].ID == id {
					at = i
					break
				}
			}
		}
		m.cursor, m.selectionID = at, m.visible[at].ID
	} else {
		m.cursor, m.selectionID = 0, ""
	}
	m.syncViewport()
}

// groupRows keeps each group together in first-seen order without reordering rows within it.
func groupRows(rows []offer.Result) {
	order := make(map[string]int)
	for _, r := range rows {
		if _, seen := order[r.Group]; !seen {
			order[r.Group] = len(order)
		}
	}
	if len(order) > 1 {
		sort.SliceStable(rows, func(i, j int) bool { return order[rows[i].Group] < order[rows[j].Group] })
	}
}

// syncViewport sizes the viewport around the panels actually shown, then redraws rows and leaders.
func (m *Model) syncViewport() {
	m.leaders = offer.Cheapest(m.visible, m.selectedGroup(), 3)
	if !m.viewportReady {
		return
	}
	m.viewport.SetHeight(m.viewportHeight())
	lines, selectedLine := m.renderRows()
	m.viewport.SetContentLines(lines)
	if selectedLine >= 0 {
		m.viewport.EnsureVisible(selectedLine, 0, 0)
	}
}
