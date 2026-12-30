package cli

// What the page does around a question (helper/chat/src/store.js), in Go: what
// a chat's model hears of its person and project, the chat's files for the
// code, and keeping an answer in its chat. It is for hi chat in a terminal,
// and for other programs at the door (door_chat.go).

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

func chatRefusedWith(err error, status int) (chatAnswerError, bool) {
	var refused chatAnswerError
	return refused, errors.As(err, &refused) && refused.status == status
}

// changeDoc changes a chat's messages, on top of what others changed
// meanwhile. change says whether there is something to keep.
func (c *chatClient) changeDoc(ctx context.Context, id string, fresh bool, change func(*chatDocument) bool) error {
	for tries := 0; ; tries++ {
		doc := chatDocument{V: 1}
		rev, err := c.load(ctx, "chat", id, &doc)
		if _, none := chatRefusedWith(err, http.StatusNotFound); err != nil && !(fresh && none) {
			return err
		}
		if doc.Messages == nil {
			doc.Messages = map[string]*chatMessage{}
		}
		if !change(&doc) {
			return nil
		}
		_, err = c.save(ctx, "chat", id, rev, doc)
		refused, changed := chatRefusedWith(err, http.StatusConflict)
		if !changed || tries > 3 {
			return err
		}
		if gone, _ := refused.body["gone"].(bool); gone {
			return errors.New("the chat was deleted meanwhile")
		}
	}
}

// changeMeta changes what the list of chats knows of one, from the copy that
// is there. The page may change it at the same time.
func (c *chatClient) changeMeta(ctx context.Context, id, rev string, meta chatMeta, change func(*chatMeta)) (chatMeta, string, error) {
	for tries := 0; ; tries++ {
		change(&meta)
		saved, err := c.save(ctx, "meta", id, rev, meta)
		if _, changed := chatRefusedWith(err, http.StatusConflict); !changed || tries > 3 {
			return meta, saved, err
		}
		meta = chatMeta{}
		if rev, err = c.load(ctx, "meta", id, &meta); err != nil {
			return meta, rev, err
		}
	}
}

// ---------------------------------------------------------------------------
// what the model hears

// chatProjectMost is how many letters of a project's files go along with a
// question.
const chatProjectMost = 60000

