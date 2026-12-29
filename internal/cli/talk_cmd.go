package cli

// hi server talk, and the same on the admin page: Server → Chat → Talk.

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"text/tabwriter"
	"time"
)

const talkUsage = `hi server talk is the voice: a person talks with a chat, or with the coder on an
app's dev page, and can show it their screen. The voice passes on what they ask for.

  hi server talk                       On or off, the model, and this month in minutes and dollars
  hi server talk on [--who admins|all] Turn it on: for the server's owner and admins, to try it, or for everyone
                                       who has the chat or a dev page
  hi server talk off                   Turn it off; talks that run end within a minute
  hi server talk model [<model> | default]
                                       The live model, through OpenRouter
  hi server talk limit <dollars>|off|default
                                       Dollars a month for each person on the dev pages. In the chat, its own limits count.

The person's voice, and their screen when they show it, go to OpenRouter and the model's
maker. The page says so before the first time. hi keeps neither of them.`

func serverTalkCommand(args []string, stdout io.Writer) error {
	if adminOrgDir() == "" {
		return errors.New("this machine has no server: Talk is the server's (hi server init)")
	}
	say := func(change talkChange) error {
		text, err := talkDo(change, adminActor())
		if err == nil {
			fmt.Fprintln(stdout, text)
		}
		return err
	}
	if len(args) == 0 {
		return talkStatusCommand(stdout)
	}
	rest := args[1:]
	switch args[0] {
	case "help", "--help", "-h":
		fmt.Fprintln(stdout, talkUsage)
		return nil
	case "on":
		who := firstNonEmpty(loadTalkConfig().Who, talkWhoAdmins)
		if len(rest) == 2 && rest[0] == "--who" {
			who = rest[1]
		} else if len(rest) > 0 {
			return usageError{talkUsage}
		}
		if who == "off" {
			return usageError{talkUsage}
		}
		return say(talkChange{Who: &who})
	case "off":
		off := "off"
		return say(talkChange{Who: &off})
	case "model":
		if len(rest) == 0 {
			for _, m := range talkModels {
				fmt.Fprintf(stdout, "%s  %s, from %s\n", m.ID, m.Name, m.To)
			}
			return nil
		}
		if len(rest) == 1 {
			return say(talkChange{Model: &rest[0]})
		}
	case "limit":
		if len(rest) == 1 {
			return say(talkChange{Most: &rest[0]})
		}
	}
	return usageError{talkUsage}
}

func talkStatusCommand(stdout io.Writer) error {
	view := talkViewOf(time.Now())
	fmt.Fprintf(stdout, "Talk is %s.\n", view.WhoText)
	fmt.Fprintf(stdout, "Model     %s, from %s, through OpenRouter\n", view.ModelName, view.To)
	limit := "no limit"
	if view.Most > 0 {
		limit = formatDollars(view.Most) + " a month for each person"
	}
	fmt.Fprintf(stdout, "Dev pages %s\n", limit)
	if len(view.People) == 0 {
		fmt.Fprintln(stdout, "Nobody has talked this month.")
		return nil
	}
	table := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "\nWHO\tWHERE\tMINUTES\tCOST\tLAST")
	for _, one := range view.People {
		fmt.Fprintf(table, "%s\t%s\t%d\t%s\t%s\n", one.Name, one.Place, one.Minutes, formatDollars(one.USD), one.Last)
	}
	return table.Flush()
}

type talkView struct {
	Who       string              `json:"who"` // off, admins, all
	WhoText   string              `json:"who_text"`
	Model     string              `json:"model"`
	ModelName string              `json:"model_name"`
	To        string              `json:"to"`
	Models    []map[string]string `json:"models"`
	Most      float64             `json:"most"`
	Month     string              `json:"month"`
	People    []talkPersonUse     `json:"people"`
}

func talkViewOf(month time.Time) talkView {
	config := loadTalkConfig()
	view := talkView{Who: firstNonEmpty(config.Who, "off"), WhoText: talkWhoWords(config.Who), Model: config.model(), Most: config.most(), Month: chatMonth(month), People: talkPeopleUse(talkUses(month))}
	view.ModelName, view.To = talkModelName(view.Model)
	for _, m := range talkModels {
		view.Models = append(view.Models, map[string]string{"id": m.ID, "name": m.Name + ", from " + m.To})
	}
	return view
}

func (s *adminServer) talkAdminRoutes(mux *http.ServeMux, signedIn func(func(http.ResponseWriter, *http.Request, adminPerson)) http.HandlerFunc) {
	mux.HandleFunc("GET /api/talk", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		month := time.Now()
		if asked, err := time.Parse("2006-01", r.URL.Query().Get("month")); err == nil {
			month = asked
		}
		replyJSON(w, http.StatusOK, talkViewOf(month))
	}))
	mux.HandleFunc("POST /api/talk", signedIn(func(w http.ResponseWriter, r *http.Request, admin adminPerson) {
		var change talkChange
		if err := decodeBody(r, 16<<10, &change); err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		if !admin.Org && !admin.Owner {
			replyError(w, http.StatusForbidden, errors.New("the server's owner and admins change Talk"))
			return
		}
		text, err := talkDo(change, admin.Name)
		if err != nil {
			replyError(w, http.StatusBadRequest, err)
			return
		}
		replyJSON(w, http.StatusOK, map[string]any{"text": text, "view": talkViewOf(time.Now())})
	}))
}
