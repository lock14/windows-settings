// Package envpath provides Windows-native path helpers, session artifact paths,
// PATH calibration, and Mise-aware tool binary resolution for the ide CLI.
package envpath

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/lock14/windows-settings/internal/constants"
	"github.com/lock14/windows-settings/internal/shellutil"
)

var (
	toolCacheMu sync.RWMutex
	toolCache   = map[string]string{}
)

// UserHomeDir returns the active user profile directory.
func UserHomeDir() string {
	if up := strings.TrimSpace(os.Getenv("USERPROFILE")); up != "" {
		return up
	}
	if h, err := os.UserHomeDir(); err == nil && strings.TrimSpace(h) != "" {
		return strings.TrimSpace(h)
	}
	return strings.TrimSpace(os.Getenv("HOME"))
}

// XDGConfigHome returns XDG_CONFIG_HOME when set or <home>\.config.
func XDGConfigHome() string {
	if x := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); x != "" {
		return x
	}
	return filepath.Join(UserHomeDir(), ".config")
}

// StateDir returns <home>\.cache\windows-settings\ide.
func StateDir() string {
	return filepath.Join(UserHomeDir(), ".cache", "windows-settings", "ide")
}

// SessionStatePath returns the JSON metadata path for session.
func SessionStatePath(session string) string {
	return filepath.Join(StateDir(), session+".json")
}

// SessionPipePath returns the Windows Named Pipe path for session's Neovim server.
func SessionPipePath(session string) string {
	return `\\.\pipe\nvim-ide-` + session
}

// RoleSidecarPath returns the pane-id sidecar file path for session and role.
func RoleSidecarPath(session, role string) string {
	spec := constants.CanonicalRole(role)
	return filepath.Join(StateDir(), session+".pane-"+spec.Internal)
}

// RepoRootFromSelf resolves the windows-settings repo root from IDE_SELF or os.Executable().
func RepoRootFromSelf(ideSelf string) string {
	cand := ideSelf
	if cand == "" {
		if exe, err := os.Executable(); err == nil {
			cand = exe
		}
	}
	if cand == "" {
		return SafeGetwd()
	}
	abs, err := filepath.Abs(cand)
	if err == nil {
		cand = abs
	}
	dir := filepath.Dir(cand)
	base := strings.ToLower(filepath.Base(dir))
	if base == ".build" || base == "bin" {
		return filepath.Dir(dir)
	}
	if IsFile(filepath.Join(dir, "go.mod")) {
		return dir
	}
	return filepath.Dir(dir)
}

