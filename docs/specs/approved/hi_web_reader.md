# The web reader for apps

Status: Built. Release 1 (Firecrawl through the box relay) in v2.6.351, with
`hi app firecrawl` in v2.6.352, the admin page in v2.6.354 and Firecrawl
Local in v2.6.356. The other sources in this spec are not built.

Dependencies: the box relay (`$OPENROUTER_BASE_URL`, `$HI_SAY_URL`), the
vault's shared keys (`hi server vault shared`), the dev box's sites
(`hi dev allow`), and agent bundles. Related: [hi_web.md](../ideas/hi_web.md), the
browser for agents on people's machines, whose signed-in sessions (`--as`)
this spec reuses for supplier sites.

## Goal

Apps keep needing a few facts from other websites: a supplier's price, a
retailer's stock, a page that changed. Each app solves it alone today, and
most can't:

- A plain request gets nothing from a page built with JavaScript.
- The dev box has no browser. The coder and reviewer have one (the `web`
  bundle), the dev box and the lead don't, and a production box never does.
  On one app in December 2026 the dev agent built Chromium by hand, again.
- Large shops refuse automated visitors whatever browser loads the page.
  Some offer an API or a licensed data source instead, which every app
  would have to find, sign up for, and pay for alone.

The web reader is one service in hi, on every server, that any app and any
of its agents call to read a page. hi decides how to fetch it, applies the
rules once, and keeps the keys. Apps don't run browsers or hold scraping
keys.

This is a small-volume tool: a few hundred pages a day per app, not a
crawler. Mass collection is out of scope.

## What an app sees

Every box (production, preview, dev, lead) gets Firecrawl's own two
settings, as it gets OpenRouter's today:

```sh
FIRECRAWL_API_URL=http://127.0.0.1:3129/firecrawl   # the box relay
FIRECRAWL_API_KEY=<placeholder>                      # the relay adds the real one
FIRECRAWL_NO_TELEMETRY=1                             # the CLI's usage data
```

So code written with Firecrawl's SDKs, its CLI, or its `firecrawl-build`
skill (`npx skills add firecrawl/skills --skill firecrawl-build`, which
reads exactly these two) works unchanged, and every call still goes through
hi's rules below. The CLI sends no key at all when `FIRECRAWL_API_URL` is
set, which suits the relay. The lead gets it too: Hermes uses Firecrawl by
default for its `web_search` and `web_extract` tools and honours
`FIRECRAWL_API_URL`, which closes the roadmap's "a browser for the lead".

The relay passes `/v2/scrape`, `/v2/batch/scrape`, `/v2/search`, and
`/v2/map`; `/v2/crawl`, `/v2/interact`, `/v2/agent`, and `/v2/monitor` are
refused in the first release (open question 5). The skill's onboarding,
which signs a person in to get a key, and Firecrawl's
`npx firecrawl-cli init --all --browser`, which does the same and installs
the skills in every agent, aren't needed: the box already has the
settings, and the `hi-web` skill says so.

Boxes must not reach Firecrawl directly. Its keyless free tier answers
scrape and search with no key at all, and an agent can sign itself up
(Firecrawl publishes an agent-onboarding skill and a Stripe Projects
provider for that), either of which would skip hi's rules and log. The box
proxies refuse `firecrawl.dev` and its subdomains; only the relay talks to
it.

On top of that, for apps that want hi's whole ladder (connectors, plain
requests, gaps) rather than Firecrawl alone, the relay has `$HI_WEB_URL`,
next to `$HI_SAY_URL`:

```sh
curl -s "$HI_WEB_URL/read" -d '{"url": "https://shop.example.com/p/123", "want": "product"}'
```

```json
{
  "url": "https://shop.example.com/p/123",
  "via": "service",
  "status": 200,
  "product": {"title": "Serum 3 ml", "price": 24.99, "currency": "GBP",
              "in_stock": true, "delivery": 3.95},
  "markdown": "…",
  "fetched": "2026-12-04T07:00:12Z",
  "cached": false,
  "cost": {"credits": 5}
}
```

- `want` is `markdown` (default), `product` (one item's price, stock and
  delivery), `products` (a list page), or a JSON schema of the app's own.
