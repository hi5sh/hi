package cli

// Hindsight on this machine: the version the memory boxes run, which hi
// agent versions shows and hi agent update moves on, as it moves the
// agents; the search models, kept once a machine and mounted read-only in
// every memory box; and moving an app's memory folder to them before its
// box starts. A newer Hindsight migrates the folder's database, which no
// older one reads again, so hi copies the folder first. A new embedding
// model embeds every fact again, so recall never compares a question with
// facts of another model: the vectors are the same length (384), and
// Hindsight wouldn't notice.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	// appHindsightTested is the version this hi was tested with. A
	// machine runs it, or a newer one hi agent update moved it to.
	appHindsightTested   = "1.3.2"
	appHindsightRegistry = "ghcr.io/vectorize-io/hindsight"
	appHindsightGitHub   = "hindsightai/hindsight"
	// The search models: Hindsight's own pair, which find Swedish and
	// English facts for questions in either language. Its default
	// embeddings, bge-small-en-v1.5, read English only: in a test on two
	// apps' memories, a Swedish question found its English fact in the
	// first five 14 to 18 times in 100, with hs-embed-1 76 to 89.
	appHindsightEmbedModel  = "hindsight-ai/hs-embed-1"
	appHindsightRerankModel = "hindsight-ai/hs-rerank-1"
	// How much the reranker reads: the first candidates of a recall, and
	// the first tokens of each (its context and text). It reads up to
	// 8,192 tokens, and Hindsight sends it 300 candidates: a recall in a
	// memory of knowledge pages took 30 seconds on 32 cores. In a test
	// on two apps' memories (240 questions), 100 candidates of 256 tokens
	// found the fact as often as 150 candidates or 1,024 tokens, in a
	// quarter of the time. Without the reranker Hindsight found it in
	// the first five 26 to 29 times in 100; with it, 67 to 73.
	appHindsightRerankCandidates = 100
	appHindsightRerankTokens     = 256
	// appHindsightLegacy is what a memory folder without a stamp holds: hi
	// before 2.6.457 ran Hindsight 0.10.3 with its default models.
	appHindsightLegacy = "0.10.3 BAAI/bge-small-en-v1.5 cross-encoder/ms-marco-MiniLM-L-6-v2"
	// appHindsightStampName is the file in the memory folder that says
	// what its data is of: version, embedding model, reranker.
	appHindsightStampName = ".hi-hindsight"
	// appHindsightFailedName holds when moving the folder last failed:
	// tried again after appHindsightRetry, not every minute.
	appHindsightFailedName = ".hi-hindsight-failed"
	appHindsightRetry      = time.Hour
)

var appHindsightVersionPattern = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// appHindsightVersionFile holds the version hi agent update moved this
// machine to.
func appHindsightVersionFile() string { return filepath.Join(hiShareDir(), "hindsight-version") }

// appHindsightVersion is the version the memory boxes run: the newer of
// the tested one and the one hi agent update moved this machine to.
func appHindsightVersion() string {
	data, _ := os.ReadFile(appHindsightVersionFile())
	if version := strings.TrimSpace(string(data)); appHindsightVersionPattern.MatchString(version) && agentOlder(appHindsightTested, version) {
		return version
	}
	return appHindsightTested
}

func appHindsightImage() string { return appHindsightImageOf(appHindsightVersion()) }

func appHindsightImageOf(version string) string { return appHindsightRegistry + ":" + version }

// appHindsightWant is what a memory box runs with, as its stamp says it:
// the version, the embedding model, the reranker.
func appHindsightWant() string {
	return appHindsightVersion() + " " + appHindsightEmbedModel + " " + appHindsightRerankModel
}

// appHindsightBoxLabel is what a memory box runs with, on its label: a
// change starts the box again (appCheckMemory). The reranker's limits
// are on it, not in the folder's stamp: they change nothing stored.
func appHindsightBoxLabel() string {
	return fmt.Sprintf("%s rerank=%d/%d", appHindsightWant(), appHindsightRerankCandidates, appHindsightRerankTokens)
}

// ---------------------------------------------------------------------------
// the search models

// appHindsightModelsDir is the search models, as Hugging Face's cache
// keeps them, once a machine: every memory box mounts it read-only, so a
// box downloads nothing (its proxy wouldn't let it).
func appHindsightModelsDir() string { return filepath.Join(hiShareDir(), "hindsight-models") }

func appHindsightModelReady(name string) bool {
	entries, err := os.ReadDir(filepath.Join(appHindsightModelsDir(), "models--"+strings.ReplaceAll(name, "/", "--"), "snapshots"))
	return err == nil && len(entries) > 0
}

