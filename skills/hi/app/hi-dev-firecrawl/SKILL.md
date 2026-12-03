---
name: hi-dev-firecrawl
description: Read web pages, prices, and search results for this hi app through Firecrawl, which hi runs for the app. Use when the app or the user needs a supplier's or shop's price, stock, a product page, a page as markdown, a site's links, or a web search, when a page won't load with a plain request or needs a browser, when someone mentions Firecrawl, scraping, or crawling, or before signing up for any scraping service or adding a headless browser.
---

# Read web pages through hi

The app's boxes (production, the preview, and this dev box) read web
pages through **Firecrawl**, with the app's key and rules. hi holds the
key; you never see it and never need one.

Every box has:

- `FIRECRAWL_API_URL` — hi's relay (`http://127.0.0.1:3129/firecrawl`)
- `FIRECRAWL_API_KEY` — a placeholder; the relay puts the real key in

Firecrawl's SDKs (`firecrawl-py`, `@mendable/firecrawl-js`) and its CLI
use these by themselves. Don't set them in code, don't sign up for a key,
and don't call `api.firecrawl.dev` directly: the dev box can't reach it, and a call around hi skips the app's key and rules.

```python
from firecrawl import Firecrawl
app = Firecrawl(api_url=os.environ["FIRECRAWL_API_URL"], api_key=os.environ["FIRECRAWL_API_KEY"])
page = app.scrape("https://shop.example.com/p/123", formats=["product"])
```

```bash
curl -s "$FIRECRAWL_API_URL/v2/scrape" -H 'Content-Type: application/json' \
  -d '{"url":"https://shop.example.com/p/123","formats":["product"]}'
```

## What is here

| Call | For | Credits |
|---|---|---|
| `POST /v2/scrape`, `formats: ["product"]` | A product page: price, sale, stock, each variant | 1 |
| `POST /v2/scrape`, `formats: ["markdown"]` | Any page as text | 1 |
| `POST /v2/scrape`, `formats: [{"type":"json","schema":...}]` | Data the page has no structure for | 5 |
| `POST /v2/map` | A site's links | 1 |
| `POST /v2/search` | Web search results (titles and links) | 2 per 10 |

Prefer `product` for prices: it reads the page's own structured data, is
cheap, and makes nothing up. Use `json` only when `product` gives nothing.

When the machine has a web box (Firecrawl Local), hi reads `markdown`,
`html`, `rawHtml`, `links`, `product`, and `/v2/map` there first, at no
credits; a site that refuses it, a page without a price in its data, and
`json` or `/v2/search` go to Firecrawl Cloud. You call the same address
either way. `data.source` says `local` when the machine read it. Asking
only for the formats you need keeps more reads local.

Not here yet: crawl, batch scrape, `actions` (clicks, typing), browser
profiles, interact, agent, and stealth or enhanced proxies. A search
can't read its results' pages (`scrapeOptions`): scrape each result.

## The rules hi keeps

- **The app's sites only.** A page's site must be one the owners allowed
  for this app. If it isn't, ask: `hi dev allow <site> --why "<what for>"`.
- **robots.txt.** A page the site's robots.txt disallows is refused.
  Search pages often are; product pages usually aren't. Don't work
  around a refusal: find the product page, the site's sitemap, or its
  API. Only an owner can let the app read one site against its
  robots.txt, on the dev page (Keys, Sites), with a reason. If a page
  really matters, tell the user that, and why; don't press for it.
- **Pace.** One read of a site every 10 seconds, at most 500 a day. A
  read waits its turn; one that would wait past a minute gets `429` and
  `Retry-After`.
- **Country.** Pages are read from the app's country (`location`), so
  prices are the ones its people see. Pass your own `location` only to
  compare.
- **Cache.** A `product` or `json` read may come from Firecrawl's cache,
  up to an hour old. Pass `"maxAge": 0` for a fresh read (it costs the same).
- **Credits.** The app has a monthly budget; past it, reads get `402`.

## Read the answer properly

- Firecrawl answers `success: true` even when **the page** was a 404 or
  a refusal, and charges for it. Check `data.metadata.statusCode`: 400
  or more means there was no page; any price "found" there is made up.
- An answer from hi itself starts `hi:` in `error`: it says which rule
  stopped the read and what to do.
- Keep what you read in the app's data with the time you read it; don't
  read the same page again to show it.

## When there's no way through

Some sites refuse automated visitors, or show prices only after signing
in. Say so to the user plainly: it is a gap, not something to get around.
Ask whether the site has an API or a feed, or whether its price is
needed at all.

`hi app firecrawl <app>` (for an admin) shows the app's key, country, the
month's credits, and the last reads that failed.
