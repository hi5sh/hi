---
title: Read web pages
description: "How a hi app reads web pages, prices and search results through Firecrawl: the shared key no box holds, the rules hi keeps for each read, the month's credits, and Firecrawl Local on the machine."
---

An app's boxes read web pages through [Firecrawl](https://www.firecrawl.dev/):
a product page's price and stock, a page as text, a site's links, a web
search. hi stands between the app and Firecrawl:

- hi holds the key. No box sees it.
- hi checks each read before a credit is spent.
- hi counts what each app reads in a month.

Production, Stage and the dev box each have:

| Variable | What it is |
|---|---|
| `FIRECRAWL_API_URL` | hi's relay to Firecrawl |
| `FIRECRAWL_API_KEY` | A placeholder. The relay puts the real key in |

Firecrawl's SDKs and its CLI use the two by themselves. The dev box
can't reach `api.firecrawl.dev` directly, and `hi dev allow` refuses
Firecrawl's own sites.

## Give an app the key

The key is a [shared key](/guide/reference/vault/#shared-keys) in the
server's vault. An admin of the machine sets it once and gives it to each
app:

```sh
hi server vault shared set firecrawl               # asked without echo
hi server vault shared give firecrawl payments
hi app key payments firecrawl --from shared/firecrawl --country GB
```

- `--country` is where the app reads pages from, as a two-letter code.
  Shops show a visitor from another country other prices.
- `hi server firecrawl --country GB` sets one country for every app.
  Then `--country` can be left out.
- `hi app key payments firecrawl --unset` stops the app's reads.

## What the app can call

| Call | For | Credits |
|---|---|---|
| `POST /v2/scrape`, `formats: ["product"]` | A product page: price, sale, stock, each variant | 1 |
| `POST /v2/scrape`, `formats: ["markdown"]` | A page as text | 1 |
| `POST /v2/scrape`, `formats: [{"type":"json","schema":...}]` | Data the page has no structure for | 5 |
| `POST /v2/map` | A site's links | 1 |
| `POST /v2/search` | Web search results | 2 for each 10 |

```sh
curl -s "$FIRECRAWL_API_URL/v2/scrape" -H 'Content-Type: application/json' \
  -d '{"url":"https://shop.example.com/p/123","formats":["product"]}'
```

Not there: crawl, batch scrape, clicks and typing (`actions`), kept
sign-ins, and bypass proxies. The relay refuses them.

The agents in the dev box have a skill for this, `hi-dev-firecrawl`.

## The rules hi keeps

hi checks each read. An answer from hi itself starts with `hi:` in
`error`, and says which rule stopped the read.

- **The app's sites only.** The page's site must be one the owners
  allowed for the app. An agent asks with `hi dev allow <site> --why "..."`.
- **robots.txt.** hi refuses a page the site's robots.txt disallows.
- **Pace.** One read of a site every 10 seconds, and 500 a day at most.
  A read waits its turn. A read that would wait more than a minute gets
  `429` with `Retry-After`.
- **Country.** hi adds the app's country to each read.
- **Credits.** Each app has a number of credits for the month. After
  that, a read gets `402`.

hi logs each read: the address, the time, the result, the credits, and
where the read was made. It does not log the page.

The app can read one site against its robots.txt, with a reason. An
owner decides that on the dev page (Keys, Sites, on a refused read), or
an admin on the machine. Only robots.txt is skipped; the other rules
stay. The ops channel hears of it.

```sh
hi app firecrawl payments --ignore-robots shop.example.com --why "their price list, agreed with them"
hi app firecrawl payments --obey-robots shop.example.com
```

## See what an app reads

```sh
hi app firecrawl payments                          # key, country, the month's credits, failed reads
hi app firecrawl payments --country SE
hi app firecrawl payments --monthly-credits 5000   # default: the server's number
```

On the dev page, **Keys, Sites** has **Web reads**: the key, the country
(owners change it), the month's credits, each site the app read, and the
reads hi refused in the last 7 days, with why.

## For the whole machine

```sh
hi server firecrawl                                # the keys, the warnings, each app's month
hi server firecrawl --country GB --monthly-credits 10000
hi server firecrawl --app-warn 80                  # an app's ops channel hears at 80%, and at 100%
hi server firecrawl --warn-credits 50000           # the server's ops channel: all apps past this in a month
hi server firecrawl --warn-left 2000               # and a key with fewer credits left at Firecrawl
```

- `off` in place of a number turns that setting off.
- Each warning comes once.
- The admin page has the same, under **Firecrawl**: the key and what
  Firecrawl says is left, the warnings, and each app with its country,
  credits and robots.txt exceptions.

## Firecrawl Local

A machine can run Firecrawl Local in a web box of its own. Reads there
cost no credits.

```sh
hi server firecrawl --local on --local-countries SE
```

- `--local-countries` are the countries the machine reads as a visitor
  from. A read from another country goes to Firecrawl Cloud.
- hi tries the web box first for `markdown`, `html`, `rawHtml`, `links`,
  `product` and `/v2/map`.
- These go to Firecrawl Cloud: a site that refuses the machine, a
  product page with no price in its own data, `json`, and `/v2/search`.
- The app calls the same address in both cases. `data.source` in the
  answer is `local` for a read the machine made.
- `hi server firecrawl` shows whether the web box answers, and how many
  reads it made in the month.