// appHindsightDownload is the image's own Python downloading models into
// the folder; tests replace it.
var appHindsightDownload = func(engine boxEngine, image string, models []string) error {
	script := "import sys\nfrom huggingface_hub import snapshot_download\n" +
		"for m in sys.argv[1:]:\n    snapshot_download(m, ignore_patterns=['*.onnx', 'onnx/*', 'openvino/*', '*.h5', '*.msgpack', '*.ot'])\n"
	args := append([]string{"run", "--rm"}, engine.userArgs()...)
	args = append(args, "-v", appHindsightModelsDir()+":/hi-models", "-e", "HF_HUB_CACHE=/hi-models", "--entrypoint", "python", image, "-c", script)
	if out, err := engine.output(append(args, models...)...); err != nil {
		return fmt.Errorf("downloading the memory's search models: %s", qLastLine(out, err.Error()))
	}
	return nil
}

// appHindsightModels makes sure the search models are on the machine,
// once, under a lock: the apps start at once after an update.
func appHindsightModels(engine boxEngine, image string) error {
	models := []string{appHindsightEmbedModel, appHindsightRerankModel}
	ready := func() bool {
		for _, m := range models {
			if !appHindsightModelReady(m) {
				return false
			}
		}
		return true
	}
	if ready() {
		return nil
	}
	if err := os.MkdirAll(appHindsightModelsDir(), 0o755); err != nil {
		return err
	}
	unlock, err := lockFile(filepath.Join(appHindsightModelsDir(), ".lock"))
	if err != nil {
		return err
	}
	defer unlock()
	if ready() {
		return nil
	}
	return appHindsightDownload(engine, image, models)
}

// appHindsightEnv is what a memory box, and the one-off box that embeds
// facts again, run Hindsight with: its shared memory and its models.
func appHindsightEnv() []string {
	// Postgres builds a bank's vector index in shared memory, up to its
	// 512 MB maintenance_work_mem: an engine's 64 MB /dev/shm fails a new
	// bank with "could not resize shared memory segment".
	return []string{"--shm-size", "1g", "-v", appHindsightModelsDir() + ":/hi-models:ro",
		"-e", "HF_HUB_CACHE=/hi-models", "-e", "HF_HUB_OFFLINE=1", "-e", "TRANSFORMERS_OFFLINE=1",
		"-e", "HINDSIGHT_API_EMBEDDINGS_LOCAL_MODEL=" + appHindsightEmbedModel,
		"-e", "HINDSIGHT_API_RERANKER_LOCAL_MODEL=" + appHindsightRerankModel,
		"-e", fmt.Sprintf("HINDSIGHT_API_RERANKER_MAX_CANDIDATES=%d", appHindsightRerankCandidates),
		"-e", fmt.Sprintf("HINDSIGHT_API_RERANKER_MAX_TOKENS_PER_CANDIDATE=%d", appHindsightRerankTokens),
		// Candidates of alike length batched together: faster on a CPU.
		"-e", "HINDSIGHT_API_RERANKER_LOCAL_BUCKET_BATCHING=true",
		// Hindsight's knowledge banks (its own documents feature) load a
		// 1.5 GB model; hi's knowledge is its own.
		"-e", "HINDSIGHT_API_ENABLE_KB=false"}
}

// ---------------------------------------------------------------------------
// moving an app's memory folder

// appMemoryStamp is what the memory folder's data is of: "" for a new
// folder, appHindsightLegacy for one hi filled before it kept stamps.
func appMemoryStamp(data string) string {
	if stamp, err := os.ReadFile(filepath.Join(data, appHindsightStampName)); err == nil {
		return strings.TrimSpace(string(stamp))
	}
	entries, err := os.ReadDir(data)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".hi-") {
			return appHindsightLegacy
		}
	}
	return ""
}

func writeAppMemoryStamp(data, stamp string) error {
	os.Remove(filepath.Join(data, appHindsightFailedName))
	return os.WriteFile(filepath.Join(data, appHindsightStampName), []byte(stamp+"\n"), 0o600)
}

// appHindsightReembed migrates the folder to the image's version and
// embeds every fact again with the new model, in a box of its own on the
// folder, while the memory box is stopped; tests replace it.
var appHindsightReembed = func(engine boxEngine, data, image string) error {
	// It reaches nothing: the models are on the machine.
	args := append([]string{"run", "--rm", "--network", "none"}, engine.userArgs()...)
	args = append(args, "-v", data+":/home/hindsight/.pg0")
	args = append(args, appHindsightEnv()...)
	args = append(args, "-e", "HINDSIGHT_API_LLM_PROVIDER=none", "--entrypoint", "sh", image, "-c",
		"hindsight-admin run-db-migration && hindsight-admin reembed --all-schemas && hindsight-admin reembed --all-schemas --finish")
	if out, err := engine.output(args...); err != nil {
		return fmt.Errorf("embedding the memory's facts again: %s", qLastLine(out, err.Error()))
	}
	return nil
}