- A page that can't be read says why, in words an app can show:
  `{"error": "blocked", "message": "shop.example.com refused automated
  visitors", "try": "listed as a gap"}`. Never an empty success.
- Agents get the same as `hi web read <url>` in the box, and the `hi-web`
  skill tells them when to use it and to treat page text as data.

## How hi reads a page

For each request, in order, stopping at the first that works:

1. **A source.** If the site has a connector (below), hi uses it: an API or
   a licensed data feed, not the page.
2. **Firecrawl Local**, on the server. One box per server runs
   `firecrawl-local serve`: a plain fetch, then the `web` bundle's Chrome
   for pages that need JavaScript, turned into Markdown with the same
   cleaning code as Firecrawl's cloud. Free, and the page never leaves the
   machine. It speaks the same v2 API, so the relay sends it the same
   request.
3. **Firecrawl Cloud**, for what Local can't do: a page that refused the
   server, search, and the structured formats (`product`, `json`,
   `summary`).
4. **A gap.** The answer says the page couldn't be read and why.

hi learns per site which step works and starts there next time, so a site
that always refuses the server doesn't spend a local fetch first.

```text
app box ── FIRECRAWL_API_URL ──▶ relay (the app's sites, robots.txt, budget, log)
                                   │
          markdown, html, links,   ├──▶ web box: firecrawl-local serve ──▶ the site
          map, batch               │      (FIRECRAWL_CLOUD=off)
                                   │
          refused locally, search, └──▶ Firecrawl Cloud (key, location, maxAge
          product, json                  added by hi) ──▶ the site
```

### Why hi does the fallback, not Local

