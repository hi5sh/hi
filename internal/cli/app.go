package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// hi app runs a team's app and its dev box: its owners build in the dev
// box with coding agents and release from the dev page, and a lead
// (Hermes) helps the people in its Slack channel, files what they ask for
// as tickets, and watches the app. A team is a folder; its containers are
// rebuilt from it. See docs/specs/approved/hi_app_dev.md.
//
// This file is the command and its help. The app's settings and where
// they are kept are in app_config.go, hi app new and its questions in
// app_new.go, the folder and repository it makes in app_folder.go, the
// checks with Slack in app_slack_check.go, and up, down, rm, ls, status
// and logs in app_lifecycle.go.

// ---------------------------------------------------------------------------
// the command

// appStageCommands take stage for preview, and --stage for --preview.
var appStageCommands = map[string]bool{"data": true, "limit": true, "bom": true, "env": true, "jobs": true, "incidents": true, "helper": true}

func runApp(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		if os.Getenv(appSocketEnv) != "" {
			// In the lead's box: the lead's commands, not the machine's.
			fmt.Fprint(stdout, appLeadUsage())
			return 0
		}
		printAppUsage(stdout)
		return 0
	}
	command, rest := args[0], args[1:]
	// Stage is what people call the preview: the commands that name it
	// take either.
	if appStageCommands[command] {
		rest = slices.Clone(rest)
		for i, arg := range rest {
			switch arg {
			case "stage":
				rest[i] = appSlotPreview
			case "--stage":
				rest[i] = "--preview"
			}
		}
	}
	// The lead's own commands, inside its box.
	if command == "channel" {
		return exitCode(runAppChannel(rest, stdout), stderr)
	}
	if appLeadCommands[command] || appLeadOrHost[command] && os.Getenv(appSocketEnv) != "" {
		return exitCode(runAppLeadCommand(command, rest, stdin, stdout), stderr)
	}
	if code, ok := runSubcommand(appCommands(), command, rest, stdin, stdout, stderr); ok {
		return code
	}
	fmt.Fprintf(stderr, "hi: unknown app command %q\n\n", command)
	printAppUsage(stderr)
	return 2
}

// named runs do with the one app name the command takes.
func named(do func(name string, c commandCall) error) func(commandCall) error {
	return func(c commandCall) error {
		return withAppName(c.rest, func(name string) error { return do(name, c) })
	}
}

