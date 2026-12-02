package cli

import (
	"fmt"
	"io"
	"strings"
)

// hi app models: whether the developers pick the dev page chat's model
// and effort, with Claude Code's own /model and /effort. They do unless
// the app's admin says otherwise; then the chat shows no picker, and the
// sessions keep what they start with. With allow, which models they may
// pick (app_devmodels.go).

func appModelsCommand(args []string, stdout io.Writer) error {
	usage := usageError{"usage: hi app models <name> [on|off | show <claude|codex|agy> <models|efforts> <list>|none|server]"}
	if len(args) < 1 {
		return usage
	}
	config, err := loadTeam(args[0])
	if err != nil {
		return err
	}
	switch {
	case len(args) == 1:
	case len(args) == 2 && (args[1] == "on" || args[1] == "off"):
		config.LockModels = args[1] == "off"
	case len(args) == 5 && args[1] == "show":
		agent, what := args[2], args[3]
		var list []string
		if args[4] != "server" {
			if list, err = parseDevPicks(agent, what, args[4]); err != nil {
				return err
			}
		} else if err := checkDevPicks(agent, what, nil); err != nil {
			return err
		}
		config.DevPicks = setDevPicks(config.DevPicks, agent, what, list)
		if agent == "claude" && what == "models" {
			config.DevModels = nil
		}
	default:
		return usage
	}
	if len(args) > 1 {
		if err := saveTeam(config); err != nil {
			return err
		}
	}
	fmt.Fprintln(stdout, appModelsLine(config))
	fmt.Fprint(stdout, appDevModelsLines(config))
	return nil
}

// appDevModelsLines say what the chat's picker shows for each agent, and
// what a new Claude workspace starts with.
func appDevModelsLines(config appConfig) string {
	var lines strings.Builder
	for _, agent := range appDevAgents {
		picks, ownModels, ownEfforts := appDevAllowed(config, agent)
		whose := func(own bool) string {
			if own {
				return "its own"
			}
			return "the server's"
		}
		fmt.Fprintf(&lines, "%s: models %s (%s), efforts %s (%s).\n", appDevPickerKinds[agent].Name,
			devModelsWords(picks.Models), whose(ownModels), devModelsWords(picks.Efforts), whose(ownEfforts))
	}
	model, effort := appDevStartChoice(config)
	fmt.Fprintf(&lines, "Each new Claude workspace starts on %s, effort %s (the coder's, on hi app member).\n", model, effort)
	return lines.String()
}

func appModelsLine(config appConfig) string {
	if config.LockModels {
		return fmt.Sprintf("%s's developers don't pick the chat's model and effort: its sessions keep what they start with (hi app models %s on lets them).", config.Name, config.Name)
	}
	return fmt.Sprintf("%s's developers pick the chat's model and effort on the dev page (hi app models %s off keeps them as they start).", config.Name, config.Name)
}
