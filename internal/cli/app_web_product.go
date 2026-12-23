package cli

// The web reader, release 3: Firecrawl Local has no product format, so
// hi reads a product page's own structured data (schema.org's Product in
// JSON-LD, which shops publish for search engines) from the page's HTML
// and answers in the shape Firecrawl's product format has. A page
// without it goes to Firecrawl Cloud.
//
// Spec: docs/specs/approved/hi_web_reader.md.

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
)

// appWebProduct is Firecrawl's product format.
type appWebProduct struct {
	Title       string                 `json:"title,omitempty"`
	Brand       string                 `json:"brand,omitempty"`
	Category    string                 `json:"category,omitempty"`
	URL         string                 `json:"url,omitempty"`
	Description string                 `json:"description,omitempty"`
	Variants    []appWebProductVariant `json:"variants"`
}

type appWebProductVariant struct {
	ID           string               `json:"id,omitempty"`
	Title        string               `json:"title,omitempty"`
	SKU          string               `json:"sku,omitempty"`
	GTIN         string               `json:"gtin,omitempty"`
	Condition    string               `json:"condition,omitempty"`
	Price        *appWebPrice         `json:"price,omitempty"`
	Availability *appWebAvailability  `json:"availability,omitempty"`
	Images       []appWebProductImage `json:"images,omitempty"`
}

type appWebPrice struct {
	Amount    float64 `json:"amount"`
	Currency  string  `json:"currency,omitempty"`
	Formatted string  `json:"formatted,omitempty"`
}

type appWebAvailability struct {
	InStock bool   `json:"inStock"`
	Text    string `json:"text,omitempty"`
}

type appWebProductImage struct {
	URL string `json:"url"`
}

var appWebJSONLD = regexp.MustCompile(`(?is)<script[^>]+type\s*=\s*["']?application/ld\+json["']?[^>]*>(.*?)</script>`)

// appWebProductOf is the page's product from its JSON-LD, with a price,
// or nil.
func appWebProductOf(page string) *appWebProduct {
	var nodes []map[string]any
	for _, match := range appWebJSONLD.FindAllStringSubmatch(page, -1) {
		var data any
		text := strings.TrimSpace(match[1])
		text = strings.TrimSuffix(strings.TrimPrefix(text, "<!--"), "-->")
		if json.Unmarshal([]byte(text), &data) != nil {
			continue
		}
		appLDNodes(data, &nodes)
	}
	for _, node := range nodes {
		if !appLDIsType(node, "ProductGroup") {
			continue
		}
		product := appWebProductHead(node)
		for _, variant := range appLDList(node["hasVariant"]) {
			if v, ok := variant.(map[string]any); ok {
				product.Variants = append(product.Variants, appWebVariantsOf(v)...)
			}
		}
		if appWebPriced(product) {
			return product
		}
	}
	for _, node := range nodes {
		if !appLDIsType(node, "Product") {
			continue
		}
		product := appWebProductHead(node)
		product.Variants = appWebVariantsOf(node)
		if appWebPriced(product) {
			return product
		}
	}
	return nil
}

func appWebPriced(product *appWebProduct) bool {
	for _, v := range product.Variants {
		if v.Price != nil {
			return true
		}
	}
	return false
}

// appLDNodes are every object in the JSON-LD, @graph's included.
func appLDNodes(data any, nodes *[]map[string]any) {
	switch d := data.(type) {
	case []any:
		for _, item := range d {
			appLDNodes(item, nodes)
		}
	case map[string]any:
		*nodes = append(*nodes, d)
		if graph, ok := d["@graph"]; ok {
			appLDNodes(graph, nodes)
		}
	}
}

func appLDIsType(node map[string]any, kind string) bool {
	for _, t := range appLDList(node["@type"]) {
		if s, ok := t.(string); ok && strings.TrimPrefix(strings.TrimPrefix(s, "https://schema.org/"), "http://schema.org/") == kind {
			return true
		}
	}
	return false
}

func appLDList(value any) []any {
	switch v := value.(type) {
	case nil:
		return nil
	case []any:
		return v
	default:
		return []any{v}
	}
}

// appLDText is a JSON-LD value as text: a string, a number, or an
// object's name.
func appLDText(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(html.UnescapeString(v))
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case map[string]any:
		return appLDText(v["name"])
	case []any:
		if len(v) > 0 {
			return appLDText(v[0])
		}
	}
	return ""
}

