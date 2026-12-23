package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The page in a part's frame on the board can fail to come, as while the
// app restarts: the browser shows a grey page of its own there, and tells
// the dev page nothing. The board asks here whether the app answers, and
// loads the frame again when it does (canvas.js, checkInside).

// appCanvasAnswer is what the app says on the machine for one page.
type appCanvasAnswer struct {
	Up bool `json:"up"`
	// Page says the page has hi's script, so the board hears from it when
	// it is there: an HTML page, with no sign-in of hi's in front.
	Page bool `json:"page"`
}

// canvasAnswer asks a slot's app for a page, on its own port.
func (b *appBroker) canvasAnswer(ctx context.Context, slot, page string) (appCanvasAnswer, error) {
	if slot != appSlotPreview && slot != appSlotProduction {
		return appCanvasAnswer{}, fmt.Errorf("%q isn't the preview or production", slot)
	}
	address, err := url.Parse(page)
	if err != nil || address.IsAbs() || address.Host != "" || !strings.HasPrefix(address.Path, "/") {
		return appCanvasAnswer{}, errors.New("say which page: ?path=/orders")
	}
	state, ok := loadAppSlot(b.team, slot)
	if !ok || state.HostPort == 0 {
		return appCanvasAnswer{}, nil
	}
	address.Scheme, address.Host, address.Fragment = "http", fmt.Sprintf("127.0.0.1:%d", state.HostPort), ""
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address.String(), nil)
	if err != nil {
		return appCanvasAnswer{}, err
	}
	request.Header.Set("Accept", "text/html,application/xhtml+xml")
	response, err := appDevWebClient.Do(request)
	if err != nil {
		return appCanvasAnswer{}, nil
	}
	response.Body.Close()
	html := strings.HasPrefix(strings.ToLower(response.Header.Get("Content-Type")), "text/html")
	return appCanvasAnswer{Up: true, Page: response.StatusCode == http.StatusOK && html && !b.usersOn(slot)}, nil
}

func (b *appBroker) devCanvasAnswersRoute(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error)) {
	mux.HandleFunc("GET "+appDevPagePrefix+"api/canvas/answers", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		answer, err := b.canvasAnswer(r.Context(), r.URL.Query().Get("slot"), r.URL.Query().Get("path"))
		if err != nil {
			failure(w, http.StatusBadRequest, err)
			return
		}
		reply(w, http.StatusOK, answer)
	})
}
