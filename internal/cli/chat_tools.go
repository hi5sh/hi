package cli

// What a model can do in a chat: search the web and read a page here,
// make pages and remember (chat_pages.go), and run code (chat_box.go).
// hi does each on this machine; the page shows each, with its sources.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// The tools a person turns on and off.
const (
	chatToolWeb    = "web"
	chatToolCode   = "code"
	chatToolPages  = "pages"
	chatToolMemory = "memory"
)

// toolsFor are the tools of a turn: those that are on, and that the
// machine has.
func (s *chatServer) toolsFor(turn *chatTurn, ask chatAsk) []chatTool {
	if !turn.model.Tools {
		return nil
	}
	var tools []chatTool
	if slices.Contains(ask.Tools, chatToolWeb) {
		tools = append(tools, chatWebTools(turn)...)
	}
	if slices.Contains(ask.Tools, chatToolPages) {
		tools = append(tools, chatPageTools(turn)...)
	}
	if slices.Contains(ask.Tools, chatToolMemory) {
		tools = append(tools, chatMemoryTools()...)
	}
	if slices.Contains(ask.Tools, chatToolCode) && !turn.config.NoCode {
		if _, _, err := detectBoxEngine(); err == nil {
			tools = append(tools, s.codeTool(turn.person.ID, ask.Chat))
		}
	}
	return tools
}

// chatSource is a page an answer used.
type chatSource struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
}

const chatPageText = 40_000 // letters of a page that a model gets

// chatLinks are the addresses a turn may read: those in the person's own
// messages, and those a search or a page brought. A page with bad
// instructions can't have the model carry the chat away in an address it
// made up.
type chatLinks struct {
	mu    sync.Mutex
	known map[string]bool
}

var chatLinkPattern = regexp.MustCompile(`https?://[^\s<>"'\]\x60]+`)

func chatPlainLink(link string) string {
	parsed, err := url.Parse(strings.TrimRight(link, ".,;:!?)*_"))
	if err != nil || parsed.Host == "" || parsed.Scheme != "http" && parsed.Scheme != "https" || parsed.User != nil {
		return ""
	}
	parsed.Fragment, parsed.Host = "", strings.ToLower(parsed.Host)
	if parsed.Path == "" {
		parsed.Path = "/"
	}
	return parsed.String()
}

func (l *chatLinks) learn(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, link := range chatLinkPattern.FindAllString(text, 5000) {
		if plain := chatPlainLink(link); plain != "" {
			l.known[plain] = true
		}
	}
}

func (l *chatLinks) has(link string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.known[chatPlainLink(link)]
}

// chatMessageTexts are the texts of a role's messages.
func chatMessageTexts(messages []map[string]any, roles ...string) []string {
	var texts []string
	for _, message := range messages {
		role, _ := message["role"].(string)
		if !slices.Contains(roles, role) {
			continue
		}
		switch content := message["content"].(type) {
		case string:
			texts = append(texts, content)
		case []any:
			for _, part := range content {
				if one, ok := part.(map[string]any); ok {
					if text, ok := one["text"].(string); ok {
						texts = append(texts, text)
					}
				}
			}
		}
	}
	return texts
}

func chatObject(required []string, fields map[string]any) map[string]any {
	return map[string]any{"type": "object", "properties": fields, "required": required, "additionalProperties": false}
}

func chatText(about string) map[string]any {
	return map[string]any{"type": "string", "description": about}
}

