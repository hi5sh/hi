package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// qRisk is how much a proposed command can change. hi decides it by parsing
// the command; the model's own label can only raise it.
type qRisk int

const (
	qReadOnly qRisk = iota
	qChanges
	qDangerous
)

func (r qRisk) String() string {
	switch r {
	case qReadOnly:
		return "read-only"
	case qChanges:
		return "changes files"
	default:
		return "dangerous"
	}
}

func parseQRisk(label string) qRisk {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "read-only", "readonly", "read_only", "safe":
		return qReadOnly
	case "dangerous", "destructive":
		return qDangerous
	default:
		return qChanges
	}
}

// qAssessment is hi's view of a command: its risk, why, and what its globs
// match, so the user sees which files a mv or rm will touch.
type qAssessment struct {
	risk    qRisk
	reasons []string
	matches []string
	// cd is where an earlier cd of the command line went, when that is
	// out of the current folder: "cd / && rm -rf home" deletes there.
	cd string
}

func (a *qAssessment) raise(risk qRisk, reason string) {
	if risk > a.risk {
		a.risk = risk
	}
	if risk == qDangerous && reason != "" {
		for _, existing := range a.reasons {
			if existing == reason {
				return
			}
		}
		a.reasons = append(a.reasons, reason)
	}
}

// qReadOnlyCommands never write files on their own. Some only with checks
// on their flags, below.
var qReadOnlyCommands = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "less": true, "more": true,
	"grep": true, "egrep": true, "fgrep": true, "rg": true, "fd": true, "fdfind": true,
	"wc": true, "uniq": true, "cut": true, "tr": true, "du": true, "df": true,
	"ps": true, "pwd": true, "echo": true, "printf": true, "which": true, "type": true,
	"whereis": true, "file": true, "stat": true, "tree": true, "jq": true, "date": true,
	"uname": true, "whoami": true, "id": true, "env": true, "printenv": true,
	"hostname": true, "free": true, "uptime": true, "lsblk": true, "ss": true,
	"netstat": true, "basename": true, "dirname": true, "realpath": true,
	"readlink": true, "sha256sum": true, "sha1sum": true, "md5sum": true, "diff": true,
	"cmp": true, "column": true, "man": true, "test": true, "[": true, "true": true,
	"false": true, "nproc": true, "lscpu": true, "lspci": true, "lsusb": true,
	"tldr": true, "xxd": true, "hexdump": true, "od": true, "strings": true,
	"base64": true, "cd": true, "seq": true, "sleep": true, "command": true,
	"history": true, "locate": true, "pgrep": true, "lsof": true, "nl": true,
	"comm": true, "join": true, "paste": true, "fold": true, "rev": true, "tac": true,
	"cal": true, "getent": true, "groups": true, "last": true, "w": true, "who": true,
	"dig": true, "host": true, "nslookup": true, "ping": true, "rocminfo": true,
	"nvidia-smi": true, "amd-smi": true, "rocm-smi": true, "glxinfo": true,
}

// qDangerousCommands can wreck a machine or its data in one line.
var qDangerousCommands = map[string]string{
	"sudo": "runs as root", "doas": "runs as root", "su": "runs as root",
	"dd": "writes raw devices", "shred": "destroys files", "wipefs": "wipes disks",
	"fdisk": "changes partitions", "parted": "changes partitions", "sfdisk": "changes partitions",
	"shutdown": "turns the machine off", "reboot": "restarts the machine",
	"poweroff": "turns the machine off", "halt": "turns the machine off",
	"kill": "stops processes", "killall": "stops processes", "pkill": "stops processes",
	"crontab": "changes scheduled jobs", "eval": "runs code hi cannot check",
	"chattr": "changes file attributes",
}

var qShells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "fish": true}

// qShellReadAsBash says hi's check, which reads a command as bash, holds
// for the command in this shell. It does in the POSIX family. fish, nu,
// csh and others read some of the same text another way; so does zsh for
// a pattern in brackets, where *(e:'cmd':) runs cmd and bash sees a
// pattern.
func qShellReadAsBash(shell, command string) bool {
	switch shell {
	case "sh", "bash", "dash", "ksh", "ash":
		return true
	case "zsh":
		return !strings.Contains(command, "(")
	}
	return false
}

// assessCommand classifies a shell command. home is the user's home folder,
// used to spot targets outside the current one.
func assessCommand(command, home string) qAssessment {
	var assessment qAssessment
	assessCommandInto(&assessment, command, home, 0)
	return assessment
}

func assessCommandInto(a *qAssessment, command, home string, depth int) {
	if depth > 3 {
		a.raise(qDangerous, "nested too deeply to check")
		return
	}
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil {
		a.raise(qDangerous, "hi could not parse it to check")
		return
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.Stmt:
			for _, redirect := range n.Redirs {
				assessRedirect(a, redirect, home)
			}
		case *syntax.BinaryCmd:
			if n.Op == syntax.Pipe || n.Op == syntax.PipeAll {
				if qFetches(n.X) && qRunsInput(n.Y) {
					a.raise(qDangerous, "runs a script straight from the internet")
				}
			}
		case *syntax.CallExpr:
			assessAssigns(a, n.Assigns, len(n.Args) == 0)
			assessCall(a, qWords(n.Args), home, depth)
		case *syntax.ExtGlob:
			// zsh, the user's shell, reads *(…) as a glob qualifier,
			// which can run code; bash's parser sees a pattern.
			a.raise(qChanges, "")
		case *syntax.FuncDecl:
			a.raise(qChanges, "")
		case *syntax.DeclClause:
			a.raise(qChanges, "")
		case *syntax.LetClause, *syntax.ArithmCmd:
			// let and (( )) assign, and evaluate a subscript such as
			// a[$(cmd)] even from inside quotes.
			a.raise(qChanges, "")
		case *syntax.TestClause:
			// [[ ]] evaluates the same subscripts in its numbers.
			syntax.Walk(n, func(inner syntax.Node) bool {
				switch part := inner.(type) {
				case *syntax.SglQuoted:
					if qHidesCode(part.Value) {
						a.raise(qChanges, "")
					}
				case *syntax.Lit:
					if qHidesCode(part.Value) {
						a.raise(qChanges, "")
					}
				}
				return true
			})
		}
		return true
	})
}

