package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

var version = "dev"

// Main runs hi with the process's arguments and exits with its status.
func Main() {
	// In an app's box, hi is also hi-env (app_settings_live.go).
	if filepath.Base(os.Args[0]) == "hi-env" {
		os.Exit(runHiEnv(os.Args[1:], os.Stderr))
	}
	setTerminalBackground()
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// setTerminalBackground tells Lip Gloss whether the terminal is dark, so it
// never asks the terminal: a terminal that answers late leaves its reply,
// such as ^[[34;1R, in the shell after hi exits. hi's colours read on both;
// COLORFGBG says when the background is light (third_party/bubbletea/HI.md).
func setTerminalBackground() {
	dark := true
	if colors := os.Getenv("COLORFGBG"); strings.Contains(colors, ";") {
		background, err := strconv.Atoi(colors[strings.LastIndex(colors, ";")+1:])
		dark = err != nil || (background != 7 && background < 9)
	}
	lipgloss.SetHasDarkBackground(dark)
}

// command is one of hi's top-level commands. The table below is the one
// place that says which exist: run dispatches from it, and a test holds
// the help text and the command reference to it.
type command struct {
	// names are the command's name, then other names that run it.
	names []string
	// hidden is on for a command people don't type: an old name that
	// still works, or one hi's own units and boxes run. It is in neither
	// the help nor the command reference.
	hidden bool
	// run gets the whole line, the command's name first.
	run func(args []string, stdin io.Reader, stdout, stderr io.Writer) int
}

// subcommand is one command of a group (hi app, hi server, hi compute).
// Each group's table is the one place that says which exist: the group
// dispatches from it, and a test holds its help and the command reference
// to it.
type subcommand struct {
	// names are the command's name, then other names that run it.
	names []string
	// hidden is on for what people don't type: hi's own units and boxes
	// run it, or it is an old name that only says where the thing went.
	hidden bool
	// run does it. status is for the few that print their own errors
	// and give an exit status.
	run    func(commandCall) error
	status func(commandCall) int
}

// commandCall is one command as typed: its name, and what follows.
type commandCall struct {
	name           string
	rest           []string
	stdin          io.Reader
	stdout, stderr io.Writer
}

// runSubcommand runs name from the table; false when it isn't there.
func runSubcommand(table []subcommand, name string, rest []string, stdin io.Reader, stdout, stderr io.Writer) (int, bool) {
	for _, known := range table {
		if !slices.Contains(known.names, name) {
			continue
		}
		call := commandCall{name: name, rest: rest, stdin: stdin, stdout: stdout, stderr: stderr}
		if known.status != nil {
			return known.status(call), true
		}
		return exitCode(known.run(call), stderr), true
	}
	return 0, false
}

// commands builds the table. A function, not a variable: some commands
// run hi again through run.
func commands() []command {
	return []command{
		{names: []string{"help", "-h", "--help"}, run: func(_ []string, _ io.Reader, stdout, _ io.Writer) int {
			printUsage(stdout)
			return 0
		}},
		{names: []string{"version", "-v", "--version"}, run: func(_ []string, _ io.Reader, stdout, _ io.Writer) int {
			fmt.Fprintf(stdout, "hi %s\n", version)
			return 0
		}},
		{names: []string{"adduser"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			if len(args) != 2 {
				fmt.Fprintln(stderr, "usage: hi adduser <username>")
				return 2
			}
			if err := addUser(args[1], stdin, stdout, stderr); err != nil {
				fmt.Fprintf(stderr, "hi: %v\n", err)
				return 1
			}
			return 0
		}},
		{names: []string{"install"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runInstall(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"uninstall"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runUninstall(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"net"}, run: runNet},
		{names: []string{"update"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runUpdate(args[1:], stdin, stdout, stderr)
		}},
		// hi admin went into hi server; it says so.
		{names: []string{"admin"}, hidden: true, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runAdminGone(stderr)
		}},
		{names: []string{"people"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runPeople(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"skill", "skills"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runSkill(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"q"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runQ(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"agency", "agencies"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runAgency(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"chat"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runChat(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"box"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runBox(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"agent"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runAgent(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"app"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runApp(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"dev"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runDev(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"bundle", "bundles"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runBundle(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"shell-init"}, run: func(args []string, _ io.Reader, stdout, stderr io.Writer) int {
			return runShellInit(args[1:], stdout, stderr)
		}},
		{names: []string{"init"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runInit(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"login"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			if len(args) != 2 {
				fmt.Fprintln(stderr, "usage: hi login <hf|colab|runpod|shadeform>")
				return 2
			}
			return exitCode(login(args[1], stdin, stdout, stderr), stderr)
		}},
		{names: []string{"compute"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runCompute(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"data"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runData(args[1:], stdin, stdout, stderr)
		}},
		// hi connect and hi disconnect are hi server join and leave.
		{names: []string{"connect"}, hidden: true, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			oldNameHint(stderr, args)
			return runConnect(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"disconnect"}, hidden: true, run: func(args []string, _ io.Reader, stdout, stderr io.Writer) int {
			oldNameHint(stderr, args)
			return runDisconnect(args[1:], stdout, stderr)
		}},
		{names: []string{"heartbeat"}, run: func(args []string, _ io.Reader, stdout, stderr io.Writer) int {
			return runHeartbeat(args[1:], stdout, stderr)
		}},
		{names: []string{"serve"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runServe(args[1:], stdin, stdout, stderr)
		}},
		// hi org is hi server's name from before v2.6.67.
		{names: []string{"server", "org"}, run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return runOrg(args[1:], stdin, stdout, stderr)
		}},
		{names: []string{"verify"}, run: func(args []string, _ io.Reader, stdout, stderr io.Writer) int {
			if len(args) != 2 || args[1] != "strix" {
				fmt.Fprintln(stderr, "usage: hi verify strix")
				return 2
			}
			if result := verifyStrix(stdout); result.failures > 0 {
				return 1
			}
			return 0
		}},
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}
	for _, command := range commands() {
		if slices.Contains(command.names, args[0]) {
			return command.run(args, stdin, stdout, stderr)
		}
	}
	return unknownCommand(args[0], stderr)
}

func unknownCommand(name string, stderr io.Writer) int {
	fmt.Fprintf(stderr, "hi: unknown command %q\n\n", name)
	printUsage(stderr)
	return 2
}

// runNet is hi net: NetBird on this machine, and hi net expose and domain.
func runNet(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) >= 2 && args[1] == "expose" {
		return runNetExpose(args[2:], stdin, stdout, stderr)
	}
	if len(args) >= 2 && args[1] == "entrance" {
		if err := runNetEntrance(args[2:], stdout, stderr); err != nil {
			return exitCode(err, stderr)
		}
		return 0
	}
	if len(args) >= 2 && args[1] == "dns" {
		if err := runNetDNS(args[2:], stdin, stdout, stderr); err != nil {
			return exitCode(err, stderr)
		}
		return 0
	}
	if len(args) >= 2 && args[1] == "domain" {
		if err := runNetDomain(args[2:], stdin, stdout, stderr); err != nil {
			return exitCode(err, stderr)
		}
		return 0
	}
	var err error
	switch {
	case len(args) == 1:
		err = connectNetBird("", stdin, stdout, stderr)
	case len(args) == 2 && (args[1] == "status" || args[1] == "down" || args[1] == "reconnect"):
		err = runNetBirdLifecycle(args[1], stdin, stdout, stderr)
	case len(args) == 3 && args[1] == "--setup-key-file" && args[2] != "":
		err = connectNetBird(args[2], stdin, stdout, stderr)
	default:
		printNetUsage(stderr)
		return 2
	}
	if err != nil {
		fmt.Fprintf(stderr, "hi: %v\n", err)
		return 1
	}
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `hi prepares hi5 development machines and projects.

Usage:
  hi adduser <name>             Create a user with render and video access
  hi install                    Choose workstation software to install or remove
  hi install <tool>... | --all  Install the named tools, or all of them
  hi install --list             List the tools and whether they are installed
  hi uninstall <tool>...        Remove the named tools
  hi net                        Securely enroll this machine with NetBird
  hi net status                 Show NetBird connection status
  hi net down                   Disconnect NetBird
  hi net reconnect              Reconnect an enrolled NetBird peer
  hi net expose <port>          Put a local service on a temporary public address (hi net expose help)
  hi net domain <domain>        https for the apps' addresses on this machine, with a domain of yours
  hi net entrance               Where the machine answers for its apps besides NetBird, such as the office LAN
  hi net dns                    Where the apps' names are kept (DNS views), and where they lead in each
  hi compute                    Start and use remote GPU machines (Colab, Hugging Face, RunPod, Shadeform)
  hi login <hf|colab|runpod|shadeform>
                                Sign in to a compute provider
  hi data                       Download your team's Hugging Face datasets, models, and buckets
  hi serve llm <recipe>         Serve a model with an OpenAI-compatible API, rented or on this machine
                                (hi serve help; not hi server)
  hi init [<template> <dir>]    Start a project from a template (python, web, webapp, service, pipeline, ml, autoresearch-ml)
  hi q <what you want to do>    Ask an AI model for a shell command, then run, copy, or explain it
  hi q                          Chat with it; hi q --setup chooses the model and sets up the shell
  hi chat                       Your org's chat, here: hi chat connect chat.<your org's domain> first
  hi agency                     This server's organisations of AI agents, which work day and night (hi agency help)
  hi shell-init bash|zsh        The shell integration for hi q, for eval in an rc file
  hi agent [claude|codex|hermes|agy] [task]
                                Hand a task to a coding agent in a box and get its report (hi agent help)
  hi agent best-of <n> <task>   The same task in n boxes, checked and ranked; --score runs rounds that keep only gains
  hi agent brainstorm <question>
                                Several agents give ideas alone; one compiles them into a proposal
  hi app new|up|down|ls <name>  An app in a Slack channel: owners build it in a dev box, a Hermes lead helps the people (hi app help)
  hi server                     The hi server on this machine: its admin page for the apps, approvals and
                                spend, shared keys, templates and data; devices join it (hi server help)
  hi dev                        In an app's dev box: preview, ship, ask for a site, a second opinion (hi dev help)
  hi people                     Everyone on this machine, by email, with their level in each app (hi people help)
  hi bundle ls|show             Bundles for hi agent --bundle: skills and the tools they need
  hi box shell|run              Run a shell or a command in a rootless box with no credentials
  hi skills                     Find, install, and update agent skills from skills.sh (hi skill help);
                                hi skill add hi teaches agents to use hi
  hi verify strix               Check an installed Strix Halo workstation
  hi heartbeat [<url> [--every 5m]|off|test]
                                This machine's heartbeat to a service such as healthchecks.io, which alerts when it stops
  hi update [--check|--back]    Update hi to the latest release, and restart a hi server or app running the old one;
                                --back puts back the hi from before the last update
  hi version                    Print the installed version
  hi help                       Show this help`)
}

func printNetUsage(w io.Writer) {
	fmt.Fprintln(w, `usage:
  hi net
  hi net --setup-key-file <path>
  hi net status
  hi net down
  hi net reconnect
  hi net expose <port> [--max 1h] [--link | --password T | --pin P | --groups G | --public] [--detach]
  hi net expose ls | stop <name> | stop --all        (hi net expose help)
  hi net domain [<domain> --dns <provider> | --unset]   https for the apps' addresses
  hi net entrance [add <name> --listen <address:port> … | rm <name>]   the apps on the machine's
                                                       own address too (hi net entrance help)
  hi net dns [add <view> … | point <view> <entrance> | show | done | rm]   where the apps'
                                                       names are kept, and lead (hi net dns help)`)
}

func readLine(r io.Reader) (string, error) {
	var line strings.Builder
	var next [1]byte
	for {
		n, err := r.Read(next[:])
		if n == 1 {
			switch next[0] {
			case '\n':
				return line.String(), nil
			case '\r':
			default:
				line.WriteByte(next[0])
			}
		}
		if err != nil {
			return line.String(), err
		}
	}
}

func validHostname(hostname string) bool {
	if len(hostname) == 0 || len(hostname) > 64 {
		return false
	}
	for _, label := range strings.Split(hostname, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, char := range label {
			if (char < 'a' || char > 'z') &&
				(char < 'A' || char > 'Z') &&
				(char < '0' || char > '9') &&
				char != '-' {
				return false
			}
		}
	}
	return true
}
