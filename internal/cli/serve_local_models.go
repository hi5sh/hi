package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
)

// Recipes, hi serve pull, and the models on disk.

func serveRecipesCommand(args []string, stdout, stderr io.Writer) error {
	flags := newComputeFlags("serve recipes", stderr)
	backendFlag := flags.String("backend", "", "rocm, vulkan, cuda, or cpu (default: what the GPU points to)")
	positional, err := parseInterspersedFlags(flags, args)
	if err != nil {
		return err
	}
	if len(positional) > 1 || (len(positional) == 1 && positional[0] != "llm") {
		if len(positional) == 1 && isServeKind(positional[0]) {
			return fmt.Errorf("hi serve %s isn't built yet; hi serve llm is", positional[0])
		}
		return usageError{"usage: hi serve recipes [llm] [--backend rocm|vulkan|cuda|cpu]"}
	}
	backend := *backendFlag
	if backend == "" {
		backend = defaultServeBackend()
	} else if !isServeBackend(backend) {
		return usageError{fmt.Sprintf("--backend %s: hi serve knows %s", backend, strings.Join(serveBackends, ", "))}
	}
	m := detectServeMachine(backend)
	table := newServeTable(stdout)
	fmt.Fprintln(table, "RECIPE\tKIND\tMODEL\tRUNS ON\tHERE")
	for _, name := range serveRecipeNames() {
		recipe := serveRecipes[name]
		here := "no local profile"
		if backend != "" {
			here = "no " + backend + " profile"
		}
		if profile, ok := recipe.local[backend]; ok {
			need, _ := parseSize(profile.Need)
			vram, _ := parseSize(profile.VRAM)
			switch {
			case len(m.problems) > 0:
				here = "can't serve here (hi serve detect)"
			case vram > m.vramRoom():
				here = fmt.Sprintf("too big: needs %s of GPU memory, %s free", sizeText(vram), sizeText(m.vramRoom()))
			case need > m.room():
				here = fmt.Sprintf("too big: needs %s, %s free", sizeText(need), sizeText(m.room()))
			case vram > 0:
				here = fmt.Sprintf("fits on %s: needs %s of %s of GPU memory", backend, sizeText(vram), sizeText(m.vramRoom()))
			default:
				here = fmt.Sprintf("fits on %s: needs %s of %s", backend, sizeText(need), sizeText(m.room()))
			}
		}
		fmt.Fprintf(table, "%s\tllm\t%s:%s\t%s\t%s\n", name, recipe.repo, recipe.quant, strings.Join(recipe.places(), ", "), here)
	}
	table.Flush()
	fmt.Fprintln(stdout, "\nAny GGUF model on the Hub also serves: hi serve llm owner/Model-GGUF --quant Q4_K_M --on local")
	return nil
}

func isServeKind(word string) bool {
	for _, kind := range serveKinds {
		if word == kind {
			return true
		}
	}
	return false
}

func servePullCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := newComputeFlags("serve pull", stderr)
	quant := flags.String("quant", "", "GGUF quant")
	backend := flags.String("backend", "", "rocm, vulkan, cuda, or cpu (default: what the GPU points to)")
	yes := flags.Bool("yes", false, "skip confirmation")
	positional, err := parseInterspersedFlags(flags, args)
	if err != nil {
		return err
	}
	if len(positional) != 2 || positional[0] != "llm" {
		if len(positional) >= 1 && isServeKind(positional[0]) && positional[0] != "llm" {
			return fmt.Errorf("hi serve %s isn't built yet; hi serve llm is", positional[0])
		}
		return usageError{"usage: hi serve pull llm <recipe | owner/repo-GGUF --quant Q> [--backend rocm|vulkan|cuda|cpu]"}
	}
	if *backend == "" {
		if *backend = defaultServeBackend(); *backend == "" {
			return errors.New("no GPU was found here to pull an image for; choose one with --backend rocm, vulkan, cuda, or cpu")
		}
	} else if !isServeBackend(*backend) {
		return usageError{fmt.Sprintf("--backend %s: hi serve knows %s", *backend, strings.Join(serveBackends, ", "))}
	}
	plan, err := planLocal(positional[1], *quant, 0, "", "", *backend, "")
	if err != nil {
		return err
	}
	modelsDir, err := serveModelsDir()
	if err != nil {
		return err
	}
	modelDir := filepath.Join(modelsDir, modelDirName(plan.recipe.repo))
	download := toDownload(modelDir, plan.model)
	if download > 0 {
		free, err := freeDisk(modelsDir)
		if err != nil {
			return err
		}
		if free < download+download/10 {
			return fmt.Errorf("it needs %s to download, with 10%% to spare, and %s has %s free", sizeText(download+download/10), modelsDir, sizeText(free))
		}
		describeDownload(plan.model, modelDir, download, stdout)
		if err := confirm(stdin, stdout, *yes, fmt.Sprintf("Download %s?", sizeText(download))); err != nil {
			return err
		}
	}
	if err := downloadModel(modelDir, plan.model, stdout); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s:%s at %s is here, checked: %s\n", plan.recipe.repo, plan.recipe.quant, shortCommit(plan.model.Revision), modelDir)
	path, err := boxLookPath("podman")
	if err != nil {
		fmt.Fprintln(stdout, "Podman isn't installed, so its image isn't pulled; hi install podman adds it.")
		return nil
	}
	if err := pullServeImage(boxEngine{name: "podman", bin: path}, plan.profile.Image, *backend, stdout, stderr); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Its image is here: %s\n", plan.profile.Image)
	return nil
}