func assessRedirect(a *qAssessment, redirect *syntax.Redirect, home string) {
	target := qWordText(redirect.Word)
	switch redirect.Op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrAll, syntax.AppAll, syntax.ClbOut, syntax.RdrInOut:
	case syntax.DplOut:
		// >&2 and >&- move a descriptor; >&file writes file, as &> does.
		if target == "-" || strings.Trim(target, "0123456789") == "" {
			return
		}
	default:
		return
	}
	if target == "/dev/null" || target == "/dev/stdout" || target == "/dev/stderr" {
		return
	}
	a.raise(qChanges, "")
	if reason := qSensitivePath(target, home); reason != "" {
		a.raise(qDangerous, reason)
	}
}

// qWords turns call arguments into text, keeping $VAR and globs as written.
func qWords(words []*syntax.Word) []string {
	out := make([]string, 0, len(words))
	for _, word := range words {
		out = append(out, qWordText(word))
	}
	return out
}

// qWordText is a word as the shell reads it: quotes and backslashes
// taken out, so su\do is sudo and .s"s"h is .ssh; $VAR, $(…), and globs
// stay as written.
func qWordText(word *syntax.Word) string {
	if word == nil {
		return ""
	}
	var text strings.Builder
	for _, part := range word.Parts {
		qPartText(&text, part, false)
	}
	return text.String()
}

func qPartText(text *strings.Builder, part syntax.WordPart, quoted bool) {
	switch p := part.(type) {
	case *syntax.Lit:
		text.WriteString(qUnescape(p.Value, quoted))
	case *syntax.SglQuoted:
		text.WriteString(p.Value)
	case *syntax.DblQuoted:
		for _, inner := range p.Parts {
			qPartText(text, inner, true)
		}
	default:
		syntax.NewPrinter().Print(text, part)
	}
}

// qUnescape takes out the backslashes the shell would: before any
// character outside quotes, before $ ` " \ and a newline inside them.
func qUnescape(value string, quoted bool) string {
	if !strings.Contains(value, `\`) {
		return value
	}
	var out strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) && (!quoted || strings.IndexByte("$`\"\\\n", value[i+1]) >= 0) {
			i++
			if value[i] == '\n' {
				continue // a line continued
			}
		}
		out.WriteByte(value[i])
	}
	return out.String()
}

// qSafeAssigns are variables a command may be given without changing what
// it runs or reads: language, time zone, colour, and the terminal's size.
var qSafeAssigns = map[string]bool{"LANG": true, "LANGUAGE": true, "TZ": true, "NO_COLOR": true, "COLUMNS": true, "LINES": true, "TERM": true, "CLICOLOR": true, "FORCE_COLOR": true}

// assessAssigns: FOO=bar before a command, or alone, can change what runs
// (PATH, LD_PRELOAD, GIT_EXTERNAL_DIFF, PAGER) or what later commands do.
func assessAssigns(a *qAssessment, assigns []*syntax.Assign, alone bool) {
	for _, assign := range assigns {
		name := ""
		if assign.Name != nil {
			name = assign.Name.Value
		}
		if alone || !(qSafeAssigns[name] || strings.HasPrefix(name, "LC_")) {
			a.raise(qChanges, "")
		}
	}
}

func qCallName(stmt *syntax.Stmt) string {
	if stmt == nil {
		return ""
	}
	if call, ok := stmt.Cmd.(*syntax.CallExpr); ok && len(call.Args) > 0 {
		return filepath.Base(qWordText(call.Args[0]))
	}
	return ""
}

func qFetches(stmt *syntax.Stmt) bool {
	if binary, ok := stmt.Cmd.(*syntax.BinaryCmd); ok {
		return qFetches(binary.X) || qFetches(binary.Y)
	}
	name := qCallName(stmt)
	return name == "curl" || name == "wget"
}

func qRunsInput(stmt *syntax.Stmt) bool {
	if binary, ok := stmt.Cmd.(*syntax.BinaryCmd); ok {
		return qRunsInput(binary.X)
	}
	name := qCallName(stmt)
	return qShells[name] || strings.HasPrefix(name, "python") || name == "perl" || name == "ruby" || name == "node" || name == "sudo"
}