// about is what every chat gets of its person: their own words about
// themselves, what is remembered, and the project's instructions and files.
func (c *chatClient) about(ctx context.Context, project, question string) string {
	var parts []string
	var settings struct {
		About  string `json:"about"`
		Memory *bool  `json:"memory"`
	}
	c.load(ctx, "settings", "settings", &settings)
	if text := strings.TrimSpace(settings.About); text != "" {
		parts = append(parts, "What the person says about themselves and how to answer:\n"+text)
	}
	if settings.Memory == nil || *settings.Memory {
		var items []struct {
			Value struct {
				Text string `json:"text"`
			} `json:"value"`
		}
		var notes []string
		if c.call(ctx, http.MethodGet, "/api/items/memory", nil, &items) == nil {
			for _, item := range items {
				if item.Value.Text != "" {
					notes = append(notes, "- "+item.Value.Text)
				}
			}
		}
		if len(notes) > 0 {
			parts = append(parts, "What you remember about them from other chats:\n"+strings.Join(notes, "\n"))
		}
	}
	var in struct {
		Name         string `json:"name"`
		Instructions string `json:"instructions"`
		Files        []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"files"`
	}
	if project == "" {
		return strings.Join(parts, "\n\n")
	}
	if _, err := c.load(ctx, "project", project, &in); err != nil {
		return strings.Join(parts, "\n\n")
	}
	if text := strings.TrimSpace(in.Instructions); text != "" {
		parts = append(parts, "This chat is in the project “"+in.Name+"”. Its instructions:\n"+text)
	}
	if len(in.Files) > 0 {
		var pieces []chatPiece
		var names []string
		for _, file := range in.Files {
			var texts []string
			c.load(ctx, "index", file.ID, &texts)
			for _, text := range texts {
				pieces = append(pieces, chatPiece{file.Name, text})
			}
			names = append(names, file.Name)
		}
		chosen, whole := chatPick(pieces, question, chatProjectMost)
		lines := []string{"The project's files:"}
		if !whole {
			lines[0] = "The project has these files: " + strings.Join(names, ", ") + ". The parts that fit the question best:"
		}
		now := ""
		for _, piece := range chosen {
			if piece.file != now {
				now = piece.file
				lines = append(lines, "", "## "+now)
			}
			lines = append(lines, piece.text)
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	return strings.Join(parts, "\n\n")
}

// chatPiece is a piece of a project's file.
type chatPiece struct{ file, text string }

var chatWordPattern = regexp.MustCompile(`[\p{L}\p{N}]{2,}`)

func chatWordsOf(text string) []string {
	return chatWordPattern.FindAllString(strings.ToLower(text), -1)
}

// chatPick gives the pieces that fit a question best, in their order, up to
// most letters: pick in helper/chat/src/chat.js.
func chatPick(pieces []chatPiece, question string, most int) (chosen []chatPiece, whole bool) {
	total := 0
	for _, piece := range pieces {
		total += len([]rune(piece.text))
	}
	if total <= most {
		return pieces, true
	}
	asked := slices.Compact(slices.Sorted(slices.Values(chatWordsOf(question))))
	counts, seen := make([]map[string]float64, len(pieces)), map[string]float64{}
	for i, piece := range pieces {
		counts[i] = map[string]float64{}
		for _, word := range chatWordsOf(piece.file + " " + piece.text) {
			counts[i][word]++
		}
		for _, word := range asked {
			if counts[i][word] > 0 {
				seen[word]++
			}
		}
	}
	mean := float64(total) / float64(len(pieces))
	scores, order := make([]float64, len(pieces)), make([]int, len(pieces))
	for i, piece := range pieces {
		order[i] = i
		for _, word := range asked {
			if n := counts[i][word]; n > 0 {
				rare := math.Log(1 + (float64(len(pieces))-seen[word]+0.5)/(seen[word]+0.5))
				scores[i] += rare * n * 2.2 / (n + 1.2*(0.25+0.75*float64(len([]rune(piece.text)))/mean))
			}
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		switch {
		case scores[a] > scores[b]:
			return -1
		case scores[a] < scores[b]:
			return 1
		}
		return 0
	})
	used, take := 0, []int{}
	for _, i := range order {
		if used += len([]rune(pieces[i].text)); used > most {
			break
		}
		take = append(take, i)
	}
	slices.Sort(take)
	for _, i := range take {
		chosen = append(chosen, pieces[i])
	}
	return chosen, false
}

// ---------------------------------------------------------------------------
// files

func (c *chatClient) file(ctx context.Context, id string) ([]byte, error) {
	data, _, err := c.answered(c.request(ctx, http.MethodGet, "/api/items/file/"+id, nil, ""))
	return data, err
}

func (c *chatClient) putFile(ctx context.Context, path string, data []byte) error {
	_, _, err := c.answered(c.request(ctx, http.MethodPut, path, bytes.NewReader(data), "application/octet-stream"))
	return err
}

// dataURL is a picture as a model takes it, "" when it isn't there any more.
func (c *chatClient) dataURL(ctx context.Context, part chatMessagePart) string {
	if part.File == "" {
		return part.URL
	}
	data, err := c.file(ctx, part.File)
	if err != nil {
		return ""
	}
	return "data:" + firstNonEmpty(part.Mime, "image/png") + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// giveFiles puts a chat's files where its code runs. Those that are there
// already aren't sent again.
func (c *chatClient) giveFiles(ctx context.Context, chat string, branch []*chatMessage) error {
	files := map[string]chatMessagePart{}
	for _, message := range branch {
		for _, part := range message.Parts {
			if part.T == "file" || part.T == "image" {
				files[part.Name] = part
			}
		}
	}
	if len(files) == 0 {
		return nil
	}
	var there struct{ Files []string }
	if err := c.call(ctx, http.MethodGet, "/api/box/"+chat, nil, &there); err != nil {
		return err
	}
	for name, part := range files {
		if slices.Contains(there.Files, name) {
			continue
		}
		data := []byte(part.Text)
		if part.File != "" {
			var err error
			if data, err = c.file(ctx, part.File); err != nil {
				continue // it was deleted
			}
		} else if part.Text == "" {
			_, coded, _ := strings.Cut(part.URL, ",")
			data, _ = base64.StdEncoding.DecodeString(coded)
		}
		clean := strings.Map(func(r rune) rune {
			if r == '/' || r < ' ' {
				return ' '
			}
			return r
		}, name)
		if err := c.putFile(ctx, "/api/box/"+chat+"/files/"+url.PathEscape(clean), data); err != nil {
			return err
		}
	}
	return nil
}

// keepMade keeps the files that code made with the chat: its box is gone soon.
func (c *chatClient) keepMade(ctx context.Context, parts []chatMessagePart) {
	for i, part := range parts {
		var data map[string]any
		if part.T != "tool" || json.Unmarshal(part.Data, &data) != nil {
			continue
		}
		files, _ := data["files"].([]any)
		for _, one := range files {
			file, _ := one.(map[string]any)
			coded, _ := file["data"].(string)
			if coded == "" {
				continue
			}
			content, err := base64.StdEncoding.DecodeString(coded)
			if err != nil {
				continue
			}
			if id := newChatID(); c.putFile(ctx, "/api/items/file/"+id, content) == nil {
				file["file"] = id
			}
			delete(file, "data")
		}
		if len(files) > 0 {
			parts[i].Data, _ = json.Marshal(data)
		}
	}
}

// ---------------------------------------------------------------------------
// answers

// chatLeft is an answer that no page kept yet, as the inbox has it.
type chatLeft struct {
	What   string      `json:"what"` // answer, or job
	Run    string      `json:"run"`
	Chat   string      `json:"chat"`
	Parent string      `json:"parent"`
	Model  string      `json:"model"`
	At     time.Time   `json:"at"`
	Events []chatEvent `json:"events"`
	// Of a job, which begins a chat of its own.
	Job   string `json:"job"`
	Title string `json:"title"`
	Task  string `json:"task"`
}

// keepAnswer puts an answer in its chat, with the files that code made, and
// what its model was to remember. A page may do it at the same time: it is the
// same message then.
func (c *chatClient) keepAnswer(ctx context.Context, left chatLeft) error {
	parts, use := chatPartsOf(left.Events)
	if len(parts) == 0 {
		parts = []chatMessagePart{{T: "error", Why: "stopped"}}
	}
	answer := &chatMessage{ID: left.Run, Parent: left.Parent, Role: "assistant", At: left.At, Model: left.Model, Parts: parts, Use: use}
	var meta chatMeta
	rev, err := c.load(ctx, "meta", left.Chat, &meta)
	_, none := chatRefusedWith(err, http.StatusNotFound)
	switch {
	case none && left.What != "job":
		return nil // the chat was deleted: nobody waits for it
	case err != nil && !none:
		return err
	case none:
		meta = chatMeta{Title: firstNonEmpty(left.Title, "A job"), Made: left.At, Model: left.Model, Job: left.Job}
	}
	added := false
	var first *chatMessage
	err = c.changeDoc(ctx, left.Chat, none, func(doc *chatDocument) bool {
		if doc.Messages[answer.ID] != nil {
			return false
		}
		if none {
			question := &chatMessage{ID: left.Run[:min(24, len(left.Run))] + "question", Role: "user", At: left.At, Parts: []chatMessagePart{{T: "text", Text: left.Task}}}
			doc.Messages[question.ID], doc.Head, answer.Parent = question, question.ID, question.ID
		}
		if !added {
			c.keepMade(ctx, parts)
			added = true
		}
		if doc.Messages[answer.Parent] == nil {
			answer.Parent = doc.Head
		}
		doc.Messages[answer.ID] = answer
		if doc.Head == answer.Parent || doc.Head == "" {
			doc.Head = answer.ID
		}
		if branch := doc.branch(); len(branch) > 0 {
			first = branch[0]
		}
		return true
	})
	if err != nil || !added {
		return err
	}
	for i, part := range parts {
		var args struct{ Text string }
		if part.T == "tool" && part.Name == "remember" && part.Done && part.Why == "" && json.Unmarshal(part.Args, &args) == nil && args.Text != "" {
			// As the page names it, so that it is kept once.
			c.save(ctx, "memory", fmt.Sprintf("%.28s%04d", left.Run+"0000", i), "", map[string]any{"text": args.Text, "at": left.At, "chat": left.Chat})
		}
	}
	title := ""
	if meta.Untitled && first != nil && answer.text() != "" {
		title = c.title(ctx, left.Model, first.text(), answer.text())
	}
	_, _, err = c.changeMeta(ctx, left.Chat, rev, meta, func(meta *chatMeta) {
		meta.Changed, meta.Unread = time.Now().UTC(), true
		if title != "" && meta.Untitled {
			meta.Title, meta.Untitled = title, false
		}
	})
	return err
}

// title is a name for a chat, from its first words, or "".
func (c *chatClient) title(ctx context.Context, model, question, answer string) string {
	var named struct {
		Title string `json:"title"`
	}
	c.call(ctx, http.MethodPost, "/api/title", map[string]any{"model": model, "text": "Question: " + clipRunes(question, 1000) + "\n\nAnswer: " + clipRunes(answer, 600)}, &named)
	return named.Title
}