func chatWebTools(turn *chatTurn) []chatTool {
	links := &chatLinks{known: map[string]bool{}}
	for _, text := range chatMessageTexts(turn.messages, "user", "tool") {
		links.learn(text)
	}
	return []chatTool{{
		Name:  "web_search",
		About: "Search the web. Use it for what may have changed since you were trained, and for facts you aren't sure of. The words you search for leave the organization: never put names of colleagues, customers, or anything confidential in them. Cite what you use as Markdown links to its address.",
		Args:  chatObject([]string{"query"}, map[string]any{"query": chatText("The words to search for, as in a search engine")}),
		Do: func(ctx context.Context, args json.RawMessage) (string, any, error) {
			var ask struct {
				Query string `json:"query"`
			}
			if json.Unmarshal(args, &ask) != nil || strings.TrimSpace(ask.Query) == "" {
				return "", nil, errors.New("give a query")
			}
			ask.Query = clipRunes(strings.TrimSpace(ask.Query), 400)
			if stops, warns := chatCheckText(turn.config, []string{ask.Query}); len(stops)+len(warns) > 0 {
				chatNoteMatches(turn.person.ID, chatForSearch, append(stops, warns...))
				return "", nil, errors.New("the query has " + chatFoundWords(append(stops, warns...)) + " in it, and wasn't sent")
			}
			sources, err := chatSearch(ctx, turn, ask.Query)
			if err != nil {
				return "", nil, err
			}
			if len(sources) == 0 {
				return "Nothing was found. Try other words.", []chatSource{}, nil
			}
			var b strings.Builder
			shown := []chatSource{}
			for i, source := range sources {
				links.learn(source.URL)
				fmt.Fprintf(&b, "%d. %s\n%s\n%s\n\n", i+1, source.Title, source.URL, clipRunes(source.Text, 1500))
				shown = append(shown, chatSource{URL: source.URL, Title: source.Title, Text: clipRunes(source.Text, 200)})
			}
			return b.String(), shown, nil
		},
	}, {
		Name:  "read_page",
		About: "Read a page on the web, as Markdown. Only an address that the person wrote, that a search found, or that is on a page you read.",
		Args:  chatObject([]string{"url"}, map[string]any{"url": chatText("The page's address")}),
		Do: func(ctx context.Context, args json.RawMessage) (string, any, error) {
			var ask struct {
				URL string `json:"url"`
			}
			if json.Unmarshal(args, &ask) != nil {
				return "", nil, errors.New("give a url")
			}
			link := chatPlainLink(ask.URL)
			if link == "" {
				return "", nil, errors.New("that isn't a web address")
			}
			if !links.has(link) {
				return "", nil, errors.New("this address is neither in the person's messages nor in a search's results, so it isn't opened; ask the person for it, or search")
			}
			page, err := chatReadPage(ctx, link)
			if err != nil {
				return "", nil, err
			}
			links.learn(page.Text)
			text := clipRunes(page.Text, chatPageText)
			if len(text) < len(page.Text) {
				text += "\n\n[the page goes on]"
			}
			return "# " + page.Title + "\n" + link + "\n\n" + text, []chatSource{{URL: link, Title: page.Title}}, nil
		},
	}}
}

// chatReadPage reads a public page: through the web box, else by hi
// itself.
var chatReadPage = chatReadPageLive

func chatReadPageLive(ctx context.Context, link string) (chatSource, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	parsed, err := url.Parse(link)
	if err != nil {
		return chatSource{}, err
	}
	ips, err := boxLookupIP(ctx, parsed.Hostname())
	if err != nil || len(ips) == 0 {
		return chatSource{}, fmt.Errorf("%s has no address", parsed.Hostname())
	}
	if slices.ContainsFunc(ips, boxPrivateIP) {
		return chatSource{}, errors.New("this address is inside the org's network, which web reading never opens")
	}
	if answer, _ := appWebAskLocal(ctx, "/v2/scrape", map[string]any{"url": link, "formats": []string{"markdown"}, "onlyMainContent": true}); answer != nil {
		page, _ := answer.body["data"].(map[string]any)
		text, _ := page["markdown"].(string)
		meta, _ := page["metadata"].(map[string]any)
		title, _ := meta["title"].(string)
		if strings.TrimSpace(text) != "" {
			return chatSource{URL: link, Title: firstNonEmpty(title, parsed.Host), Text: text}, nil
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return chatSource{}, err
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; hi-chat)")
	request.Header.Set("Accept", "text/html, text/plain, application/json;q=0.8")
	response, err := chatWebClient.Do(request)
	if err != nil {
		return chatSource{}, errors.New("the page can't be reached")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return chatSource{}, errors.New("the site answered " + response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 5<<20))
	if err != nil {
		return chatSource{}, errors.New("the page broke off")
	}
	kind := response.Header.Get("Content-Type")
	switch {
	case strings.Contains(kind, "html"):
		return chatSource{URL: link, Title: firstNonEmpty(chatHTMLTitle(data), parsed.Host), Text: knowledgeHTMLText(data, nil)}, nil
	case strings.HasPrefix(kind, "text/"), strings.Contains(kind, "json"), strings.Contains(kind, "xml"):
		return chatSource{URL: link, Title: parsed.Host, Text: string(data)}, nil
	}
	return chatSource{}, fmt.Errorf("this is %s, not a page", firstNonEmpty(kind, "a file"))
}

// chatWebClient reaches public addresses only, also after a redirect.
var chatWebClient = &http.Client{Timeout: 40 * time.Second, Transport: &http.Transport{
	DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		return boxPublicDialer(nil)(ctx, network, address)
	},
	TLSHandshakeTimeout: 15 * time.Second,
	DisableKeepAlives:   true,
}}

var chatTitlePattern = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

