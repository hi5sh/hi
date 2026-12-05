package cli

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/text/unicode/norm"
)

// How hi app new looks. At a terminal its questions are hi install's: a
// field at a time, a list where the answer is one of a few, a hidden field
// for a token, and a line left behind for each answer. Without a terminal
// (a script, the tests) each is a line to answer, as before.

// errAppSetupStopped is ctrl+c in a question: nothing was set up.
var errAppSetupStopped = errors.New("setup stopped; nothing was set up")

// appStyled says whether the setup asks with hi install's fields.
func appStyled(stdin io.Reader, stdout io.Writer) bool {
	_, ok := newMenuUI(stdin, stdout).(*styledUI)
	return ok
}

// appQuestion splits a question such as "  provider [openrouter]" into its
// title and what Enter gives, shown in the field as its placeholder.
func appQuestion(question string) (title, hint string) {
	title = strings.TrimSpace(question)
	if i := strings.LastIndex(title, " ["); i > 0 && strings.HasSuffix(title, "]") {
		title, hint = title[:i], title[i+2:len(title)-1]
	}
	return title, strings.TrimPrefix(hint, "Enter: ")
}

// appFieldAsk asks one question in a field, until check takes the answer:
// a refused answer is asked again, with why under the title. Checks run
// after the field closes, since some ask questions of their own.
func appFieldAsk(stdin io.Reader, stdout io.Writer, question string, secret bool, check func(string) error) (string, error) {
	ui := &styledUI{in: stdin, out: stdout}
	title, hint := appQuestion(question)
	refused, value := "", ""
	for {
		field := huh.NewInput().Title(title).Placeholder(hint).Value(&value)
		if secret {
			field = field.EchoMode(huh.EchoModePassword)
		}
		if refused != "" {
			field = field.Description(lipgloss.NewStyle().Foreground(colorRed).Render("✗ " + refused))
		}
		if err := ui.run(field); err != nil {
			if errors.Is(err, errMenuBack) {
				return "", errAppSetupStopped
			}
			return "", err
		}
		answer := strings.TrimSpace(stripTerminalCodes(value))
		err := check(answer)
		if err == nil {
			shown := firstNonEmpty(answer, hint)
			if secret {
				shown = "(hidden)"
				if answer == "" {
					shown = firstNonEmpty(hint, "(none)")
				}
			}
			ui.answered(title, shown)
			return answer, nil
		}
		refused = err.Error()
	}
}

// appOption is one answer a list offers: what it gives, and how it shows.
type appOption struct{ value, label string }

// appChoose asks for one of options; offered is the one Enter takes.
// Without a terminal it's a line, which must be one of them.
func appChoose(stdin io.Reader, stdout io.Writer, question string, options []appOption, offered string) (string, error) {
	title := strings.TrimSpace(question)
	if !appStyled(stdin, stdout) {
		var values []string
		for _, option := range options {
			values = append(values, option.value)
		}
		answer, err := appAskUntil(stdin, stdout, question+" ["+offered+"]", false, func(answer string) error {
			if !slices.Contains(values, firstNonEmpty(answer, offered)) {
				return fmt.Errorf("the %s is %s, not %q", strings.ToLower(title), strings.Join(values, ", "), answer)
			}
			return nil
		})
		return firstNonEmpty(answer, offered), err
	}
	width := 0
	for _, option := range options {
		width = max(width, len(option.value))
	}
	var shown []string
	start := 0
	for i, option := range options {
		label := option.value
		if option.label != "" {
			label = fmt.Sprintf("%-*s  %s", width, option.value, option.label)
		}
		shown = append(shown, label)
		if option.value == offered {
			start = i
		}
	}
	// hi's own list, not huh's: huh's scrolls the offered answer to the
	// top, hiding the ones above it.
	choice, err := runListSelectAt(stdin, stdout, title, shown, start)
	if err != nil {
		if errors.Is(err, errMenuBack) {
			return "", errAppSetupStopped
		}
		return "", err
	}
	(&styledUI{in: stdin, out: stdout}).answered(title, options[choice].value)
	return options[choice].value, nil
}

// appBannerShown: the setup's banner is out, before the team's name was
// asked.
var appBannerShown bool

