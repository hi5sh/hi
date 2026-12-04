package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// What this machine can serve: its GPUs, memory and llama.cpp.

// serveMachine is what this machine can serve on, from evidence.
type serveMachine struct {
	backend       string
	gpu           string // such as gfx1151, from the kernel's KFD topology
	driver        string // the NVIDIA kernel module's version
	nvidia        nvidiaGPUs
	devices       bool // the backend's devices: /dev/kfd and /dev/dri, /dev/dri, or NVIDIA's CDI spec
	missingGroups []string
	engine        boxEngine
	podman        string // its version
	runtime       string
	lingers       bool
	memTotal      int64
	memAvailable  int64
	appsReserve   int64 // what apps' boxes may still take, under their limits
	appBoxes      int
	problems      []string // each says what is missing and what adds it
}

// room is the memory a model may take: what is available, less what
// teams' boxes may still take and a headroom.
func (m serveMachine) room() int64 {
	return max(0, m.memAvailable-m.appsReserve-serveHeadroom)
}

func detectServeMachine(backend string) serveMachine {
	m := serveMachine{backend: backend}
	switch backend {
	case backendROCm, backendVulkan:
		m.detectAMD()
	case backendCUDA:
		m.detectNVIDIA()
	case backendCPU:
	case "":
		m.problems = append(m.problems, "No GPU was found: no AMD GPU in the kernel's KFD, and no NVIDIA driver. On a Strix Halo, hi install strix sets it up; --backend cpu serves a recipe with a CPU profile on the CPU.")
	default:
		m.problems = append(m.problems, fmt.Sprintf("%q isn't a backend; hi serve knows %s.", backend, strings.Join(serveBackends, ", ")))
	}
	if path, err := boxLookPath("podman"); err == nil {
		m.engine = boxEngine{name: "podman", bin: path}
		if out, err := m.engine.output("info", "--format", "{{.Version.Version}} {{.Host.OCIRuntime.Name}}"); err == nil {
			if fields := strings.Fields(out); len(fields) == 2 {
				m.podman, m.runtime = fields[0], fields[1]
			}
		}
		if m.podman == "" {
			m.problems = append(m.problems, "Podman doesn't answer (podman info failed); check it with podman info.")
		} else if m.runtime != "crun" && (backend == backendROCm || backend == backendVulkan) {
			m.problems = append(m.problems, fmt.Sprintf("Podman runs containers with %s, and passing the GPU's groups in needs crun: install crun, and set runtime = \"crun\" under [engine] in ~/.config/containers/containers.conf.", m.runtime))
		} else if compareVersions(m.podman, "4.9") < 0 {
			m.problems = append(m.problems, fmt.Sprintf("Podman %s is too old for hi serve's units; it needs 4.9 or later.", m.podman))
		}
	} else {
		m.problems = append(m.problems, "Podman isn't installed; hi install podman adds it. (Docker isn't used: its daemon runs boxes as root.)")
	}
	m.lingers = serveLingers()
	m.memTotal, m.memAvailable = memInfo()
	if m.engine.bin != "" && m.podman != "" {
		m.appsReserve, m.appBoxes = appsReserve(m.engine)
	}
	return m
}

// kfdGPU is the first GPU in the kernel's KFD topology, as gfxNNNN.
func kfdGPU() string {
	nodes, _ := filepath.Glob(servePath("/sys/class/kfd/kfd/topology/nodes/*/properties"))
	for _, node := range nodes {
		data, err := os.ReadFile(node)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if value, ok := strings.CutPrefix(line, "gfx_target_version "); ok {
				if version, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && version > 0 {
					return fmt.Sprintf("gfx%d%x%x", version/10000, version/100%100, version%100)
				}
			}
		}
	}
	return ""
}

func memInfo() (total, available int64) {
	data, err := os.ReadFile(servePath("/proc/meminfo"))
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		kb, _ := strconv.ParseInt(fields[1], 10, 64)
		switch fields[0] {
		case "MemTotal:":
			total = kb << 10
		case "MemAvailable:":
			available = kb << 10
		}
	}
	return total, available
}

// appsReserve is what the running boxes that hi serve didn't start may
// still take: each one's memory limit less what it uses now, which is
// already out of what is available.
func appsReserve(engine boxEngine) (int64, int) {
	out, err := engine.output("ps", "-q")
	if err != nil || strings.TrimSpace(out) == "" {
		return 0, 0
	}
	args := append([]string{"inspect", "--format", `{{.HostConfig.Memory}}|{{.State.CgroupPath}}|{{index .Config.Labels "hi.serve"}}`}, strings.Fields(out)...)
	out, err = engine.output(args...)
	if err != nil {
		return 0, 0
	}
	var reserve int64
	boxes := 0
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		parts := strings.Split(line, "|")
		if len(parts) != 3 || (parts[2] != "" && parts[2] != "<no value>") {
			continue
		}
		limit, _ := strconv.ParseInt(parts[0], 10, 64)
		if limit <= 0 {
			continue
		}
		boxes++
		used := int64(0)
		if data, err := os.ReadFile(servePath(filepath.Join("/sys/fs/cgroup", parts[1], "memory.current"))); err == nil {
			used, _ = strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
		}
		reserve += max(0, limit-used)
	}
	return reserve, boxes
}

