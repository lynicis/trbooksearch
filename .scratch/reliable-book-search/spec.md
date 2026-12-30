# Reliable book search across Turkish stores

**Status:** Proposed design for approval. No application changes implied. See the [domain vocabulary](../../GLOSSARY.md) and [21-source feasibility study](../../docs/plans/2026-12-30-source-feasibility.md). Where this design differs from the earlier global Firecrawl design, this proposal replaces it upon approval.

## Purpose and constraints

Readers use the existing Turkish terminal application to compare offers for the right book across retailers, marketplaces and second-hand sellers. Search on demand, not by continually collecting catalogs. Prefer fewer trustworthy results over a misleading low price. The application must still work without a paid provider or a browser wherever an eligible HTTP source exists.

No checkout, background indexing, price history, alerts, cart optimization, web front end or automatic software installation. Do not claim that registration, an HTTP 200, a successful fixture or an indexed snippet proves working access. Do not work around access restrictions. The live study found no marketplace or second-hand source cleared for deployment; coverage of all three categories remains a goal, not an established capability.

## Approaches considered

- **Browser for every page:** handles some dynamic views, but requires a browser for even static results and consumes scarce rendering slots. The BKM and Kitapseç samples both contained useful data before rendering.
- **HTTP only:** low overhead and easy to test, but ambiguous HTML can include hidden no-result templates. It would miss dynamic content and could misclassify empty responses.
- **Selected: a per-platform hybrid.** Prefer an authorized API or feed, then structured data or semantic HTML over HTTPS. Render with Blood Browser when necessary. A configured proxy precedes optional Firecrawl for eligible network failures. More outcomes must be modeled, but the choice is local to each source and does not force all searches through a provider.

Use the authenticated Blood HTTP service instead of launching a CLI per URL or relying on Chromium protocol compatibility. Retire Chromium, Rod and the stealth dependency after verifying the intended routes on Blood; do not retain a hidden Chromium fallback. Local SQLite supports independent expiration, provenance and diagnostic history without a database daemon.

## Reader experience

Preserve `search`, title and `--isbn` input, author and publisher filters, site inclusion/exclusion, relevance filtering, `--limit`, `--flat`, keyboard navigation and product links. Validate ISBN input before network access. Search results appear as platforms respond; incomplete searches remain visibly in progress. Show the source, seller, edition identifiers where available, condition, item price, shipping, mandatory fees, payable total and match quality. Keep original condition text, listing URL, last verification time, cache status, verified fields and applicable benefit conditions available in the details. Do not move the selected offer when new results arrive.

Physical single books are the default. Allow explicit filters for sets, e-books and audiobooks; mark signed and collectible copies separately. Exclude unrelated products and known unavailable offers. Group new and used copies by the copy's actual condition, not the platform. Unspecified condition stays separate. Flat view removes headings, not comparability rules. Apply filters to the cheapest panel as well as the main list.

Illustrative detail, not a live quote:

```text
Dune — Frank Herbert · İthaki · 9786053754794
Platform A · Seller B · New · Exact edition
Item: 500 TRY   Shipping: unknown   Payable total: unknown
Not ranked: shipping not confirmed
```

## Source support and failure reporting

Every assessed source has an evidence-backed support level, distinct from a single run's outcome. Preserve the existing 12 sources in the assessment and include all nine candidates in the study. Do not add dummy adapters for unverified sites. Keep evidence, reason and last check visible in `doctor`.

| Level | Meaning | Proposed default |
|---|---|---|
| Supported | Authorized and verified retrieval, identity and offer data | Search automatically |
| Partial | Retrieval verified; specific fields or coverage are incomplete | Search automatically, label missing data |
| Experimental | Permitted route, not sufficiently validated | Explicit selection only |
| Restricted | Permission or an authorized source is required | Do not request |
| Unavailable | No working technical route verified | Report the blocker; no regular search |
| Inactive | No current storefront found | Exclude from searches |

Participation always requires a permitted route and a working adapter. Allow selection only to narrow scope, never to override a restriction. A missing local dependency is not evidence that a platform is inactive. A change in access policy takes precedence over cached data. Reassess support on fresh evidence rather than automatically demoting a source on a timeout.

