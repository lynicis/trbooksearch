# Task 03: Resolve buyer and proxy settings safely

Status: ready-for-agent

Requires: None; Q40 for destination context. Read the [plan and global constraints](../../../docs/superpowers/plans/2026-12-30-reliable-book-search.md) and [spec](../spec.md) first. Resolve any listed decision checkpoint before implementing it.

## Files

- Modify: `internal/config/config.go`, `cmd/setapikey.go` as needed for settings preservation.
- Test: `internal/config/config_test.go`, `cmd/cmd_test.go`.

## Interfaces

- Consumes: Existing `config.Load() (config.Config, error)`, `config.Save(cfg config.Config) error`, and the YAML example in the spec.
- Produces: `config.Config` with `Proxy`, `Sites`, `Loyalty`, `Delivery` and existing `Firecrawl`; `(Config) Route(site string) (Route, error)` with `Mode` and `URLEnv` (variable name, never the secret).

## Steps

- [ ] **1. Write the failing test** — `TestRouteSettings`. Round-trip an existing Firecrawl key plus new settings through `set-api-key` in an isolated home. Require disabled site > global proxy, required site > global disabled, site variable > global variable. Reject unknown route modes and malformed names. Assert serialized YAML and errors do not contain resolved proxy credentials.
- [ ] **2. Demonstrate red** — run `go test ./internal/config ./cmd -run "TestRouteSettings|TestSetAPIKey|TestLoad|TestSave"`. Expect the missing contract or the specific behavior above to fail, not a network or environment failure.
- [ ] **3.** Extend the existing YAML structure, retaining private directory and file permissions. Absent settings imply direct access, no memberships, no destination and no cloud. Accept `proxy.enabled`, `proxy.url_env`, per-site `proxy: disabled|required|optional` and `url_env`. Inherit global mode when no override exists.
- [ ] **4.** Add `loyalty.amazon_prime`, `hepsiburada_premium`, `trendyol_elite` and optional `delivery.city`/`district`. No exact address. Never serialize a resolved URL. Return a site-local configuration error for a missing required proxy reference, not a global search failure.
- [ ] **5. Verify** — repeat `go test ./internal/config ./cmd -run "TestRouteSettings|TestSetAPIKey|TestLoad|TestSave"`; expect PASS. Verify an existing key-only config still loads and a bad site override does not disable unrelated sites.
- [ ] **6. Commit only this task** — `Preserve site routing and buyer preferences in local configuration`.
