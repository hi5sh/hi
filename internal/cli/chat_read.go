package cli

// Word, Excel and PowerPoint files as text, for the page. The browser
// reads PDFs, pictures and text by itself; these three it sends here, and
// nothing of them is kept.

import (
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const chatFileMost = 40 << 20

// chatReading keeps the memory in bounds: these files are zips, and grow.
var chatReading = make(chan struct{}, 3)

func (s *chatServer) readRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/read", s.signedIn(func(w http.ResponseWriter, r *http.Request, who chatAsker) {
		if !s.wholeBody(w, r, who.person.ID, chatFileMost, "the file is larger than 40 MB") {
			return
		}
		select {
		case chatReading <- struct{}{}:
			defer func() { <-chatReading }()
		case <-time.After(30 * time.Second):
			replyError(w, http.StatusServiceUnavailable, errors.New("others are having files read; try again in a moment"))
			return
		}
		data, _ := io.ReadAll(r.Body)
		text, err := chatOfficeText(r.URL.Query().Get("kind"), data)
		if err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		replyJSON(w, http.StatusOK, map[string]string{"text": text})
	}))
}

// chatOfficeText reads an office file. hi's readers take a path; the file
// is in memory (/run/user), under no name once it is open there.
func chatOfficeText(kind string, data []byte) (text string, err error) {
	defer func() {
		if recover() != nil {
			text, err = "", errors.New("this file can't be read")
		}
	}()
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = chatSocketDir()
	}
	file, err := os.CreateTemp(dir, "hi-chat-*")
	if err != nil {
		return "", errors.New("the server has no room to read files now")
	}
	defer file.Close()
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		return "", errors.New("the server has no room to read files now")
	}
	var pages []string
	switch kind {
	case "docx":
		text, err = knowledgeDOCXText(file.Name(), nil)
	case "xlsx":
		pages, err = knowledgeXLSXPages(file.Name())
	case "pptx":
		pages, err = knowledgePPTXPages(file.Name(), nil)
	default:
		return "", errors.New("only Word, Excel and PowerPoint files are read here")
	}
	if err != nil {
		return "", errors.New("this file can't be read: " + err.Error())
	}
	return firstNonEmpty(text, strings.Join(pages, "\n\n")), nil
}