// IsDir reports whether path exists and is a directory.
func IsDir(path string) bool {
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// IsFile reports whether path exists and is not a directory.
func IsFile(path string) bool {
	if path == "" {
		return false
	}
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// ExpandUser expands a leading ~, ~/, or ~\ prefix and cleans the path.
func ExpandUser(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	home := UserHomeDir()
	switch {
	case s == "~":
		if abs, err := filepath.Abs(home); err == nil {
			return abs
		}
		return home
	case strings.HasPrefix(s, `~\`) || strings.HasPrefix(s, "~/"):
		joined := filepath.Join(home, s[2:])
		if abs, err := filepath.Abs(joined); err == nil {
			return abs
		}
		return joined
	default:
		if abs, err := filepath.Abs(s); err == nil {
			return abs
		}
		return filepath.Clean(s)
	}
}

// ShortenHome replaces a leading user home prefix with "~" for compact display.
func ShortenHome(pathValue string) string {
	if pathValue == "" {
		return "-"
	}
	home := strings.TrimRight(UserHomeDir(), `\/`)
	if home == "" {
		return pathValue
	}
	normVal := strings.TrimRight(pathValue, `\/`)
	if strings.EqualFold(normVal, home) {
		return "~"
	}
	lowVal := strings.ToLower(pathValue)
	lowHome := strings.ToLower(home)
	if strings.HasPrefix(lowVal, lowHome+`\`) || strings.HasPrefix(lowVal, lowHome+"/") {
		return "~" + pathValue[len(home):]
	}
	return pathValue
}

// SafeGetwd returns the current working directory or falls back to IDE_WORKDIR/home.
func SafeGetwd() string {
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		return cwd
	}
	for _, cand := range []string{os.Getenv("IDE_WORKDIR"), os.Getenv("IDE_INITIAL_ROOT"), UserHomeDir()} {
		if IsDir(cand) {
			return cand
		}
	}
	return `C:\`
}

// CalibratePath prepends the active repo bin directory and mise installs ahead of shims on PATH.
func CalibratePath(repoRoot string) {
	pathVal := os.Getenv("PATH")
	var parts []string
	seen := map[string]bool{}
	add := func(d string) {
		if d == "" {
			return
		}
		key := strings.ToLower(strings.TrimRight(d, `\/`))
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		parts = append(parts, d)
	}
	if repoRoot != "" {
		add(filepath.Join(repoRoot, "bin"))
	}
	localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if localApp != "" {
		installsDir := filepath.Join(localApp, "mise", "installs")
		if IsDir(installsDir) {
			for _, tool := range []string{"zellij", "neovim", "fzf", "zoxide", "go"} {
				if exe := findNewestFile(filepath.Join(installsDir, tool), toolExeName(tool)); exe != "" {
					add(filepath.Dir(exe))
				}
			}
		}
	}
	for _, existing := range strings.Split(pathVal, string(os.PathListSeparator)) {
		add(existing)
	}
	_ = os.Setenv("PATH", strings.Join(parts, string(os.PathListSeparator)))
}

func toolExeName(miseTool string) string {
	if miseTool == "neovim" {
		return "nvim.exe"
	}
	return miseTool + ".exe"
}

func findNewestFile(root, fileName string) string {
	var hits []string
	target := strings.ToLower(fileName)
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.ToLower(d.Name()) == target {
			hits = append(hits, p)
		}
		return nil
	})
	if len(hits) == 0 {
		return ""
	}
	sort.Sort(sort.Reverse(sort.StringSlice(hits)))
	return hits[0]
}

// ResolveToolBinary resolves a CLI binary, honoring envOverride and bypassing mise shims.
func ResolveToolBinary(candidates []string, miseTool, binaryFilter, envOverride string) string {
	if envOverride != "" {
		if ovr := strings.TrimSpace(os.Getenv(envOverride)); ovr != "" {
			if IsFile(ovr) {
				return ovr
			}
			if found, err := exec.LookPath(ovr); err == nil {
				return found
			}
		}
	}
	cacheKey := strings.Join(candidates, ",") + "|" + miseTool + "|" + os.Getenv("PATH")
	toolCacheMu.RLock()
	if cached, ok := toolCache[cacheKey]; ok {
		toolCacheMu.RUnlock()
		return cached
	}
	toolCacheMu.RUnlock()

	resolved := ""
	for _, name := range candidates {
		found, err := exec.LookPath(name)
		if err != nil || found == "" {
			continue
		}
		lowFound := strings.ToLower(found)
		if miseTool != "" && binaryFilter != "" && strings.Contains(lowFound, `\mise\shims\`) {
			miseRoot := filepath.Dir(filepath.Dir(found))
			installsDir := filepath.Join(miseRoot, "installs", miseTool)
			if IsDir(installsDir) {
				if realExe := findNewestFile(installsDir, binaryFilter); realExe != "" {
					resolved = realExe
					break
				}
			}
		}
		resolved = found
		break
	}
	if resolved == "" && miseTool != "" && binaryFilter != "" {
		if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
			installsDir := filepath.Join(localApp, "mise", "installs", miseTool)
			if IsDir(installsDir) {
				resolved = findNewestFile(installsDir, binaryFilter)
			}
		}
	}
	toolCacheMu.Lock()
	toolCache[cacheKey] = resolved
	toolCacheMu.Unlock()
	return resolved
}

// ResetToolCache clears the memoized tool binary lookup cache (for tests).
func ResetToolCache() {
	toolCacheMu.Lock()
	toolCache = map[string]string{}
	toolCacheMu.Unlock()
}

// ResolveZellij returns the resolved zellij.exe path, bypassing mise shims when possible.
func ResolveZellij() string {
	return ResolveToolBinary([]string{"zellij.exe", "zellij"}, "zellij", "zellij.exe", "")
}

// ResolveNvim returns the resolved nvim.exe path, bypassing mise shims when possible.
func ResolveNvim() string {
	return ResolveToolBinary([]string{"nvim.exe", "nvim"}, "neovim", "nvim.exe", "")
}

// ResolveFzf returns the resolved fzf.exe path (honoring IDE_FZF_BIN).
func ResolveFzf() string {
	return ResolveToolBinary([]string{"fzf.exe", "fzf"}, "fzf", "fzf.exe", "IDE_FZF_BIN")
}

// ResolveZoxide returns the resolved zoxide.exe path (honoring IDE_ZOXIDE_BIN).
func ResolveZoxide() string {
	return ResolveToolBinary([]string{"zoxide.exe", "zoxide"}, "zoxide", "zoxide.exe", "IDE_ZOXIDE_BIN")
}

// ResolvePwsh returns pwsh.exe (or powershell.exe fallback).
func ResolvePwsh() string {
	if p := ResolveToolBinary([]string{"pwsh.exe", "pwsh"}, "", "", ""); p != "" {
		return p
	}
	if p := ResolveToolBinary([]string{"powershell.exe", "powershell"}, "", "", ""); p != "" {
		return p
	}
	return "pwsh.exe"
}

// ResolveGit returns git.exe on PATH.
func ResolveGit() string {
	return ResolveToolBinary([]string{"git.exe", "git"}, "", "", "")
}

// ZellijConfigDir returns the active Zellij configuration directory.
func ZellijConfigDir(repoRoot string) string {
	if z := strings.TrimSpace(os.Getenv("ZELLIJ_CONFIG_DIR")); IsDir(z) {
		return z
	}
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		cfg := filepath.Join(appData, "Zellij", "config")
		if IsFile(filepath.Join(cfg, "config.kdl")) {
			return cfg
		}
	}
	if repoRoot != "" {
		repoCfg := filepath.Join(repoRoot, "config", "zellij")
		if IsFile(filepath.Join(repoCfg, "config.kdl")) {
			return repoCfg
		}
	}
	if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
		return filepath.Join(appData, "Zellij", "config")
	}
	return filepath.Join(UserHomeDir(), ".config", "zellij")
}

// WasmBarDeployed reports whether windows-settings-bar.wasm is installed in Zellij's plugin directory.
func WasmBarDeployed() bool {
	appData := strings.TrimSpace(os.Getenv("APPDATA"))
	if appData == "" {
		return false
	}
	wasm := filepath.Join(appData, "Zellij", "data", "plugins", "windows-settings-bar.wasm")
	return IsFile(wasm)
}

// AIExecInfo holds the normalized AI CLI name and resolved executable path.
type AIExecInfo struct {
	Name string
	Path string
}

// ValidateAICLIName validates requested AI CLI names, returning empty string if invalid.
func ValidateAICLIName(requested string, fromFlag bool) string {
	cli := strings.TrimSpace(requested)
	if cli == "" {
		cli = "agy"
	}
	if cli == "openai" {
		cli = "codex"
	}
	switch cli {
	case "agy", "claude", "codex":
		return cli
	}
	low := strings.ToLower(cli)
	if !fromFlag && (low == "none" || low == "shell" || low == "pwsh") {
		return "shell"
	}
	if IsFile(cli) {
		return cli
	}
	if found, err := exec.LookPath(cli); err == nil && found != "" {
		return cli
	}
	if !fromFlag {
		for _, fb := range []string{"agy", "claude", "codex"} {
			if found, err := exec.LookPath(fb); err == nil && found != "" {
				return fb
			}
		}
		return "agy"
	}
	return ""
}

// ResolveAIExecutable resolves an AI CLI name to its executable path, optionally falling back.
func ResolveAIExecutable(requested string, allowFallback bool) AIExecInfo {
	cli := strings.TrimSpace(requested)
	if cli == "" {
		cli = "agy"
	}
	low := strings.ToLower(cli)
	if low == "none" || low == "shell" || low == "pwsh" {
		return AIExecInfo{Name: "shell", Path: ""}
	}
	if cli == "openai" {
		cli = "codex"
	}
	if IsFile(cli) {
		abs, err := filepath.Abs(cli)
		if err != nil {
			abs = cli
		}
		stem := strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs))
		return AIExecInfo{Name: stem, Path: abs}
	}
	if found, err := exec.LookPath(cli); err == nil && found != "" {
		return AIExecInfo{Name: cli, Path: found}
	}
	if allowFallback {
		for _, fb := range []string{"agy", "claude", "codex"} {
			if fb == cli {
				continue
			}
			if found, err := exec.LookPath(fb); err == nil && found != "" {
				return AIExecInfo{Name: fb, Path: found}
			}
		}
	}
	return AIExecInfo{Name: cli, Path: ""}
}

// WriteFileAtomic writes content to path using a temporary file and atomic rename.
func WriteFileAtomic(path string, content []byte) error {
	parent := filepath.Dir(path)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(parent, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// SanitizeSessionFromDir derives a sanitized session token from a directory path.
func SanitizeSessionFromDir(dir string) string {
	trimmed := strings.TrimRight(dir, `\/`)
	if trimmed == "" {
		trimmed = SafeGetwd()
	}
	return shellutil.SanitizeNameToken(filepath.Base(trimmed))
}
