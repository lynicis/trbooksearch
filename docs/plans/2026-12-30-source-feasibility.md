# Turkish book search: source feasibility

**Snapshot: 2026-12-30.** This is an access and data-quality study, not a list of supported integrations. The [current registry](../../internal/scraper/sites/registry.go) contains 12 sources; nine more were evaluated. The vocabulary follows the [glossary](../../GLOSSARY.md).

**Decision for planning:** BKM Kitap is the strongest technical candidate for an HTTP-first adapter. Kitapseç also exposed structured results, but its terms require permission. Neither sample establishes the cheapest delivered offer. No automated marketplace or second-hand search was cleared for deployment by this study. Obtain an authorized feed or permission where needed; do not turn a blocked source into a zero-result search.

## What was measured

The reference edition was Frank Herbert's *Dune*, İthaki, ISBN `9786053754794`. The title intentionally also finds sequels, sets and unrelated items. Direct measurements were unauthenticated HTTPS GETs with certificate validation, a descriptive user agent, no automatic redirects and a 20-second deadline. Browser measurements used local Blood Browser 0.1.8, authenticated loopback HTTP, three workers, no persistent session, and image, font and media blocking. Times are one observation per request, rounded to milliseconds, not percentiles or whole-CLI times. Browser times exclude service startup. Failed local sandbox setup attempts before DNS was available are not vendor timings.

Direct access checks, separate public-page observations and indexed excerpts are distinguished below. Indexed evidence can identify fields, **not** current prices, access permission or availability. No login, purchase, commercial proxy or Firecrawl rendering fallback was tested. Firecrawl Search was used for source discovery. A single unauthenticated Kitapseç quick-order link returned a redirect to a membership flow; it was not followed. Use canonical product URLs, never action links.

### Live search and detail measurements

| Source | Title HTTP | Title Blood | ISBN HTTP | Detail HTTP | Negative control HTTP | Negative control Blood |
|---|---:|---:|---:|---:|---:|---:|
| BKM Kitap | 868 ms | 2,590 ms | 464 ms | 1,399 ms | 727 ms | 2,565 ms |
| Kitapseç | 485 ms | 1,728 ms | 453 ms | 464 ms | 942 ms | Not needed |

Each measured request above returned HTTP 200. Blood's status is the local service response; the rendered content was checked independently. The negative control was `trbsnoresultxcy741092`. These two stores were the only ones with comparable direct and rendered searches. No latency is inferred for untested routes.

### BKM Kitap