func assessCall(a *qAssessment, args []string, home string, depth int) {
	if len(args) == 0 {
		return
	}
	name := filepath.Base(args[0])
	rest := args[1:]
	if strings.Contains(args[0], "/") {
		// ./ls, or a program named by its path: not the one hi knows.
		a.raise(qChanges, "")
	}
	if reason, ok := qDangerousCommands[name]; ok {
		a.raise(qDangerous, name+" "+reason)
		return
	}
	if strings.HasPrefix(name, "mkfs") {
		a.raise(qDangerous, name+" formats a disk")
		return
	}
	for _, arg := range rest {
		if strings.Contains(arg, ".ssh") {
			if !qReadOnlyCommands[name] {
				a.raise(qDangerous, "touches ~/.ssh")
			}
		}
		if strings.Contains(arg, ".config/hi") && !qReadOnlyCommands[name] {
			a.raise(qDangerous, "touches hi's own settings")
		}
	}

	if qReadOnlyCommands[name] && !(qLongFlagsKnown(name, rest) && qShortFlagsKnown(name, rest)) {
		// A long option hi doesn't know, or a shortened one (GNU takes
		// --outp for --output), or a short one hi doesn't know for this
		// command: not read-only until someone says it is.
		a.raise(qChanges, "")
	}
	switch name {
	case "test", "[", "printf":
		// bash works out a subscript such as a[$(cmd)] in test -v, in a
		// number test compares, and in printf -v, also from inside quotes.
		for _, arg := range rest {
			if qHidesCode(arg) {
				a.raise(qChanges, "")
			}
		}
		if name == "printf" && qHasShortFlag(rest[:min(1, len(rest))], 'v') {
			a.raise(qChanges, "") // it sets a variable
		}
	case "sh", "bash", "zsh", "dash", "ksh":
		for i, arg := range rest {
			if arg == "-c" && i+1 < len(rest) {
				assessCommandInto(a, rest[i+1], home, depth+1)
				return
			}
		}
		a.raise(qChanges, "")
	case "xargs":
		inner := qSkipFlags(rest)
		if len(inner) == 0 {
			return
		}
		assessCall(a, inner, home, depth)
	case "env":
		// env runs the command after its settings: assess that one, and
		// the settings as FOO=bar before a command.
		inner := rest
		for len(inner) > 0 {
			word := inner[0]
			if word == "-i" || word == "--ignore-environment" || word == "-0" || word == "--null" || word == "--" {
				inner = inner[1:]
				continue
			}
			if strings.HasPrefix(word, "-") {
				a.raise(qChanges, "") // -S, -u, -C, and the rest change what runs, or how
				inner = inner[1:]
				continue
			}
			if variable, _, ok := strings.Cut(word, "="); ok && variable != "" {
				if !(qSafeAssigns[variable] || strings.HasPrefix(variable, "LC_")) {
					a.raise(qChanges, "")
				}
				inner = inner[1:]
				continue
			}
			break
		}
		assessCall(a, inner, home, depth)
	case "command", "builtin":
		// command -v and -V only say what a name is; otherwise it runs it.
		if qHasFlag(rest, "-v", "-V") {
			return
		}
		assessCall(a, qSkipFlags(rest), home, depth)
	case "nice", "time", "timeout", "nohup", "stdbuf", "watch":
		inner := qSkipFlags(rest)
		if name == "timeout" && len(inner) > 0 {
			inner = inner[1:]
		}
		assessCall(a, inner, home, depth)
	case "find":
		assessFind(a, rest, home, depth)
	case "sed":
		assessSed(a, rest)
	case "awk", "gawk", "mawk":
		for _, arg := range rest {
			// system with or without a space before its bracket, gawk's
			// call through a name (@f), a pipe or a file to write to, and
			// getline from a command.
			if strings.Contains(arg, "system") || strings.Contains(arg, "@") || strings.Contains(arg, ">") || strings.Contains(arg, "|") || strings.Contains(arg, "getline") {
				a.raise(qChanges, "")
			}
		}
		// -i inplace edits files; -f, -E, and -l load programs hi can't see.
		if qHasShortFlag(rest, 'i', 'f', 'E', 'l') || qHasAnyLongFlag(rest) {
			a.raise(qChanges, "")
		}
	case "sort":
		if !qShortFlagsKnown(name, rest) || !qLongFlagsKnown(name, rest) {
			a.raise(qChanges, "") // -o and --output write a file; --compress-program runs one
		}
	case "xxd", "uniq":
		// xxd in out, xxd -r in out, and uniq in out write out.
		if len(qOperands(rest)) > 1 {
			a.raise(qChanges, "")
		}
	case "amd-smi":
		// amd-smi set and reset change the cards.
		if word := qFirstWord(rest); word != "" && !qOneOf(word, "list", "static", "metric", "monitor", "process", "version", "firmware", "bad-pages", "topology", "xgmi") {
			a.raise(qChanges, "")
		}
	case "hostname":
		if len(qOperands(rest)) > 0 {
			a.raise(qChanges, "") // hostname <name> sets it
		}
	case "history":
		if len(rest) > 0 {
			a.raise(qChanges, "") // -c, -d, -w, -a, -r: the history itself
		}
	case "git":
		assessGit(a, rest)
	case "docker", "podman":
		assessDocker(a, rest)
	case "systemctl":
		if len(rest) > 0 && !qOneOf(qFirstWord(rest), "status", "list-units", "list-unit-files", "list-timers", "is-active", "is-enabled", "is-failed", "show", "cat") {
			a.raise(qChanges, "")
		}
	case "journalctl":
		if !qLongFlagsKnown(name, rest) {
			a.raise(qChanges, "") // --vacuum-…, --rotate, --flush, and what hi doesn't know
		}
	case "ip":
		for _, arg := range rest {
			// exec is ip netns exec, which runs a command; -batch reads
			// commands from a file.
			if qOneOf(arg, "add", "del", "delete", "set", "flush", "change", "replace", "exec", "-b", "-batch", "-force") {
				a.raise(qChanges, "")
			}
		}
	case "cd", "pushd":
		// Read-only itself; what comes after it works where it went.
		switch target := firstNonEmpty(strings.Join(qOperands(rest), " "), "~"); {
		case target == "." || target == "./":
		case target == "-" || qOutside(target, home) != "":
			a.cd = target
		}
	case "rm", "rmdir", "unlink":
		a.raise(qChanges, "")
		recursive := name == "rm" && qHasRecursive(rest)
		for _, target := range qOperands(rest) {
			if recursive {
				if reason := qOutside(target, home); reason != "" {
					a.raise(qDangerous, "rm -r "+reason)
				} else if a.cd != "" {
					a.raise(qDangerous, "rm -r after cd "+a.cd)
				}
			}
			if reason := qSensitivePath(target, home); reason != "" {
				a.raise(qDangerous, reason)
			}
		}
	case "chmod", "chown", "chgrp":
		a.raise(qChanges, "")
		if qHasRecursive(rest) {
			for _, target := range qOperands(rest) {
				if target == "/" || target == "~" || target == "~/" || target == "$HOME" || target == home {
					a.raise(qDangerous, name+" -R on "+target)
				}
			}
		}
	default:
		if !qReadOnlyCommands[name] {
			a.raise(qChanges, "")
			for _, target := range qOperands(rest) {
				if reason := qSensitivePath(target, home); reason != "" {
					a.raise(qDangerous, reason)
				}
			}
		}
	}

	if qOneOf(name, "mv", "cp", "rm", "ln", "chmod", "chown", "trash", "trash-put") {
		for _, arg := range rest {
			if strings.HasPrefix(arg, "-") || !strings.ContainsAny(arg, "*?[") {
				continue
			}
			a.matches = append(a.matches, qGlobPreview(arg))
		}
	}
}

