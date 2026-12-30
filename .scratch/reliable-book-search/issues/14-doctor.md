# Task 14: Diagnose source and transport readiness

Status: ready-for-agent

Requires: 12. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Create: `cmd/doctor.go`, `cmd/doctor_test.go`.
- Modify: `cmd/root.go`, `cmd/cmd_test.go`; share command setup with `cmd/search.go`.

## Interfaces

- Consumes: 04 catalog, 05–07 effective routing, 08 `Store.Last`/`Store.Record`, 12 search events.
- Produces: `trbooksearch doctor` via `runDoctor(cmd *cobra.Command, args []string) error`. `--sites` restricts probes; `--firecrawl` is explicit paid-provider consent.

## Steps

- [ ] **1. Write the failing test** — `TestDoctor`. With restricted, offline, missing-browser, bad proxy auth, malformed markup and healthy sources, assert Turkish output distinguishes support level from this run, includes method/latency or dated saved evidence, emits no secrets and makes zero denied or unapproved paid calls.
- [ ] **2. Demonstrate red** — run `go test ./cmd -run "TestDoctor|TestRoot" -count=1`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Register the Cobra command and replace obsolete root help lists with discovery through `doctor`. Check executable availability, endpoint settings, proxy protocol/connectivity/authentication and cloud readiness. Use only approved destinations. Reuse normal policy, limits and context, never user session cookies.
- [ ] **4.** For enabled sites run an approved validation query bypassing cache. Distinguish successful transport from a recognized result or empty response. Report source reason, last check, effective method and elapsed time. Store sanitized checks separately from offers. Show timestamped saved assessments for non-contactable sites and the official install link when Blood is missing.
- [ ] **5. Verify** — repeat `go test ./cmd -run "TestDoctor|TestRoot" -count=1`; expect PASS. Run `go run . doctor --help` and inspect the Turkish usage; test stdout/stderr separately, including no configuration and zero eligible sources.
- [ ] **6. Commit only this task** — `Add source-aware browser and routing diagnostics`.
