package cli

// The chat's page: built from helper/chat (React, assistant-ui) when hi
// is released, and in the binary. Nothing of it comes from another
// address.

import (
	"fmt"
	"net/http"
	"path"
	"strings"

	hi "github.com/hi5sh/hi"
)

// chatPagePolicy is what the page may do: its own scripts alone, no
// picture or connection of another address. The frames it shows are its
// own, and those of the person's apps.
const chatPagePolicy = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; worker-src 'self'; frame-src 'self'%s; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; manifest-src 'self'"

func (s *chatServer) pageRoutes(mux *http.ServeMux) {
	page := func(w http.ResponseWriter, r *http.Request) {
		data, err := hi.ChatPage.ReadFile("helper/chat/dist/index.html")
		if err != nil {
			http.Error(w, "the page isn't in this hi", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Security-Policy", fmt.Sprintf(chatPagePolicy, chatAppFrames(r)))
		w.Header().Set("X-Frame-Options", "DENY")
		w.Write(data)
	}
	mux.HandleFunc("GET /{$}", page)
	mux.HandleFunc("GET /c/{id}", page)  // a chat's own address
	mux.HandleFunc("GET /connect", page) // where a terminal is let in
	mux.HandleFunc("GET /apps/open", s.openApp)
	mux.HandleFunc("GET /assets/{file}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("file")
		data, err := hi.ChatPage.ReadFile("helper/chat/dist/assets/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		kind := map[string]string{".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".woff2": "font/woff2", ".svg": "image/svg+xml", ".wasm": "application/wasm"}[path.Ext(name)]
		w.Header().Set("Content-Type", firstNonEmpty(kind, "application/octet-stream"))
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // its name has its hash
		if zipped, err := hi.ChatPage.ReadFile("helper/chat/dist/assets/" + name + ".gz"); err == nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Add("Vary", "Accept-Encoding")
			data = zipped
		}
		w.Write(data)
	})
	mux.HandleFunc("GET /licenses.txt", func(w http.ResponseWriter, r *http.Request) {
		data, _ := hi.ChatPage.ReadFile("helper/chat/dist/licenses.txt")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(data)
	})
	mux.HandleFunc("GET /talk-mic.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(hi.TalkMicScript)
	})
	font := func(name string, data []byte) {
		mux.HandleFunc("GET /"+name, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "font/woff2")
			w.Header().Set("Cache-Control", appAssetCache("font/woff2"))
			w.Write(data)
		})
	}
	font("geist.woff2", hi.AppFontSans)
	font("geist-mono.woff2", hi.AppFontMono)
}