func assessFind(a *qAssessment, args []string, home string, depth int) {
	for i, arg := range args {
		switch arg {
		case "-delete":
			a.raise(qChanges, "")
			// Nothing between the folders and -delete: all of it goes,
			// as with rm -r.
			all := true
			for _, word := range args[:i] {
				all = all && !strings.HasPrefix(word, "-") && word != "(" && word != "!"
			}
			for _, target := range args[:i] {
				if strings.HasPrefix(target, "-") {
					break
				}
				if a.cd != "" && qOutside(target, home) == "" || target == "." && a.cd != "" {
					a.raise(qDangerous, "find -delete after cd "+a.cd)
				}
				if target == "." || target == "./" {
					if all {
						a.raise(qDangerous, "find -delete on the whole current folder")
					}
					continue
				}
				if reason := qOutside(target, home); reason != "" {
					a.raise(qDangerous, "find -delete "+reason)
				}
			}
		case "-exec", "-execdir", "-ok", "-okdir":
			var inner []string
			for _, word := range args[i+1:] {
				if word == ";" || word == `\;` || word == "+" {
					break
				}
				inner = append(inner, word)
			}
			assessCall(a, inner, home, depth)
		case "-fprint", "-fprintf", "-fls", "-fprint0":
			a.raise(qChanges, "")
		}
	}
}

func assessGit(a *qAssessment, args []string) {
	sub := qFirstWord(args)
	rest := args
	for len(rest) > 0 && rest[0] != sub {
		rest = rest[1:]
	}
	if len(rest) > 0 {
		rest = rest[1:]
	}
	switch sub {
	case "status", "log", "diff", "show", "blame", "ls-files", "rev-parse", "describe", "shortlog", "grep", "ls-remote", "cat-file", "whatchanged":
		// --output writes the diff or log to a file; --ext-diff and
		// --textconv run programs the repository's config names.
		if qHasFlag(rest, "--output", "--ext-diff", "--textconv") {
			a.raise(qChanges, "")
		}
		// --upload-pack and --open-files-in-pager run a command, -O is
		// the pager's short form, and git takes any unique start of a
		// long option: one hi doesn't know isn't read-only.
		if !qLongFlagsKnown("git", rest) || (sub == "grep" && qHasShortFlag(rest, 'O')) {
			a.raise(qChanges, "")
		}
	case "reflog":
		if word := qFirstWord(rest); word != "" && word != "show" {
			a.raise(qChanges, "")
			if word == "expire" || word == "delete" {
				a.raise(qDangerous, "git reflog "+word+" throws away what undoes mistakes")
			}
		}
	case "stash":
		if word := qFirstWord(rest); word != "list" && word != "show" {
			a.raise(qChanges, "") // git stash, push, pop, apply: the working tree changes
		}
		if qOneOf(qFirstWord(rest), "drop", "clear") {
			a.raise(qDangerous, "git stash "+qFirstWord(rest)+" throws work away")
		}
	case "branch", "tag", "remote", "config", "worktree":
		if len(qOperands(rest)) > 0 || qHasFlag(rest, "-d", "-D", "--delete", "-m", "-M", "--unset", "--add") {
			a.raise(qChanges, "")
		}
	case "push":
		a.raise(qChanges, "")
		for _, arg := range rest {
			if arg == "-f" || arg == "--force" || strings.HasPrefix(arg, "--force-with-lease") || (strings.HasPrefix(arg, "+") && len(arg) > 1) {
				a.raise(qDangerous, "git push --force rewrites shared history")
			}
		}
	case "reset":
		a.raise(qChanges, "")
		if qHasFlag(rest, "--hard") {
			a.raise(qDangerous, "git reset --hard throws away changes")
		}
	case "clean":
		a.raise(qChanges, "")
		for _, arg := range rest {
			if (strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.Contains(arg, "f")) || arg == "--force" {
				a.raise(qDangerous, "git clean -f deletes untracked files")
			}
		}
	case "checkout", "restore":
		a.raise(qChanges, "")
		if qHasFlag(rest, "-f", "--force") || qOneOf(".", rest...) {
			a.raise(qDangerous, "git "+sub+" can throw away changes")
		}
	default:
		a.raise(qChanges, "")
	}
}

func assessDocker(a *qAssessment, args []string) {
	sub := qFirstWord(args)
	switch sub {
	case "ps", "images", "logs", "inspect", "version", "info", "stats", "top", "port", "history", "search":
	case "system", "volume", "image", "container", "network", "builder", "compose":
		action := ""
		if words := qOperands(args); len(words) > 1 {
			action = words[1]
		}
		switch {
		case action == "prune":
			a.raise(qDangerous, "docker "+sub+" prune deletes data")
		case qOneOf(action, "ls", "list", "inspect", "df", "ps", "logs", "images", "config", "history"):
		default:
			a.raise(qChanges, "")
		}
	default:
		a.raise(qChanges, "")
		if sub == "run" {
			for _, arg := range args {
				if arg == "--privileged" || strings.HasPrefix(arg, "/:") || strings.HasPrefix(arg, "-v=/:") {
					a.raise(qDangerous, "docker run with host access")
				}
			}
		}
	}
}

