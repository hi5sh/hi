package cli

// What comes from the web into a chat: which addresses may be opened, the
// pictures that a page has, and a file itself (hi_chat_apps.md, release
// 0).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

const (
	chatFetchMost    = 25 << 20
	chatPicturesMost = 60 // of one page, that a model is told of
)

// chatLinks are the addresses a turn may read: those in the person's own
// messages, those a search or a page brought, and every page of a site
// that the person named. A page with bad instructions can't have the model
// carry the chat away in an address it made up.
type chatLinks struct {
	mu    sync.Mutex
	known map[string]bool
	sites map[string]bool // without www.
}

// newChatLinks begins with what the chat's messages have.
func newChatLinks(messages []map[string]any) *chatLinks {
	l := &chatLinks{known: map[string]bool{}, sites: map[string]bool{}}
	for _, text := range chatMessageTexts(messages, "user", "tool") {
		l.learn(text)
	}
	for _, site := range chatNamedSites(messages) {
		l.sites[site] = true
	}
	return l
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

// has says whether an address may be opened. On a site that the person
// named, any page may, but none with something after a ?: that part could
// carry words of the chat along.
func (l *chatLinks) has(link string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	plain := chatPlainLink(link)
	if l.known[plain] {
		return true
	}
	parsed, err := url.Parse(plain)
	return err == nil && plain != "" && parsed.Port() == "" && parsed.RawQuery == "" && len(parsed.Path) <= 200 && l.sites[strings.TrimPrefix(parsed.Hostname(), "www.")]
}

// chatSitePattern is a site as people write it: corp.example, or
// www.corp.example/products. What is before and after it is looked at in
// chatNamedSites.
var chatSitePattern = regexp.MustCompile(`(?i)(https?://)?((?:[\pL\pN](?:[\pL\pN-]{0,61}[\pL\pN])?\.)+\pL{2,24})(/[^\s<>"'\]\x60]*)?`)

// chatFileEndings are names of files that look like a site.
var chatFileEndings = []string{"pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "csv", "tsv", "txt", "md", "rtf", "json", "xml", "yaml", "yml", "toml", "ini", "log", "html", "htm", "css", "js", "jsx", "ts", "tsx", "mjs", "py", "go", "rs", "java", "rb", "php", "sh", "sql", "png", "jpg", "jpeg", "gif", "webp", "svg", "zip", "gz", "mp3", "mp4", "mov", "wav", "exe", "env", "lock"}

// chatPutInFiles is what came with a message as a file: not the person's
// own words.
var chatPutInFiles = regexp.MustCompile(`(?s)<file name="(?:.*</file>|.*)`)

// chatNamedSites are the sites that the person named in their own words:
// by name alone, or by the address of its first page. The address of
// another page names that page only.
func chatNamedSites(messages []map[string]any) []string {
	var sites []string
	for _, text := range chatMessageTexts(messages, "user") {
		text = chatPutInFiles.ReplaceAllString(text, " ")
		for _, at := range chatSitePattern.FindAllStringSubmatchIndex(text, 500) {
			before, after := text[:at[0]], text[at[1]:]
			if strings.HasPrefix(after, "@") || strings.HasPrefix(after, ":") && len(after) > 1 && after[1] >= '0' && after[1] <= '9' || before != "" && strings.ContainsAny(before[len(before)-1:], "@/.-_:\\") {
				continue // an email address, or a part of something else
			}
			full, place := at[2] >= 0, ""
			if at[6] >= 0 {
				place = strings.TrimRight(text[at[6]:at[7]], ".,;:!?)*_/")
			}
			site := strings.TrimPrefix(strings.ToLower(text[at[4]:at[5]]), "www.")
			if full && place != "" || slices.Contains(chatFileEndings, site[strings.LastIndex(site, ".")+1:]) || slices.Contains(sites, site) {
				continue
			}
			sites = append(sites, site)
		}
	}
	return sites
}

// ---------------------------------------------------------------------------
// the pictures of a page

// chatPagePictures are the pictures a page shows, as lines for a model:
// their addresses, and what they are of. The text of a page has none.
func chatPagePictures(page []byte, base string) string {
	root, err := html.Parse(bytes.NewReader(page))
	from, fromErr := url.Parse(base)
	if err != nil || fromErr != nil {
		return ""
	}
	var lines []string
	seen := map[string]bool{}
	add := func(link, about string) {
		link = strings.TrimSpace(link)
		if link == "" || strings.HasPrefix(link, "data:") || len(lines) >= chatPicturesMost {
			return
		}
		parsed, err := from.Parse(link)
		if err != nil {
			return
		}
		plain := chatPlainLink(parsed.String())
		if plain == "" || seen[plain] {
			return
		}
		seen[plain] = true
		lines = append(lines, strings.TrimSpace("- "+plain+" "+clipRunes(strings.Join(strings.Fields(about), " "), 120)))
	}
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			of := map[string]string{}
			for _, attribute := range node.Attr {
				of[attribute.Key] = attribute.Val
			}
			switch node.Data {
			case "base":
				if next, err := from.Parse(of["href"]); err == nil && of["href"] != "" {
					from = next
				}
			case "meta":
				if of["property"] == "og:image" {
					add(of["content"], "the page's own picture")
				}
			case "img":
				// A page often shows a placeholder until the picture is seen.
				add(firstNonEmpty(chatLargest(firstNonEmpty(of["data-srcset"], of["srcset"])), of["data-src"], of["data-lazy-src"], of["src"]), of["alt"])
			case "source":
				if node.Parent != nil && node.Parent.Data == "picture" {
					break // its img says the same
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	if len(lines) == 0 {
		return ""
	}
	return "\n\nPictures on this page (fetch_file brings one into the chat):\n" + strings.Join(lines, "\n")
}

// chatLargest is the largest picture of a srcset, but no wider than a
// screen needs.
func chatLargest(set string) string {
	best, width := "", 0
	for _, one := range regexp.MustCompile(`,\s+`).Split(set, -1) {
		fields := strings.Fields(one)
		if len(fields) == 0 {
			continue
		}
		wide := 1
		if len(fields) > 1 {
			fmt.Sscanf(fields[1], "%d", &wide)
		}
		if best == "" || wide > width && wide <= 2000 {
			best, width = fields[0], wide
		}
	}
	return best
}

// ---------------------------------------------------------------------------
// a file

type chatWebFile struct {
	Name, Kind string
	Data       []byte
}

// chatFetchFile fetches a public file. It asks as a page of the same site
// would: many sites give their pictures to nobody else.
var chatFetchFile = func(ctx context.Context, link string) (chatWebFile, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return chatWebFile{}, errors.New("that isn't a web address")
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; hi-chat)")
	request.Header.Set("Accept", "image/png, image/jpeg, image/webp, image/gif, image/svg+xml, */*;q=0.5")
	request.Header.Set("Referer", request.URL.Scheme+"://"+request.URL.Host+"/")
	response, err := chatWebClient.Do(request)
	if err != nil {
		return chatWebFile{}, errors.New("the file can't be reached")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return chatWebFile{}, errors.New("the site answered " + response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, chatFetchMost+1))
	switch {
	case err != nil:
		return chatWebFile{}, errors.New("the file broke off")
	case len(data) > chatFetchMost:
		return chatWebFile{}, fmt.Errorf("the file is larger than %d MB", chatFetchMost>>20)
	case len(data) == 0:
		return chatWebFile{}, errors.New("the file is empty")
	}
	kind, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if kind == "" || kind == "application/octet-stream" || kind == "binary/octet-stream" {
		kind, _, _ = mime.ParseMediaType(http.DetectContentType(data))
	}
	if kind == "text/html" {
		return chatWebFile{}, errors.New("this is a page, not a file: read_page reads it")
	}
	name, _ := url.PathUnescape(path.Base(response.Request.URL.EscapedPath()))
	return chatWebFile{Name: name, Kind: kind, Data: data}, nil
}

// chatPictureEndings are the endings of what a page can show.
var chatPictureEndings = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif", "image/svg+xml": ".svg", "image/avif": ".avif"}

var chatOddInName = regexp.MustCompile(`[^\pL\pN._ -]+`)

// chatFileName is a file's name in the chat: a plain one, with the ending
// of what it is.
func chatFileName(name, kind string) string {
	name = strings.Trim(chatOddInName.ReplaceAllString(path.Base(strings.ReplaceAll(name, `\`, "/")), "-"), " .-")
	ending := chatPictureEndings[kind]
	if ending == "" && path.Ext(name) == "" {
		if all, _ := mime.ExtensionsByType(kind); len(all) > 0 {
			ending = all[0]
		}
	}
	had := strings.ToLower(path.Ext(name))
	if ending != "" && had != ending && !(ending == ".jpg" && had == ".jpeg") {
		if len(had) > 1 && len(had) <= 5 {
			name = name[:len(name)-len(had)]
		}
		name += ending
	}
	base := strings.TrimRight(strings.TrimSuffix(name, path.Ext(name)), " .-")
	return firstNonEmpty(clipRunes(base, 60), "file") + path.Ext(name)
}

// fetchTool brings a file into the chat: the person sees it, a page can
// show it, and code finds it in /work.
func (s *chatServer) fetchTool(turn *chatTurn, links *chatLinks, chat string) chatTool {
	taken := map[string]string{} // by name, its address
	return chatTool{
		Name:  "fetch_file",
		About: "Fetch a picture or another file from the web into this chat. The person sees it and can download it, run_code finds it in /work, and a page you make shows a picture with src=\"chat:<its name>\". Only an address that the person wrote, that a search found, or that is on a page you read; read_page lists a page's pictures. At most 25 MB.",
		Args: chatObject([]string{"url"}, map[string]any{
			"url":  chatText("The file's address"),
			"name": chatText("A short name for it, as red-lamp.jpg; without one it keeps its own"),
		}),
		Do: func(ctx context.Context, args json.RawMessage) (string, any, error) {
			var ask struct {
				URL  string `json:"url"`
				Name string `json:"name"`
			}
			if json.Unmarshal(args, &ask) != nil {
				return "", nil, errors.New("give a url")
			}
			link := chatPlainLink(ask.URL)
			if link == "" {
				return "", nil, errors.New("that isn't a web address")
			}
			if !links.has(link) {
				return "", nil, errChatUnknownLink
			}
			file, err := chatFetchFile(ctx, link)
			if err != nil {
				return "", nil, err
			}
			name := chatFileName(firstNonEmpty(ask.Name, file.Name), file.Kind)
			for n := 2; taken[name] != "" && taken[name] != link; n++ {
				ending := path.Ext(name)
				name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ending), n, ending)
			}
			taken[name] = link
			if err := s.boxes.hold(turn.person.ID, chat, name, file.Data); err != nil {
				return "", nil, err
			}
			text := fmt.Sprintf("%s is in the chat (%s, %s).", name, file.Kind, formatDataSize(int64(len(file.Data))))
			if chatPictureEndings[file.Kind] != "" {
				text += fmt.Sprintf(" In a page: <img src=\"chat:%s\" alt=\"…\">", name)
			}
			return text, map[string]any{"files": []chatBoxFile{{Name: name, Size: int64(len(file.Data))}}, "from": link}, nil
		},
	}
}

var errChatUnknownLink = errors.New("this address is neither in the person's messages nor in what a search or a page brought, so it isn't opened; ask the person for it, or search")