func chatHTMLTitle(page []byte) string {
	if match := chatTitlePattern.FindSubmatch(page); match != nil {
		return clipRunes(strings.Join(strings.Fields(knowledgeHTMLText(match[1], nil)), " "), 200)
	}
	return ""
}

// chatSearch searches the web: with the org's own Firecrawl key when an
// admin chose one, else through OpenRouter, paid with the chat's key and
// counted for the person.
var chatSearch = func(ctx context.Context, turn *chatTurn, query string) ([]chatSource, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if turn.config.Search != "" {
		return chatSearchFirecrawl(ctx, turn, query)
	}
	return chatSearchOpenRouter(ctx, turn, query)
}

// chatSearchFirecrawl asks Firecrawl's search. Its credits aren't
// dollars, so it counts as a call without a cost.
func chatSearchFirecrawl(ctx context.Context, turn *chatTurn, query string) ([]chatSource, error) {
	key, err := vaultSharedValue(turn.config.Search)
	if err != nil {
		return nil, errors.New("the web can't be searched: " + err.Error())
	}
	var answer struct {
		Data struct {
			Web []struct {
				URL   string `json:"url"`
				Title string `json:"title"`
				Text  string `json:"description"`
			} `json:"web"`
		} `json:"data"`
	}
	if _, err := chatSearchPost(ctx, appFirecrawlUpstream+"/v2/search", key, map[string]any{"query": query, "limit": 8}, &answer); err != nil {
		return nil, err
	}
	turn.note(chatUse{Person: turn.person.ID, For: chatForSearch, Model: "web search"})
	sources := []chatSource{}
	for _, one := range answer.Data.Web {
		if link := chatPlainLink(one.URL); link != "" {
			sources = append(sources, chatSource{URL: link, Title: firstNonEmpty(one.Title, link), Text: one.Text})
		}
	}
	return sources, nil
}

// chatSearchModel only carries OpenRouter's search: its own answer is
// thrown away, so it is a cheap one.
const chatSearchModel = "mistralai/mistral-5-nano"

// chatSearchOpenRouter uses OpenRouter's web plugin, which searches once
// for the words it gets, and gives the pages it found beside an answer.
// Its newer tool leaves it to the model whether to search at all.
func chatSearchOpenRouter(ctx context.Context, turn *chatTurn, query string) ([]chatSource, error) {
	key, err := chatOpenRouterKey(turn.config)
	if err != nil {
		return nil, errors.New("the web can't be searched: " + err.Error())
	}
	var answer struct {
		Choices []struct {
			Message struct {
				Annotations []struct {
					Citation struct {
						URL     string `json:"url"`
						Title   string `json:"title"`
						Content string `json:"content"`
					} `json:"url_citation"`
				} `json:"annotations"`
			} `json:"message"`
		} `json:"choices"`
	}
	call, err := chatSearchPost(ctx, chatOpenRouterURL()+"/chat/completions", key, map[string]any{"model": chatSearchModel, "max_tokens": 16,
		"plugins":  []any{map[string]any{"id": "web", "engine": "exa", "max_results": 6}},
		"messages": []any{map[string]any{"role": "user", "content": query}}}, &answer)
	if err != nil {
		return nil, err
	}
	turn.spent += call.USD
	turn.note(chatUse{Person: turn.person.ID, For: chatForSearch, Model: "web search", In: call.In, Out: call.Out, USD: call.USD})
	sources := []chatSource{}
	if len(answer.Choices) == 0 {
		return sources, nil
	}
	for _, one := range answer.Choices[0].Message.Annotations {
		if link := chatPlainLink(one.Citation.URL); link != "" {
			sources = append(sources, chatSource{URL: link, Title: firstNonEmpty(one.Citation.Title, link), Text: one.Citation.Content})
		}
	}
	return sources, nil
}

// chatSearchPost asks a search, and says what the call used.
func chatSearchPost(ctx context.Context, link, key string, ask map[string]any, into any) (modelCall, error) {
	var call modelCall
	data, _ := json.Marshal(ask)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, link, bytes.NewReader(data))
	if err != nil {
		return call, err
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	response, err := chatHTTP.Do(request)
	if err != nil {
		return call, errors.New("the search didn't answer")
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil || response.StatusCode != http.StatusOK {
		return call, errors.New("the search said: " + clipRunes(qErrorMessage(body), 200))
	}
	var object map[string]any
	if json.Unmarshal(body, &object) == nil {
		modelUsageFrom(object, &call)
	}
	if json.Unmarshal(body, into) != nil {
		return call, errors.New("the search's answer can't be read")
	}
	return call, nil
}
