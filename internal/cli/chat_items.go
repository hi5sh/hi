package cli

// What the chat keeps for a person (hi_chat.md, Encryption): boxes that
// their browser locked, by kind and id. The server knows how large one is
// and when it came, and no more. An answer that finished without the
// person is in their inbox, locked with their public key.

import (
	"crypto/sha256"
	"encoding/hex"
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
// whether a list of them brings the boxes themselves along.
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

// chatRev is a box's version: its hash, so a change made on an older copy
// is seen.
func chatRev(box []byte) string {
	sum := sha256.Sum256(box)
	return hex.EncodeToString(sum[:12])
}

type chatItem struct {
	ID   string    `json:"id"`
	Rev  string    `json:"rev,omitempty"`
	At   time.Time `json:"at"`
	Size int64     `json:"size"`
	Data []byte    `json:"data,omitempty"`
}

// chatItemList is a person's things of one kind.
func chatItemList(person, kind string, data bool) []chatItem {
	entries, _ := os.ReadDir(chatItemDir(person, kind))
	list := []chatItem{}
	for _, entry := range entries {
		if !chatIDPattern.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		item := chatItem{ID: entry.Name(), At: info.ModTime().UTC(), Size: info.Size()}
		if data {
			box, err := os.ReadFile(chatItemPath(person, kind, entry.Name()))
			if err != nil {
				continue
			}
			item.Data, item.Rev = box, chatRev(box)
		}
		list = append(list, item)
	}
	return list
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
	return total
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

// chatPutItem keeps a box. was is the version it changes: "" makes a new
// one, and any other must be the one that is there.
func chatPutItem(person, kind, id string, box []byte, was string) (string, error) {
	unlock, err := chatItemLock(person)
	if err != nil {
		return "", err
	}
	defer unlock()
	path := chatItemPath(person, kind, id)
	now, err := os.ReadFile(path)
	switch {
	case err == nil && (was == "" || chatRev(now) != was):
		if chatRev(now) == chatRev(box) {
			return was, nil // the same, sent again
		}
		return "", errChatChanged
	case errors.Is(err, fs.ErrNotExist) && was != "":
		return "", errChatGone
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	if grows := int64(len(box) - len(now)); grows > 0 && !chatHasRoom(person, grows) {
		return "", errChatFull
	}
	if now == nil {
		// Lists are read whole, so there is an end to how long they are.
		if there, _ := os.ReadDir(filepath.Dir(path)); len(there) >= chatKinds[kind].count {
			return "", errChatFull
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	return chatRev(box), writeFileAtomic(path, box, 0o600)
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

// chatDeliver locks something for a person who isn't there, and puts it
// in their inbox.
func chatDeliver(person chatPerson, id string, plain []byte) error {
	if person.Lock == nil {
		return errors.New("they have no key to lock it with")
	}
	box, err := chatSealTo(person.Lock.Public, plain, chatAbout(person.ID, chatInbox, id))
	if err != nil {
		return err
	}
	unlock, err := chatItemLock(person.ID)
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.MkdirAll(chatItemDir(person.ID, chatInbox), 0o700); err != nil {
		return err
	}
	return writeFileAtomic(chatItemPath(person.ID, chatInbox, id), box, 0o600)
}

// ---------------------------------------------------------------------------
// the routes

// itemRoutes are the person's own things: only their own session, open,
// gets to them.
func (s *chatServer) itemRoutes(mux *http.ServeMux) {
	kindOf := func(w http.ResponseWriter, r *http.Request) (kind, id string, ok bool) {
		kind, id = r.PathValue("kind"), r.PathValue("id")
		if _, known := chatKinds[kind]; !known || id != "" && !chatIDPattern.MatchString(id) {
			replyError(w, http.StatusNotFound, errChatGone)
			return "", "", false
		}
		return kind, id, true
	}
	mux.HandleFunc("GET /api/items/{kind}", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		if kind, _, ok := kindOf(w, r); ok {
			replyJSON(w, http.StatusOK, chatItemList(who.person.ID, kind, chatKinds[kind].list))
		}
	}))
	mux.HandleFunc("GET /api/items/{kind}/{id}", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		kind, id, ok := kindOf(w, r)
		if !ok {
			return
		}
		box, err := os.ReadFile(chatItemPath(who.person.ID, kind, id))
		if err != nil {
			replyError(w, http.StatusNotFound, errChatGone)
			return
		}
		chatSendBox(w, box)
	}))
	mux.HandleFunc("PUT /api/items/{kind}/{id}", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		kind, id, ok := kindOf(w, r)
		if !ok {
			return
		}
		if !s.wholeBody(w, r, who.person.ID, chatKinds[kind].most, "this is too large to keep") {
			return
		}
		box, _ := io.ReadAll(r.Body)
		// A page that sends something readable has a bug, and the server
		// doesn't keep it: every box starts with its version.
		if len(box) < 29 || box[0] != chatBoxVersion {
			replyError(w, http.StatusBadRequest, errors.New("only locked things are kept"))
			return
		}
		rev, err := chatPutItem(who.person.ID, kind, id, box, strings.Trim(r.Header.Get("If-Match"), `"`))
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
	mux.HandleFunc("DELETE /api/items/{kind}/{id}", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		if kind, id, ok := kindOf(w, r); ok && id != "" {
			chatDone(w, chatDropItem(who.person.ID, kind, id))
		}
	}))
	mux.HandleFunc("GET /api/inbox", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		replyJSON(w, http.StatusOK, chatItemList(who.person.ID, chatInbox, false))
	}))
	mux.HandleFunc("GET /api/inbox/{id}", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		id := r.PathValue("id")
		if !chatIDPattern.MatchString(id) {
			replyError(w, http.StatusNotFound, errChatGone)
			return
		}
		box, err := os.ReadFile(chatItemPath(who.person.ID, chatInbox, id))
		if err != nil {
			replyError(w, http.StatusNotFound, errChatGone)
			return
		}
		chatSendBox(w, box)
	}))
	mux.HandleFunc("DELETE /api/inbox/{id}", s.opened(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		if id := r.PathValue("id"); chatIDPattern.MatchString(id) {
			chatDone(w, chatDropItem(who.person.ID, chatInbox, id))
		}
	}))
}

func chatSendBox(w http.ResponseWriter, box []byte) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("ETag", `"`+chatRev(box)+`"`)
	w.Write(box)
}

// chatDone answers a change that has nothing more to say.
func chatDone(w http.ResponseWriter, err error) {
	if err != nil {
		replyError(w, http.StatusInternalServerError, err)
		return
	}
	replyJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
