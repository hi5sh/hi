package cli

// hi server chat: the org's chat, on the server's machine.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"
)

const chatUsage = `hi server chat is the org's chat: a page where people talk to models, at the
org's own address. Their chats are encrypted on this machine, with a key in the vault.

  hi server chat                       On or off, its address, and this month in numbers
  hi server chat on [--who workspace|channel|team|admins] [--channel <Slack ID>]
                    [--name <name> | --host <host> | --local] [--entrance <name>]
                                       Turn it on at chat.<domain>, or change it. --name is another name under the
                                       domain, --host one the IT team's proxy has with TLS, --local this machine alone
  hi server chat off                   Stop it; the chats are kept
  hi server chat limit [<email>|all] [--warn <dollars>|off|default] [--stop <dollars>|off|default]
                                       Dollars a month: for each person, for one, or for the whole chat (all)
  hi server chat tokens <count>|off    Tokens a day for each person on the org's own models
  hi server chat models [<model>... | default]
                                       Which of OpenRouter's models people see; default is hi's own pick
  hi server chat key [shared/<name> | server]
                                       The key OpenRouter is paid with: a shared key of its own, or the server's
  hi server chat search [shared/<name> | openrouter]
                                       What searches the web: the org's Firecrawl key, or OpenRouter
  hi server chat code on|off           Whether models may run code, in a closed box
  hi server chat apps                  The apps people have built in the chat: who may, the coders and who pays them,
                                       and the limits (hi server chat apps help)
  hi server chat people                Who used it this month, and what it cost
  hi server chat rm <email>            Delete the chats of someone who left

Suppliers, the org's own rules, and what IT sees are on the admin page: Server → Chat.`

func serverChatCommand(args []string, stdin io.Reader, stdout io.Writer) error {
	if adminOrgDir() == "" {
		return errors.New("this machine has no server: the chat is the server's (hi server init)")
	}
	by := adminActor()
	say := func(text string, err error) error {
		if err == nil {
			fmt.Fprintln(stdout, text)
		}
		return err
	}
	if len(args) == 0 {
		return chatStatusCommand(stdout)
	}
	rest := args[1:]
	one := func() (string, error) {
		if len(rest) != 1 {
			return "", usageError{chatUsage}
		}
		return rest[0], nil
	}
	switch args[0] {
	case "help", "--help", "-h":
		fmt.Fprintln(stdout, chatUsage)
		return nil
	case "on":
		change := chatChange{What: "on"}
		if config, ok := loadChatConfig(); ok {
			// What isn't said stays as it was.
			change.Name, change.Host, change.Local, change.Entrance, change.Who, change.Channel = config.Name, config.Host, config.Local, config.Entrance, config.Who, config.Channel
		}
		for i := 0; i < len(rest); i++ {
			if rest[i] == "--local" {
				change.Local, change.Host = true, ""
				continue
			}
			if i+1 >= len(rest) {
				return usageError{chatUsage}
			}
			value := rest[i+1]
			switch rest[i] {
			case "--who":
				change.Who = value
			case "--channel":
				change.Channel = strings.Trim(value, "<#>")
				change.Who = chatWhoChannel
			case "--name":
				change.Name, change.Host, change.Local = value, "", false
			case "--host":
				change.Host, change.Local = value, false
			case "--entrance":
				change.Entrance, change.Local = value, false
				if value == "none" {
					change.Entrance = ""
				}
			default:
				return usageError{chatUsage}
			}
			i++
		}
		return say(chatDo(change, by))
	case "off":
		return say(chatDo(chatChange{What: "off"}, by))
	case "limit":
		change := chatChange{What: "limit"}
		for i := 0; i < len(rest); i++ {
			switch {
			case rest[i] == "--warn" && i+1 < len(rest):
				i++
				change.Warn = rest[i]
			case rest[i] == "--stop" && i+1 < len(rest):
				i++
				change.Stop = rest[i]
			case change.Person == "" && !strings.HasPrefix(rest[i], "-"):
				change.Person = rest[i]
			default:
				return usageError{chatUsage}
			}
		}
		return say(chatDo(change, by))
	case "models":
		if len(rest) == 0 {
			config, _ := loadChatConfig()
			list, problem := chatModels(context.Background(), config)
			if problem != "" {
				fmt.Fprintln(stdout, problem)
			}
			for _, m := range list {
				note := firstNonEmpty(m.Note, "no cost")
				if m.Down != "" {
					note = "down: " + m.Down
				}
				fmt.Fprintf(stdout, "%s  %s, to %s  %s\n", m.ID, m.Name, m.To, note)
			}
			return nil
		}
		if len(rest) == 1 && rest[0] == "default" {
			rest = nil
		}
		return say(chatDo(chatChange{What: "models", Models: rest}, by))
	case "key", "search":
		value, err := one()
		if err != nil {
			return err
		}
		if value == "server" || value == "openrouter" {
			value = ""
		}
		return say(chatDo(chatChange{What: args[0], Value: value}, by))
	case "tokens", "code":
		value, err := one()
		if err != nil {
			return err
		}
		return say(chatDo(chatChange{What: args[0], Value: value}, by))
	case "apps":
		return chatAppsCommand(rest, stdin, stdout, by)
	case "people":
		return chatPeopleCommand(stdout)
	case "rm":
		who, err := one()
		if err != nil {
			return err
		}
		person, err := chatFindPerson(who)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Delete every chat of %s (%s)? They can't be brought back. Type yes: ", person.label(), person.Email)
		answer, _ := bufio.NewReader(stdin).ReadString('\n')
		if strings.TrimSpace(answer) != "yes" {
			fmt.Fprintln(stdout, "Nothing was deleted.")
			return nil
		}
		return say(chatDo(chatChange{What: "rm", Person: person.ID}, by))
	}
	return usageError{chatUsage}
}

func chatStatusCommand(stdout io.Writer) error {
	config, ok := loadChatConfig()
	if !ok || !config.On {
		fmt.Fprintln(stdout, "Chat is off. hi server chat on turns it on; hi server chat help says more.")
		return nil
	}
	fmt.Fprintf(stdout, "Chat is on, at %s for %s.\n", chatURL(config), chatWhoWords(config))
	if running, err := chatVersion(); err != nil {
		fmt.Fprintln(stdout, "It isn't up: "+err.Error())
	} else {
		fmt.Fprintf(stdout, "It runs hi %s.\n", running)
	}
	view := chatViewOf(context.Background(), time.Now())
	fmt.Fprintf(stdout, "This month: %d people, %d calls, %s.\n", view.Used, view.Calls, formatDollars(view.USD))
	fmt.Fprintf(stdout, "Each person: %s a month. The whole chat: %s.\n", chatLimitWords(view.Warn, view.Stop), chatLimitWords(view.WarnAll, view.StopAll))
	if view.KeyText != "" {
		fmt.Fprintln(stdout, view.KeyText)
	}
	return nil
}

func chatPeopleCommand(stdout io.Writer) error {
	config, _ := loadChatConfig()
	people := chatPeopleUse(config, chatUses(time.Now()))
	if len(people) == 0 {
		fmt.Fprintln(stdout, "Nobody has been in the chat yet.")
		return nil
	}
	table := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "WHO\tCALLS\tTOKENS\tCOST\tLIMITS")
	for _, person := range people {
		own := ""
		if person.Own {
			own = " (their own)"
		}
		fmt.Fprintf(table, "%s\t%d\t%s\t%s\t%s%s\n", person.Name, person.Calls, formatTokens(int(person.Tokens)), formatDollars(person.USD), chatLimitWords(person.Warn, person.Stop), own)
	}
	return table.Flush()
}
