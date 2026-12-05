package cli

import (
	"fmt"
	"io"
	"strings"
)

// What the commands that read their own flags share. Most of hi's
// commands use the flag package; these few take flags between their
// words, or flags of the command they pass on.

// flagIs says an argument is the flag: --name, or --name=value.
func flagIs(arg, name string) bool {
	return arg == name || strings.HasPrefix(arg, name+"=")
}

// flagValue is the value of the flag at args[*i]: what follows its =,
// or the next argument, which it steps over.
func flagValue(args []string, i *int) (string, error) {
	arg := args[*i]
	if _, after, ok := strings.Cut(arg, "="); ok {
		return after, nil
	}
	if *i+1 >= len(args) {
		return "", fmt.Errorf("%s needs a value", arg)
	}
	*i++
	return args[*i], nil
}

// answeredYes reads a line and says it is y or yes: the answer to a
// question that ends in [y/N]. Anything else, and no answer, is no.
func answeredYes(stdin io.Reader) bool {
	answer := readSkillAnswer(stdin)
	return answer == "y" || answer == "yes"
}