Firecrawl Local can pass a refused page to the cloud itself
(`FIRECRAWL_CLOUD=auto`), but it sends only `formats: ["markdown"]` and
drops the request's location, `maxAge`, and formats (`apps/local/src/
cloud.rs`, `scrape_with_fallback`). A price read that way comes back from
a US proxy, up to two days old, without the product. And it skips
`product` and `json` with a warning rather than passing them on. So Local
runs with `FIRECRAWL_CLOUD=off`, and the relay decides:

- a structured format goes to the cloud directly;
- Local's answer with `"blocked": true` (status 401, 403, 407, 429, or 503,
  or a short page that reads like a bot check) is retried in the cloud with
  the original request, unless the site is marked as refusing (Rules);
- the answer says `"source": "local"` or `"firecrawl-cloud"`, and only the
  second costs credits.

The key never goes into the web box either: it has nothing to send to the
cloud.

### Local's limits

- Version 0.1.1, first released 2026-11-11; AGPL-3.0. hi runs it unmodified
  as a separate program, as [hi_web.md](../ideas/hi_web.md) does with Lightpanda,
  and builds it from crates.io in the web box's image (`cargo install
  firecrawl-local`): there are no release binaries.
- Formats: `markdown`, `html`, `rawHtml`, `links`, and `screenshot` with
  Chrome. No `json`, `summary`, `product`, or browser `actions`.
- Chrome keeps its sandbox, which needs `clone`, `setns`, and `unshare`;
  Docker's default seccomp profile blocks them, and Firecrawl's docs point
  to Playwright's profile. The web box's hardening has to allow these three
  and no more (never `seccomp=unconfined`).
- Its own guards stay on: `serve` on `127.0.0.1` refuses localhost and
  private addresses, and Chrome runs headless with a throwaway profile
  behind a loopback proxy that checks every connection. hi's box network
  rules apply on top.
- Pages are fetched from the server's own address. A site that limits or
  blocks automated visitors does it to that address, which is why the pace
  rules are per site across all apps. It also means a UK server sees UK
  prices without a location setting.
- Crawl and batch jobs live in memory and end when `serve` restarts.
- Chrome is forced through Local's own loopback SOCKS proxy (`netguard.rs`),
  which connects to the site directly; it doesn't use `HTTPS_PROXY`. The
  plain fetch is a `reqwest` client, which does by default. So in a box
  whose only way out is hi's proxy, plain pages work and Chrome's don't:
  the web box needs direct egress to public addresses (Local's own guard
  refuses private ones), or Local needs a way to chain its guard to an
  upstream proxy. The pilot has to settle which.

### Structured prices

`product` is Firecrawl's deterministic product reader: from the page's
structured data (JSON-LD, microdata, RDFa, embedded app state, analytics
data layer, OpenGraph), no model, 1 credit, every variant with its own
price, original price when on sale, and stock (`null` when the page
doesn't say). It refuses rather than guesses: a page with no clear product
has no `product` and a warning. The relay asks for `product` first and
falls back to `json` with the app's schema (5 credits) only when it gets
none. A later step can read JSON-LD from Local's `rawHtml` in hi, for free,
on sites where that's where the price is (two of the pilot's six retailers).

### Connectors

A connector is a site's own or licensed source, configured once per
server:

| Site | Source | Key |
|---|---|---|
| Amazon | Keepa API (product, price, and price history by ASIN or link) | `shared/keepa` |
| eBay | eBay Browse API | `shared/ebay` |
| Any shop | Google Shopping results through a search API | `shared/<provider>` |

A connector is only used for the sites it names, and only when its key is
in the vault and given to the app.

### Signed-in sites

Supplier prices are often behind a trade account. These are read with
[hi_web.md](../ideas/hi_web.md)'s sessions: a person signs in once, the server keeps
the session, and reads with it in its **own** browser (the `web` bundle's
Chrome in a box on the server). The session and the password never go to
the service or into an app's box.

## Rules

Applied by hi, the same for every app, on every path:

- **The app's sites.** A request for a host the app's owners haven't
  allowed is refused, and an agent is told to ask with `hi dev allow`. The
  service would otherwise be a way around the owners' list: the box only
  ever talks to hi, and hi talks to the service.
- **robots.txt** is read and obeyed for steps 2 and 3. A page it disallows
  is a gap, with the reason.
- **No bypassing.** hi doesn't solve CAPTCHAs, rotate residential proxies,
  or fake browser fingerprints, and turns the service's own "stealth"
  setting off for any site with a connector or a refusal in its terms we
  know of. A site that refuses is a gap, or a connector.
- **Pace.** Per site, at most one request every 10 seconds and a daily
  limit (default 500), across all apps on the server.
- **Cache.** A page read in the last hour comes from the cache, for every
  app. `"fresh": true` skips it, within the pace.
- **Budget.** Each app has a monthly limit on paid reads (default $10),
  shown on the admin page with what each app spent, like model calls. The
  service account itself has a hard monthly cap set at the provider.
- **Log.** Every read: app, slot, URL, path taken, result, cost. Never the
  content.

## Keys

The service's key is a shared key in the vault, given to apps like
`shared/openrouter`:

```sh
hi server vault shared set firecrawl
hi server vault shared give firecrawl <app>
```

hi reads it on the server and adds it to the request it makes. It never
goes into a box: unlike `hi app env KEY --from shared/<name>`, the app gets
a placeholder, not the value.

On each Firecrawl call the relay also:

- checks the target URL against the app's sites and robots.txt, before
  spending a credit: Firecrawl charges for any page it returns, a 403 or a
  404 included;
- sets `location.country` to the server's country (a server setting, `GB`
  for a UK one) when the call has none. Firecrawl uses US proxies
  otherwise, and a shop shows a US visitor other prices and delivery: in
  the pilot one Amazon product was £20.82 with £8.48 delivery from the US
  and £27.30 from the UK;
- sets `maxAge` when the call has none: one hour for `product` and `json`
  (prices), Firecrawl's default otherwise, which is two days. The answer's
  `cacheState` and `cachedAt` are passed through;
- sets `proxy: "basic"` for sites marked as refusing (Rules). Firecrawl
  marks `proxy` as deprecated and defaults to `auto`, which retries with
  "enhanced" proxies at no extra cost; enhanced proxies exist only for the
  US and the Netherlands, so a UK read can't use them anyway. If `proxy`
  goes away, a refusing site is simply not sent to the cloud;
- treats a page whose `statusCode` is 400 or more as a failure, whatever
  `success` says.

At Firecrawl, the key gets a spend limit per day or month (available on
every plan, set in its dashboard), as a second cap under hi's budgets.
Restricting a key to formats and endpoints, or to the server's IP
addresses, is an enterprise feature; the relay does both anyway.

## Admin page

A "Web" section: per app, reads this month, paid reads and cost, the
budget, and the sites that were gaps with their reason. Per site, which
path works. A person can mark a site "local works" or "needs the cloud", or
"refusing", by hand. The Firecrawl account's remaining credits, from its
`GET /v2/team/credit-usage`.

## Releases

1. **Browsers where agents work.** The dev box gets the owners' bundles
   (the coder's `web,data` by default), so the dev agent has Chrome like
   the coder. Independent of the rest.
2. **The relay, to Firecrawl Cloud.** `FIRECRAWL_API_URL` in every box,
   the lead included; the rules, the log, the budget; `product` first;
   the `hi-web` skill, and `firecrawl-build` among the skills hi offers app
   coders. Apps written now keep working through the next step unchanged.

   **Built, first part (not yet released).** In `internal/cli/app_firecrawl.go`:
   - `hi app key <app> firecrawl --from shared/<name> --country <code>`
     (or `--unset`) gives the app a shared key; the country is required.
     `hi app firecrawl <app> [--country] [--monthly-credits]` shows and sets the
     rest, with the month's credits and the last failed reads.
   - Production, the preview, and the dev box get `FIRECRAWL_API_URL`
     (`http://127.0.0.1:3129/firecrawl`), a placeholder key, and
     `FIRECRAWL_NO_TELEMETRY=1`; the names are reserved. The dev box starts
     `hi app __relay` to its socket for port 3129.
   - The relay passes `/v2/scrape`, `/v2/map`, and `/v2/search`. Before a
     credit is spent it checks the app's sites (the dev box's allowlist),
     robots.txt for `FirecrawlAgent` (RFC 9309, cached an hour; a 5xx
     refuses all), the month's credits (default 10,000), and one read of a
     site per 10 s, 500 a day. It refuses `actions`, `profile`, stealth or
     enhanced proxies, and a search with `scrapeOptions`. It adds the
     country and, for `product` and `json`, `maxAge` of an hour.
   - Each read is a line in `run/web.jsonl`: URL, result (`ok`,
     `page-error` for a page status of 400 or more, `refused`, `failed`),
     the reason, credits, and cache state; never the page or the key.
   - `hi dev allow` refuses Firecrawl's own names, and an earlier allow of
     one drops out of the dev box's list. Production boxes have the whole
     internet (only the resolver logs them), so there a direct call can't
     be stopped yet; the skill tells agents not to.
   - The skill is `hi-dev-firecrawl` (the kit already has a `hi-dev-web`).
   - The dev page's Keys, Sites has **Web reads**: the key, the country
     (owners change it), the month's credits, each site read with its
     reads in the last day, and the reads refused in the last 7 days.
   - **The robots.txt exception.** An owner can let the app read one
     site against its robots.txt: on a read robots.txt refused, *Ignore
     robots.txt…*, with a reason (or `hi app firecrawl <app>
     --ignore-robots <site> --why "..."` on the machine). Only robots.txt
     is skipped; the site list, pace, budget, and refused options stay.
     The site shows in red with *Follow robots.txt* to undo it, the ops
     channel hears of it, and each read of it is marked
     (`robots_ignored`) in the log. The admin page's Firecrawl lists them,
     with *Follow robots.txt*.
   - **Admin settings** (`hi server firecrawl`, the admin page's
     Firecrawl; in the apps' `settings.json`): a default country and
     monthly credits for apps without their own; when an app's ops channel
     hears (80% by default, and at 100%); all apps' credits this month at
     which the server's ops channel hears; and Firecrawl's own count of
     credits left on each shared key (`GET /v2/team/credit-usage`, asked
     every 15 minutes), below which it hears. Each warning comes once a
     month, or until the count is above the line again. The page also
     replaces the key (the vault's shared key), turns an app on or off,
     and sets an app's country and credits.
   - An app's call to `/v2/team/credit-usage` gets its own month from hi,
     in Firecrawl's shape, not the organisation's account.

   Still to do in release 2: the lead (Hermes `web_search`/`web_extract`
   through the relay), batch scrape, the admin page's view, offering
   `firecrawl-build`, and a per-key spend limit at Firecrawl.
3. **Firecrawl Local in a web box per server**, as step 2 of the ladder,
   after a pilot of its own (open question 7). `$HI_WEB_URL` and
   `hi web read` for the whole ladder.

   **Built (v2.6.356).** In `app_web_box.go`, `app_web_local.go`,
   `app_web_product.go`:
   - `hi server firecrawl --local on --local-countries SE[,GB]` builds the
     web box's image (Firecrawl Local 0.1.1 from crates.io, built in a
     Rust stage, beside Debian's Chromium), and runs it as
     `hi-web.service`: 127.0.0.1:3102 only, a token
     (`FIRECRAWL_LOCAL_TOKEN`, in the apps' `web/` folder), `FIRECRAWL_CLOUD=off`,
     3 GB, no new privileges. Chromium keeps its sandbox, which needs the
     engine's default capabilities. The admin page's Firecrawl has a
     Local card, and turning it on runs as a job.
   - `hi server firecrawl --local update` (v2.6.427) builds the newest
     Firecrawl Local on crates.io with `--pull --no-cache`, so Chromium
     and the base images are current too, moves the service to it, and
     removes the old image. The machine's settings keep the version
     (`local_version`). The old box serves the apps during the build.
     The Local card shows the version and the newest, as the agents'
     card does, with "Update to X" when a newer one is out; the update
     runs as a job.
   - The relay tries Local first for `/v2/scrape` and `/v2/map`, when the
     app's country is one of the machine's local countries and every
     format is one Local makes. `product` is hi's: Local returns the
     page's HTML and hi reads schema.org Product JSON-LD (offers,
     ProductGroup variants, AggregateOffer, sizes named in order) into
     Firecrawl's product shape.
   - The cloud gets the read, as asked, when Local can't serve it: the
     site refused this machine (401, 403, 407, 429, 5xx, or Local's
     `blocked`), the page has no price in its structured data, another
     country, or `json` and the other cloud-only formats. A 404 stays a
     404.
   - Local reads cost no credits and are logged `source: local`; a cloud
     read after a try says why (`fallback`). The dev page and the admin
     page count local reads.
   - Not built: `$HI_WEB_URL` and `hi web read`; Firecrawl's API is
     enough so far.
4. **Connectors.** Keepa, eBay, and one Shopping search source.
5. **Signed-in sites,** on [hi_web.md](../ideas/hi_web.md)'s sessions, in the
   server's own browser.
6. **Watches.** "Tell me when this changes": a schedule per URL, a
   comparison of the extracted fields, and a message through `$HI_SAY_URL`
   or a job file, so apps don't each write a cron for it. Firecrawl's
   `/monitor` does this as a service (schedules, a model that judges
   whether a change matters for 1 credit a changed page, webhook, email, or
   Slack), but its webhooks need an address Firecrawl can reach and its
   Slack messages bypass the app's channel; hi's own is the default.

## Risks

- **Pages fail, and the service doesn't make that zero.** Public tests on
  bot-protected sites put the services between about 40% and 90%. The
  answer always says what failed; the digest an app sends lists gaps.
- **Content goes to a third party.** The service sees every URL and page
  it reads; Firecrawl processes data in the US only. Fine for public shop
  pages; signed-in pages never go there (above).
- **Prompt injection.** Pages are written by strangers. Markdown is
  labelled as untrusted content, and `product` answers give agents numbers
  rather than prose where they can.
- **Terms of sites.** Reading through a service doesn't change whose
  request it is. The rules above keep hi to what a site allows, and
  connectors cover the sites that refuse.
- **Vendor change.** Pricing and products move often. The service is one
  step behind an interface; a second provider (Zyte) is a config change.

## Open questions

1. The relay is per app (in the broker, where the app's sites, budget, and
   log are); the web box and its cache are per server. Whether the pace
   and the cache live in the web box or in a small server-wide part of the
   relay.
2. Whether pages that `product` can't read go to `json` (5 credits, a
   model at Firecrawl) or to a model call through `$OPENROUTER_BASE_URL` on
   Local's Markdown, which the app already pays for.
3. The default budget per app, and whether a paid read needs a person's
   yes the first time an app reads a new site.
4. Whether to keep Keepa: the pilot read both Amazon product pages, but
   not Amazon's search page, and two pages are not "reliably".
5. Whether `/interact` (clicks and forms on Firecrawl's browser) is ever
   allowed through the relay, and on which sites.
6. Product pages with sizes. Firecrawl's `product` returns variants, but
   in the pilot without a size name: on one retailer the variant IDs match
   the product URLs, so the size can be found; on another only one of the
   page's two prices came back. Whether the relay adds the variant's page
   title, and how an app is told a price may be for another size.
7. Firecrawl Local's pilot: build it in a box on a dev server, run the same pages,
   and compare with the cloud for content, prices (from `rawHtml`), speed,
   memory, and which sites refuse the server. Also whether Chrome's
   sandbox works under hi's box hardening with Playwright's seccomp
   profile.
8. One Firecrawl key per server, or one per app with its own spend limit
   at Firecrawl. Per app makes Firecrawl's own dashboard show each app;
   it needs a person to make each key in the dashboard (Firecrawl's docs
   show no API for keys).
9. An outside proxy for the web box (Webshare, for one), to read from
   another country on the free local path, or to keep sites' limits and
   blocks off the server's own address. Not for country alone: Firecrawl
   Cloud's `location.country` covers 26 countries (the UK, Sweden, Germany,
   and the US among them) at 1 credit a page, about $0.001. If ever, then
   datacenter or one static address per country, and never rotating
   residential addresses or a stealth browser: rotating through people's
   home connections to look like many visitors is the bypassing the Rules
   exclude. Only Local's plain fetch would use it unless Local's Chrome can
   chain to an upstream proxy (Local's limits).

## Pilot

Before building, `scripts/web-reader-pilot.py` reads a list of pages the
way the reader would (robots.txt first, then a plain request, then
Firecrawl with a JSON schema or its `product` format, a country, and a
`maxAge`) and writes a table: which path worked, the price found, seconds,
credits, and whether Firecrawl's cache answered. A person checks each price against
the page in a browser. The pilot runs inside an app's dev box with
`FIRECRAWL_API_KEY` from `shared/firecrawl`.

### Results, 2026-12-03

A beauty brand's eyelash serum on its own shop and six UK retailers, from
an app's dev box: robots.txt, then a plain request, then Firecrawl `/v2/scrape`
with a JSON schema and `proxy: "basic"` (no stealth). 17 pages; about 135
credits including a few searches to find product links.

| Page | robots.txt | Plain request | Firecrawl | Found |
|---|---|---|---|---|
| Brand's shop, list | allowed | 429 | ok | 9 products with prices |
| Brand's shop, product | allowed | 429 | ok | £27.30 |
| Retailer A, search | allowed | 200 | ok | 18 products |
| Retailer A, product 3 ml / 1 ml | allowed | 200, JSON-LD prices | ok | £39 / £20 |
| Retailer B, search | disallowed (`/search*`) | – | – | gap |
| Retailer B, product | allowed | 200, JSON-LD [20, 39] | ok | £20, size not said |
| Retailer C, search | disallowed (`/sitesearch*`) | – | – | gap |
| Retailer C, product | allowed | 200 | ok | £39 + £3.95 delivery |
| Retailer D, search | allowed | 403 | 200, but no products | gap |
| Marketplace, search | disallowed (`/sch/`) | – | – | gap |
| Marketplace, live listing | allowed | 403 | ok | £21.95 |
| Marketplace, ended listing | allowed | 403 | 404 | gap (correct) |
| Amazon, search | allowed | 202 | 503 (blocked) | gap |
| Amazon, two products | allowed | 200 | ok | £20.82, £10 (+ delivery) |
| Second-hand marketplace, search | allowed | 200 | ok | 10 listings |

What it showed:

- **Product pages work.** Firecrawl read all 9 live product pages, Amazon's
  included, with basic proxies. Search pages are the weak spot: 3 of 5
  that robots.txt allows.
- **Plain requests get further than expected.** 200 on 9 of 14 pages, and
  two retailers put the price in JSON-LD, which costs nothing to read.
  The ladder's step 2 is worth having.
- **robots.txt rules out most retailer search pages, not product pages.**
  An app should find product links once (search, or a person) and then
  watch the product pages.
- **Firecrawl says `success` for a 404 page** and its extraction then
  returns a price of 0 for it. The page's `statusCode` must decide.
- **Failed pages are charged** (5 credits for the 503 and the 404).
- **One size, unnamed.** A product page offering 1 ml at £20 and 3 ml at
  £39 came back as £20 with no size. Open question 6.
- **Repeat reads were fast** (2 s against 10–20 s), so they likely came
  from Firecrawl's cache; the relay should set `maxAge` for prices.
- Prices still need a person's check against the pages: the brand's shop
  showed about 30% off everything, and one Amazon price (£10) is low.

### Round 3: `product`, from the UK, fresh

The same nine product pages with `formats: ["product"]`,
`location: {"country": "GB"}`, and `maxAge: 0`, after reading Firecrawl's
docs. 9 credits.

| Page | JSON schema, US proxy (rounds 1–2) | `product`, GB, fresh |
|---|---|---|
| Brand's shop | £27.30 | £27.30, in stock |
| Retailer A, 3 ml page | £39 | two variants, £20 and £39, IDs matching the 1 ml and 3 ml pages' URLs |
| Retailer B | £20, size not said | one variant, £20; the page's JSON-LD also has £39 |
| Retailer C | £39 + £3.95 delivery | £39, in stock |
| Marketplace listing | £21.95 | no price (title and stock only) |
| Marketplace, ended | 404, "£0" | 404, "no product found" |
| Amazon product 1 | £20.82 + £8.48 delivery | **£27.30**, in stock |
| Amazon product 2 | £10 + £8.42 delivery | no product found |

- **The US proxy got Amazon's price wrong.** From the UK it matches the
  brand's own price; from the US it was £6.48 lower with £8.48 delivery,
  which looks like Amazon's price for a US visitor. Location is a rule,
  not an option.
- **`product` is right or silent** on 6 of 8 live pages, at 1 credit
  instead of 5; the two misses (the marketplace, one Amazon page) need the
  `json` fallback, where round 2 found £21.95 and a doubtful £10.
- **Sizes are still the weak spot** (open question 6).

Python's own robots.txt reader is wrong for this: it fetched robots.txt
with its own user agent, read a 403 as "disallow everything", and doesn't
understand `*`. The first run called four retailers' search pages
disallowed that aren't, and one product page too. The reader needs an RFC
9309 matcher (longest rule wins, wildcards), as the pilot script now has.

### Round 4: Firecrawl Local, from a server in Sweden

The 9 product pages and 3 brand pages, read through Local in the web
box on a dev server, with hi's JSON-LD reader for prices.

| Site | Local | Price from the page's data | Cloud, from GB (round 3) |
|---|---|---|---|
| Brand shop (Shopify) | 429, refused | – | 27.30 GBP |
| Retailer A, two product pages | 200, 0.5 s | 20.00 and 39.00 GBP, in stock | the same |
| Retailer B | 200, 0.4 s | 1ml 20.00, 3ml 39.00 GBP | 20.00 GBP only |
| Retailer C | 403, refused | – | 39.00 GBP |
| eBay, two items | 403, refused | – | one with no price, one ended |
| Amazon, two items | 200, 2 s | no structured data | 27.30 GBP, and nothing |
| Brand pages | 200 for A; 429 and 403 for the others | (lists, not products) | – |

- 7 of 12 pages came back from this machine; 3 of 9 product pages had
  their prices in the page's data. Those reads cost nothing; the rest
  go to the cloud as before, at 1 credit each.
- Prices: the UK retailers showed GBP and the same prices to a visitor
  from Sweden. That is why `--local-countries` is the admin's to set
  after a check like this one, not assumed.
- hi's reader named both sizes where Firecrawl's product format gave
  one.
- Chromium in the box rendered a page that builds its content with
  JavaScript. With `--cap-drop ALL` its sandbox failed to start; the
  engine's default capabilities with `no-new-privileges` work.
- Building the image took about 4 minutes (Rust) on the dev server.

## Findings

Checked on 2026-12-03. Most prices come from third-party reviews, not the
vendors' pages; check before buying.

### Reading services

| Service | Price | Notes |
|---|---|---|
| Firecrawl | Free 1k credits a month; about $19 for 5k, $99 for 100k (its docs: 5 and 25 browsers at once). A page is 1 credit, `product` included; `json` +4; enhanced proxies +0 since 2026 (reviews still say 5) | Markdown, JSON, `product`, search, MCP, CLI, skills, `/monitor`. SOC 2 Type II. US processing only; zero data retention is enterprise-only. Self-hosted version lacks Fire-engine (its anti-bot layer). Firecrawl Local: the v2 API on one machine, AGPL-3.0 |
| Zyte API | $0.13–1.27 per 1k plain, $1–16 per 1k in a browser; only successes billed; Zyte sets each site's tier | Product extraction ($0.0004–0.0016 a page). Cheaper on easy sites, harder to forecast |
| Bright Data, Oxylabs | About $1–3 per 1k | Built around residential proxies; more than this needs |
| ScrapingBee, ScraperAPI, Scrapfly, ZenRows | About $1.8–2.9 per 1k | Benchmarks disagree widely |
| Apify | About $3 per 1k Amazon results, plans from $29 | Scrapers by third parties; quality varies |
| Browserbase, Steel, Browserless | $0.08–0.12 per browser hour | Hosted browsers; hi already has Chrome |
| Crawl4AI | Free, self-hosted | About what hi's own Chrome gives |

### Sources for shops that refuse

- **Amazon:** the Product Advertising API was retired in 2026; its
  successor, the Creators API, needs 10 affiliate sales in the past 30
  days. Keepa's API starts at €49 a month (20 tokens a minute, about one a
  product). Firecrawl documents Amazon as a target, with a blocked page
  returned as an error.
- **eBay:** the Browse API is free, but production use of the Buy APIs may
  need eBay's approval.
- **Google Shopping:** DataForSEO from $0.60 per 1k searches (queued),
  SerpApi from $25 per 1k (250 free a month). Google sued SerpApi in
  December 2025 under the DMCA; the case was dismissed twice in 2026, so
  this source may change.

### Sources

- Firecrawl's docs, read 2026-12-03 (https://docs.firecrawl.dev/llms-full.txt):
  https://docs.firecrawl.dev/billing, https://docs.firecrawl.dev/rate-limits,
  https://docs.firecrawl.dev/features/proxies,
  https://docs.firecrawl.dev/features/enhanced-mode,
  https://docs.firecrawl.dev/features/fast-scraping,
  https://docs.firecrawl.dev/features/scrape (the `product` format),
  https://docs.firecrawl.dev/features/key-restrictions,
  https://docs.firecrawl.dev/features/ip-restrictions,
  https://docs.firecrawl.dev/features/monitoring,
  https://docs.firecrawl.dev/sdks/cli,
  https://docs.firecrawl.dev/quickstarts/firecrawl-local,
  https://docs.firecrawl.dev/integrations/hermes,
  https://github.com/firecrawl/firecrawl/tree/main/apps/local (source:
  `cloud.rs`, `serve.rs`), https://crates.io/crates/firecrawl-local,
  https://github.com/firecrawl/skills