// qOutside says why a recursive delete target is outside the current folder,
// or returns "".
func qOutside(target, home string) string {
	switch {
	case target == "." || target == "./" || target == "*" || target == "./*" || target == ".*":
		return "on the whole current folder"
	case strings.Contains(target, "*") && strings.Trim(target, "*?./") == "":
		// */, */*, ./*/, **: nothing but wildcards names all of it.
		return "on the whole current folder"
	case strings.HasPrefix(target, "/"):
		return "on " + target
	case target == "~" || strings.HasPrefix(target, "~/") || strings.HasPrefix(target, "$HOME") || strings.HasPrefix(target, "${HOME}"):
		return "in the home folder"
	case target == ".." || strings.HasPrefix(target, "../") || strings.Contains(target, "/../"):
		return "outside the current folder"
	case strings.HasPrefix(target, "$"):
		return "on a path from a variable"
	case home != "" && strings.HasPrefix(target, home):
		return "in the home folder"
	}
	return ""
}

func qSensitivePath(target, home string) string {
	clean := strings.TrimPrefix(target, "~")
	if home != "" {
		clean = strings.TrimPrefix(clean, home)
	}
	switch {
	case strings.HasPrefix(target, "/etc") || strings.HasPrefix(target, "/boot") || strings.HasPrefix(target, "/usr") || strings.HasPrefix(target, "/dev/sd") || strings.HasPrefix(target, "/dev/nvme"):
		return "writes system files in " + target
	case strings.Contains(clean, ".ssh"):
		return "touches ~/.ssh"
	case strings.Contains(clean, ".config/hi"):
		return "touches hi's own settings"
	}
	return ""
}

func qGlobPreview(pattern string) string {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return fmt.Sprintf("%s is not a valid pattern", pattern)
	}
	switch len(matches) {
	case 0:
		return pattern + " matches nothing"
	case 1:
		return pattern + " matches 1 file: " + matches[0]
	}
	shown := matches
	more := ""
	if len(shown) > 8 {
		more = fmt.Sprintf(", and %d more", len(shown)-8)
		shown = shown[:8]
	}
	return fmt.Sprintf("%s matches %d files: %s%s", pattern, len(matches), strings.Join(shown, ", "), more)
}

func qSkipFlags(args []string) []string {
	for i, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			return args[i:]
		}
	}
	return nil
}

func qFirstWord(args []string) string {
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			return arg
		}
	}
	return ""
}

func qOperands(args []string) []string {
	var out []string
	operands := false
	for _, arg := range args {
		if arg == "--" && !operands {
			operands = true
			continue
		}
		if !operands && strings.HasPrefix(arg, "-") && arg != "-" {
			continue
		}
		out = append(out, arg)
	}
	return out
}

// qHidesCode says a word holds a command substitution as text, which
// the parser didn't see as one (it was quoted) and which bash runs when
// it works the word out as a number or a subscript.
func qHidesCode(text string) bool {
	return strings.Contains(text, "$(") || strings.Contains(text, "`")
}

// qSafeLongFlags are the long options hi knows to only read, for the
// commands people ask about most; qSafeLongFlagsAny are safe on every
// read-only command. They are matched whole: GNU programs take any
// unique start of a long option, so a list of the ones that write could
// never be complete (--outp, --in-pl), and a list of the ones that read
// can. An option not here isn't refused: the command asks first.
var qSafeLongFlagsAny = []string{"help", "version", "color", "colour", "no-color", "verbose", "quiet", "silent", "all",
	"human-readable", "ignore-case", "line-number", "count", "recursive", "reverse", "null", "zero", "zero-terminated",
	"lines", "bytes", "no-pager", "json", "no-headers", "no-heading", "numeric-sort", "unique", "max-depth", "summarize",
	"total", "si", "width", "delimiter", "fields", "characters", "only-delimited", "number", "show-all", "format",
	"time-style", "sort", "time", "brief", "unified", "context", "side-by-side", "ignore-all-space", "ignore-space-change",
	"ignore-blank-lines", "text", "long", "tree", "raw-output", "compact-output", "sort-keys", "arg", "argjson", "slurp",
	"null-input", "tab", "indent", "exit-status", "follow", "retry", "pid", "full", "forest", "no-headers", "headers",
	"utc", "universal", "iso-8601", "rfc-3339", "date", "reference", "dereference", "terse", "printf", "file-system",
	"kernel-name", "kernel-release", "machine", "nodename", "processor", "operating-system", "block-size", "apparent-size",
	"one-file-system", "threshold", "exclude", "inodes", "local", "print-type", "type", "output-delimiter", "complement",
	"squeeze-repeats", "truncate-set1", "check", "ignore-leading-blanks", "dictionary-order", "general-numeric-sort",
	"human-numeric-sort", "month-sort", "version-sort", "random-sort", "stable", "key", "field-separator", "merge",
	"skip-fields", "skip-chars", "repeated", "all-repeated", "group", "check-chars", "mega", "giga", "kilo", "wide", "seconds",
	"listening", "tcp", "udp", "numeric", "processes", "extended", "memory", "info", "ipv4", "ipv6", "query-gpu", "query",
	"id", "loop", "list-gpus"}

