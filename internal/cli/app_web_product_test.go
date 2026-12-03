package cli

import "testing"

// A shop's JSON-LD becomes Firecrawl's product format: a Product's
// offers, a ProductGroup's variants, @graph, AggregateOffer, and a page
// without a price gives nothing.
func TestAppWebProductOf(t *testing.T) {
	page := `<html><head><script type="application/ld+json">{"@context":"https://schema.org","@graph":[{"@type":"WebSite","name":"Shop"},
{"@type":"Product","name":"Lash Serum &amp; Brow","brand":{"@type":"Brand","name":"UKLASH"},"sku":"UK-3","gtin13":"5060613230008",
"image":["https://shop.example.com/a.jpg"],"offers":[{"@type":"Offer","price":"24.99","priceCurrency":"GBP","availability":"https://schema.org/InStock","itemCondition":"https://schema.org/NewCondition"},
{"@type":"Offer","sku":"UK-1","price":12,"priceCurrency":"GBP","availability":"http://schema.org/OutOfStock"}]}]}</script></head></html>`
	p := appWebProductOf(page)
	if p == nil || p.Title != "Lash Serum & Brow" || p.Brand != "UKLASH" || len(p.Variants) != 2 {
		t.Fatalf("%+v", p)
	}
	a, b := p.Variants[0], p.Variants[1]
	if a.Price.Amount != 24.99 || a.Price.Currency != "GBP" || !a.Availability.InStock || a.Condition != "new" || a.GTIN != "5060613230008" || len(a.Images) != 1 {
		t.Fatalf("%+v %+v", a, a.Price)
	}
	if b.SKU != "UK-1" || b.Price.Amount != 12 || b.Availability.InStock || b.Availability.Text != "Out of stock" {
		t.Fatalf("%+v", b)
	}
	group := `<script type='application/ld+json'>[{"@type":"ProductGroup","name":"Serum","hasVariant":[{"@type":"Product","name":"Serum 1ml","sku":"S1","offers":{"@type":"Offer","price":"9.50","priceCurrency":"EUR"}},{"@type":"Product","name":"Serum 3ml","sku":"S3","offers":{"@type":"Offer","price":"19.00","priceCurrency":"EUR"}}]}]</script>`
	if p := appWebProductOf(group); p == nil || len(p.Variants) != 2 || p.Variants[1].Title != "Serum 3ml" || p.Variants[1].Price.Amount != 19 {
		t.Fatalf("%+v", p)
	}
	sized := `<script type="application/ld+json">{"@type":"Product","name":"Serum","size":["1ml","3ml"],"offers":[{"@type":"Offer","price":"20.00","priceCurrency":"GBP"},{"@type":"Offer","price":"39.00","priceCurrency":"GBP"}]}</script>`
	if p := appWebProductOf(sized); p == nil || p.Variants[0].Title != "Serum 1ml" || p.Variants[1].Title != "Serum 3ml" {
		t.Fatalf("%+v", p)
	}
	aggregate := `<script type="application/ld+json">{"@type":["Product"],"name":"X","offers":{"@type":"AggregateOffer","lowPrice":"7","highPrice":"9","priceCurrency":"SEK"}}</script>`
	if p := appWebProductOf(aggregate); p == nil || p.Variants[0].Price.Amount != 7 {
		t.Fatalf("%+v", p)
	}
	for _, none := range []string{
		`<script type="application/ld+json">{"@type":"Product","name":"No price"}</script>`,
		`<script type="application/ld+json">{not json</script>`,
		`<html>no data</html>`,
	} {
		if p := appWebProductOf(none); p != nil {
			t.Fatalf("%s: %+v", none, p)
		}
	}
}
