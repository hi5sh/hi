# The release runner

The Release workflow (`.github/workflows/release.yml`) runs on a
self-hosted GitHub Actions runner on aiw9, not on GitHub's machines. Go's
build cache stays warm there, and the machine has more cores, so a
release is ready for `hi update` in less time. Set up 2026-12-09.

- **Where:** aiw9, as its own Linux user, `ghrunner`, in
  `/home/ghrunner/actions-runner`. That user can't read hi's home folder.
- **Service:** `actions.runner.hi5sh-hi.aiw9.service` (system service).
  `sudo systemctl status actions.runner.hi5sh-hi.aiw9`.
- **Label:** `hi-release`. Only the Release workflow asks for it.
- **Only Release:** Release runs only for a pushed `v*` tag, which only
  maintainers can push, or for a dry run by hand. Test and the other
  workflows stay on GitHub's machines: they run for pull requests, and
  this repository is public, so a pull request's code must never run on
  our machines. The repository also asks for approval before any outside
  contributor's workflows run (`all_external_contributors`).
- **Dry run:** Actions → Release → Run workflow, or
  `gh workflow run release.yml --ref main`. It vets, tests and builds,
  skips the changelog check, and publishes nothing.

## When aiw9 is off

A release waits in the queue until the runner is back. To release
without it, change `runs-on` back to `ubuntu-latest` and set
`cache: true` in the setup-go step.

## Updating or removing it

The runner updates itself. To remove it:

```sh
cd /home/ghrunner/actions-runner
sudo ./svc.sh stop && sudo ./svc.sh uninstall
sudo -u ghrunner ./config.sh remove --token "$(gh api -X POST repos/hi5sh/hi/actions/runners/remove-token -q .token)"
sudo userdel -r ghrunner
```