var qSafeLongFlags = map[string][]string{
	"ls":         {"almost-all", "directory", "classify", "group-directories-first", "size", "inode", "no-group", "numeric-uid-gid", "hide", "ignore", "indicator-style", "literal", "quote-name", "author", "escape", "file-type", "full-time", "hyperlink"},
	"grep":       {"extended-regexp", "fixed-strings", "perl-regexp", "regexp", "invert-match", "word-regexp", "line-regexp", "max-count", "files-with-matches", "files-without-match", "only-matching", "with-filename", "no-filename", "include", "exclude-dir", "after-context", "before-context", "binary-files", "no-messages", "byte-offset", "initial-tab", "label", "line-buffered", "dereference-recursive", "devices", "directories"},
	"rg":         {"hidden", "no-ignore", "no-ignore-vcs", "glob", "iglob", "type", "type-not", "files", "files-with-matches", "files-without-match", "fixed-strings", "word-regexp", "line-regexp", "invert-match", "smart-case", "case-sensitive", "max-count", "max-depth", "after-context", "before-context", "context", "only-matching", "no-line-number", "no-filename", "with-filename", "heading", "multiline", "multiline-dotall", "pcre2", "sort", "sortr", "stats", "count-matches", "column", "vimgrep", "trim", "max-columns", "follow", "regexp", "replace", "passthru", "unrestricted", "type-list", "search-zip", "binary", "no-messages", "one-file-system", "crlf", "encoding", "engine", "line-buffered", "max-filesize", "threads", "pretty", "no-config"},
	"fd":         {"hidden", "no-ignore", "no-ignore-vcs", "glob", "regex", "fixed-strings", "extension", "type", "max-depth", "min-depth", "exact-depth", "exclude", "follow", "full-path", "absolute-path", "list-details", "case-sensitive", "ignore-case", "size", "changed-within", "changed-before", "owner", "max-results", "print0", "strip-cwd-prefix", "one-file-system", "prune", "base-directory", "path-separator", "search-path", "unrestricted", "threads"},
	"du":         {"dereference-args", "separate-dirs", "exclude-from", "time", "files0-from"},
	"ps":         {"ppid", "user", "User", "group", "sid", "tty", "cols", "columns", "rows", "cumulative", "deselect", "quick-pid", "lines"},
	"tree":       {"dirsfirst", "filelimit", "noreport", "charset", "gitignore", "prune", "du", "sort", "matchdirs", "ignore-case", "fromfile", "filesfirst", "inodes", "device", "nolinks", "timefmt"},
	"diff":       {"recursive", "new-file", "report-identical-files", "minimal", "suppress-common-lines", "label", "ignore-case", "ignore-matching-lines", "strip-trailing-cr", "exclude-from", "starting-file", "show-c-function", "show-function-line", "normal", "ed", "rcs", "expand-tabs", "initial-tab", "no-dereference", "speed-large-files", "from-file", "to-file", "ignore-tab-expansion", "ignore-trailing-space"},
	"tail":       {"pid", "sleep-interval", "max-unchanged-stats"},
	"cat":        {"number-nonblank", "show-ends", "show-tabs", "show-nonprinting", "squeeze-blank"},
	"wc":         {"chars", "words", "max-line-length", "files0-from"},
	"lsblk":      {"fs", "paths", "output", "nodeps", "list", "pairs", "raw", "scsi", "topology", "ascii", "discard", "perms", "output-all", "inverse", "noheadings"},
	"stat":       {"cached"},
	"tr":         {"delete"},
	"journalctl": {"unit", "user", "system", "since", "until", "output", "boot", "priority", "grep", "kernel", "dmesg", "identifier", "catalog", "pager-end", "list-boots", "disk-usage", "no-full", "no-hostname", "user-unit", "facility", "case-sensitive", "output-fields", "show-cursor", "after-cursor", "cursor", "merge", "header", "field", "no-tail", "this-boot"},
	"free":       {"bytes", "kibi", "mebi", "gibi", "tera", "lohi", "committed", "count"},
	"nvidia-smi": {"list-gpus", "query-compute-apps", "query-gpu", "format", "id", "loop", "loop-ms", "display", "query-accounted-apps", "query-retired-pages"},
	"sed":        {"quiet", "silent", "regexp-extended", "null-data", "separate", "unbuffered", "line-length", "posix", "debug", "sandbox", "expression", "file", "in-place", "help", "version"},
	"git":        {"oneline", "stat", "graph", "all", "decorate", "no-decorate", "name-only", "name-status", "cached", "staged", "since", "until", "after", "before", "author", "committer", "grep", "format", "pretty", "abbrev-commit", "abbrev", "short", "porcelain", "branch", "follow", "patch", "no-patch", "reverse", "max-count", "skip", "first-parent", "merges", "no-merges", "date", "color", "no-color", "word-diff", "heads", "tags", "show-toplevel", "abbrev-ref", "verify", "quiet", "count", "numstat", "shortstat", "summary", "diff-filter", "ignore-all-space", "ignore-space-change", "unified", "topo-order", "date-order", "line-number", "ignore-case", "files-with-matches", "untracked-files", "ignored", "contains", "merged", "no-merged", "sort", "list", "verbose", "show-current", "remotes", "long", "always", "dirty", "others", "modified", "deleted", "stage", "exclude-standard", "full-name", "recurse-submodules", "left-right", "cherry-pick", "no-renames", "find-renames", "find-copies", "minimal", "patience", "histogram", "word-diff-regex", "color-words", "name-only", "raw", "full-index", "binary", "relative", "show-signature", "source", "simplify-by-decoration", "ancestry-path", "boundary", "no-walk", "walk-reflogs", "all-match", "invert-grep", "regexp-ignore-case", "extended-regexp", "fixed-strings", "perl-regexp", "word-regexp", "invert-match", "show-function", "function-context", "break", "heading", "null", "text", "no-index", "refs", "symref", "exit-code", "get-url", "is-inside-work-tree", "git-dir", "show-cdup", "show-prefix", "symbolic", "symbolic-full-name", "batch", "batch-check", "textconv-off", "numbered", "email", "help", "version", "no-pager", "stat-width", "compact-summary", "dirstat", "check", "ignore-submodules", "submodule", "no-ext-diff", "no-textconv", "no-color-moved", "color-moved", "indent-heuristic", "inter-hunk-context", "root", "combined", "cc", "show-notes", "no-notes", "notes", "expand-tabs", "encoding", "children", "parents", "objects", "unpacked", "branches", "glob", "exclude", "not", "stdin", "merge", "full-history", "dense", "sparse", "simplify-merges", "show-pulls", "date-format", "incremental", "line-porcelain", "show-name", "show-number", "show-email", "show-stats", "score-debug", "ahead-behind", "no-ahead-behind", "column", "no-column", "find-object", "pickaxe-all", "pickaxe-regex", "irreversible-delete", "break-rewrites", "no-prefix", "src-prefix", "dst-prefix", "line-prefix", "ita-invisible-in-index", "no-abbrev", "no-abbrev-commit", "candidates", "exact-match", "match", "first-match", "debug", "broken", "tags"},
}

