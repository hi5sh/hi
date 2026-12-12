package cli

// The dev page's Cost view: what the app's model calls cost through hi, by
// month, day, part and model (hi_model_spend.md), read only; the budget is
// the machine's admins', on the admin page. And what each Slack channel the
// app records cost its memory (hi_slack_ingest.md).

import (
	"net/http"
	"sort"
	"time"
)

// appMemorySpend is what the app's memory cost in a month (YYYY-MM): its
// Hindsight's model calls ("memory", the lead's own memory too), the
// files written out for it ("slack-memory"), and the pages the reader
// wrote out ("knowledge-pages").
func appMemorySpend(team, month string) float64 {
	usd := 0.0
	for _, row := range appModelSpend(team, month).ByWho {
		if row.Name == "memory" || row.Name == "slack-memory" || row.Name == knowledgeSlot {
			usd += row.USD
		}
	}
	return usd
}

// appSlackChannelCost is what a channel cost the memory: its share of each
// month's memory spend, by the conversations and files it gave the memory
// that month beside the app's other channels.
type appSlackChannelCost struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Month      float64 `json:"month_usd"`
	Total      float64 `json:"total_usd"`
	UnitsMonth int     `json:"units_month"`
	Units      int     `json:"units"`
}

func appSlackChannelCosts(config appConfig, now time.Time) []appSlackChannelCost {
	state := loadAppSlackMemory(config.Name)
	this := now.UTC().Format("2006-01")
	spent := map[string]float64{}
	costs := []appSlackChannelCost{}
	for _, sub := range config.SlackIngest {
		cost := appSlackChannelCost{ID: sub.Channel, Name: firstNonEmpty(loadSlackIngestChannel(sub.Channel).Name, sub.Name, sub.Channel)}
		if channel := state.Channels[sub.Channel]; channel != nil {
			for month, n := range channel.Units {
				all := state.Units[month]
				if all <= 0 || n <= 0 {
					continue
				}
				usd, ok := spent[month]
				if !ok {
					usd = appMemorySpend(config.Name, month)
					spent[month] = usd
				}
				share := usd * float64(n) / float64(all)
				cost.Total += share
				cost.Units += n
				if month == this {
					cost.Month, cost.UnitsMonth = share, n
				}
			}
		}
		costs = append(costs, cost)
	}
	sort.SliceStable(costs, func(i, j int) bool { return costs[i].Total > costs[j].Total })
	return costs
}

// devSpendRoutes is the Cost view: everyone who builds sees it.
func (b *appBroker) devSpendRoutes(mux *http.ServeMux, builder func(http.ResponseWriter, *http.Request) (appPersonKey, bool),
	reply func(http.ResponseWriter, int, any), failure func(http.ResponseWriter, int, error)) {
	mux.HandleFunc("GET "+appDevPagePrefix+"api/spend", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := builder(w, r); !ok {
			return
		}
		config, err := loadApp(b.team)
		if err != nil {
			failure(w, http.StatusInternalServerError, err)
			return
		}
		// The last 12 months, unless a month is asked for.
		month := r.URL.Query().Get("month")
		if _, err := time.Parse("2006-01", month); err != nil {
			month = modelSpendYear
		}
		appSumModelCalls(b.team)
		now := time.Now()
		answer := map[string]any{"spend": appModelSpend(b.team, month), "budget": appBudgetStateOf(config, now)}
		if collections := appKnowledgeCollectionCosts(config, now); len(collections) > 0 {
			answer["collections"] = collections
		}
		if len(config.SlackIngest) > 0 {
			answer["slack"] = appSlackChannelCosts(config, now)
			if rate, ok := appSlackMeasuredRate(b.team); ok {
				answer["slack_per_unit"] = rate
			}
		}
		reply(w, http.StatusOK, answer)
	})
}