// downloadedModel is one repository's folder under the models folder.
type downloadedModel struct {
	Repo  string   `json:"repo"`
	Path  string   `json:"path"`
	Size  int64    `json:"size"`
	Users []string `json:"used_by"`
}

func downloadedModels() ([]downloadedModel, error) {
	dir, err := serveModelsDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	served, err := loadServed()
	if err != nil {
		return nil, err
	}
	var models []downloadedModel
	for _, entry := range entries {
		if !entry.IsDir() || !strings.Contains(entry.Name(), "--") {
			continue
		}
		model := downloadedModel{Repo: strings.Replace(entry.Name(), "--", "/", 1), Path: filepath.Join(dir, entry.Name()), Users: []string{}}
		filepath.WalkDir(model.Path, func(_ string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if info, err := d.Info(); err == nil {
					model.Size += info.Size()
				}
			}
			return nil
		})
		for _, name := range sortedKeys(served) {
			if record := served[name]; record.Provider == "local" && record.ModelDir == entry.Name() {
				model.Users = append(model.Users, name)
			}
		}
		models = append(models, model)
	}
	return models, nil
}

func serveModelsCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "rm" {
		return serveModelsRemove(args[1:], stdin, stdout, stderr)
	}
	flags := newComputeFlags("serve models", stderr)
	asJSON := flags.Bool("json", false, "print JSON")
	positional, err := parseInterspersedFlags(flags, args)
	if err != nil {
		return err
	}
	if len(positional) != 0 {
		return usageError{"usage: hi serve models [--json] | hi serve models rm <owner/repo>"}
	}
	models, err := downloadedModels()
	if err != nil {
		return err
	}
	if *asJSON {
		if models == nil {
			models = []downloadedModel{}
		}
		data, _ := json.MarshalIndent(models, "", "  ")
		fmt.Fprintln(stdout, string(data))
		return nil
	}
	if len(models) == 0 {
		fmt.Fprintln(stdout, "No models are downloaded here. hi serve pull llm <recipe> downloads one.")
		return nil
	}
	table := newServeTable(stdout)
	fmt.Fprintln(table, "MODEL\tSIZE\tUSED BY")
	for _, model := range models {
		users := strings.Join(model.Users, ", ")
		if users == "" {
			users = "-"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\n", model.Repo, sizeText(model.Size), users)
	}
	table.Flush()
	return nil
}

func serveModelsRemove(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := newComputeFlags("serve models rm", stderr)
	yes := flags.Bool("yes", false, "skip confirmation")
	positional, err := parseInterspersedFlags(flags, args)
	if err != nil {
		return err
	}
	if len(positional) != 1 {
		return usageError{"usage: hi serve models rm <owner/repo>"}
	}
	models, err := downloadedModels()
	if err != nil {
		return err
	}
	for _, model := range models {
		if !strings.EqualFold(model.Repo, positional[0]) {
			continue
		}
		if len(model.Users) > 0 {
			return fmt.Errorf("%s is used by %s; hi serve rm %s first", model.Repo, strings.Join(model.Users, ", "), model.Users[0])
		}
		if err := confirm(stdin, stdout, *yes, fmt.Sprintf("Delete %s (%s)?", model.Path, sizeText(model.Size))); err != nil {
			return err
		}
		if err := os.RemoveAll(model.Path); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Deleted %s.\n", model.Path)
		return nil
	}
	return fmt.Errorf("%s isn't downloaded here; see hi serve models", positional[0])
}

func newServeTable(w io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
}
