package cli

import (
	"fmt"
	"io"
	"strings"
)

// hi server is the organization: devices join and leave it, and its server
// runs on one box. The commands that join (once hi connect and hi
// disconnect) are handled here; everything else is the server's, in
// runOrgServer. hi server, hi connect, and hi disconnect still run these, and
// are never removed: old units and scripts keep running.

func runOrg(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printOrgUsage(stdout)
		return 0
	}
	command, rest := args[0], args[1:]
	if code, ok := runSubcommand(orgCommands(), command, rest, stdin, stdout, stderr); ok {
		return code
	}
	if serveOwns(command) {
		fmt.Fprintf(stderr, "hi: hi server is the server your machines and people join; did you mean hi serve %s?\n", command)
		return 2
	}
	fmt.Fprintf(stderr, "hi: unknown server command %q\n\n", command)
	printOrgUsage(stderr)
	return 2
}

// orgCommands are hi server's commands.
func orgCommands() []subcommand {
	return []subcommand{
		{names: []string{"join"}, status: func(c commandCall) int {
			if len(c.rest) == 0 {
				fmt.Fprintln(c.stderr, "usage: hi server join <server> [--user NAME] [--no-wait]")
				return 2
			}
			return exitCode(connectCommand(c.rest, c.stdout, c.stderr), c.stderr)
		}},
		{names: []string{"status"}, run: func(c commandCall) error {
			err := connectStatusCommand(c.rest, c.stdout)
			if _, set := loadAdminConfig(); set && len(c.rest) == 0 {
				fmt.Fprintln(c.stdout)
				if pageErr := adminStatus(c.stdout); err == nil {
					err = pageErr
				}
			}
			if len(c.rest) == 0 && orgUserUnitHere() {
				fmt.Fprintln(c.stdout)
				vaultBrief(c.stdout)
			}
			return err
		}},
		// The admin page is the server's (hi_server_apps.md, release 3).
		{names: []string{"link"}, run: func(c commandCall) error { return adminLinkCommand(c.rest, c.stdout) }},
		{names: []string{"address"}, run: func(c commandCall) error { return adminAddressCommand(c.rest, c.stdout) }},
		{names: []string{"mail", "email"}, run: func(c commandCall) error { return adminMailCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"sites"}, run: func(c commandCall) error { return adminSitesCommand(c.rest, c.stdout) }},
		{names: []string{"vault"}, run: func(c commandCall) error { return vaultCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"backups"}, run: func(c commandCall) error { return serverBackupsCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"firecrawl"}, run: func(c commandCall) error { return serverFirecrawlCommand(c.rest, c.stdout) }},
		{names: []string{"solidcraft"}, run: func(c commandCall) error { return serverSolidcraftCommand(c.rest, c.stdout) }},
		{names: []string{"endpoint", "endpoints"}, run: func(c commandCall) error { return serverEndpointCommand(c.rest, c.stdout) }},
		{names: []string{"chat"}, run: func(c commandCall) error { return serverChatCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"talk"}, run: func(c commandCall) error { return serverTalkCommand(c.rest, c.stdout) }},
		{names: []string{"__chat"}, hidden: true, run: func(c commandCall) error { return chatServe(c.stderr) }},
		{names: []string{"agency", "agencies"}, run: func(c commandCall) error { return serverAgencyCommand(c.rest, c.stdout) }},
		{names: []string{"__agencies"}, hidden: true, run: func(c commandCall) error { return agencyServe(c.stderr) }},
		{names: []string{"devcost"}, run: func(c commandCall) error { return serverDevCostCommand(c.rest, c.stdout) }},
		{names: []string{"restore"}, run: func(c commandCall) error { return serverRestoreCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"__page"}, hidden: true, run: func(c commandCall) error { return adminServe(c.stderr) }},
		{names: []string{"__job"}, hidden: true, status: func(c commandCall) int { return adminJobMain(c.rest, c.stderr) }},
		{names: []string{"__askpass"}, hidden: true, status: func(c commandCall) int { return adminAskpassMain(c.rest, c.stdout, c.stderr) }},
		{names: []string{"key"}, run: func(c commandCall) error { return connectKeyCommand(c.rest, c.stdout) }},
		{names: []string{"leave"}, status: func(c commandCall) int { return runDisconnect(c.rest, c.stdout, c.stderr) }},
		{names: []string{"init"}, run: func(c commandCall) error { return orgInitCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"run"}, run: func(c commandCall) error { return orgRunCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"provider"}, run: func(c commandCall) error { return orgProviderCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"user"}, run: func(c commandCall) error { return orgUserCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"requests"}, run: func(c commandCall) error { return orgRequestsCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"approve", "deny"}, run: func(c commandCall) error { return orgDecideCommand(c.name, c.rest, c.stdout, c.stderr) }},
		{names: []string{"ls"}, run: func(c commandCall) error { return orgListCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"stop"}, run: func(c commandCall) error { return orgStopCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"audit"}, run: func(c commandCall) error { return orgAuditCommand(c.rest, c.stdout, c.stderr) }},
		// hi server slack link is a device's; the rest is the server's.
		{names: []string{"slack"}, status: func(c commandCall) int {
			if len(c.rest) > 0 && c.rest[0] == "link" {
				return orgSlackLink(c.rest[1:], c.stdout, c.stderr)
			}
			return exitCode(orgSlackCommand(c.rest, c.stdin, c.stdout, c.stderr), c.stderr)
		}},
		{names: []string{"netbird"}, run: func(c commandCall) error { return orgNetBirdCommand(c.rest, c.stdin, c.stdout) }},
		{names: []string{"approvers"}, run: func(c commandCall) error { return orgApproversCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"owner"}, run: func(c commandCall) error { return orgOwnerCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"admins"}, run: func(c commandCall) error { return orgAdminsCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"policy"}, run: func(c commandCall) error { return orgPolicyCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"spend"}, run: func(c commandCall) error { return orgSpendCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"ai"}, run: func(c commandCall) error { return orgAICommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"live", "viewer", "wall"}, hidden: true, status: func(c commandCall) int {
			command, stderr := c.name, c.stderr
			fmt.Fprintf(stderr, "hi: hi server %s is gone: the admin page shows what runs and what waits (Running and Requests), and a wall screen opens a wall link from it, in a browser. On this machine: hi server init.\n", command)
			return 1
		}},
		{names: []string{"templates"}, run: func(c commandCall) error { return orgTemplatesCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"data"}, run: func(c commandCall) error { return orgDataCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"expose"}, run: func(c commandCall) error { return orgExposeCommand(c.rest, c.stdout, c.stderr) }},
		{names: []string{"net"}, run: func(c commandCall) error { return orgNetCommand(c.rest, c.stdin, c.stdout, c.stderr) }},
		{names: []string{"watch"}, hidden: true, status: func(c commandCall) int {
			fmt.Fprintln(c.stderr, "hi: hi server watch is gone: apps watch themselves on their own machine (hi app watch), and this machine's heartbeat is hi heartbeat <url>.")
			return 1
		}},
	}
}

