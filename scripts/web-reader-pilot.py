#!/usr/bin/env python3
"""Pilot for docs/specs/approved/hi_web_reader.md.

Reads each page the way the web reader would: robots.txt first, then a
plain request, then Firecrawl with a product schema. Writes a table of
which path worked, the price found, seconds, and credits, for a person to
check against the page in a browser.

    FIRECRAWL_API_KEY=... python3 web-reader-pilot.py pages.json [--proxy basic|auto] [--out results.jsonl]

pages.json is a list of {"site": "...", "url": "...", "want": "product" | "products"}.
Python's standard library only, so it runs in any box.
"""

import argparse
import json
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

AGENT = "hi-web-reader-pilot"
BROWSER_UA = "Mozilla/5.0 (compatible; hi-web-reader-pilot)"
FIRECRAWL = "https://api.firecrawl.dev/v2/scrape"

ITEM = {
    "type": "object",
    "properties": {
        "title": {"type": "string"},
        "price": {"type": "number"},
        "currency": {"type": "string"},
        "in_stock": {"type": "boolean"},
        "delivery": {"type": "number", "description": "delivery cost, 0 if free"},
        "url": {"type": "string"},
    },
    "required": ["title", "price"],
}
SCHEMAS = {
    "product": ITEM,
    "products": {"type": "object", "properties": {"items": {"type": "array", "items": ITEM}}, "required": ["items"]},
}


def robots_rules(text, agent):
    """The Allow and Disallow lines for agent (or *), per RFC 9309."""
    groups, agents, rules, in_rules = {}, [], [], False
    for line in text.splitlines():
        line = line.split("#", 1)[0].strip()
        if ":" not in line:
            continue
        field, value = (s.strip() for s in line.split(":", 1))
        field = field.lower()
        if field == "user-agent":
            if in_rules:
                agents, rules, in_rules = [], [], False
            agents.append(value.lower())
            for a in agents:
                groups.setdefault(a, rules)
        elif field in ("allow", "disallow") and agents:
            in_rules = True
            if value:
                rules.append((field == "allow", value))
    own = [rules for name, rules in groups.items() if name != "*" and name in agent.lower()]
    return own[0] if own else groups.get("*", [])


def robots_match(rule, path):
    pattern = re.escape(rule).replace(r"\*", ".*")
    if pattern.endswith(r"\$"):
        pattern = pattern[:-2] + "$"
    return re.match(pattern, path) is not None


def robots_allows(url):
    """Longest matching rule wins, Allow on a tie; Python's robotparser
    has no wildcards and reads a 403 on robots.txt as "disallow all"."""
    parts = urllib.parse.urlsplit(url)
    request = urllib.request.Request(f"{parts.scheme}://{parts.netloc}/robots.txt", headers={"User-Agent": BROWSER_UA})
    try:
        with urllib.request.urlopen(request, timeout=20) as response:
            text = response.read(512 << 10).decode("utf-8", "replace")
    except urllib.error.HTTPError as e:
        return True, f"robots.txt {e.code}"
    except Exception as e:
        return True, f"robots.txt unreadable ({e.__class__.__name__})"
    path = parts.path or "/"
    if parts.query:
        path += "?" + parts.query
    best = None
    for allow, rule in robots_rules(text, AGENT):
        if robots_match(rule, path) and (best is None or len(rule) > len(best[1]) or (len(rule) == len(best[1]) and allow)):
            best = (allow, rule)
    return (True, "") if best is None or best[0] else (False, f"Disallow: {best[1]}")


def jsonld_prices(html):
    prices = []
    for block in re.findall(r'<script[^>]+application/ld\+json[^>]*>(.*?)</script>', html, re.S | re.I):
        for match in re.finditer(r'"price"\s*:\s*"?([0-9]+(?:\.[0-9]+)?)', block):
            prices.append(float(match.group(1)))
    return prices


def plain(url):
    start = time.time()
    request = urllib.request.Request(url, headers={"User-Agent": BROWSER_UA, "Accept": "text/html"})
    try:
        with urllib.request.urlopen(request, timeout=30) as response:
            html = response.read(4 << 20).decode("utf-8", "replace")
            status = response.status
    except urllib.error.HTTPError as e:
        return {"status": e.code, "seconds": round(time.time() - start, 1)}
    except Exception as e:
        return {"status": 0, "error": e.__class__.__name__, "seconds": round(time.time() - start, 1)}
    prices = jsonld_prices(html)
    return {"status": status, "bytes": len(html), "prices": prices[:5], "seconds": round(time.time() - start, 1)}