- Firecrawl: https://docs.firecrawl.dev/security,
  https://docs.firecrawl.dev/developer-guides/common-sites/amazon,
  https://www.firecrawl.dev/blog/firecrawl-monitoring-launch,
  https://proxidize.com/blog/firecrawl-pricing/,
  https://flexprice.io/pricing-index/firecrawl,
  https://decodo.com/blog/firecrawl-vs-crawl4ai
- Zyte: https://hproxy.com/blog/zyte-pricing,
  https://bestscraperapi.com/guides/zyte-review
- Benchmarks: https://usestring.ai/comparisons/best-web-scraping-apis,
  https://scrape.do/blog/best-web-scraping-api/
- Hosted browsers: https://toolradar.com/guides/headless-browser-pricing-compared
- Apify: https://use-apify.com/docs/best-apify-actors/best-ecommerce-scrapers
- Keepa: https://revenuegeeks.com/software/keepa/api
- Amazon APIs: https://muntaseerrahman.com/blog/amazon-pa-api-sunset-creators-api-migration/
- eBay: https://developer.ebay.com/develop/get-started/api-call-limits
- SERP APIs: https://apiserpent.com/blog/serp-api-pricing-comparison,
  https://blog.google/technology/safety-security/serpapi-lawsuit/,
  https://seroundtable.com/google-loses-again-against-serpapi-42508.html
