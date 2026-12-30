# trbooksearch

Search Turkish book listings from the terminal. The interface is in Turkish. A listing is not a delivered price: the app shows a payable total only when it can account for shipping and mandatory fees.

## Install and search

Build this branch with Go 1.27 or later:

```sh
go build -o trbooksearch .
./trbooksearch doctor
./trbooksearch search "Dune"
./trbooksearch search --isbn 9786053754794
./trbooksearch search --author "Frank Herbert" --publisher "İthaki" --limit 5 "Dune"
```

[Published releases](https://github.com/lynicis/trbooksearch/releases) may predate this search model. The release targets are Linux, macOS and Windows, on amd64 and arm64.

HTTP searches need neither a browser nor a paid account. An ambiguous page may require [Blood Browser](https://bloodbrowser.context.dev/docs/install). Install `blood-browser` on `PATH` to enable local rendering on Linux or macOS. The local Blood 0.1.8 service is not supported on native Windows; HTTP search still works there. If Blood Browser is missing on a supported platform, the app asks you to download it and continues where possible. It does not download software, use your browser profile or start a different browser.

## Check coverage first

`doctor` lists the support assessment, its date and the latest check separately. It can contact enabled sources. Use `doctor --sites bkmkitap.com` to narrow the probe. A successful connection alone does not verify a book offer.

- **BKM Kitap:** partial coverage for reader-initiated public search. The search page can establish an ISBN and selling price, not necessarily shipping, fees or every page of results. This is not a commercial data feed.
- **Other bookstores, marketplaces and second-hand sites:** assessed, not enabled for live search. The [21-source study](docs/plans/2026-12-30-source-feasibility.md) records the evidence and blockers. Offline parser tests are not live access. No marketplace or second-hand comparison is currently verified.

`--sites` selects comma-separated domains, `--exclude` takes precedence. Neither overrides a restriction. Supported and partial sources run by default; experimental sources require explicit selection. Restricted, unavailable and inactive sources are never queried. An inaccessible page is not an empty result.

## Compare offers

```sh
./trbooksearch search --sites bkmkitap.com --refresh "Dune"
./trbooksearch search --flat --min-relevance 0.5 "Dune"
./trbooksearch search --format set "Dune"
./trbooksearch search --collectible signed "Dune"
```

- `--isbn` validates ISBN-10 or ISBN-13 before searching. A store stock code is not proof of an edition. Title, author and publisher can support a probable match, but not an exact one.
- The default is a single physical book. Use `--format physical` for confirmed physical copies only, or `set`, `ebook` or `audio`. `--collectible` accepts `any` (default), `ordinary`, `signed`, `first-print` or `collectible`.
- `--limit` caps observations per site (default 10), not the cheapest ten offers across the store. A site has 20 seconds including queueing and retries. Results appear as sites finish.
- Each seller, variant and used copy stays distinct. Only comparable, verified offers can lead their group. Supplier orders are separate from immediate stock. Unknown charges are not zero. The top three reflect the current filters, and remain provisional while the search is running. `--flat` only hides group headings.

| Key | Action |
| --- | --- |
| Up / Down | Select an offer |
| `/` or `1`–`8` | Filter all text or a column |
| `s` / `S` | Change sort column / reverse direction |
| Enter | Open the selected listing, or confirm a filter |
| `d` / `k` | Toggle offer details / skipped-source reasons |
| Esc | Leave or clear filtering |
| `q` / Ctrl-C | Quit and cancel outstanding work |

## Optional settings

Use `trbooksearch/config.yaml` under your user configuration directory: `$XDG_CONFIG_HOME` (normally `~/.config`) on Linux, `~/Library/Application Support` on macOS, or `%AppData%` on Windows. No file is required for direct search.

```yaml
proxy:
  enabled: true
  url_env: TRBOOKSEARCH_PROXY_URL
sites:
  bkmkitap.com:
    proxy: optional
    url_env: BKM_PROXY_URL
loyalty:
  amazon_prime: false
  hepsiburada_premium: false
  trendyol_elite: false
delivery:
  city: İstanbul
  district: Kadıköy
```

Keep the actual HTTP, HTTPS or SOCKS5 proxy URL and credentials in the named environment variable, not in YAML. A site inherits global settings unless overridden. `disabled` uses no proxy. `optional` tries direct access first, then the configured proxy for transient failures. `required` uses only the proxy, never direct access or Firecrawl. A denial, challenge, invalid certificate or rate limit is not permission to try another route.

The configured proxy resolves the store hostname and is responsible for rejecting private or otherwise disallowed destinations. Use a proxy you trust to enforce that policy. `doctor` reports configuration separately from observed results; an optional proxy that was not used has not been tested.

Proxy-backed browser jobs require a separate authenticated service whose network policy permits outbound traffic only through the designated enforcing proxy. Without verified isolation this route is unavailable. Do not enable private-network access on the ordinary local renderer.

`trbooksearch set-api-key` saves a Firecrawl key interactively. `--firecrawl` permits a potentially billable last resort only on individually authorized sources, after eligible local and proxy attempts. It does not add sites. No current source is cleared for cloud access. Neither isolated proxy rendering nor paid rendering has been verified end to end against a controlled deployment.

Memberships do not imply free delivery. The app applies only verified, applicable benefits not already included in the price. Destination settings separate cached quotes; they do not provide a quote. Do not enter a street address.

### Qualifying an isolated Blood service

<details>
<summary>Operator setup for proxy-backed rendering (not needed for direct search)</summary>

Use a disposable, separately administered service with no user mounts, no direct DNS and default-deny egress. Permit only the selected proxy. It must block private addresses, non-approved destinations, redirects and subresources outside policy. Restrict the control plane to a private HTTPS gateway forwarding authenticated `GET /ready` and `POST /v1/html`. Do not log headers or request bodies. Destroy job state on completion or cancellation. Blood 0.1.8 requires its private-network option for per-job proxies; use that option **only inside this isolated environment**, never on the normal service.

Configure `TRBOOKSEARCH_BLOOD_ISOLATED_URL` (HTTPS origin), `TRBOOKSEARCH_BLOOD_ISOLATED_TOKEN` (the isolated service's independent `BLOOD_BROWSER_TOKEN`, at least 24 visible ASCII characters), and `TRBOOKSEARCH_BLOOD_ISOLATED_PROOF` (a new file path in a private directory). Use `TRBOOKSEARCH_BLOOD_ISOLATED_CA_FILE` for a private PEM trust bundle if needed.

For controlled qualification only, set `TRBOOKSEARCH_BLOOD_INTEGRATION=1`, `TRBOOKSEARCH_BLOOD_TEST_PROXY_URL` to the intended proxy, `TRBOOKSEARCH_BLOOD_TEST_FIXTURE_URL` to your HTTPS test page on port 443, and `TRBOOKSEARCH_BLOOD_TEST_OBSERVER_URL` and `TRBOOKSEARCH_BLOOD_TEST_OBSERVER_TOKEN` for an independent HTTPS observer. The fixture must use JavaScript to create `<p id="blood-proof">rendered-<nonce></p>` from the supplied `nonce` query parameter and try a prohibited subresource. Instrument an unproxied canary attempt from the same egress boundary.

After cleanup, the observer's `GET /v1/observation?nonce=<nonce>` must report JSON `version: 1`, the matching `nonce`, positive `proxied_https_requests`, `direct_attempts_blocked`, `prohibited_attempts_blocked`, and explicit zeros for `direct_https_requests`, `prohibited_https_requests` and `active_jobs`. Use actual proxy, origin and network observations, not the renderer's own report.

```sh
go test -tags=integration ./internal/scraper -run '^TestBloodEndToEnd$' -count=1 -v
```

Only a passing qualification creates the seven-day receipt bound to the service, TLS key, token and exact proxy. Invalidate it whenever isolation policy or deployment changes. It is not continuous attestation.

</details>

## Local data and tests

SQLite lives under `trbooksearch` in the OS user cache directory. Verified edition metadata lasts 30 days, new offers 15 minutes, used or uncertain copies 5 minutes, and confirmed empty results 2 minutes. `--refresh` requests a live check. If a refresh fails, expired observations may appear with their original timestamp, never as winning prices. A source restriction also blocks cached listings.

Default tests are offline. Live verification requires the integration build tag, explicit domain selection and permission to make the requests. It does not use saved proxy or paid-provider settings.

```sh
go test -race ./...
TRBOOKSEARCH_LIVE_SITES=bkmkitap.com go test -tags=integration ./internal/engine -run '^TestLiveSources$' -count=1 -v
```

## License

[MIT](LICENSE)