func appCommands() []subcommand {
	return []subcommand{
		{names: []string{"new"}, run: func(c commandCall) error { return appNew(c.rest, c.stdin, c.stdout) }},
		{names: []string{"adopt"}, run: func(c commandCall) error { return appAdoptCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"up"}, run: appUpCommand},
		{names: []string{"down"}, run: named(func(name string, c commandCall) error { return appDown(name, c.stdout) })},
		{names: []string{"move"}, run: func(c commandCall) error { return appMoveCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"machines"}, run: func(c commandCall) error { return appMachinesCommand(c.rest, c.stdout) }},
		{names: []string{"__receive"}, hidden: true, status: func(c commandCall) int { return runAppReceive(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"rebuild"}, run: named(func(name string, c commandCall) error { return appRebuild(name, c.stdout, c.stderr) })},
		{names: []string{"rm", "remove"}, run: func(c commandCall) error { return appRemove(c.rest, c.stdin, c.stdout) }},
		{names: []string{"rename"}, run: func(c commandCall) error { return appRename(c.rest, c.stdin, c.stdout) }},
		{names: []string{"ls", "list"}, run: func(c commandCall) error { return appList(c.stdout) }},
		{names: []string{"status"}, run: named(func(name string, c commandCall) error { return appStatus(name, c.stdout) })},
		{names: []string{"logs"}, run: func(c commandCall) error { return appLogs(c.rest, c.stdout, c.stderr) }},
		{names: []string{"usage"}, run: func(c commandCall) error { return appUsageCommand(c.rest, c.stdout) }},
		{names: []string{"upstream"}, run: func(c commandCall) error { return appUpstreamCommand(c.rest, c.stdout) }},
		{names: []string{"branches"}, run: func(c commandCall) error { return appBranchesCommand(c.rest, c.stdout) }},
		{names: []string{"jobs"}, run: func(c commandCall) error { return appJobsCommand(c.rest, c.stdout) }},
		{names: []string{"incidents"}, run: func(c commandCall) error { return appIncidentsCommand(c.rest, c.stdout) }},
		{names: []string{"job"}, run: func(c commandCall) error { return appJobCommand(c.rest, c.stdout) }},
		{names: []string{"gitlab"}, run: func(c commandCall) error {
			if len(c.rest) != 2 {
				return usageError{"usage: hi app gitlab <name> <group/project | host/group/project>"}
			}
			config, err := loadApp(c.rest[0])
			if err == nil {
				err = appCheckGitLab(c.rest[1])
			}
			if err != nil {
				return err
			}
			return appConnectGitLab(&config, c.rest[1], c.stdout)
		}},
		{names: []string{"github"}, run: func(c commandCall) error {
			if len(c.rest) != 2 {
				return usageError{"usage: hi app github <name> <owner/repository>"}
			}
			config, err := loadApp(c.rest[0])
			if err == nil {
				err = appCheckGitHub(c.rest[1])
			}
			if err != nil {
				return err
			}
			return appConnectGitHub(&config, c.rest[1], c.stdout)
		}},
		{names: []string{"snapshot"}, run: func(c commandCall) error { return appSnapshotCommand(c.rest, c.stdout) }},
		{names: []string{"snapshots"}, run: named(func(name string, c commandCall) error { return appSnapshotsCommand(name, c.stdout) })},
		{names: []string{"budget"}, run: func(c commandCall) error { return appBudgetCommand(c.rest, c.stdout) }},
		{names: []string{"restore"}, run: func(c commandCall) error { return appRestoreCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"rollback"}, run: func(c commandCall) error { return appRollbackCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"data"}, run: func(c commandCall) error { return appDataCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"say"}, run: func(c commandCall) error { return appSayCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"dev"}, run: func(c commandCall) error { return appDevCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"owners"}, run: func(c commandCall) error { return appOwnersCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"access"}, run: func(c commandCall) error { return appAccessCommand(c.rest, c.stdout) }},
		// ticket: its name before hi 2.5.14.
		{names: []string{"task", "tasks", "ticket", "tickets"}, run: func(c commandCall) error { return appTicketCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"backups"}, run: func(c commandCall) error { return appBackupsCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"key"}, run: func(c commandCall) error { return appKey(c.rest, c.stdin, c.stdout) }},
		{names: []string{"firecrawl"}, run: func(c commandCall) error { return appWebCommand(c.rest, c.stdout) }},
		{names: []string{"__relay"}, hidden: true, status: func(c commandCall) int { return runAppRelay(c.rest, c.stderr) }},
		{names: []string{"signin"}, run: func(c commandCall) error { return appSignin(c.rest, c.stdin, c.stdout) }},
		{names: []string{"member"}, run: func(c commandCall) error { return appMemberCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"env"}, run: func(c commandCall) error { return appEnv(c.rest, c.stdin, c.stdout) }},
		{names: []string{"ops"}, run: func(c commandCall) error { return appOpsCommand(c.rest, c.stdout) }},
		{names: []string{"slack"}, run: func(c commandCall) error { return appSlackCommand(c.rest, c.stdout) }},
		// knowledge: hi app slack ingest's name since hi_knowledge.md.
		{names: []string{"knowledge"}, run: func(c commandCall) error { return appSlackIngestCommand(c.rest, c.stdout) }},
		{names: []string{"heartbeat"}, run: func(c commandCall) error { return appHeartbeatCommand(c.rest, c.stdout) }},
		{names: []string{"watch"}, run: func(c commandCall) error { return appWatchCommand(c.rest, c.stdout) }},
		{names: []string{"freeze", "unfreeze", "pause", "unpause"}, run: func(c commandCall) error { return appStopCommand(c.name, c.rest, c.stdout) }},
		{names: []string{"limit"}, run: func(c commandCall) error { return appLimitCommand(c.rest, c.stdout) }},
		{names: []string{"bom"}, run: func(c commandCall) error { return appBomCommand(c.rest, c.stdout) }},
		{names: []string{"advisories"}, run: func(c commandCall) error { return appAdvisoriesCommand(c.rest, c.stdout) }},
		{names: []string{"advisory"}, run: func(c commandCall) error { return appAdvisoryCommand(c.rest, c.stdout) }},
		{names: []string{"__app"}, hidden: true, status: func(c commandCall) int { return runAppFirst(c.rest, c.stderr) }},
		{names: []string{"__snapshot-key"}, hidden: true, run: func(c commandCall) error { return appSnapshotKeyCommand(c.rest, c.stdout) }},
		{names: []string{"__resolver"}, hidden: true, status: func(c commandCall) int { return runAppResolver(c.rest, c.stderr) }},
		{names: []string{"__leadapi"}, hidden: true, status: func(c commandCall) int { return runAppLeadAPI(c.rest, c.stderr) }},
		{names: []string{"helper"}, run: func(c commandCall) error { return appHelperCommand(c.rest, c.stdout) }},
		{names: []string{"users"}, run: func(c commandCall) error { return appUsersCommand(c.rest, c.stdout) }},
		{names: []string{"models"}, run: func(c commandCall) error { return appModelsCommand(c.rest, c.stdout) }},
		{names: []string{"domain"}, run: func(c commandCall) error { return appDomainCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"addresses"}, run: func(c commandCall) error { return appAddressesCommand(c.rest, c.stdout) }},
		{names: []string{"entrances"}, run: func(c commandCall) error { return appEntrancesCommand(c.rest, c.stdout) }},
		{names: []string{"allow-ip"}, run: func(c commandCall) error { return appAllowIPCommand(c.rest, c.stdout) }},
		{names: []string{"sso"}, run: func(c commandCall) error { return appSSOCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"__serve"}, hidden: true, run: named(func(name string, c commandCall) error { return appServe(name, c.stdout, c.stderr) })},
	}
}

// appUpCommand is hi app up: a menu of the apps with no name, and a
// folder in place of a name for an app that was moved here.
func appUpCommand(c commandCall) error {
	rest := c.rest
	if len(rest) == 0 && interactive(c.stdin, c.stdout) {
		name, err := appPick(c.stdin, c.stdout, "Start or restart an app")
		if errors.Is(err, errMenuBack) {
			return nil
		}
		if err != nil {
			return err
		}
		rest = []string{name}
	}
	return withAppName(rest, func(name string) error {
		// A folder instead of a name: a team that was moved, or copied
		// from another machine.
		if strings.ContainsRune(name, '/') || name == "." {
			var err error
			if name, err = appAdopt(name, c.stdout); err != nil {
				return err
			}
		}
		return appUp(name, c.stdout)
	})
}

func withAppName(args []string, action func(string) error) error {
	if len(args) != 1 {
		return usageError{"name the app: hi app <command> <name>"}
	}
	return action(args[0])
}

func printAppUsage(w io.Writer) {
	fmt.Fprintln(w, `hi app runs an app for the people in one Slack channel. Its owners build it
with coding agents in the app's dev box and release it from the dev page; a lead
(Hermes) helps the people in the channel, files what they ask for as tasks, and
watches the app.

usage:
  hi app new <name>                a step-by-step setup: channel, people, members, code,
                                   in a new folder ./app-<name>; the app's bot is the server's
                                   Slack app, @hi
      [--dir <folder>]             the app's folder somewhere else
      [--from <file.json>]         the answers from a file; the
                                   app's own OpenRouter key from HI_APP_OPENROUTER_API_KEY, and
                                   its ChatGPT sign-in from HI_APP_CHATGPT_AUTH (an auth.json), and
                                   its Claude token from HI_APP_CLAUDE_TOKEN
  hi app adopt <name> <source>     the same setup for a project someone else wrote, such as one on
                                   GitHub (github.com/owner/name, owner/name, or a URL): the app keeps
                                   its own copy and never pushes to it; an owner's agent surveys it
  hi app adopt <name> <folder>     the same for a folder on this machine, copied without its history:
                                   what git would commit, without .git, secrets such as .env, or
                                   links that point outside it; the folder doesn't change
      [--ref <branch|tag|commit>]  where to start; upstream's default branch otherwise
      [--github <owner/name>]      keep the app's copy in a new private GitHub repository too
      [--shallow|--full]           only its latest commit, or its whole history (a folder: all of it) even over 1 GB
      [--dir, --from, --yes]       as for hi app new; --yes doesn't ask before adopting
  hi app up [<name>]               start or restart the app and keep it up, also after a reboot;
                                   without a name, pick it from a list
  hi app up <folder>               the same for an app whose folder moved or was copied here
  hi app down <name>               stop it; its folder stays
  hi app move <name> <machine>     move it to another machine with hi: a stop of about a minute,
                                   the same addresses, its snapshots with it
      [--check]                    only what the machine has and lacks for it
      [--now]                      don't wait for running tasks; their commits stay on their branches
      [--dir <folder>]             its folder there; the same path by default
      [--yes]                      don't ask first
  hi app machines                  this machine's key for moving apps, and the machines it takes them from
  hi app machines add <machine> <key>  take apps from that machine (its key runs only hi's receiving end)
  hi app machines rm <machine>     no longer take apps from it
  hi app rebuild <name>            hi's base image again, with Ubuntu's current packages, and the
                                   machine's apps on it: what fixes the image's advisories
  hi app rm [<name>]               stop it and remove it from this machine: its service, boxes,
                                   and folder; without a name, pick it from a list
      [--keep-folder]              keep the folder; hi app up <folder> brings the app back
      [--purge]                    delete its snapshots and its settings in the vault too
  hi app rm <folder> [--purge]     delete the folder of an app that isn't one here now (removed with
                                   its folder kept, moved, or copied here), for good
      [--yes]                      don't ask first
  hi app rename <name> <new>       give the app another name: in /hi <name>, its addresses, and
                                   its service; memory and snapshots stay
      [--yes]                      don't ask first
  hi app ls                        apps on this machine
  hi app status <name>             whether it is up, and its members
  hi app logs <name> [-f]          the lead's log; -f follows it
  hi app usage <name> [--preview] [--month YYYY-MM] [--json]
                                   how much people use the app, and which of its parts
  hi app say <name> <text|->       tell the lead something from this machine: hi posts it in the
                                   channel, and the lead answers in its thread; what it asks to
                                   change, the lead files as a task
      [--wait]                     wait for the answer and print it
  hi app dev <name>                the app's dev box, where owners build with agents over SSH:
                                   whether it runs, its NetBird name, and how to get in
      [restart | netbird [<key file>] | new-host-key]  a new box; join NetBird; a new host key
      [start <task> [--agent claude|codex]]  a task's branch, worktree, and herdr workspace
      [finish <branch> [--discard]]  once it's shipped: its worktree, workspace, branch, and task
      [allow [<site> [--why <what for>] | --remove <site>]]  the sites the dev box reaches, as
                                   owners allow them on the dev page; a database's name too
      [view [production on|off]]   whether the dev box sees production's logs, jobs, and tools
      [memory [show <id>... | rm <id> | on | off]]  what the dev box's agents learned and share
      [sites check [off|rules|watch]]  hi's own check of the sites the dev box asks for
  hi app owners <name>             the app's owners, who build in the dev box, and their SSH keys
      [add|remove <member ID>|<email> | key <member ID>|<email> <public key>|--remove]
  hi app access <name>             who reaches what: owners, developers (who build and
                                   publish), and contributors (who report bugs); nobody else
      [<member ID> developer|contributor|none]  an owner's change, also on the dev page: a
                                   developer has Chat, terminal, and SSH (pro and vibe mean
                                   it too); none takes the level away
      [key <member ID> <public key>|--remove]  a developer's or owner's SSH key for the dev box
  hi app task <name>               the app's tasks: GitHub Issues (gh) or GitLab issues (glab),
                                   where its repository is, or hi's own
      [list [--closed] | show <n> | add <title> [<body|->] | comment <n> <text|-> | close <n> [<comment>]]
      [edit <n> [--title <title>] <body|-> | files <n>]  --attach <file> on add and comment
  hi app channel <name> [--since 2h] [--ids]
                                      what was said in the channel (the last day by default); --ids adds each
                                      message's Slack timestamp. In the lead's box: no name, and --new for
                                      what the lead has not read yet
  hi app key <name> openrouter     give the app an OpenRouter key of its own (asked, never an
                                   argument); --unset goes back to this machine's. No box holds it:
                                   the app reaches models at $OPENROUTER_BASE_URL through hi
      [--from shared/<name>]       a shared key from the vault (hi server vault shared)
  hi app key <name> firecrawl --from shared/<name> --country <code>
                                   the app reads web pages at $FIRECRAWL_API_URL through hi, from
                                   that country; --unset stops it. No box holds the key
  hi app firecrawl <name> [--country <code>] [--monthly-credits <n>]
                                   its country, its month's credits, and the reads that failed
  hi app ops <name> [<channel ID> | new [<channel name>] | feed]
                                   App Ops: where the app's incidents, warnings, security, keys,
                                   and access go. A channel of its own (new: hi makes a private
                                   one), with its owners and developers invited; feed: the
                                   server's ops channel, as without one
  hi app slack <name>              which Slack app the app's bot is
  hi app slack shared <name>
                                   the server's Slack app, @hi, for the app: no Slack app of its own
  hi app slack channel <name> <channel ID>
                                   App Dev: move the app's channel, where people talk to @hi
  hi app knowledge <name> [add <channel> --by <owner> [--label L] [--from now|7d|30d|90d|all|<date>]
                                   | remove <channel>]  the app's knowledge: the Slack channels it
                                   records without taking part; @hi says so there, and keeps the
                                   log for good (hi app slack ingest is the same)
  hi app heartbeat <name> [<url> [--every 1m] | off | test]  a GET to an outside service, such as
                                   healthchecks.io, while the app runs: it alerts when they stop
  hi app watch <name>              the app's watcher, on its machine: health, network, advisories
      [--auto-freeze on|off]       whether it freezes the app on its own for the worst of them
  hi app freeze|unfreeze|pause|unpause <name> --why "…"  stop the app's boxes reaching anything,
                                   or pause them, within a minute, and undo it
  hi app signin <name> chatgpt     sign the app in to ChatGPT, for its roles on a ChatGPT plan: a
                                   code to type on any device; only the app's server refreshes it
  hi app signin <name> claude      the app's own Claude token, from claude setup-token (asked for):
                                   its Claude members use it before this machine's sign-in
      [--machine]                  use this machine's sign-in (Codex's, or Claude Code's) instead
      [--from shared/<name>]       Claude: a shared key from the vault (hi server vault shared)
  hi app signin <name> agy --file <token>  Antigravity (agy) in the dev box, as the app's own Google
                                   account: its ~/.gemini/antigravity-cli/antigravity-oauth-token.
                                   The box holds it, so anyone with SSH into the box can copy it
      [--machine | --unset]        this machine's agy sign-in instead, or none (no agy)
  hi app member <name> <role>      a member's agent, model, and who pays for it
      [--provider openrouter|chatgpt] [--model <model>] [--fallback <model on OpenRouter>]
      [--effort low|medium|high|xhigh|max]  how hard it thinks; medium unless set
                                   on ChatGPT, the fallback (the same model on OpenRouter unless
                                   given) takes over when the plan refuses; a running app restarts
  hi app env <name>                the settings the app gets, by name
  hi app env <name> KEY=VALUE...   add or change settings, for the app's boxes only (Stage and
                                   production): files in memory at /run/hi/settings, and environment
                                   variables from the box's start; KEY alone asks for the value
      [--file KEY=<path>]          a file, such as a certificate with its key: the app's boxes
                                   get it read-only, and $KEY holds its path there
      [--unset KEY]                remove one
      [--production]               production's only: a key that sends, posts, orders, or pays per
                                   call, which Stage mustn't use
      [--stage]                    a value of Stage's own, such as a test key; production
                                   keeps its own
      [--dev]                      the dev box's own, such as a test database's certificate; it
                                   gets no others, from its next start (hi app dev <name> restart)
      [KEY --from shared/<name>]   a shared key from the vault as that setting
      [--from <prefix>/<path>]     every name at a connected team store's path (hi server vault
                                   connect); --skip NAME leaves one out, --unset-from <path> drops
                                   it, and KEY=VALUE --override sets a name the path gives
  hi app env <name> --on-change files|restart|SIGHUP|SIGUSR1|SIGUSR2
                                   what a change does besides rewriting the files within a minute:
                                   nothing (files, the default), new boxes, or that signal
  hi app limit <name>              what Stage's model calls may cost a day, and spent today
      [stage <usd> | stage off]    set it ($5 a day unless set); production has one only with hi app budget
  hi app limit <name> memory       the boxes' memory: the dev box 16g, Stage's and production's 4g
      [dev|app <size>|default]     the app's own, such as dev 24g; running boxes get it at once
  hi app budget <name>             what the app's model calls cost through hi this month, by who
                                   and by model
      [--month YYYY-MM]            another month
      [--monthly <usd>|off] [--daily <usd>|off]  its budget: at it, hi stops the calls that cost money
  hi app bom <name> [v<n>|stage]   production's bill of materials (CycloneDX), or a release's
  hi app advisories <name>         known advisories for what production runs, from the app's own
                                   watcher, which matches them every night
  hi app advisory <name> ignore <id> --because "<why>" [--package <p>]
                                   an owner's word that one doesn't apply, until it changes;
                                   unignore <id> takes it back
  hi app snapshot <name>           take a snapshot now: the lead's memory, the app's record, and
                                   its data; the app keeps running. It takes one daily too
  hi app snapshots <name>          list them
  hi app restore <name> <snapshot>  put the app back as it was: a snapshot's ID, latest, v3 (the
                                   one taken before v3 went out), or a day (2026-10-12)
      [--code]                     put the code (repo/) back too
      [--from s3:https://<host>/<bucket> [--region <region>] [--folder <folder>]]
                                   after losing the machine: bring the app back here from its
                                   offsite copy
      [--yes]                      don't ask first
  hi app rollback <name> v2        put production back on v2, with its data as v2 left it; what was
                                   entered since is kept in a snapshot, and going forward the same
                                   way puts it back
      [--code-only]                the code alone; production's data stays as it is
      [--yes]                      don't ask first
  hi app data <name>               the app's data folders: production's, and Stage's fork of
                                   it with what Stage wrote itself
  hi app data <name> fork          Stage gets a new fork of production's data now (it gets
                                   one at every release): all of it, in seconds, with no copy
  hi app data <name> copy stage production  production starts from what Stage gathered;
                                   its own data is snapshotted first
      [--yes]                      don't ask first
  hi app data <name> stage empty   Stage starts empty at every release, for an app whose
                                   people's data Stage shouldn't show; stage fork undoes it
  hi app backups <name>            where snapshots are kept, and for how long
      [--offsite server]           copy them to the server's bucket (hi server backups), the
                                   default for an app that hasn't chosen; --offsite off stops
      [--offsite s3:https://<host>/<bucket>]  a bucket of this app's own instead (asks for
                                   its keys)
      [--region <region>]          that bucket's region, if it isn't us-east-1; hi reads it
                                   from a Backblaze, Wasabi, or AWS host itself
      [--keep 7,4,6]               how many daily, weekly, and monthly snapshots to keep;
                                   --keep default follows the server's plan
      [--show-key]                 the key they are encrypted with; keep a copy elsewhere
  hi app helper <name>             whether the app's pages have the helper, help and feedback
  hi app users <name>              who may open Stage and production: sign-in, each its own rule
      [stage|production|both off|team|channel|chosen <@group|email>,...|workspace]
                                   the app gets X-Hi-Email, X-Hi-Name, X-Hi-Groups, X-Hi-Level
      [stage|production on|off]    turn it on or off for an address, from the next page load
  hi app models <name> [on|off]    whether its developers pick the dev page chat's model and effort
  hi app models <name> show <agent> models|efforts <list>|server   what the chat's picker shows
                                   for claude, codex, or agy, such as show codex models sol,luna
                                   or show claude efforts low,medium,high; server follows the server's
  hi app addresses <name>          what its addresses on NetBird are named: this machine's domain
      [domain|netbird|<host>]      on https (hi net domain), the NetBird name, or a host name IT
                                   keeps in its DNS; asked in hi app new
      [names <production's name> | names production=<name> stage=<name> dev=<name>] [--https]
                                   a name for each address, which IT keeps; --https when their
                                   proxy ends TLS in front
  hi app entrances <name>          where the app is reachable: its NetBird peer, and the machine's
                                   other entrances it is on (hi net entrance)
      [<entrance> on [--dev] | <entrance> off]  put it on one, the dev page too with --dev,
                                   or take it off; says which DNS records to ask for
  hi app domain [<domain>|off]     a domain verified in NetBird for the apps on this machine
  hi app domain <name> on|off      the app at <name>.<domain>, its preview at
                                   <name>-preview.<domain>; off by default
  hi app allow-ip <name>           the only addresses the app's Stage and production let in
      [<ip,cidr> | off]            (NetBird's Access Control; needs hi app domain's token);
                                   hi puts back exactly this list every minute, so add an
                                   address here, not in NetBird's dashboard
  hi app sso provider add <name> <issuer>  an OIDC provider for signing in (Google Workspace,
      [--client-id <id>] [--groups-claim <c>]  Entra ID, Keycloak, Auth0, Okta...); asks for the secret
  hi app sso <name> on <provider> people without the link sign in to the app, needing
      [--domain <d>] [--group <g>] [--anyone]  these rules; on a name that stays (hi app domain)
  hi app sso [<name> [off]]        the providers and apps; an app's rules and last sign-ins
  hi app github <name> <owner/repo>  put the project on GitHub (a new private repository, or an
                                   empty one); the app pushes every merge there
  hi app gitlab <name> <group/project | host/group/project>
                                   the same on GitLab, gitlab.com or your own, with glab
  hi app jobs <name> [--stage]     the app's long work: each job's state, count, rate a day, last error
  hi app job <job> [--running|--blocked|--failed|--finished] [--done <n>] [--total <n>] [--note <text>]
                                   in the app's box, from its code: say how far a long job is
  hi app incidents <name> [<id>]   what went wrong while nobody looked, and what the lead did about it
                                   (--rules: the decisions the people made about the app's jobs)
  hi app upstream <name>           for an adopted project: fetch the project it came from, and say
                                   where dev stands against it and what's new there
  hi app branches <name> [--fetch] the branches people pushed to the app's GitHub or GitLab project
                                   from their own machines; the dev page adds them to the preview

An app is its folder. hi finds it by name through `+appsDir()+`.`)
}