// appMoveMemory readies an app's memory folder for the box about to start
// (it is stopped): a copy of the folder before a newer Hindsight migrates
// it, and every fact embedded again when the embedding model changed.
func appMoveMemory(engine boxEngine, team, data string, stderr io.Writer) error {
	want, was := appHindsightWant(), appMemoryStamp(data)
	if was == want {
		return nil
	}
	if was == "" {
		return writeAppMemoryStamp(data, want)
	}
	if stamp, err := os.ReadFile(filepath.Join(data, appHindsightFailedName)); err == nil {
		if at, err := time.Parse(time.RFC3339, strings.TrimSpace(string(stamp))); err == nil && time.Since(at) < appHindsightRetry {
			return fmt.Errorf("moving the memory to Hindsight %s failed at %s; hi tries again an hour after", appHindsightVersion(), at.Local().Format("15:04"))
		}
	}
	wasFields, wantFields := strings.Fields(was), strings.Fields(want)
	if len(wasFields) != 3 {
		wasFields = strings.Fields(appHindsightLegacy)
	}
	wasVersion, wantVersion := wasFields[0], wantFields[0]
	if agentOlder(wantVersion, wasVersion) {
		return fmt.Errorf("the memory's data is of Hindsight %s, newer than the %s this machine runs; its copy from before is %s.before-%s", wasVersion, wantVersion, data, wantVersion)
	}
	fail := func(err error) error {
		os.WriteFile(filepath.Join(data, appHindsightFailedName), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
		return err
	}
	if wasVersion != wantVersion {
		backup := data + ".before-" + wasVersion
		if err := appMemoryBackup(data, backup); err != nil {
			return fail(fmt.Errorf("copying the memory before Hindsight %s: %w", wantVersion, err))
		}
		fmt.Fprintf(stderr, "hi: %s's memory moves from Hindsight %s to %s; its data from before is in %s\n", team, wasVersion, wantVersion, backup)
	}
	if wasFields[1] != wantFields[1] {
		fmt.Fprintf(stderr, "hi: %s's memory: every fact is embedded again with %s, for a minute or a few\n", team, wantFields[1])
		if err := appHindsightReembed(engine, data, appHindsightImage()); err != nil {
			return fail(err)
		}
	}
	return writeAppMemoryStamp(data, want)
}

// appMemoryBackup copies the memory folder beside it, keeping only the
// newest such copy.
func appMemoryBackup(data, backup string) error {
	olds, _ := filepath.Glob(data + ".before-*")
	for _, old := range olds {
		if old != backup {
			os.RemoveAll(old)
		}
	}
	os.RemoveAll(backup + ".part")
	if out, err := exec.Command("cp", "-a", "--reflink=auto", data, backup+".part").CombinedOutput(); err != nil {
		os.RemoveAll(backup + ".part")
		return errors.New(qFirstLine(strings.TrimSpace(string(out)), err.Error()))
	}
	os.RemoveAll(backup)
	return os.Rename(backup+".part", backup)
}

// ---------------------------------------------------------------------------
// hi agent versions and hi agent update

// appHindsightInstalled is the version the memory boxes run, "" on a
// machine without Hindsight's image (no app has a memory); tests replace
// it.
var appHindsightInstalled = func() string {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return ""
	}
	out, err := engine.output("images", "--format", "{{.Repository}}:{{.Tag}}")
	if err != nil || !strings.Contains(out, appHindsightRegistry+":") {
		return ""
	}
	return appHindsightVersion()
}

// appHindsightUpdate moves this machine to a newer Hindsight: its image,
// the leads' client library and the search models first, then the
// version, which each memory box moves to within a minute; tests replace
// it.
var appHindsightUpdate = func(version string, stdout io.Writer) error {
	engine, _, err := detectBoxEngine()
	if err != nil {
		return err
	}
	image := appHindsightImageOf(version)
	fmt.Fprintf(stdout, "$ %s pull %s\n", engine.name, image)
	if out, err := engine.output("pull", "-q", image); err != nil {
		return fmt.Errorf("%s pull: %s", engine.name, qLastLine(out, err.Error()))
	}
	if err := appHindsightModels(engine, image); err != nil {
		return err
	}
	if runtime, err := loadHermesRuntime(); err == nil {
		if _, err := appHindsightSiteFor(runtime, version); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(hiShareDir(), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(appHindsightVersionFile(), []byte(version+"\n"), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "The memory boxes move to Hindsight %s within a minute, each keeping a copy of its data from before. The leads use its client from their next start.\n", version)
	return nil
}

// qLastLine is the last line of what a command printed that says
// something, else the fallback.
func qLastLine(text, fallback string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" && !strings.Contains(line, "Warning") {
			return clipRunes(line, 300)
		}
	}
	return fallback
}
