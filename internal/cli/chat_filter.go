package cli

// The check for secrets (hi_chat.md): fixed rules, on this machine, on
// what a person sends to a model outside the org. It finds known shapes.
// It doesn't understand what is confidential, and the page doesn't say it
// does. The org's own words and patterns are checked beside them
// (chat.json's rules).

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// chatSecretShapes are the shapes of secrets. Those of an assignment
// (password: …) only count with a value that looks made by a machine, so
// that code which names a password isn't stopped.
var chatSecretShapes = []struct {
	what    string
	pattern *regexp.Regexp
	value   int // the group that must look random; 0 is none
}{
	{"a private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`), 0},
	{"an API key", regexp.MustCompile(`\b(?:sk-(?:ant-|proj-|or-)?[A-Za-z0-9_-]{16,}|AIza[0-9A-Za-z_-]{30,}|hf_[A-Za-z0-9]{20,}|rpa_[A-Za-z0-9]{20,}|AKIA[0-9A-Z]{16}|hi_[A-Za-z0-9_-]{32,})`), 0},
	{"an access token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_-]{20,}|xox[abpors]-[A-Za-z0-9-]{10,}|xapp-[A-Za-z0-9-]{10,})`), 0},
	{"a sign-in token", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`), 0},
	{"a password in a link", regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^/\s:@"'<>]+:[^/\s@"'<>]+@`), 0},
	{"a password or key", regexp.MustCompile(`(?i)["']?[a-z0-9_.-]*(?:api[_-]?key|secret|token|passwd|password|credential)[a-z0-9_]*["']?\s*[:=]\s*["']?([A-Za-z0-9+/_=.~!@#$%^&*-]{12,})`), 1},
}

// chatFound is one thing the check found.
type chatFound struct {
	What string `json:"what"`
	// Text is what was found, for the page to take out; it goes to its
	// writer alone, and into no log.
	Text string `json:"text"`
	// Stop is whether it can't be sent; else it is a warning.
	Stop bool `json:"stop"`
	// Rule is the org's rule's name; "" for a secret.
	Rule string `json:"rule,omitempty"`
}

// chatLooksRandom says a value has letters and digits both, and isn't a
// call or a name in code.
func chatLooksRandom(value string) bool {
	digits, letters := 0, 0
	for _, r := range value {
		switch {
		case unicode.IsDigit(r):
			digits++
		case unicode.IsLetter(r):
			letters++
		}
	}
	lower := strings.ToLower(value)
	for _, plain := range []string{"example", "xxxx", "process.env", "os.environ", "removed", "your_", "your-", "changeme", "placeholder"} {
		if strings.Contains(lower, plain) {
			return false
		}
	}
	return digits >= 2 && letters >= 4
}

// chatSecrets are the secrets in a text.
func chatSecrets(text string) []chatFound {
	found, seen := []chatFound{}, map[string]bool{}
	for _, shape := range chatSecretShapes {
		for _, at := range shape.pattern.FindAllStringSubmatchIndex(text, 50) {
			if shape.value > 0 && !chatLooksRandom(text[at[2*shape.value]:at[2*shape.value+1]]) {
				continue
			}
			match := text[at[0]:at[1]]
			known := seen[match]
			for other := range seen {
				known = known || strings.Contains(other, match) || strings.Contains(match, other)
			}
			if known {
				continue
			}
			seen[match] = true
			found = append(found, chatFound{What: shape.what, Text: match, Stop: true})
		}
	}
	return found
}

// chatWithoutSecrets takes the secrets out of a text that the person
// didn't write: a page the model read, what a program printed.
func chatWithoutSecrets(text string) string {
	for _, found := range chatSecrets(text) {
		text = strings.ReplaceAll(text, found.Text, "["+strings.TrimPrefix(strings.TrimPrefix(found.What, "a "), "an ")+" removed]")
	}
	return text
}

// chatCleaned takes out what may not leave, of a text that nobody can be
// asked about: secrets, and what a rule of the org stops.
func chatCleaned(config chatConfig, text string) string {
	text = chatWithoutSecrets(text)
	for _, rule := range config.Rules {
		expression, err := rule.compile()
		if !rule.Stop || err != nil {
			continue
		}
		for range 3 { // two words side by side share the space between them
			var out strings.Builder
			last := 0
			for _, at := range expression.FindAllStringSubmatchIndex(text, -1) {
				from, to := at[0], at[1]
				for i := 2; i+1 < len(at); i += 2 {
					if at[i] >= 0 {
						from, to = at[i], at[i+1]
						break
					}
				}
				out.WriteString(text[last:from] + "[removed by a rule]")
				last = to
			}
			if last == 0 {
				break
			}
			text = out.String() + text[last:]
		}
	}
	return text
}

// ---------------------------------------------------------------------------
// the org's own rules

// chatRule is one of the org's: words, or a pattern.
type chatRule struct {
	Name string `json:"name"`
	// Words are looked for whole, any case; Pattern is a regular
	// expression (Go's, which can't run away).
	Words   []string `json:"words,omitempty"`
	Pattern string   `json:"pattern,omitempty"`
	// Stop refuses the message; else the writer is warned, and may send.
	Stop bool `json:"stop,omitempty"`
}

func (r chatRule) check() error {
	if name := strings.TrimSpace(r.Name); name == "" || len(name) > 60 {
		return errors.New("a rule has a name, up to 60 letters, which the writer sees")
	}
	if len(r.Words) == 0 && r.Pattern == "" {
		return errors.New("a rule has words, or a pattern")
	}
	if len(r.Words) > 500 {
		return errors.New("a rule has up to 500 words")
	}
	_, err := r.compile()
	return err
}

// compile is the rule as one expression.
func (r chatRule) compile() (*regexp.Regexp, error) {
	var parts []string
	for _, word := range r.Words {
		if word = strings.TrimSpace(word); word != "" {
			// \b is ASCII's: a word that starts or ends in å would never
			// match with it.
			parts = append(parts, `(?:^|[^\pL\pN_])(`+regexp.QuoteMeta(word)+`)(?:$|[^\pL\pN_])`)
		}
	}
	expression := `(?i)` + strings.Join(parts, "|")
	if r.Pattern != "" {
		if len(parts) > 0 {
			expression += "|"
		}
		expression += `(` + r.Pattern + `)`
	}
	compiled, err := regexp.Compile(expression)
	if err != nil {
		return nil, fmt.Errorf("the rule %s: %w", r.Name, err)
	}
	if compiled.MatchString("") {
		return nil, fmt.Errorf("the rule %s matches everything", r.Name)
	}
	return compiled, nil
}

// chatRulesFind are the org's rules that match a text.
func chatRulesFind(rules []chatRule, text string) []chatFound {
	found := []chatFound{}
	for _, rule := range rules {
		pattern, err := rule.compile()
		if err != nil {
			continue // checked when it was added
		}
		seen := map[string]bool{}
		for _, at := range pattern.FindAllStringSubmatchIndex(text, 50) {
			match := ""
			for i := 2; i+1 < len(at); i += 2 {
				if at[i] >= 0 && match == "" {
					match = text[at[i]:at[i+1]]
				}
			}
			if match != "" && !seen[match] {
				seen[match] = true
				found = append(found, chatFound{What: rule.Name, Text: match, Stop: rule.Stop, Rule: rule.Name})
			}
		}
	}
	return found
}

// chatMatch is a line of filter.jsonl: that a rule matched, for whom, and
// what came of it. Never the text.
type chatMatch struct {
	At     time.Time `json:"at"`
	Person string    `json:"person"`
	Rule   string    `json:"rule"`
	Did    string    `json:"did"` // stopped, or warned
	Via    string    `json:"via,omitempty"`
}

func chatFilterLogPath() string { return filepath.Join(chatDir(), "usage", "filter.jsonl") }

func chatNoteMatches(person, via string, found []chatFound) {
	seen := map[string]bool{}
	for _, f := range found {
		did := "warned"
		if f.Stop {
			did = "stopped"
		}
		if seen[f.What+did] {
			continue
		}
		seen[f.What+did] = true
		chatAppendLine(chatFilterLogPath(), chatMatch{At: time.Now().UTC(), Person: person, Rule: f.What, Did: did, Via: via})
	}
}

// chatMatchesFor are a month's matches, of one person or with "" of all,
// the newest first.
func chatMatchesFor(person string, month time.Time) []chatMatch {
	var list []chatMatch
	data, _ := os.ReadFile(chatFilterLogPath())
	for _, line := range strings.Split(string(data), "\n") {
		var match chatMatch
		if json.Unmarshal([]byte(line), &match) == nil && chatMonth(match.At) == chatMonth(month) && (person == "" || match.Person == person) {
			list = append(list, match)
		}
	}
	slices.Reverse(list)
	return list
}

// chatAppendLine adds a line of JSON to a log.
func chatAppendLine(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	line, err := json.Marshal(value)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.Write(append(line, '\n'))
	return err
}

// chatFoundWords says what was found, without it.
func chatFoundWords(found []chatFound) string {
	var words []string
	seen := map[string]bool{}
	for _, f := range found {
		if !seen[f.What] {
			seen[f.What] = true
			words = append(words, f.What)
		}
	}
	return strings.Join(words, ", ")
}
