package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ModelOption is a chat model mokou knows how to recommend.
type ModelOption struct {
	Key     string // LM Studio catalog key, used for `lms get` and as the API id
	Name    string
	MinGB   float64 // GPU (or unified) memory it wants, approximate, 4-bit weights
	Summary string
}

// ChatModels are the Gemma 4 sizes, best first. Memory figures are rough
// estimates for 4-bit weights plus a small context.
var ChatModels = []ModelOption{
	{Key: "google/gemma-4-31b", Name: "Gemma 4 31B", MinGB: 22, Summary: "best quality, slowest"},
	{Key: "google/gemma-4-26b-a4b", Name: "Gemma 4 26B A4B (MoE)", MinGB: 18, Summary: "near-31B quality, much faster (recommended)"},
	{Key: "google/gemma-4-12b", Name: "Gemma 4 12B", MinGB: 10, Summary: "good middle ground"},
	{Key: "google/gemma-4-e4b", Name: "Gemma 4 E4B", MinGB: 6, Summary: "small; fine for captions and emotions"},
	{Key: "google/gemma-4-e2b", Name: "Gemma 4 E2B", MinGB: 0, Summary: "smallest; runs on CPU"},
}

const EmbedModelKey = "google/embedding-gemma-300m"

// Hardware is what DetectHardware found.
type Hardware struct {
	OS         string
	GPU        string
	VRAMGB     float64 // dedicated GPU memory
	RAMGB      float64
	Unified    bool // Apple silicon: the GPU shares system memory
	CanOffload bool
}

func (h Hardware) String() string {
	var parts []string
	parts = append(parts, h.OS)
	if h.GPU != "" {
		parts = append(parts, fmt.Sprintf("%s (%.0f GB)", h.GPU, h.VRAMGB))
	}
	if h.RAMGB > 0 {
		parts = append(parts, fmt.Sprintf("%.0f GB RAM", h.RAMGB))
	}
	if h.Unified {
		parts = append(parts, "unified memory")
	}
	return strings.Join(parts, ", ")
}

// UsableGB is the memory a model can use for fast inference.
func (h Hardware) UsableGB() float64 {
	if h.Unified {
		return h.RAMGB * 0.65 // macOS leaves roughly a third for itself
	}
	return h.VRAMGB
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, name, args...).Output()
	return strings.TrimSpace(string(out)), err
}

// DetectHardware looks for an NVIDIA GPU (nvidia-smi), an AMD GPU (rocm-smi),
// Apple silicon, and system RAM. Anything it cannot find is left zero.
func DetectHardware(ctx context.Context) Hardware {
	h := Hardware{OS: runtime.GOOS + "/" + runtime.GOARCH}
	if out, err := run(ctx, "nvidia-smi", "--query-gpu=name,memory.total", "--format=csv,noheader,nounits"); err == nil && out != "" {
		// Use the largest GPU.
		for _, line := range strings.Split(out, "\n") {
			name, mem, ok := strings.Cut(line, ",")
			if !ok {
				continue
			}
			mb, _ := strconv.ParseFloat(strings.TrimSpace(mem), 64)
			if gb := mb / 1024; gb > h.VRAMGB {
				h.VRAMGB, h.GPU = gb, strings.TrimSpace(name)
			}
		}
	}
	if h.GPU == "" {
		if out, err := run(ctx, "rocm-smi", "--showmeminfo", "vram", "--csv"); err == nil {
			for _, line := range strings.Split(out, "\n")[1:] {
				f := strings.Split(line, ",")
				if len(f) >= 2 {
					if b, err := strconv.ParseFloat(strings.TrimSpace(f[1]), 64); err == nil && b/1e9 > h.VRAMGB {
						h.VRAMGB, h.GPU = b/(1<<30), "AMD GPU"
					}
				}
			}
		}
	}
	switch runtime.GOOS {
	case "darwin":
		if out, err := run(ctx, "sysctl", "-n", "hw.memsize"); err == nil {
			if b, err := strconv.ParseFloat(out, 64); err == nil {
				h.RAMGB = b / (1 << 30)
			}
		}
		h.Unified = runtime.GOARCH == "arm64"
		if h.Unified {
			h.GPU = "Apple silicon"
		}
	case "linux":
		if f, err := os.Open("/proc/meminfo"); err == nil {
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				if strings.HasPrefix(sc.Text(), "MemTotal:") {
					kb, _ := strconv.ParseFloat(strings.Fields(sc.Text())[1], 64)
					h.RAMGB = kb / (1 << 20)
				}
			}
			f.Close()
		}
	case "windows":
		if out, err := run(ctx, "powershell", "-NoProfile", "-Command", "(Get-CimInstance Win32_ComputerSystem).TotalPhysicalMemory"); err == nil {
			if b, err := strconv.ParseFloat(out, 64); err == nil {
				h.RAMGB = b / (1 << 30)
			}
		}
	}
	return h
}