// orgSlackLink links this device's user to their Slack account, with the
// code /hi link gave them.
func orgSlackLink(args []string, stdout, stderr io.Writer) int {
	if err := connectSlackCommand(args); err != nil {
		return exitCode(err, stderr)
	}
	fmt.Fprintln(stdout, "Linked. Slack now sends you messages about your requests, and its Home tab shows your machines.")
	return 0
}

func printOrgUsage(w io.Writer) {
	fmt.Fprintln(w, `hi server is the server your machines and people join. It keeps who belongs
and their devices, holds the provider keys, and approves and counts what
compute costs, so nothing paid starts without an approval. It serves your
team's shared keys, private project templates (hi init), and Hugging Face
datasets and models (hi data). Without joining, hi compute uses your own keys.

On any device:
  hi server join <server> [--user NAME] [--no-wait]
                                       Join: enroll this device and wait for an admin's approval
  hi server join <server> --agent NAME --owner PERSON
                                       Enroll an agent that runs on its own, such as a build bot
  hi server status                     Server, user, group, and managed providers
  hi server key                        This device's public key, for an admin to pre-approve
  hi server slack link <code>          Link your Slack account, with the code from /hi link
  hi server leave                      Forget the server and delete this device's key

On the server box:
  hi server init --owner <Slack ID> --email <address> [--setup-key-file F [--management-url URL]] [--listen ADDR] [--local | --netbird F]
                                       Create the server and its owner here, and start it and the admin page;
                                       with a setup key, on a NetBird peer of its own
  hi server run                        Serve clients (hi-server.service runs it)
  hi server owner [<Slack ID> --email <address>]
                                       The server's owner, who owns the machine and its apps too; or hand it on
  hi server admins [add <Slack ID> --name <user> [--email E] | remove <user>]
                                       The server's admins: they approve, and run the machine's apps on the admin page
  hi server link [<admin>]             A new sign-in link to the admin page, for 14 days; the old one ends
  hi server address [<host> [--https] | <name>.<domain> | default]
                                       The admin page's name: one under this machine's domain, which hi keeps
                                       (the peer's name by default), or one the IT team keeps
  hi server mail [set ... | test <address> | off]
                                       How the machine sends email: sign-in links and invitations
  hi server vault [init|unlock|lock|recovery|ls|history|rollback|forget|shared|connect|move]
                                       The vault every secret hi keeps is in, encrypted on disk
  hi server backups [--bucket s3:https://<host>/<bucket> | on|off <app>... | now [--server]]
                                       One S3 bucket for every app's snapshots and the server's own state, the daily
                                       plan (--at, --keep, --limit-upload), and each app's last copy and check;
                                       test-restore [<app>... | --server] restores to a folder of its own and checks
  hi server firecrawl [--country <code>] [--monthly-credits <n>] [--app-warn <percent>] [--warn-credits <n>] [--warn-left <n>]
                                       The apps' web reads: their default country and credits, when an app's ops
                                       channel and the server's hear of credits, and what Firecrawl says is left
  hi server firecrawl [--local on|off] [--local-countries <code>,...]
                                       Firecrawl Local on this machine reads first, for visitors from these countries
  hi server firecrawl --local update   Build the newest Firecrawl Local from crates.io, with Chromium's newest, and
                                       move the web box to it; the apps read through the old one until it starts
  hi server solidcraft [on|off]        3D models in the apps: SolidCraft, which reads STEP and other CAD files, in every
                                       app's boxes on this machine; on downloads it once (160 MB)
  hi server endpoint [add <name> --url <url> --key shared/<name> [--at-once N] | test|remove <name>]
                                       The org's own model servers, as a DGX farm: their models, which read pictures,
                                       how many calls this machine sends at once; pages <name>/<model> | openrouter
                                       says where the Pages part reads, and is <name>/<model> <model> its fallback
  hi server chat [on|off|limit|models|key|people|rm]
                                       The org's chat at chat.<domain>: OpenRouter's models and the org's own, with
                                       the chats encrypted on this machine; hi server chat help says more
  hi server talk [on|off|model|limit]  The voice: people talk with a chat, or with the coder on an app's dev page, and
                                       show it their screen; hi server talk help says more
  hi server agency [on|off|limit|most|builder|key|search]
                                       Organisations of AI agents at agencies.<domain>, which work day and night by
                                       rules that people set; hi server agency help says more
  hi server devcost [--rate <amount>] [--currency <code>] [--pause|--minimum|--round|--shortest <minutes>] [--daily <hours>]
                                       The hourly cost of the people who build the apps, and how hi counts their
                                       time on the dev pages; --defaults puts hi's rules back
  hi server restore --from s3:https://<host>/<bucket>/<server>
                                       On a new machine: the server, its vault, admin page, and apps, from the bucket
  hi server sites [allow <site> [--why W] | remove <site> | org on|off]
                                       What every app's dev box reaches beyond its own list
  hi server provider add|remove <p>    Store or remove a provider key (runpod, shadeform)
  hi server provider list              Show managed providers
  hi server user add <u> --group G [--key K]
                                       Add a user; --key pre-approves a device
  hi server user remove <u>            Remove a user and all their devices
  hi server user list                  Users, groups, and devices
  hi server requests [--all]           Pending requests (--all: every request)
  hi server approve <id> [--group G]   Approve an enrollment or compute request
  hi server deny <id> [--reason R]     Deny a request
  hi server ls                         Everything running, for every user
  hi server stop <name> | --user U | --all
                                       Stop instances
  hi server audit [--since 7d]         Requests, approvals, starts, and stops
  hi server slack setup                Connect a Slack app
  hi server slack manifest             Print the Slack app's manifest, to create it from
  hi server slack off | on             Disconnect from Slack and keep the tokens, or connect again
  hi server netbird [set | unset]      The NetBird setup key the machine's apps join with: reusable, kept in the vault
  hi server approvers add <Slack ID> --name <user>
                                       Let someone approve and stop from Slack
  hi server approvers remove <Slack ID> | list
  hi server policy show|edit|example|check
                                       Groups: limits, auto-approve, budgets
  hi server spend [--since 30d]        Spend per user and group, compute and models
  hi server ai [set|off|remove]        Pass hi q's model requests to OpenRouter with your team's key,
                                       and to models served on the team's machines (hi serve --org)
  hi server ai remove local/<name>     Stop passing requests to a model served on a team's machine
  hi server templates add <name> <git-url> [--ref R]
                                       Serve a private repository's templates and skills
  hi server templates list|sync|remove    Show, fetch now, or stop serving template sources
  hi server templates rename <name> <new> Rename a source; keeps its token and history
  hi server data                       Hugging Face organizations for hi data (menu)
  hi server data add <hf-org>... [--token-file F]
                                       Serve a Hugging Face organization's datasets, models, and buckets
  hi server data list|test|remove      Show, check, or stop serving organizations
  hi server net                        The server's NetBird peer: its name, address, network, and old addresses
  hi server net join [--setup-key-file F] [--management-url URL] [--name N]
                                       A NetBird peer of its own, or move it to another network; the machine stays
  hi server net forget-old             Stop answering at the old addresses now, once devices have followed
  hi server expose [stop | revoke <run>]
                                       The public URL cloud runs reach hi data through, if any;
                                       revoke ends one run's token now

Commands on the server box talk to the running server through its admin
socket. Decisions are recorded under your login name; change it with --as.
The admin page (hi server init) does all of this in a browser, and shows
what runs and what waits; a wall link shows that on a shared screen.

Options:
  --dir <dir>    State directory (default: $HI_ORG_DIR or ~/.local/state/hi/org)`)
}

// oldNameIsTerminal is replaced in tests.
var oldNameIsTerminal = func(w io.Writer) bool {
	r, ok := w.(io.Reader)
	return ok && isTerminal(r)
}

// oldNameHint tells a person at a terminal the new name of hi connect or hi
// disconnect. hi server is the name again and hi org stays, silently, beside
// it (hi_server_apps.md). Scripts and units see nothing new.
func oldNameHint(stderr io.Writer, args []string) {
	if args[0] == "server" || args[0] == "org" || !oldNameIsTerminal(stderr) {
		return
	}
	fmt.Fprintf(stderr, "hi: %s is now %s\n", "hi "+strings.Join(args, " "), orgFormOf(args))
}

// orgFormOf is the hi server command an old command runs.
func orgFormOf(args []string) string {
	rest := args[1:]
	switch args[0] {
	case "disconnect":
		return "hi server leave"
	case "connect":
		if len(rest) == 0 || (rest[0] != "status" && rest[0] != "key" && rest[0] != "slack" && rest[0] != "help") {
			rest = append([]string{"join"}, rest...)
		}
	}
	return strings.TrimSpace("hi server " + strings.Join(rest, " "))
}