- [Title](https://www.bkmkitap.com/arama?q=Dune) and [ISBN](https://www.bkmkitap.com/arama?q=9786053754794) use the same `q` parameter. The raw JSON-LD graph contained an `ItemList` with 32 entries on page one; 31 had ISBN, 31 author and 31 publisher. One matched the reference ISBN. The ISBN query yielded one matching item. The rendered page reported 35 results and a JavaScript page-two control. The second page was not fetched. Do not assume the first page is exhaustive.
- The [detail](https://www.bkmkitap.com/dune-149980) confirmed ISBN, author, publisher, format, `InStock` and the 516 TRY selling price. The 860 TRY strikethrough price was not the selling price. No offer-specific shipping charge or separate merchant was confirmed. The [existing adapter](../../internal/scraper/sites/bkmkitap.go) waits for `.waw-product`, absent from both raw and rendered samples, and assumes shipping amounts. Prefer structured offers; leave shipping unknown.
- The [negative control](https://www.bkmkitap.com/arama?q=trbsnoresultxcy741092) and successful searches **both** contained the raw empty-state template. Only the negative control displayed it after rendering. Absence of an item list alone is insufficient to cache an empty result. Use a targeted render when the HTTP response is ambiguous. [Robots](https://www.bkmkitap.com/robots.txt) did not exclude this search path; separate permission for ongoing commercial reuse was not established.

### Kitapseç

- [Title](https://www.kitapsec.com/Arama/index.php?a=Dune) returned 30 offer elements, including one with the reference number as `sku`. [ISBN](https://www.kitapsec.com/Arama/index.php?a=9786053754794) returned a single result. The [negative control](https://www.kitapsec.com/Arama/index.php?a=trbsnoresultxcy741092) had an explicit no-results message absent from the positive sample. Decode the HTTP response as Windows-1254; the browser returned UTF-8 markup. Sorting links with `arama` are not proof of pagination. No next page verified.
- The [detail](https://www.kitapsec.com/Products/Dune-Frank-Herbert-Ithaki-Yayinlari-410700.html) explicitly confirmed ISBN/barcode, author, publisher and 559 TRY instead of the 860 TRY list price. Search microdata said `InStock`; the detail said supplier sourcing, dispatch in 3–5 days. Do not promise immediate stock. Free shipping above 990 TRY did not establish the charge for this book. No distinct seller was confirmed.
- [Terms](https://www.kitapsec.com/Konu/Uyelik-Kullanim-Sozlesmesi.html) require prior written permission for automated collection despite the [robots policy](https://www.kitapsec.com/robots.txt). The measurements establish technical feasibility only. Keep automated access disabled pending authorization.

## Access and evidence ledger

The timings in the following tables are **for `/robots.txt` only**, not product searches. The linked site name identifies that request. A 403 here means the policy could not be read from this connection; it does not prove a site-wide prohibition or outage. For the 12 registered sources, routes are from the [adapters](../../internal/scraper/sites), not proof they work. Candidate routes are from the linked public evidence. Unless stated, ISBN, author, publisher, seller, stock, shipping, fees, pagination and renderer compatibility remain unverified. Unmeasured sources should not be enabled based on snippets alone.

### Existing sources

| Source | Policy probe | Search route | Evidence and recommendation |
|---|---|---|---|
| [BKM Kitap](https://www.bkmkitap.com/robots.txt) | 200 · 305 ms | `/arama?q=Dune` | See paired measurements above. Prefer HTTP JSON-LD, then render ambiguous pages. |
| [Amazon TR](https://www.amazon.com.tr/robots.txt) | 200 · 377 ms | `/s?k=Dune&i=stripbooks` | Named assistant crawlers excluded. No search probe. Investigate [Creators API](https://affiliate-program.amazon.com/creatorsapi/docs/en-us/introduction); Turkish coverage and authorization for this use not established. |
| [Trendyol](https://www.trendyol.com/robots.txt) | 200 · 378 ms | `/sr?q=Dune&wc=91` | Query rules exclude this route. Indexed [sequel](https://trendyol.com/ithaki-yayinlari/dune-mesihi-p-1132756284) and [set](https://trendyol.com/ithaki-yayinlari/dune-seti-6-kitap-takim-p-71255431) show author, publisher, set status, price and a shipping badge. [Merchant API](https://developers.trendyol.com/reference/filterapprovedproducts) is seller-scoped, not verified public catalog search. Seek a feed. |
| [Hepsiburada](https://www.hepsiburada.com/robots.txt) | 403 · 450 ms | `/ara?q=Dune` | Security page. Indexed [book](https://hepsiburada.com/ithaki-yayinlari-dune-frank-herbert-ithaki-pm-HBC00006346KC) names the merchant separately from İthaki. The [merchant catalog API](https://developers.hepsiburada.com/hepsiburada/reference/getallproductsbymerchantid) is not a general offer search. Seek authorized access. |
| [Kitapyurdu](https://www.kitapyurdu.com/robots.txt) | 403 · 449 ms | `/index.php?route=product/search&filter_name=Dune` | Security check. Indexed [single book](https://kitapyurdu.com/kitap/dune/375312.html) and [boxed set](https://kitapyurdu.com/kitap/dune-ciltli-kutu-set/568193.html) share author and title. Keep them separate. Obtain a permitted route. |
| [İdefix](https://www.idefix.com/robots.txt) | 200 · 611 ms | `/arama?q=Dune&kategori=3307` | A direct GET returned 200 in 390 ms but no visible results, links or query text. The policy also contains `*?q`; treat as restricted pending clarification. No browser retry. The indexed [catalog](https://idefix.com/dunya-roman-c-330723485) describes publisher, language and format filters. |
| [D&R](https://www.dr.com.tr/robots.txt) | 200 · 563 ms | `/search?q=Dune&redirect=search&ProductType=Kitap` | `/search?` excluded. Indexed [paperback](https://dr.com.tr/kitap/dune/edebiyat/roman/bilim-kurgu/urunno=0000000662978) and [film cover](https://dr.com.tr/kitap/dune-film-kapagi-/edebiyat/roman/bilim-kurgu/urunno=0002106285001) have different barcodes and distinct cart prices. Request catalog access. |
| [Pandora](https://www.pandora.com.tr/robots.txt) | 200 · 641 ms | `/Arama/Keyword?sozcuk=Dune` | Both search path variants excluded. The [storefront](https://pandora.com.tr/) advertises threshold shipping, not a per-offer quote. Ask about catalog access. |
| [NadirKitap](https://www.nadirkitap.com/robots.txt) | 403 · 387 ms | `/kitapara_sonuc.php?kelime=Dune&kategori=kitap` | Challenge page. Indexed [sequel](https://nadirkitap.com/dune-tanri-imparatoru-kitap49314167.html) has listing ID, ISBN, author, publisher, price and **new** condition. Do not label every offer as used. Request a feed. |
| [Letgo](https://www.letgo.com/robots.txt) | 200 · 814 ms | `/arama?q=Dune&category=Kitap%2C+Dergi+%26+Film` | `/arama?*` excluded for this query. Indexed [boxed set](https://letgo.com/item/dune-ciltli-set-takm-frank-herbert-iid-1666201847) exposes listing ID, location and condition. Location is not seller identity. Keep link-only pending permission. |
| [Dolap](https://dolap.com/robots.txt) | 403 · 314 ms | `/ara?q=Dune` | Access denied. Indexed [Dune](https://dolap.com/dune) mixes fashion and books, with price, condition and shipping badges. Require book evidence and authorized access. |
| [Gardrops](https://www.gardrops.com/robots.txt) | 403 · 306 ms | `/search?q=Dune` | Challenge page. No verified book listing. [Buyer protection](https://payment.gardrops.com/api/info/buyer-protection-fee) depends on order amount and package size. No exact total without an applicable quote. Seek a feed. |

### Candidates

| Source | Policy probe | Search route | Evidence and recommendation |
|---|---|---|---|
| [Kitapseç](https://www.kitapsec.com/robots.txt) | 200 · 347 ms | `/Arama/index.php?a=Dune` | See measurements and permission requirement above. |
| [n11](https://www.n11.com/robots.txt) | 403 · 235 ms | [Public search](https://www.n11.com/arama?q=Dune) | Separate public-page research returned results despite the local policy challenge. [Offer](https://www.n11.com/urun/dune-frank-herbert-ithaki-yayinlari-9711619?magaza=kentkitap) showed GTIN, seller, alternatives, stock and free shipping. [Terms §4.9.7](https://www.n11.com/genel/kullanim-sozlesmesi-61305) require prior permission. |
| [Pazarama](https://www.pazarama.com/robots.txt) | 403 · 316 ms | `/arama?q=Dune` from [storefront code](https://js.pzrmcdn.com/asset/_pzweb/js/pzcf-3d3b2409887cd51d.modern.js) | Separately retrieved policy excludes `/arama` and `/search`. [Detail](https://www.pazarama.com/dune-frank-herbert-ithaki-yayinlari-p-9786053754794) showed seller, product code, stock, item and cart prices. [Terms §3.24(h)](https://www.pazarama.com/kisisel-verilerin-korunmasi#uyelik-sozlesmesi) restrict automated access. Seek authorization. |
| [ÇiçekSepeti](https://www.ciceksepeti.com/robots.txt) | 200 · 237 ms | [Public search](https://www.ciceksepeti.com/arama?query=Dune&qt=Dune) | Local homepage challenged; separate public search returned broad results. [ISBN-bearing offer](https://www.ciceksepeti.com/dune-kc1235561) was out of stock. [Another seller](https://www.ciceksepeti.com/dune-kcm32748498) had price, stock and free shipping but no verified ISBN. Never transfer identity across offers. [Terms §4.10](https://www.ciceksepeti.com/s/ciceksepeti-uyelik-sozlesmesi) require permission. |
| [Kitap Ambarı](https://www.kitapambari.com/robots.txt) | Timeout · 20,002 ms | Unverified | [Merchant](https://www.kitapambari.com/hakkimizda): Ötüken Neşriyat. Indexed [related title](https://www.kitapambari.com/dune-harkonnen-hanedani-hanedanlik-uclemesi-ikinci-kitap) lists supplier stock and a stock code, not a confirmed ISBN. [Shipping](https://www.kitapambari.com/kargo-ve-teslimat) varies by parcel. Defer until access and terms are verified. |
| [İlknokta](https://www.ilknokta.com/robots.txt) | TLS error · 351 ms | Unverified | Hostname mismatch on both hostnames. Indexed [other book](https://ilknokta.com/stewart-ross/the-first-of-everything-a-history-of-human-invention-innovation-and-discovery.htm) shows ISBN, price and sold-out status. No live Dune offer established. Keep TLS verification on and defer. |
| [Kidega](https://kidega.com/robots.txt) | 200 · 182 ms on canonical host | None observed | [Homepage](https://kidega.com/) returned 200 in 195 ms but displayed “Coming soon” with no search form. Exclude while no storefront is available. This does not prove permanent closure. |
| [Kitantik](https://www.kitantik.com/robots.txt) | 200 · 524 ms | `/search/ps?st=Dune` inferred from [homepage](https://www.kitantik.com/) | `/search/` excluded. Indexed [sequel](https://kitantik.com/product/DUNE-COCUKLARI_1br9qfykviwvmce1z43) lists publisher, translator, price, merchant, stock and buyer-paid shipping. [Fee policy](https://kitantik.com/inf/ucretler-ve-komisyon-orani) distinguishes buyer and seller fees. Request a feed. |
| [Sahibinden](https://www.sahibinden.com/robots.txt) | 403 · 382 ms | [Keyword help](https://yardim.sahibinden.com/hc/tr/articles/360006480094-%C4%B0lan-Arama); exact route unverified | Security and sign-in gates. [Terms](https://www.sahibinden.com/agreements/ek-1-kullanim-kosullari-37) restrict collection. Eligible purchases may have a [buyer fee](https://yardim.sahibinden.com/hc/tr/articles/360020552680-S-Param-G%C3%BCvende-Hizmet-Bedeli-Nedir) even with [free buyer shipping](https://yardim.sahibinden.com/hc/tr/articles/360020576459-Kargo-S%C3%BCreci-Nas%C4%B1l-%C4%B0%C5%9Fliyor). No authorized book search verified. |

## Transport implications

- Use the site-specific permitted source first. An independently configured proxy must have priority over optional, site-authorized Firecrawl. The current [Firecrawl proxy field](../../internal/scraper/firecrawl.go) only chooses a provider tier. A proxy changes routing, not the permission to collect. A challenge, access denial, restricted path or rate limit is not a reason to switch identity or provider.
- In a non-forwarding local test, authenticated Blood Browser 0.1.8 rejected a per-job proxy with HTTP 403 (`private targets and proxies are disabled`) before contacting the listener. Its CLI sent `CONNECT example.invalid:443` to the listener, which deliberately rejected the tunnel. This verifies routing only, not TLS, credentials, or successful proxied browsing. The [service policy](https://github.com/context-dot-dev/blood-browser/blob/main/packaging/README.md) couples per-job proxy permission to private-network access. Do not relax it for ordinary jobs. Keep control endpoints local and authenticated; [workers are not a security sandbox](https://github.com/context-dot-dev/blood-browser/blob/main/SECURITY.md).
- Proposed boundary: route plain HTTP clients through the configured proxy. For sites requiring both rendering and proxying, use a separately isolated renderer with restricted egress or mark the route unavailable. Never expose credentials in command arguments, logs, or shared cache records. Do not silently send a proxy-required query directly or to a cloud provider.
- If Blood Browser is missing, warn once, ask the user to [download and install it](https://bloodbrowser.context.dev/docs/install), and keep eligible HTTP sources running. No automatic download. `doctor` should distinguish missing software, source policy, transport failure, parsing failure and confirmed empty results.

## Implementation verification — 2026-12-30

Opt-in `TestLiveSources` ran against **BKM Kitap only**, with direct HTTP and ordinary Blood Browser 0.1.8. It used no cache, proxy, cloud provider, or account. Each row is one trial against one source; timings are not service guarantees.

| Query | Method | Outcome | Elapsed |
| --- | --- | --- | ---: |
| `Dune` | HTTP | 11 matching or related offers; reference edition verified; incomplete coverage | 750 ms |
| ISBN `9786053754794` | HTTP | One exact offer; incomplete coverage | 581 ms |
| `trbsnoresultxcy741092` | HTTP, then Blood | Confirmed empty in the mounted search results | 4.15 s |

Both positive queries found the reference offer within 3 seconds. All three trials completed within 10 seconds, with no deadline failures. The reference listing showed **516.00 TRY** before shipping and mandatory fees; neither charge was verified, so it did not enter the payable-price ranking. A sequel returned by the title search did not qualify for the reference edition’s comparison.

BKM remains **Partial**. No marketplace or second-hand source is cleared for live use. Isolated proxy rendering and the paid fallback were not exercised and are not qualified; no source was promoted on the strength of offline tests.
