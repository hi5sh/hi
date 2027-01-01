package cli

// A role of an agency in a box (docs/specs/approved/hi_agency.md): Hermes,
// for one piece of work. hi agent --role <file> is for hi's own service. What
// makes it a role is its gate (boxPayer.Gate): the box's proxy passes its
// models' calls, its tools and its memory there, with a key for this one run
// that the box never sees.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// Where the gate has the role's tools and memory, beside the models at
	// /api/v1.
	boxGateTools  = "/tools"
	boxGateMemory = "/memory"
	// boxRoleHistory is the folder in the box with the history of its
	// workspace, which is outside the workspace: hi runs no git in a folder
	// that a box can write.
	boxRoleHistory = "/box/history"
)

// boxRole is what a role's box has beside an agent's.
type boxRole struct {
	// Folder is its workspace, and Also other folders it may read, each as
	// host:box.
	Folder string   `json:"folder"`
	Also   []string `json:"also,omitempty"`
	// History is a folder on this machine for the workspace's history.
	History string `json:"history,omitempty"`
	// Before is a folder with the conversation to go on with, or "".
	Before string `json:"before,omitempty"`
	// Context is how much its model takes in; 0 leaves it to Hermes.
	Context int `json:"context,omitempty"`
	// Effort is how hard it thinks; "" leaves it to the model.
	Effort string `json:"effort,omitempty"`
	// Steps is the most calls of its model in the run.
	Steps int `json:"steps,omitempty"`
	// Memory are the banks it recalls from; it keeps what it learns in the
	// first. None is no memory.
	Memory []string `json:"memory,omitempty"`
	// Tags go on what it keeps.
	Tags []string `json:"tags,omitempty"`
}

func readBoxRole(path string) (*boxRole, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	role := &boxRole{}
	if err := json.Unmarshal(data, role); err != nil {
		return nil, fmt.Errorf("--role: %s isn't a role: %v", path, err)
	}
	dirs := []string{role.Folder}
	for _, also := range role.Also {
		dir, in, ok := strings.Cut(also, ":")
		if !ok || !filepath.IsAbs(in) {
			return nil, fmt.Errorf("a role's other folder is <here>:<in the box>, not %q", also)
		}
		dirs = append(dirs, dir)
	}
	for _, dir := range append(dirs, role.History, role.Before) {
		if dir == "" && role.Folder != "" {
			continue
		}
		if !filepath.IsAbs(dir) || strings.Contains(dir, ":") {
			return nil, fmt.Errorf("a role's folder is a whole path without a colon, not %q", dir)
		}
	}
	return role, nil
}

// mounts are the role's folders in its box. The workspace is /work: its
// place on this machine is nothing for a model.
func (r boxRole) mounts() []string {
	mounts := []string{r.Folder + ":/work"}
	for _, also := range r.Also {
		mounts = append(mounts, also+":ro")
	}
	if r.History != "" {
		mounts = append(mounts, r.History+":"+boxRoleHistory)
	}
	return mounts
}

// boxRoleEnd is what each role is told at the end of its task, in place of
// agentContract.
const boxRoleEnd = `End your work by calling the tool finish, once. Your final message is not read by anyone.`

// hermesRoleOff are the toolsets of Hermes' own that a role doesn't have:
// what would go to the web past hi, and what makes no sense in a box that
// ends with its work.
var hermesRoleOff = []string{"web", "search", "browser", "vision", "image_gen", "video_gen", "tts", "cronjob", "skills_hub", "messaging", "computer_use", "session_search", "homeassistant", "clarify"}

// hermesRoleConfig is what a role's config.yaml has beside an agent's.
func hermesRoleConfig(role boxRole, proxyIP string) string {
	address := fmt.Sprintf("http://%s:%d", proxyIP, boxInjectPort)
	text := "  disabled_toolsets: [" + strings.Join(hermesRoleOff, ", ") + "]\n"
	if role.Effort != "" {
		text += "  reasoning_effort: " + role.Effort + "\n"
	}
	if role.Steps > 0 {
		text += fmt.Sprintf("  max_turns: %d\n", role.Steps)
	}
	text += "approvals:\n  mode: \"off\"\nupdates:\n  check: false\n"
	// stateless: the gate keeps nothing between calls. A coder may be waited
	// for a minute and a half at a time.
	text += fmt.Sprintf("mcp_servers:\n  hi:\n    url: %s%s\n    timeout: 180\n    skip_preflight: true\n    tools:\n      resources: false\n      prompts: false\n", address, boxGateTools)
	if len(role.Memory) > 0 {
		text += "plugins:\n  auto_update_check_hours: 0\n  enabled:\n    - " + appHindsightPlugin + "\nmemory:\n  provider: " + appHindsightPlugin + "\n"
	}
	return text
}

// writeRoleMemory has the role's Hermes keep and recall at the gate, which
// opens this agency's banks and no others.
func writeRoleMemory(role boxRole, hermesDir, proxyIP string) error {
	dir := filepath.Join(hermesDir, "hindsight")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	settings := map[string]any{"mode": "local_external", "api_url": fmt.Sprintf("http://%s:%d%s", proxyIP, boxInjectPort, boxGateMemory),
		"bank_id": role.Memory[0], "retain_tags": role.Tags, "recall_indicator": false, "retain_indicator": false}
	if len(role.Memory) > 1 {
		settings["recall_additional_banks"] = role.Memory[1:]
	}
	return writeJSONFile(filepath.Join(dir, "config.json"), settings, 0o600)
}

// hermesRoleCommand runs Hermes with the task, and keeps the workspace's
// history at its end. library is a folder of Python libraries for it:
// Hermes does its turns in a gateway that it starts itself, which reads
// Python's folder for the user and not what hi's own start of it adds.
func hermesRoleCommand(role boxRole, hermes, results, library string) []string {
	first := ""
	if library != "" {
		python, _, _ := strings.Cut(hermes, " ")
		first = "d=$(" + python + " -c 'import site; print(site.getusersitepackages())' 2>/dev/null) && mkdir -p \"$d\" && echo " + shellQuote(library) + " > \"$d/hi.pth\"; "
	}
	resume := ""
	if role.Before != "" {
		resume = " --resume latest --no-restore-cwd"
	}
	script := first + hermes + " chat --query-file " + results + "/task.md -Q --yolo" + resume + " > " + results + "/last.txt; status=$?; cat " + results + "/last.txt; "
	if role.History != "" {
		git := "git --git-dir=" + boxRoleHistory + " --work-tree=/work"
		script += "( cd /work && { [ -f " + boxRoleHistory + "/HEAD ] || git init -q --bare " + boxRoleHistory + "; } && " +
			git + " add -A && { " + git + " diff --cached --quiet || " + git + " -c user.name=role -c user.email=role@hi.invalid commit -q -m \"$HI_BOX\"; } ) >/dev/null 2>&1; "
	}
	return []string{"sh", "-c", script + "exit $status"}
}
