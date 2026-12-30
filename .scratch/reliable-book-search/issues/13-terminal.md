# Task 13: Keep comparison, filtering and selection consistent

Status: ready-for-agent

Requires: 12; Q41–Q44. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Modify: `internal/tui/model.go`, `internal/tui/update.go`, `internal/tui/view.go`.
- Test: `internal/tui/tui_test.go`.

## Interfaces

- Consumes: 12 `engine.Event`; 02 `offer.Result` and `offer.Cheapest(rows []Result, group string, n int) []Result`.
- Produces: `(*Model).refreshViewport()` derives the visible rows and leaders from one filtered snapshot; `Model.View() tea.View` shows progress, coverage and evidence.

## Steps

- [ ] **1. Write the failing test** — `TestStreamingSelection`. Select seller B, inject cheaper A, then hit Enter: the destination must still be B. Filtering A out must remove it from the panel too. Unknown total, stale, unverified, delayed and sold offers cannot win the immediate-stock group. Show no winner rather than a misleading zero.
- [ ] **2. Demonstrate red** — run `go test -race ./internal/tui -count=1`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Render progress alongside arriving rows. Keep selection by stable offer ID during sort, filter, resize and reordering; on disappearance select the nearest visible row. Keep existing keyboard navigation, sorting and column filters usable while searching. Validate product links and strip untrusted terminal control sequences.
- [ ] **4.** Group by verified edition, comparable format, availability, condition and collectible traits; `--flat` suppresses headings only. Show up to three eligible leaders for the selected group, provisional while running. Retain a partial-coverage message when a site or page is missing. Derive viewport height from actual visible panel lines.
- [ ] **5.** Expose Turkish details for seller/platform, original condition, ISBN and edition evidence, checked time, cache state, item, shipping, mandatory fees, payable total, discount conditions and exclusion reason. Test missing shipping, stale timestamp, no results vs no coverage, 80×24 and narrow terminals.
- [ ] **6. Verify** — repeat `go test -race ./internal/tui -count=1`; expect PASS. Drive real PTY searches in grouped and flat modes, including `/`, `1`–`8`, `s`, `S`, Enter, Escape, resize, `q` and Ctrl-C; confirm selection and terminal restoration without contacting denied sources.
- [ ] **7. Commit only this task** — `Keep terminal rankings aligned with selected filtered offers`.
