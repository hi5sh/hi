package cli

// The web reader, release 3: Firecrawl Local in a box of its own on the
// machine (hi-web), the ladder's second step. The relay asks it first for
// a scrape or a map it can serve; a page it can't read, a site that
// refuses it, or a price without the page's structured data goes to
// Firecrawl Cloud, as before. Local reads cost no credits.
//
// Local reads from this machine's own address, so a shop shows it the
// prices of this machine's country: it serves an app only when the
// app's country is one the admin says this machine reads (hi server
// firecrawl --local-countries).
//
// Spec: docs/specs/approved/hi_web_reader.md.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// appWebLocalURL is the web box's API on this machine; tests replace it.
var appWebLocalURL = func() string {
	if !machineFirecrawl().Local {
		return ""
	}
	return "http://127.0.0.1:" + appWebLocalPortText
}

const (
	appWebLocalPort     = 3102
	appWebLocalPortText = "3102"
)

// appWebLocalTokenPath is the web box's token, which a request to it
// carries: it answers on a port every process on the machine reaches.
func appWebLocalTokenPath() string { return filepath.Join(appsDir(), "web", "token") }

// appWebLocalFormats are the formats Local makes; product hi makes
// from the page's HTML.
var appWebLocalFormats = []string{"markdown", "html", "rawHtml", "links", "product"}

// appWebLocalAnswer is Local's answer, as the app gets it.
type appWebLocalAnswer struct {
	body map[string]any
}

func (a *appWebLocalAnswer) page() int {
	data, _ := a.body["data"].(map[string]any)
	meta, _ := data["metadata"].(map[string]any)
	status, _ := meta["statusCode"].(float64)
	return int(status)
}

// appWebLocalFits says why Local can't serve the read, or "".
func appWebLocalFits(path string, body map[string]any, config appConfig) string {
	if path != "/v2/scrape" && path != "/v2/map" {
		return "only scrape and map are read locally"
	}
	country := config.webCountry()
	if location, ok := body["location"].(map[string]any); ok {
		if c, ok := location["country"].(string); ok {
			country = strings.ToUpper(c)
		}
	}
	if country != "" && !slices.Contains(machineFirecrawl().localCountries(), country) {
		return "this machine doesn't read pages as a visitor from " + country
	}
	if path == "/v2/scrape" {
		formats, ok := body["formats"].([]any)
		if body["formats"] != nil && !ok {
			return "formats isn't a list"
		}
		for _, format := range formats {
			name, _ := format.(string)
			if object, ok := format.(map[string]any); ok {
				name, _ = object["type"].(string)
			}
			if !slices.Contains(appWebLocalFormats, name) {
				return "the " + name + " format is made only by Firecrawl Cloud"
			}
		}
	}
	return ""
}

// appWebWantsProduct is whether a scrape asks for the product format.
func appWebWantsProduct(body map[string]any) bool {
	formats, _ := body["formats"].([]any)
	for _, format := range formats {
		if format == "product" {
			return true
		}
		if object, ok := format.(map[string]any); ok && object["type"] == "product" {
			return true
		}
	}
	return false
}

// appWebTryLocal reads the page through Local; nil and why when Local
// can't serve it, so the cloud does.
func appWebTryLocal(ctx context.Context, path string, body map[string]any, config appConfig) (*appWebLocalAnswer, string) {
	base := appWebLocalURL()
	if base == "" {
		return nil, ""
	}
	if why := appWebLocalFits(path, body, config); why != "" {
		return nil, why
	}
	// Local's own request: what it makes, and the HTML for a product.
	product := path == "/v2/scrape" && appWebWantsProduct(body)
	local := map[string]any{}
	for key, value := range body {
		switch key {
		case "location", "maxAge", "proxy", "storeInCache", "zeroDataRetention", "lockdown":
		case "formats":
			var formats []any
			list, _ := value.([]any) // null, or not a list: no formats
			for _, format := range list {
				if format != "product" {
					if object, ok := format.(map[string]any); !ok || object["type"] != "product" {
						formats = append(formats, format)
					}
				}
			}
			local[key] = formats
		default:
			local[key] = value
		}
	}
	asked := map[string]bool{}
	if formats, ok := local["formats"].([]any); ok {
		for _, f := range formats {
			if s, ok := f.(string); ok {
				asked[s] = true
			}
		}
	}
	if product && !asked["rawHtml"] {
		formats, _ := local["formats"].([]any)
		local["formats"] = append(formats, "rawHtml")
	}
	if product && len(asked) == 0 {
		// Only the product: no markdown to make.
		local["formats"] = []any{"rawHtml"}
	}
	result, why := appWebAskLocal(ctx, path, local)
	if result == nil || path != "/v2/scrape" {
		return result, why
	}
	page, _ := result.body["data"].(map[string]any)
	if product {
		raw, _ := page["rawHtml"].(string)
		found := appWebProductOf(raw)
		if found == nil {
			return nil, "the page has no price in its structured data"
		}
		page["product"] = found
		if !asked["rawHtml"] {
			delete(page, "rawHtml")
		}
	}
	if meta, ok := page["metadata"].(map[string]any); ok {
		meta["creditsUsed"] = 0
	}
	return result, ""
}

// appWebAskLocal asks the web box itself; nil and why when it couldn't
// read the page, and nil and "" on a machine that has none.
func appWebAskLocal(ctx context.Context, path string, body map[string]any) (*appWebLocalAnswer, string) {
	base := appWebLocalURL()
	if base == "" {
		return nil, ""
	}
	data, _ := json.Marshal(body)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(data))
	if err != nil {
		return nil, err.Error()
	}
	request.Header.Set("Content-Type", "application/json")
	if token, err := os.ReadFile(appWebLocalTokenPath()); err == nil {
		request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	}
	response, err := appWebLocalClient.Do(request)
	if err != nil {
		return nil, "Firecrawl Local didn't answer: " + err.Error()
	}
	defer response.Body.Close()
	text, err := io.ReadAll(io.LimitReader(response.Body, appWebMaxAnswer))
	if err != nil || response.StatusCode != http.StatusOK {
		return nil, "Firecrawl Local answered " + response.Status
	}
	var answer map[string]any
	if json.Unmarshal(text, &answer) != nil || answer["success"] != true {
		return nil, "Firecrawl Local couldn't read it"
	}
	result := &appWebLocalAnswer{body: answer}
	if path != "/v2/scrape" {
		return result, ""
	}
	page, _ := answer["data"].(map[string]any)
	if page == nil {
		return nil, "Firecrawl Local gave no page"
	}
	if blocked, _ := page["blocked"].(bool); blocked {
		return nil, "the site refused this machine"
	}
	// A refusal is the cloud's to try; a page that isn't there isn't.
	switch status := result.page(); {
	case status == 401 || status == 403 || status == 407 || status == 429 || status >= 500:
		return nil, "the site answered this machine " + http.StatusText(status)
	}
	return result, ""
}

var appWebLocalClient = &http.Client{Timeout: 90 * time.Second}

func (f appsFirecrawl) localCountries() []string {
	if len(f.LocalCountries) > 0 {
		return f.LocalCountries
	}
	return nil
}