// appSetupBanner opens the setup, as hi compute's menu opens; with no
// name yet, before it's asked.
func appSetupBanner(stdout io.Writer, styled bool, name, dir string) {
	if !styled {
		fmt.Fprintf(stdout, "Setting up app %s in %s. Each answer is checked as you give it.\n", name, dir)
		return
	}
	dim := lipgloss.NewStyle().Foreground(colorDim)
	if !appBannerShown {
		badge := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#ffffff")).Background(colorAccent).Padding(0, 1)
		fmt.Fprintf(stdout, "\n%s %s\n", badge.Render("hi app new"), dim.Render("an app: its lead in Slack, its members, and its project"))
		fmt.Fprintln(stdout, dim.Render("Each answer is checked as you give it. Ctrl+C stops; nothing is set up until the end."))
		appBannerShown = true
	}
	if name != "" {
		fmt.Fprintln(stdout, dim.Render("App "+name+", in "+dir+"."))
	}
}

// appStep heads one step of the setup, such as "3/8 Slack app".
func appStep(stdout io.Writer, styled bool, step string) {
	if !styled {
		fmt.Fprintln(stdout, "\n"+step)
		return
	}
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, lipgloss.NewStyle().Foreground(colorAccent).Bold(true).Render(step))
}

// appSay is what a step tells before it asks: dim at a terminal, so the
// questions stand out.
func appSay(stdout io.Writer, styled bool, lines ...string) {
	for _, line := range lines {
		if styled {
			line = lipgloss.NewStyle().Foreground(colorDim).Render(line)
		}
		fmt.Fprintln(stdout, line)
	}
}

// appLeadTitle heads what the lead is: "Maja, the payments app's
// lead", or "The payments app's lead" when it has the team's name.
func appLeadTitle(config appConfig) string {
	if name := config.Members["lead"].Name; name != "" {
		return name + ", the " + config.Name + " app's lead"
	}
	return "The " + config.Name + " app's lead"
}

// appLeadIntro is appLeadTitle within a sentence.
func appLeadIntro(config appConfig) string {
	if config.Members["lead"].Name != "" {
		return appLeadTitle(config)
	}
	return "the " + config.Name + " app's lead"
}

// appBotHandle is the lead's @handle in Slack: its name in the letters a
// bot's handle may have (a-z, 0-9, - _ .), so Åsa Berg is @asa-berg.
func appBotHandle(config appConfig) string {
	if appUsesServerSlack(config) {
		return appServerBotHandle // the server's bot (hi_slack_one_app.md)
	}
	name := config.Members["lead"].Name
	if name == "" {
		return appBotName(config.Name)
	}
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(name)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '.':
			b.WriteRune(r)
		case r == 'ø':
			b.WriteRune('o')
		case r == 'æ':
			b.WriteString("ae")
		case r == 'ß':
			b.WriteString("ss")
		default:
			b.WriteRune('-')
		}
	}
	handle := strings.Trim(regexp.MustCompile(`-+`).ReplaceAllString(b.String(), "-"), "-._")
	if handle == "" {
		return appBotName(config.Name)
	}
	return handle
}

// appCheckLeadName refuses a name Slack wouldn't take for the app: it
// keeps an app's name to 35 characters.
func appCheckLeadName(name string) error {
	switch {
	case utf8.RuneCountInString(name) > 35:
		return fmt.Errorf("the lead's name is up to 35 characters, as Slack keeps an app's name; %q has %d", name, utf8.RuneCountInString(name))
	case strings.ContainsAny(name, "@<>\n\t"):
		return fmt.Errorf("the lead's name has no @, <, or >: %q", name)
	case name != strings.TrimSpace(name):
		return fmt.Errorf("the lead's name doesn't start or end with a space: %q", name)
	}
	return nil
}

// appNote is a line a member's questions tell, indented under the role
// on a line of its own; at a terminal, dim like appSay's.
func appNote(stdin io.Reader, stdout io.Writer, line string) {
	if appStyled(stdin, stdout) {
		line = lipgloss.NewStyle().Foreground(colorDim).Render(strings.TrimSpace(line))
	}
	fmt.Fprintln(stdout, line)
}