// qAnyShortFlags are the read-only commands that have no short option
// that writes a file, runs a program, or changes the machine: any of
// theirs passes. test and [ are here because their -f and -d are
// questions, not options.
var qAnyShortFlags = map[string]bool{
	"ls": true, "cat": true, "head": true, "tail": true, "grep": true, "egrep": true, "fgrep": true, "rg": true,
	"wc": true, "uniq": true, "cut": true, "tr": true, "du": true, "df": true, "ps": true, "pwd": true,
	"echo": true, "printf": true, "which": true, "type": true, "whereis": true, "stat": true, "jq": true,
	"uname": true, "whoami": true, "id": true, "env": true, "printenv": true, "free": true, "uptime": true,
	"lsblk": true, "netstat": true, "basename": true, "dirname": true, "realpath": true, "readlink": true,
	"sha256sum": true, "sha1sum": true, "md5sum": true, "diff": true, "cmp": true, "column": true,
	"test": true, "[": true, "true": true, "false": true, "nproc": true, "lscpu": true, "lspci": true,
	"lsusb": true, "xxd": true, "hexdump": true, "od": true, "strings": true, "base64": true, "cd": true,
	"seq": true, "sleep": true, "command": true, "history": true, "locate": true, "pgrep": true, "nl": true,
	"comm": true, "join": true, "paste": true, "fold": true, "rev": true, "tac": true, "cal": true,
	"getent": true, "groups": true, "last": true, "w": true, "who": true, "dig": true, "host": true,
	"nslookup": true, "ping": true, "rocminfo": true, "glxinfo": true,
}

// qSafeShortFlags are the short options that only read, for the
// read-only commands that have others too. A letter with a colon takes a
// value: what follows it in the same word isn't read as options. Left
// out on purpose: sort -o, less -o -O -k, tree -o -R, fd -x -X, file -C,
// man -P -H -X -p, date -s, hostname -b -F, ss -D -K, lsof -D, tldr -u
// -c, nvidia-smi -f -r -e -p -c -pl -pm, rocm-smi -r.
var qSafeShortFlags = map[string]string{
	"less":       "aBcCdeEfFgGiIJKLmMnNqQrRsSuUVwWX~b:h:j:p:P:t:T:x:y:z:",
	"more":       "dlfpcsun:",
	"fd":         "HIusigaLp0lFd:t:e:E:c:j:S:",
	"fdfind":     "HIusigaLp0lFd:t:e:E:c:j:S:",
	"sort":       "bdfghiMnRrVcCmsuzk:t:S:T:",
	"tree":       "acdfghilnpqrstuvxACDFJNQSUX1L:P:I:H:T:",
	"file":       "bcdEhikLlNnprsSvzZ0e:F:f:m:P:",
	"man":        "aclwkfKdDuhVM:S:s:L:m:e:C:",
	"date":       "uRd:f:r:I:",
	"hostname":   "adfiIsyAV",
	"ss":         "hVHnraloeEkmpTisZzb460tudwxSMOQf:A:F:N:",
	"lsof":       "abChlnNOPRtUvVwxXKi:c:d:g:p:u:s:F:S:T:k:m:r:",
	"tldr":       "lhvrqp:L:f:",
	"nvidia-smi": "LhqxauBi:l:d:",
	"amd-smi":    "hvg:",
	"rocm-smi":   "aicvtfpPMubsSglhd:",
}

// qShortFlagsKnown says every short option in args is one hi knows to
// only read, for this command. A value that follows its option as its own
// word is not looked at, unless it starts with a dash: then it is read as
// options, and an unknown letter there asks first, the safe side.
func qShortFlagsKnown(name string, args []string) bool {
	if qAnyShortFlags[name] {
		return true
	}
	known := qSafeShortFlags[name]
	for _, arg := range args {
		if arg == "--" {
			return true
		}
		if len(arg) < 2 || arg[0] != '-' || arg[1] == '-' {
			continue
		}
		for i := 1; i < len(arg); i++ {
			letter := arg[i]
			if letter >= '0' && letter <= '9' {
				continue // head -20, grep -5
			}
			at := strings.IndexByte(known, letter)
			if letter == ':' || at < 0 {
				return false
			}
			if at+1 < len(known) && known[at+1] == ':' {
				break // the rest of the word is its value
			}
		}
	}
	return true
}

// qLongFlagsKnown says every long option in args is one hi knows to only
// read, spelled in full.
func qLongFlagsKnown(name string, args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return true
		}
		if !strings.HasPrefix(arg, "--") {
			continue
		}
		flag, _, _ := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if !slices.Contains(qSafeLongFlags[name], flag) && (name == "sed" || !slices.Contains(qSafeLongFlagsAny, flag)) {
			return false
		}
	}
	return true
}

// qHasAnyLongFlag says args hold a long option, for a command whose long
// options hi takes none of on trust.
func qHasAnyLongFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if strings.HasPrefix(arg, "--") {
			return true
		}
	}
	return false
}

func qHasFlag(args []string, flags ...string) bool {
	for _, arg := range args {
		for _, flag := range flags {
			if arg == flag || strings.HasPrefix(arg, flag+"=") {
				return true
			}
			// -i.bak style suffixes on short flags.
			if len(flag) == 2 && flag[0] == '-' && strings.HasPrefix(arg, flag) && !strings.HasPrefix(arg, "--") {
				return true
			}
		}
	}
	return false
}