Report offers found, confirmed empty, no matching offers after filtering, timeout, access denied, rate limited, suspected layout change, unverifiable data and missing configuration separately. A blank page, unrecognized structure, challenge, missing selector or timeout is never a confirmed empty result. Keep valid offers from other sources. If no source can be checked, report incomplete coverage rather than “no books found.”

## Retrieval, routing and isolation

The registry associates each source with its capabilities and policy. Each independent adapter knows its permitted search and detail routes, pagination, encoding, extraction and explicit empty-state signals. It returns observed fields and evidence, not final totals or duplicate membership variants. Shared code owns transport, deadlines, validation, matching, pricing, caching and presentation. Adding an adapter should require registration and source-specific evidence/tests, not special cases in ranking or the TUI.

Read JSON-LD, Schema.org microdata, public embedded data, semantic markup and site selectors according to the adapter's evidence. Compare contradictory values; do not blindly prefer the first. Only enrich relevant candidates with missing or conflicting fields. Follow verified pagination while time and the per-site limit allow; mark incomplete coverage instead of claiming the cheapest offer on the entire site. Avoid checkout/action links. Never assume a raw template is visible.

### Routing policy

1. Check site authorization and configuration before retrieval. Prefer direct permitted API/HTTP where available. Use Blood only for routes requiring JavaScript or to resolve ambiguous markup. A proxy is a network route for either method, not a parser.
2. Support global settings and site overrides: `disabled` means no proxy, `required` means proxy only, otherwise inherit the global setting. In optional mode try the configured proxy for a transient direct network failure before Firecrawl. Required mode must never leak a request directly, through ambient proxy exceptions or to Firecrawl. Do not switch routes for a definitive empty result, certificate failure, access denial, challenge, explicit rate limit or policy restriction.
3. Support HTTP, HTTPS and SOCKS5 proxies, including authentication. Keep proxy URLs with credentials in named environment variables. Redact credentials from commands, errors, logs, SQLite and diagnostics. Validate TLS and destination policy, including redirects. Local browser control traffic and provider secrets never go through a store proxy. Honor tighter platform request limits across all routes.
4. `--firecrawl` permits cloud retrieval only for individually eligible sources with a configured key. It no longer switches all sites to Firecrawl. Use it last if a permitted route is unavailable, including when a browser is missing and cloud use is authorized. Do not send credentials, cookies or private session data. Missing configuration must not abort unrelated sources. A provider's internal proxy tier does not implement this routing policy.

Example configuration (proposed field names):

```yaml
proxy:
  enabled: true
  url_env: TRBOOKSEARCH_PROXY_URL
sites:
  bkmkitap.com:
    proxy: disabled
  kitapyurdu.com:
    proxy: required
    url_env: KITAPYURDU_PROXY_URL
```

### Blood Browser