func appWebProductHead(node map[string]any) *appWebProduct {
	product := &appWebProduct{
		Title: appLDText(node["name"]), Brand: appLDText(node["brand"]), Category: appLDText(node["category"]),
		URL: appLDText(node["url"]), Description: appLDText(node["description"]), Variants: []appWebProductVariant{},
	}
	if len(product.Description) > 4000 {
		product.Description = product.Description[:4000]
	}
	return product
}

// appWebVariantsOf is a Product's variants: one for each of its offers.
func appWebVariantsOf(node map[string]any) []appWebProductVariant {
	base := appWebProductVariant{
		ID: firstNonEmpty(appLDText(node["sku"]), appLDText(node["productID"]), appLDText(node["@id"])), Title: appLDText(node["name"]),
		SKU: appLDText(node["sku"]), GTIN: firstNonEmpty(appLDText(node["gtin13"]), appLDText(node["gtin"]), appLDText(node["gtin12"]), appLDText(node["gtin14"]), appLDText(node["gtin8"])),
	}
	for _, image := range appLDList(node["image"]) {
		if url := firstNonEmpty(appLDText(image), appLDImageURL(image)); strings.HasPrefix(url, "http") {
			base.Images = append(base.Images, appWebProductImage{URL: url})
		}
	}
	var variants []appWebProductVariant
	for _, item := range appLDList(node["offers"]) {
		offer, ok := item.(map[string]any)
		if !ok {
			continue
		}
		// An AggregateOffer's own offers, or its lowest price.
		if appLDIsType(offer, "AggregateOffer") {
			if inner := appLDList(offer["offers"]); len(inner) > 0 {
				for _, o := range inner {
					if o, ok := o.(map[string]any); ok {
						variants = append(variants, appWebOfferVariant(base, o))
					}
				}
				continue
			}
			if offer["price"] == nil {
				offer["price"] = offer["lowPrice"]
			}
		}
		variants = append(variants, appWebOfferVariant(base, offer))
	}
	if len(variants) == 0 {
		variants = append(variants, base)
	}
	// A shop that lists the sizes beside as many offers names each by
	// its size, in order: "Serum 3ml".
	if sizes := appLDList(node["size"]); len(sizes) == len(variants) && len(sizes) > 1 {
		for i := range variants {
			if size := appLDText(sizes[i]); size != "" {
				variants[i].Title = strings.TrimSpace(variants[i].Title + " " + size)
			}
		}
	}
	return variants
}

func appLDImageURL(image any) string {
	if m, ok := image.(map[string]any); ok {
		return appLDText(m["url"])
	}
	return ""
}

func appWebOfferVariant(base appWebProductVariant, offer map[string]any) appWebProductVariant {
	v := base
	v.Images = append([]appWebProductImage(nil), base.Images...)
	if sku := appLDText(offer["sku"]); sku != "" {
		v.SKU, v.ID = sku, sku
	}
	price := offer["price"]
	currency := appLDText(offer["priceCurrency"])
	if price == nil {
		for _, spec := range appLDList(offer["priceSpecification"]) {
			if s, ok := spec.(map[string]any); ok && s["price"] != nil {
				price, currency = s["price"], firstNonEmpty(currency, appLDText(s["priceCurrency"]))
				break
			}
		}
	}
	text := strings.ReplaceAll(appLDText(price), ",", "")
	if amount, err := strconv.ParseFloat(text, 64); err == nil && amount >= 0 {
		v.Price = &appWebPrice{Amount: amount, Currency: currency, Formatted: strings.TrimSpace(fmt.Sprintf("%.2f %s", amount, currency))}
	}
	if availability := appLDText(offer["availability"]); availability != "" {
		word := availability[strings.LastIndex(availability, "/")+1:]
		in := word == "InStock" || word == "LimitedAvailability" || word == "OnlineOnly" || word == "InStoreOnly" || word == "PreSale"
		v.Availability = &appWebAvailability{InStock: in, Text: appLDWords(word)}
	}
	if condition := appLDText(offer["itemCondition"]); condition != "" {
		word := condition[strings.LastIndex(condition, "/")+1:]
		v.Condition = strings.ToLower(strings.TrimSuffix(word, "Condition"))
	}
	return v
}

// appLDWords is InStock as "In stock".
func appLDWords(word string) string {
	var out []rune
	for i, r := range word {
		if i > 0 && r >= 'A' && r <= 'Z' {
			out = append(out, ' ', r+'a'-'A')
		} else {
			out = append(out, r)
		}
	}
	return string(out)
}