// qHasShortFlag says whether a cluster of short flags, such as -Ei or
// -uo, holds one of letters. It doesn't stop at a letter that takes a
// value, so -e's script can read as flags too: a false yes is the safe
// side.
func qHasShortFlag(args []string, letters ...byte) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if len(arg) < 2 || arg[0] != '-' || arg[1] == '-' {
			continue
		}
		for _, letter := range letters {
			if strings.IndexByte(arg[1:], letter) >= 0 {
				return true
			}
		}
	}
	return false
}

func qHasRecursive(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if len(arg) > 4 && strings.HasPrefix("--recursive", arg) {
			return true // --recursive, and GNU's abbreviations of it
		}
		if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.ContainsAny(arg, "rR") {
			return true
		}
	}
	return false
}

func qOneOf(value string, options ...string) bool {
	for _, option := range options {
		if value == option {
			return true
		}
	}
	return false
}

// assessSed: sed is read-only unless it edits in place (-i, in any cluster
// such as -Ei), reads its script from a file, or its script writes (w, W,
// s///w) or runs (e, s///e) something.
func assessSed(a *qAssessment, args []string) {
	var scripts []string
	explicit, operands := false, false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case operands || arg == "-" || !strings.HasPrefix(arg, "-"):
			if !explicit && len(scripts) == 0 {
				scripts = append(scripts, arg)
			}
		case arg == "--":
			operands = true
		case arg == "--expression":
			if i+1 < len(args) {
				scripts, explicit, i = append(scripts, args[i+1]), true, i+1
			}
		case strings.HasPrefix(arg, "--expression="):
			scripts, explicit = append(scripts, strings.TrimPrefix(arg, "--expression=")), true
		case arg == "--file" || strings.HasPrefix(arg, "--file=") || arg == "--in-place" || strings.HasPrefix(arg, "--in-place="):
			a.raise(qChanges, "")
			explicit = true
		case strings.HasPrefix(arg, "--"):
			// Any other long option, and a shortened one such as --in-pl
			// or --expres=…, which GNU sed takes: hi can't say what it is.
			if !qLongFlagsKnown("sed", []string{arg}) {
				a.raise(qChanges, "")
			}
		default:
			// A cluster of short flags: -n, -E, -i[SUFFIX], -e SCRIPT, -f FILE.
			for j := 1; j < len(arg); j++ {
				switch arg[j] {
				case 'i', 'f':
					a.raise(qChanges, "")
					explicit = explicit || arg[j] == 'f'
					j = len(arg)
				case 'e':
					script := arg[j+1:]
					if script == "" && i+1 < len(args) {
						script, i = args[i+1], i+1
					}
					scripts, explicit = append(scripts, script), true
					j = len(arg)
				case 'l':
					if j == len(arg)-1 {
						i++ // -l N
					}
					j = len(arg)
				}
			}
		}
	}
	for _, script := range scripts {
		if qSedScriptWrites(script) {
			a.raise(qChanges, "")
		}
	}
}

// qSedScriptWrites says whether a sed script writes a file or runs a
// command: w, W, e, or s///w and s///e. A command hi doesn't know counts
// as one that does.
func qSedScriptWrites(script string) bool {
	i := 0
	more := func() bool { return i < len(script) }
	skipSpace := func() {
		for more() && (script[i] == ' ' || script[i] == '\t') {
			i++
		}
	}
	toEnd := func(stops string) {
		for more() && strings.IndexByte(stops, script[i]) < 0 {
			if script[i] == '\\' {
				i++
			}
			i++
		}
	}
	// delimited reads up to an unescaped delimiter, past it.
	delimited := func(delimiter byte) {
		for more() && script[i] != delimiter {
			if script[i] == '\\' {
				i++
			}
			i++
		}
		i++
	}
	address := func() {
		switch {
		case !more():
		case script[i] >= '0' && script[i] <= '9':
			for more() && (script[i] >= '0' && script[i] <= '9' || script[i] == '~') {
				i++
			}
		case script[i] == '$':
			i++
		case script[i] == '/':
			i++
			delimited('/')
		case script[i] == '\\' && i+1 < len(script):
			delimiter := script[i+1]
			i += 2
			delimited(delimiter)
		case script[i] == '+' || script[i] == '~':
			i++
			for more() && script[i] >= '0' && script[i] <= '9' {
				i++
			}
		}
		for more() && (script[i] == 'I' || script[i] == 'M') {
			i++
		}
	}
	for {
		for more() && strings.IndexByte(" \t\n;", script[i]) >= 0 {
			i++
		}
		if !more() {
			return false
		}
		address()
		skipSpace()
		if more() && script[i] == ',' {
			i++
			skipSpace()
			address()
		}
		skipSpace()
		if more() && script[i] == '!' {
			i++
			skipSpace()
		}
		if !more() {
			return false
		}
		command := script[i]
		i++
		switch command {
		case '{', '}', 'p', 'P', 'd', 'D', 'n', 'N', 'g', 'G', 'h', 'H', 'x', '=', 'z', 'F':
		case 'q', 'Q', 'l', 'L':
			skipSpace()
			for more() && script[i] >= '0' && script[i] <= '9' {
				i++
			}
		case '#', 'a', 'i', 'c', 'r', 'R':
			toEnd("\n") // text, or a file read
		case ':', 'b', 't', 'T', 'v':
			toEnd(";\n}")
		case 's', 'y':
			if !more() {
				return false
			}
			delimiter := script[i]
			i++
			delimited(delimiter)
			delimited(delimiter)
			for more() && strings.IndexByte(";\n}", script[i]) < 0 {
				if command == 's' && (script[i] == 'w' || script[i] == 'e') {
					return true
				}
				i++
			}
		default: // w, W, e, and what hi doesn't know
			return true
		}
	}
}