func (m serveMachine) describe() string {
	parts := []string{}
	switch {
	case m.gpu == "gfx1151":
		parts = append(parts, "Strix Halo (gfx1151)")
	case m.gpu != "":
		parts = append(parts, m.gpu)
	case len(m.nvidia.names) > 0:
		parts = append(parts, fmt.Sprintf("%s, driver %s for CUDA %s, %s of GPU memory free", strings.Join(m.nvidia.names, " and "), m.nvidia.driver, m.nvidia.cuda, sizeText(m.nvidia.free)))
	}
	switch {
	case !m.devices:
	case m.backend == backendROCm:
		parts = append(parts, "/dev/kfd and /dev/dri")
	case m.backend == backendVulkan:
		parts = append(parts, "/dev/dri")
	case m.backend == backendCUDA:
		parts = append(parts, "its CDI devices")
	}
	if m.backend == backendCPU {
		parts = append(parts, "the CPU")
	}
	if m.podman != "" {
		parts = append(parts, "Podman "+m.podman+" with "+m.runtime)
	}
	return strings.Join(parts, ", ")
}

func serveDetectCommand(args []string, stdout, stderr io.Writer) error {
	flags := newComputeFlags("serve detect", stderr)
	backend := flags.String("backend", "", "rocm, vulkan, cuda, or cpu (default: what the GPU points to)")
	positional, err := parseInterspersedFlags(flags, args)
	if err != nil {
		return err
	}
	if len(positional) != 0 {
		return usageError{"usage: hi serve detect [--backend rocm|vulkan|cuda|cpu]"}
	}
	if *backend == "" {
		*backend = defaultServeBackend()
	} else if !isServeBackend(*backend) {
		return usageError{fmt.Sprintf("--backend %s: hi serve knows %s", *backend, strings.Join(serveBackends, ", "))}
	}
	m := detectServeMachine(*backend)
	yes := func(ok bool, text string) string {
		if ok {
			return text
		}
		return "missing"
	}
	gpu := "none found"
	switch {
	case m.gpu != "":
		gpu = m.gpu
		if m.gpu == "gfx1151" {
			gpu += " (Strix Halo)"
		}
	case len(m.nvidia.names) > 0:
		gpu = strings.Join(m.nvidia.names, " and ")
	case *backend == backendCPU:
		gpu = "not used (--backend cpu)"
	}
	fmt.Fprintf(stdout, "GPU:        %s\n", gpu)
	switch *backend {
	case backendROCm, backendVulkan:
		fmt.Fprintf(stdout, "Devices:    %s\n", yes(m.devices, map[bool]string{true: "/dev/kfd and /dev/dri", false: "/dev/dri"}[*backend == backendROCm]))
		if len(m.missingGroups) == 0 {
			fmt.Fprintln(stdout, "Groups:     render and video")
		} else {
			fmt.Fprintf(stdout, "Groups:     not in %s\n", strings.Join(m.missingGroups, " and "))
		}
	case backendCUDA:
		if m.driver != "" {
			driver := m.driver
			if m.nvidia.cuda != "" {
				driver += ", for CUDA " + m.nvidia.cuda + " and older"
			}
			fmt.Fprintf(stdout, "Driver:     %s\n", driver)
		}
		if len(m.nvidia.names) > 0 {
			fmt.Fprintf(stdout, "GPU memory: %s, %s free\n", sizeText(m.nvidia.total), sizeText(m.nvidia.free))
			fmt.Fprintf(stdout, "Devices:    %s\n", yes(m.devices, "nvidia.com/gpu, through CDI"))
		}
	}
	fmt.Fprintf(stdout, "Backend:    %s\n", backendText(*backend))
	if m.podman != "" {
		fmt.Fprintf(stdout, "Podman:     %s with %s\n", m.podman, m.runtime)
	} else {
		fmt.Fprintln(stdout, "Podman:     missing")
	}
	fmt.Fprintf(stdout, "Lingering:  %s\n", map[bool]string{true: "on: served things run without a login, and start at boot", false: "off: served things stop when you log out"}[m.lingers])
	fmt.Fprintf(stdout, "Memory:     %s, %s available\n", sizeText(m.memTotal), sizeText(m.memAvailable))
	fmt.Fprintf(stdout, "Apps:       %d %s, which may still take %s\n", m.appBoxes, map[bool]string{true: "box", false: "boxes"}[m.appBoxes == 1], sizeText(m.appsReserve))
	if *backend == backendCUDA {
		fmt.Fprintf(stdout, "For models: %s of GPU memory and %s on the host (after %s and %s of headroom)\n", sizeText(m.vramRoom()), sizeText(m.room()), sizeText(serveVRAMHeadroom), sizeText(serveHeadroom))
	} else {
		fmt.Fprintf(stdout, "For models: %s (after %s of headroom)\n", sizeText(m.room()), sizeText(serveHeadroom))
	}
	if dir, err := serveModelsDir(); err == nil {
		if free, err := freeDisk(dir); err == nil {
			fmt.Fprintf(stdout, "Disk:       %s free for %s\n", sizeText(free), dir)
		}
	}
	if len(m.problems) == 0 {
		fmt.Fprintln(stdout, "\nThis machine can serve models: hi serve recipes llm shows which fit.")
	} else {
		fmt.Fprintln(stdout, "\nThis machine can't serve models yet:")
		for _, problem := range m.problems {
			fmt.Fprintf(stdout, "  - %s\n", problem)
		}
	}
	if !m.lingers {
		fmt.Fprintf(stdout, "\nTo keep served things running after you log out, and start them at boot:\n  sudo loginctl enable-linger %s\n", currentUserName())
	}
	return nil
}