// Recommend picks the chat model for the hardware. A 24 GB card such as an
// RTX 3090 gets the 26B A4B MoE: nearly the 31B's quality at a fraction of
// the time per image.
func Recommend(h Hardware) ModelOption {
	gb := h.UsableGB()
	switch {
	case gb >= 18:
		return ChatModels[1]
	case gb >= 10:
		return ChatModels[2]
	case gb >= 6:
		return ChatModels[3]
	default:
		return ChatModels[4]
	}
}

// FindLMS returns the path of LM Studio's `lms` CLI, installed either by
// llmster or by the LM Studio desktop app, or "" if neither is present.
func FindLMS() string {
	if p, err := exec.LookPath("lms"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	name := "lms"
	if runtime.GOOS == "windows" {
		name = "lms.exe"
	}
	for _, p := range []string{
		filepath.Join(home, ".lmstudio", "bin", name),
		filepath.Join(home, ".cache", "lm-studio", "bin", name),
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// InstallCommand is the official llmster installer for this OS.
func InstallCommand() (string, []string) {
	if runtime.GOOS == "windows" {
		return "powershell", []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", "irm https://lmstudio.ai/install.ps1 | iex"}
	}
	return "bash", []string{"-c", "curl -fsSL https://lmstudio.ai/install.sh | bash"}
}

// Interactive runs a command with the terminal attached.
func Interactive(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// LoadedModel is one entry of `lms ps --json`.
type LoadedModel struct {
	Type          string `json:"type"`
	ModelKey      string `json:"modelKey"`
	Identifier    string `json:"identifier"`
	SizeBytes     int64  `json:"sizeBytes"`
	ContextLength int    `json:"contextLength"`
}

// Loaded lists the models LM Studio has in memory.
func Loaded(lms string) ([]LoadedModel, error) {
	cmd := exec.Command(lms, "ps", "--json")
	cmd.Env = lmsEnv()
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var list []LoadedModel
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("reading 'lms ps --json': %w", err)
	}
	return list, nil
}

// lmsEnv drops BUN_OPTIONS, which breaks the lms binary if set.
func lmsEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "BUN_OPTIONS=") {
			env = append(env, e)
		}
	}
	return env
}

// LMS runs an lms command with output shown, printing the command first.
func LMS(lms string, args ...string) error {
	fmt.Printf("\n$ lms %s\n", strings.Join(args, " "))
	cmd := exec.Command(lms, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = lmsEnv()
	return cmd.Run()
}

// LoadArgs builds the `lms load` arguments. gpu is "max" or a ratio like "0.8".
func LoadArgs(model string, contextLength int, gpu string, embedding bool) []string {
	args := []string{"load", model, "--identifier", model, "--yes"}
	if !embedding {
		args = append(args, "--context-length", strconv.Itoa(contextLength), "--gpu", gpu)
	}
	return args
}