Start one managed service lazily for ordinary renders, bound to loopback with an ephemeral token and isolated jobs. Limit concurrent pages to three across all renderers. Close only processes the application owns on completion, cancellation or failure. If the executable is missing, warn once, explicitly ask the user to [download and install Blood Browser](https://bloodbrowser.context.dev/docs/install), and keep eligible sources running. Do not download files, run installers or block noninteractive searches on a prompt.

Blood 0.1.8 rejects per-job proxies on the authenticated service by default. **Do not enable private network access on the ordinary service.** Proxy-required rendering must run separately with external isolation and outbound traffic restricted to the configured proxy. The trusted proxy must enforce destination restrictions, including private addresses, redirects and subresources. Keep authentication and network isolation in place; worker processes alone are not a sandbox. If isolation cannot be established, mark that route unavailable. The feasibility test verified only a local CLI connection attempt, not a complete proxy-backed render. Require a working isolated end-to-end test before advertising that capability.

### Scheduling

Target first results within 1–3 seconds and most results within 10 seconds. These are goals, not measured guarantees. Start the 20-second per-site deadline at dispatch, including queueing, detail requests, retries and provider fallbacks. Cap concurrent HTTP requests at eight, rendered pages at three, and top-level requests per site at two across methods. Limit browser subresources to what the page needs. Where a source imposes stricter network limits, enforce them at the renderer or egress boundary, or disable that route.

Permit at most two retries per failed operation for transient errors, counting route changes after failures toward that budget. A targeted render after a successful but ambiguous HTTP response is a separate verification step, not a retry. Both share the same site deadline. Cancel pending work on exit; do not block result display until all sites finish.

## Matching and offer identity

Normalize Turkish text for comparison while preserving display strings. Compare validated ISBN-10 and ISBN-13 equivalents. A numeric SKU alone is not ISBN evidence. For ISBN input compare identifiers, not title-token similarity. An exact edition match requires a verified matching ISBN. For title searches distinguish editions by verified identifiers; group compatible work-level candidates without merging different publishers, translations, formats, sequels or sets.

- Title, author and publisher agreement without verified ISBN: probable edition. Title and author alone: work match. Title similarity alone: unverified, shown separately. Explicit contradictions exclude a match. User filters must not promote an uncertain identification to exact.
- Preserve separate sellers and separate used copies. Deduplicate by platform, seller and stable listing/variant identity or a verified canonical URL that retains identifying parameters. Do not collapse unrelated offers by title or ISBN alone. Merge repeated observations of the same offer, not separate copies.
- Normalize condition to new, like new, very good, good, acceptable, worn or unspecified. Show unknown availability separately. Never treat supplier stock or a dispatch estimate as immediately available stock. Exclude sold, withdrawn and out-of-stock offers from active results.

## Price comparison

Compute amounts in TRY at kuruş precision. Use the actual selling price, not a crossed-out list price. The payable total includes shipping and all mandatory buyer fees, less only verified applicable reductions not already included. Record conditions separately: automatic discounts, minimum orders, coupons, cards and user-configured memberships such as Prime, Premium or Elite. One offer produces one row. No assumed loyalty, fixed fallback shipping or fabricated zero fees. Distinguish free, unknown, calculated at checkout and unspecified buyer-paid shipping.

Rank confirmed purchasable offers with complete totals within the same verified edition and comparable format/condition group. Never let an uncertain edition, unknown availability or incomplete total win “cheapest.” Keep such offers visible with reasons. When no total qualifies, say so rather than substituting the item price. The cheapest panel is computed from the same filtered, deduplicated offers as the list.

## Local data and diagnostics

Cache verified metadata and ISBN associations for 30 days, new offers for 15 minutes, second-hand offers for 5 minutes, and confirmed empty responses for 2 minutes. Use the shorter offer lifetime when condition is unclear. Keys must distinguish sources, search mode, normalized query, filters or coverage affecting retrieval and relevant offer context. Never reuse a smaller partial search as a complete one. Recompute pricing for the current buyer's benefits. Preserve the original check time on cache hits. A manual refresh bypasses the cache. Do not cache errors as negative answers or rank expired prices. Store only necessary public evidence and sanitized diagnostic data in local SQLite.

`trbooksearch doctor` reports source support, last check, effective method, latency and outcome, local browser installation, provider readiness and proxy protocol, connectivity and authentication. Run live checks for enabled sources and configured proxies against authorized test destinations, respecting routing policies and site limits. Show saved evidence, clearly dated, for sources that cannot be contacted. Separate successful connectivity from extracting plausible book offers. Never display credentials or initiate paid provider calls without explicit opt-in.

## Acceptance and remaining engineering choices

- Default tests are offline, using sanitized fixtures for each implemented source. Cover title, ISBN and explicit empty results, layout changes, mislabeled stock, unknown charges, benefits, cross-seller identity, duplicates and unrelated items. Include the hidden BKM empty template and the Kitapseç availability conflict as regression scenarios where permitted.
- Verify streaming, cancellation, deadlines, cache expiry and forced refresh, missing Blood and cloud settings, proxy precedence, credential redaction and failure without direct leakage. Verify the CLI and terminal with grouped and flat views. Explicit live tests are separate, policy-aware and report per-source timing and data quality. Promote support only on sufficient evidence.
- Exercise both isolated proxy-backed rendering and cloud fallback end to end against controlled, permitted destinations before marking those routes usable. A failed tunnel attempt does not pass. No live vendor claim follows from a controlled test. Test routing failures separately from missing installation, invalid credentials and policy denials.
- Engineering choices left to the builder: package boundaries, SQLite driver and migrations, exact field names, isolated runtime implementation, fixture layout and terminal layout. Preserve the safety and user-visible contracts above. Validate live eligibility before claiming coverage; do not trade the access rules for a required number of working sites.
