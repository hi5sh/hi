package cli

// What the chat keeps for a person, by kind and id: JSON that their page
// wrote, and files. Each is encrypted on disk (chat_vault.go). An answer
// that finished without the person is in their inbox.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// chatKinds are the kinds of things kept, each with its largest size, and
// whether a list of them brings the things themselves along.
var chatKinds = map[string]struct {
	most  int64
	list  bool
	count int // how many
}{
	"meta":     {64 << 10, true, 20000},  // a chat's title, project, and dates
	"chat":     {32 << 20, false, 20000}, // its messages
	"file":     {64 << 20, false, 50000}, // a file or picture in a chat or project
	"project":  {1 << 20, true, 500},
	"index":    {64 << 20, false, 10000}, // a project's files, cut up for searching
	"memory":   {256 << 10, true, 1000},
	"prompt":   {256 << 10, true, 500},
	"settings": {64 << 10, true, 20},
}

const (
	chatInbox = "inbox"
	// chatQuota is the most a person may keep.
	chatQuota = 5 << 30
)

func chatItemDir(person, kind string) string {
	return filepath.Join(chatPersonDir(person), "items", kind)
}
func chatItemPath(person, kind, id string) string {
	return filepath.Join(chatItemDir(person, kind), id)
}

// chatRev is a thing's version: its hash, so a change made on an older copy
// is seen.
func chatRev(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:12])
}

type chatItem struct {
	ID   string    `json:"id"`
	Rev  string    `json:"rev,omitempty"`
	At   time.Time `json:"at"`
	Size int64     `json:"size"`
	// Value is what the page wrote, in a list that brings it along.
	Value json.RawMessage `json:"value,omitempty"`
}

// chatReadItem is one thing of a person.
func chatReadItem(person, kind, id string) ([]byte, error) {
	data, err := chatReadSealed(chatItemPath(person, kind, id), person+"\x00"+kind+"\x00"+id)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errChatGone
	}
	return data, err
}

func chatWriteItem(person, kind, id string, data []byte) error {
	return chatWriteSealed(chatItemPath(person, kind, id), person+"\x00"+kind+"\x00"+id, data)
}

// chatItemList is a person's things of one kind. One that can't be read
// takes only itself out of the list, and is the error.
func chatItemList(person, kind string, values bool) ([]chatItem, error) {
	entries, _ := os.ReadDir(chatItemDir(person, kind))
	list := []chatItem{}
	var unread error
	for _, entry := range entries {
		if !chatIDPattern.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		item := chatItem{ID: entry.Name(), At: info.ModTime().UTC(), Size: info.Size()}
		if values {
			data, err := chatReadItem(person, kind, entry.Name())
			if err != nil {
				if !errors.Is(err, errChatGone) {
					unread = err
				}
				continue
			}
			item.Value, item.Rev = data, chatRev(data)
		}
		list = append(list, item)
	}
	return list, unread
}

