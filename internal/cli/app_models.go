package cli

import (
	"fmt"
	"io"
)

// hi app models: whether the developers pick the dev page chat's model
// and effort, with Claude Code's own /model and /effort. They do unless
// the app's admin says otherwise; then the chat shows no picker, and the
// sessions keep what they start with. With allow, which models they may
// pick (app_devmodels.go).

func appModelsCommand(args []string, stdout io.Writer) error {
	usage := usageError{"usage: hi app models <name> [on|off | allow <models>|server | allow-codex <families>|server]"}
	if len(args) < 1 || len(args) > 3 {
		return usage
	}
	config, err := loadTeam(args[0])
	if err != nil {
		return err
	}
	switch {
	case len(args) == 2 && (args[1] == "on" || args[1] == "off"):
		config.LockModels = args[1] == "off"
	case len(args) == 3 && args[1] == "allow" && args[2] == "server":
		config.DevModels = nil
	case len(args) == 3 && args[1] == "allow":
		if config.DevModels, err = parseDevModels(args[2]); err != nil {
			return err
		}
	case len(args) == 3 && args[1] == "allow-codex" && args[2] == "server":
		config.DevCodexModels = nil
	case len(args) == 3 && args[1] == "allow-codex":
		if config.DevCodexModels, err = parseDevCodexModels(args[2]); err != nil {
			return err
		}
		config.DevCodexModels = inDevCodexOrder(config.DevCodexModels)
	case len(args) != 1:
		return usage
	}
	if len(args) > 1 {
		if err := saveTeam(config); err != nil {
			return err
		}
		if len(args) == 3 {
			// A running box's Terminal gets the list too.
			if err := appDevSyncModels(config); err != nil {
				fmt.Fprintf(stdout, "The box's lists of models didn't change: %v\n", err)
			}
		}
	}
	fmt.Fprintln(stdout, appModelsLine(config))
	fmt.Fprintln(stdout, appDevModelsLine(config))
	return nil
}

// appDevModelsLine says which models the developers may use, and what a
// new workspace starts with.
func appDevModelsLine(config appConfig) string {
	models, own := appDevAllowedModels(config)
	whose := "the server's list"
	if own {
		whose = "its own list"
	}
	model, effort := appDevStartChoice(config)
	line := fmt.Sprintf("Models its developers may use: %s (%s). Each new workspace starts on %s, effort %s (the coder's, on hi app member).", devModelsWords(models), whose, model, effort)
	codex, own := appDevAllowedCodex(config)
	whose = "the server's list"
	if own {
		whose = "its own list"
	}
	start, effort := appDevCodexStart(config)
	return line + fmt.Sprintf("\nCodex models: %s (%s). A new Codex workspace starts on %s, effort %s.", devModelsWords(codex), whose, firstNonEmpty(start, "Codex's own first"), effort)
}

func appModelsLine(config appConfig) string {
	if config.LockModels {
		return fmt.Sprintf("%s's developers don't pick the chat's model and effort: its sessions keep what they start with (hi app models %s on lets them).", config.Name, config.Name)
	}
	return fmt.Sprintf("%s's developers pick the chat's model and effort on the dev page (hi app models %s off keeps them as they start).", config.Name, config.Name)
}