def firecrawl(url, want, key, proxy, product_format=False, country=None, max_age=None):
    body = {"url": url, "onlyMainContent": True, "proxy": proxy}
    if product_format and want == "product":
        # Deterministic, from the page's structured data, 1 credit; every
        # variant with its own price.
        body["formats"] = ["product"]
    else:
        body["formats"] = [{"type": "json", "schema": SCHEMAS[want],
                            "prompt": "The price in the page's own currency as a number, as a shopper on this page sees it."}]
    if country:  # Firecrawl uses US proxies unless told
        body["location"] = {"country": country}
    if max_age is not None:  # its cache is 2 days by default
        body["maxAge"] = max_age
    request = urllib.request.Request(FIRECRAWL, data=json.dumps(body).encode(), method="POST",
                                     headers={"Authorization": f"Bearer {key}", "Content-Type": "application/json"})
    start = time.time()
    try:
        with urllib.request.urlopen(request, timeout=120) as response:
            answer = json.load(response)
    except urllib.error.HTTPError as e:
        text = e.read(2000).decode("utf-8", "replace")
        return {"ok": False, "status": e.code, "error": text[:300], "seconds": round(time.time() - start, 1)}
    except Exception as e:
        return {"ok": False, "error": e.__class__.__name__, "seconds": round(time.time() - start, 1)}
    data = answer.get("data") or {}
    meta = data.get("metadata") or {}
    return {
        "ok": bool(answer.get("success")),
        "status": meta.get("statusCode"),
        "json": data.get("json"),
        "product": data.get("product"),
        "cache": meta.get("cacheState"),
        "credits": next((v for k, v in meta.items() if "credit" in k.lower()), None),
        "proxy_used": meta.get("proxyUsed"),
        "warning": data.get("warning"),
        "seconds": round(time.time() - start, 1),
    }


def summary(fc, want):
    if fc.get("product") is not None or (want == "product" and fc.get("json") is None):
        variants = (fc.get("product") or {}).get("variants") or []
        if not variants:
            return "no product (" + str(fc.get("warning") or "")[:50] + ")"
        parts = []
        for v in variants[:4]:
            price = (v.get("price") or {}).get("formatted") or (v.get("price") or {}).get("amount")
            was = ((v.get("sale") or {}).get("originalPrice") or {}).get("formatted")
            label = v.get("title") or "/".join(str(x) for x in (v.get("values") or {}).values()) or "one"
            stock = (v.get("availability") or {}).get("inStock")
            parts.append(f"{label[:40]}: {price}" + (f" (was {was})" if was else "") + f", stock {stock}")
        return "; ".join(parts) + (f" … {len(variants)} variants" if len(variants) > 4 else "")
    data = fc.get("json") or {}
    if want == "products":
        items = data.get("items") or []
        prices = [i.get("price") for i in items if isinstance(i, dict)]
        return f"{len(items)} items, e.g. {prices[:3]}" if items else "no items"
    if data.get("price") is not None:
        return f"{data.get('price')} {data.get('currency') or ''}".strip()
    return "no price"


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("pages")
    parser.add_argument("--proxy", default="basic", choices=["basic", "auto"])
    parser.add_argument("--out", default="web-reader-pilot.jsonl")
    parser.add_argument("--product-format", action="store_true", help="Firecrawl's product format for product pages")
    parser.add_argument("--country", help="proxy country, such as GB")
    parser.add_argument("--max-age", type=int, help="maxAge in ms; 0 reads the page fresh")
    args = parser.parse_args()
    key = os.environ.get("FIRECRAWL_API_KEY")
    if not key:
        sys.exit("FIRECRAWL_API_KEY isn't set")
    pages = json.load(open(args.pages))
    rows = []
    with open(args.out, "w") as out:
        for page in pages:
            url, want = page["url"], page.get("want", "product")
            allowed, note = robots_allows(url)
            row = {"site": page.get("site", urllib.parse.urlsplit(url).netloc), "url": url, "want": want,
                   "robots": "allowed" if allowed else "disallowed", "robots_note": note}
            if allowed:
                row["plain"] = plain(url)
                row["firecrawl"] = firecrawl(url, want, key, args.proxy, args.product_format, args.country, args.max_age)
            out.write(json.dumps(row) + "\n")
            out.flush()
            rows.append(row)
            print(f"{row['site']}: {row['robots']}", file=sys.stderr)
            time.sleep(2)
    print("| Site | robots.txt | Plain | Firecrawl | Found | Credits | Cache | Seconds |")
    print("|---|---|---|---|---|---|---|---|")
    for row in rows:
        if row["robots"] != "allowed":
            print(f"| {row['site']} | {row['robots_note']} | – | – | gap | – | – | – |")
            continue
        p, f = row["plain"], row["firecrawl"]
        plain_cell = f"{p.get('status')}" + (f", JSON-LD {p['prices'][:2]}" if p.get("prices") else "")
        # Firecrawl answers success for a page that was a 404 or a block
        # page, and its extraction then makes up a price: the page's own
        # status decides.
        good = f.get("ok") and isinstance(f.get("status"), int) and f["status"] < 400
        fc_cell = ("ok " if good else "failed ") + str(f.get("status") or f.get("error", "")[:60])
        print(f"| {row['site']} | {row['robots']} | {plain_cell} | {fc_cell} | {summary(f, row['want']) if good else '–'} "
              f"| {f.get('credits')} | {f.get('cache')} | {f.get('seconds')} |")


if __name__ == "__main__":
    main()