// chatUsed is how much a person keeps, in bytes.
func chatUsed(person string) int64 {
	var total int64
	filepath.WalkDir(filepath.Join(chatPersonDir(person), "items"), func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Type().IsRegular() {
			if info, err := entry.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total + chatAppsUsed(person)
}

// chatRoom remembers what each person keeps, so that not every small change
// counts all their files; each minute it does.
var chatRoom = struct {
	sync.Mutex
	of map[string]chatRoomOf // by the person's folder
}{of: map[string]chatRoomOf{}}

type chatRoomOf struct {
	used int64
	at   time.Time
}

// chatHasRoom says whether a person may keep so much more, and counts it.
func chatHasRoom(person string, grows int64) bool {
	chatRoom.Lock()
	defer chatRoom.Unlock()
	dir := chatPersonDir(person)
	room, ok := chatRoom.of[dir]
	if !ok || time.Since(room.at) > time.Minute || room.used+grows > chatQuota {
		room = chatRoomOf{chatUsed(person), time.Now()}
	}
	if fits := room.used+grows <= chatQuota; !fits {
		return false
	}
	room.used += grows
	chatRoom.of[dir] = room
	return true
}

var (
	errChatChanged = errors.New("this was changed somewhere else meanwhile")
	errChatGone    = errors.New("this isn't there any more")
	errChatFull    = errors.New("your chats have no room left: delete some with large files")
)

// chatPutItem keeps a thing. was is the version it changes: "" makes a new
// one, and any other must be the one that is there.
func chatPutItem(person, kind, id string, data []byte, was string) (string, error) {
	unlock, err := chatItemLock(person)
	if err != nil {
		return "", err
	}
	defer unlock()
	now, err := chatReadItem(person, kind, id)
	fresh := errors.Is(err, errChatGone)
	switch {
	case err == nil && (was == "" || chatRev(now) != was):
		if chatRev(now) == chatRev(data) {
			return chatRev(data), nil // the same, sent again
		}
		return "", errChatChanged
	case fresh && was != "":
		return "", errChatGone
	case err != nil && !fresh:
		return "", err
	}
	if grows := int64(len(data) - len(now)); grows > 0 && !chatHasRoom(person, grows) {
		return "", errChatFull
	}
	if fresh {
		// Lists are read whole, so there is an end to how long they are.
		if there, _ := os.ReadDir(chatItemDir(person, kind)); len(there) >= chatKinds[kind].count {
			return "", errChatFull
		}
	}
	return chatRev(data), chatWriteItem(person, kind, id, data)
}

func chatDropItem(person, kind, id string) error {
	unlock, err := chatItemLock(person)
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.Remove(chatItemPath(person, kind, id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func chatItemLock(person string) (func(), error) {
	if _, err := os.Stat(chatPersonPath(person)); err != nil {
		return nil, errors.New("the chat doesn't know this person any more")
	}
	return lockFile(filepath.Join(chatPersonDir(person), ".items.lock"))
}

// chatDeliver puts something in the inbox of a person who isn't there.
func chatDeliver(person, id string, data []byte) error {
	unlock, err := chatItemLock(person)
	if err != nil {
		return err
	}
	defer unlock()
	return chatWriteItem(person, chatInbox, id, data)
}

// ---------------------------------------------------------------------------
// the routes

// itemRoutes are the person's own things: only their own session gets to
// them.
func (s *chatServer) itemRoutes(mux *http.ServeMux) {
	kindOf := func(w http.ResponseWriter, r *http.Request) (kind, id string, ok bool) {
		kind, id = r.PathValue("kind"), r.PathValue("id")
		if _, known := chatKinds[kind]; !known || id != "" && !chatIDPattern.MatchString(id) {
			replyError(w, http.StatusNotFound, errChatGone)
			return "", "", false
		}
		return kind, id, true
	}
	mux.HandleFunc("GET /api/items/{kind}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		if kind, _, ok := kindOf(w, r); ok {
			s.sendList(w, who.person.ID, kind, chatKinds[kind].list)
		}
	}))
	mux.HandleFunc("GET /api/items/{kind}/{id}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		kind, id, ok := kindOf(w, r)
		if !ok {
			return
		}
		s.sendItem(w, who.person.ID, kind, id)
	}))
	mux.HandleFunc("PUT /api/items/{kind}/{id}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		kind, id, ok := kindOf(w, r)
		if !ok {
			return
		}
		if !s.wholeBody(w, r, who.person.ID, chatKinds[kind].most, "this is too large to keep") {
			return
		}
		data, _ := io.ReadAll(r.Body)
		if kind != "file" && !json.Valid(data) {
			replyError(w, http.StatusBadRequest, errors.New("the page sent something that can't be read: reload it"))
			return
		}
		rev, err := chatPutItem(who.person.ID, kind, id, data, strings.Trim(r.Header.Get("If-Match"), `"`))
		switch {
		case errors.Is(err, errChatChanged), errors.Is(err, errChatGone):
			replyJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "gone": errors.Is(err, errChatGone)})
		case errors.Is(err, errChatFull):
			replyError(w, http.StatusInsufficientStorage, err)
		case err != nil:
			replyError(w, http.StatusInternalServerError, err)
		default:
			replyJSON(w, http.StatusOK, map[string]string{"rev": rev})
		}
	}))
	mux.HandleFunc("DELETE /api/items/{kind}/{id}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		if kind, id, ok := kindOf(w, r); ok && id != "" {
			chatDone(w, chatDropItem(who.person.ID, kind, id))
		}
	}))
	mux.HandleFunc("GET /api/inbox", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		s.sendList(w, who.person.ID, chatInbox, false)
	}))
	mux.HandleFunc("GET /api/inbox/{id}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		id := r.PathValue("id")
		if !chatIDPattern.MatchString(id) {
			replyError(w, http.StatusNotFound, errChatGone)
			return
		}
		s.sendItem(w, who.person.ID, chatInbox, id)
	}))
	mux.HandleFunc("DELETE /api/inbox/{id}", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		if id := r.PathValue("id"); chatIDPattern.MatchString(id) {
			chatDone(w, chatDropItem(who.person.ID, chatInbox, id))
		}
	}))
}

func (s *chatServer) sendList(w http.ResponseWriter, person, kind string, values bool) {
	list, err := chatItemList(person, kind, values)
	if err != nil {
		s.logf("a list of someone's (%s) isn't whole: %v", kind, err)
	}
	replyJSON(w, http.StatusOK, list)
}

// sendItem answers with one thing. A file is what someone put in a chat,
// perhaps a web page: it is only ever a download.
func (s *chatServer) sendItem(w http.ResponseWriter, person, kind, id string) {
	data, err := chatReadItem(person, kind, id)
	if errors.Is(err, errChatGone) {
		replyError(w, http.StatusNotFound, err)
		return
	} else if err != nil {
		s.logf("reading what someone keeps: %v", err)
		replyError(w, http.StatusInternalServerError, errors.New("this can't be read; tell the IT team"))
		return
	}
	header := w.Header()
	header.Set("Content-Type", "application/json")
	if kind == "file" {
		header.Set("Content-Type", "application/octet-stream")
		header.Set("Content-Disposition", "attachment")
		header.Set("Content-Security-Policy", "sandbox; default-src 'none'")
	}
	header.Set("Cache-Control", "no-store")
	header.Set("ETag", `"`+chatRev(data)+`"`)
	w.Write(data)
}

// chatDone answers a change that has nothing more to say.
func chatDone(w http.ResponseWriter, err error) {
	if err != nil {
		replyError(w, http.StatusInternalServerError, err)
		return
	}
	replyJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
