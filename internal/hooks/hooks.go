// Package hooks executes untracked user workspace, link, notification, and
// VCS PowerShell hooks from links.ps1 with mtime caching and bounded timeouts.
package hooks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/lock14/windows-settings/internal/envpath"
)

var (
	hookCacheMu sync.RWMutex
	hookCache   = map[string]string{}
)

// RulesPath returns the configured user hooks script path (IDE_LINK_RULES or links.ps1).
func RulesPath() string {
	if p := strings.TrimSpace(os.Getenv("IDE_LINK_RULES")); p != "" {
		return p
	}
	cfgBase := envpath.XDGConfigHome()
	primary := filepath.Join(cfgBase, "ide", "links.ps1")
	if envpath.IsFile(primary) {
		return primary
	}
	alt := filepath.Join(cfgBase, "windows-settings", "ide", "links.ps1")
	if envpath.IsFile(alt) {
		return alt
	}
	return primary
}

// HasHook reports whether fnName is declared as a PowerShell function in links.ps1.
func HasHook(fnName string) bool {
	if fnName == "" {
		return false
	}
	p := RulesPath()
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return false
	}
	key := fmt.Sprintf("%s|%d|%d", p, st.ModTime().UnixNano(), st.Size())
	hookCacheMu.RLock()
	raw, ok := hookCache[key]
	hookCacheMu.RUnlock()
	if !ok {
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return false
		}
		raw = string(b)
		hookCacheMu.Lock()
		hookCache[key] = raw
		hookCacheMu.Unlock()
	}
	re, err := regexp.Compile(`(?im)^\s*function\s+` + regexp.QuoteMeta(fnName) + `\b`)
	if err != nil {
		return false
	}
	return re.MatchString(raw)
}

// CallHook invokes a PowerShell function inside links.ps1 with a bounded timeout.
func CallHook(fnName string, timeout time.Duration, args ...string) string {
	if !HasHook(fnName) {
		return ""
	}
	if timeout <= 0 {
		timeout = time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	runner := `. $env:WS_IDE_HOOK_SCRIPT; if (Get-Command $env:WS_IDE_HOOK_FN -CommandType Function ` +
		`-ErrorAction SilentlyContinue) { $cnt = [int]$env:WS_IDE_HOOK_ARGC; $hArgs = @(); ` +
		`for ($i = 0; $i -lt $cnt; $i++) { $hArgs += [Environment]::GetEnvironmentVariable("WS_IDE_HOOK_ARG_$i") }; ` +
		`& $env:WS_IDE_HOOK_FN @hArgs }`
	cmd := exec.CommandContext(ctx, envpath.ResolvePwsh(),
		"-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", runner)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	env := append([]string(nil), os.Environ()...)
	env = append(env,
		"WS_IDE_HOOK_SCRIPT="+RulesPath(),
		"WS_IDE_HOOK_FN="+fnName,
		"WS_IDE_HOOK_ARGC="+strconv.Itoa(len(args)),
	)
	for i, a := range args {
		env = append(env, fmt.Sprintf("WS_IDE_HOOK_ARG_%d=%s", i, a))
	}
	cmd.Env = env
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return ""
	}
	return strings.TrimSpace(stdout.String())
}

// WorkspaceParent returns IDE_WORKSPACE_PARENT or the user's home directory.
func WorkspaceParent() string {
	if p := strings.TrimSpace(os.Getenv("IDE_WORKSPACE_PARENT")); p != "" {
		return envpath.ExpandUser(p)
	}
	return envpath.ExpandUser(envpath.UserHomeDir())
}

// WorkspaceRootInfo contains validated configured workspace roots and their parent directories.
type WorkspaceRootInfo struct {
	Roots          []string
	ManagedParents map[string]bool
}

// ConfiguredWorkspaceRoots resolves roots from Get-IdeWorkspaceDirs and ;-delimited IDE_WORKSPACE_DIRS.
func ConfiguredWorkspaceRoots(includeHook bool) WorkspaceRootInfo {
	var rawCands []string
	if includeHook {
		if out := CallHook("Get-IdeWorkspaceDirs", time.Second); out != "" {
			for _, ln := range strings.Split(out, "\n") {
				if t := strings.TrimSpace(ln); t != "" {
					rawCands = append(rawCands, t)
				}
			}
		}
	}
	if envDirs := strings.TrimSpace(os.Getenv("IDE_WORKSPACE_DIRS")); envDirs != "" {
		// Split strictly on PathListSeparator (;) and newlines; never split on ':' (drive letters).
		for _, part := range strings.FieldsFunc(envDirs, func(r rune) bool {
			return r == os.PathListSeparator || r == '\r' || r == '\n'
		}) {
			if t := strings.TrimSpace(part); t != "" {
				rawCands = append(rawCands, t)
			}
		}
	}

	info := WorkspaceRootInfo{ManagedParents: map[string]bool{}}
	seen := map[string]bool{}
	for _, raw := range rawCands {
		norm := strings.TrimRight(envpath.ExpandUser(raw), `\/`)
		if norm == "" {
			continue
		}
		key := strings.ToLower(norm)
		if seen[key] {
			continue
		}
		parent := filepath.Dir(norm)
		if parent != "" && !strings.EqualFold(parent, norm) {
			info.ManagedParents[strings.ToLower(strings.TrimRight(parent, `\/`))] = true
		}
		if !envpath.IsDir(norm) {
			continue
		}
		seen[key] = true
		info.Roots = append(info.Roots, norm)
	}
	return info
}

// ResolveWorkspace resolves a workspace shorthand via Resolve-IdeWorkspace or configured roots.
func ResolveWorkspace(rawTarget string) string {
	clean := strings.TrimSpace(rawTarget)
	if clean == "" || clean == "." || clean == ".." ||
		strings.HasPrefix(clean, "./") || strings.HasPrefix(clean, `.\`) ||
		strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, `..\`) {
		return ""
	}
	if out := CallHook("Resolve-IdeWorkspace", time.Second, clean); out != "" {
		for _, ln := range strings.Split(out, "\n") {
			if t := strings.TrimSpace(ln); t != "" {
				exp := envpath.ExpandUser(t)
				if envpath.IsDir(exp) {
					return exp
				}
				break
			}
		}
	}
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, "~") {
		return ""
	}
	normRel := strings.TrimRight(strings.ReplaceAll(clean, "/", `\`), `\`)
	segs := strings.Split(normRel, `\`)
	if len(segs) == 0 || segs[0] == "" || segs[0] == "." || segs[0] == ".." {
		return ""
	}
	for _, s := range segs {
		if s == ".." {
			return ""
		}
	}
	head := segs[0]
	tail := ""
	if len(segs) > 1 {
		tail = filepath.Join(segs[1:]...)
	}
	wsInfo := ConfiguredWorkspaceRoots(true)
	for _, root := range wsInfo.Roots {
		if !strings.EqualFold(filepath.Base(root), head) {
			continue
		}
		if tail == "" {
			if mountOut := CallHook("Resolve-IdeWorkspace", time.Second, root); mountOut != "" {
				first := strings.TrimSpace(strings.Split(mountOut, "\n")[0])
				if first != "" {
					exp := envpath.ExpandUser(first)
					if envpath.IsDir(exp) {
						return exp
					}
				}
			}
			return root
		}
		joined := filepath.Join(root, tail)
		if envpath.IsDir(joined) {
			return joined
		}
		return ""
	}
	return ""
}

// GetSessionName invokes Get-IdeSessionName when defined in links.ps1.
func GetSessionName(targetDir string) string {
	if targetDir == "" {
		return ""
	}
	return CallHook("Get-IdeSessionName", time.Second, targetDir)
}

// ResolveLink invokes Resolve-IdeLink when defined in links.ps1.
func ResolveLink(word, cwd string) string {
	if word == "" {
		return ""
	}
	return CallHook("Resolve-IdeLink", time.Second, word, cwd)
}

// VCSSummaryHookResult holds structured output from Get-IdeVcsSummary.
type VCSSummaryHookResult struct {
	Branch string
	Dirty  bool
	Detail string
	PRURL  string
}

// GetVCSSummary invokes Get-IdeVcsSummary with a 400ms budget.
func GetVCSSummary(workdir string) (VCSSummaryHookResult, bool) {
	if workdir == "" {
		return VCSSummaryHookResult{}, false
	}
	raw := CallHook("Get-IdeVcsSummary", 400*time.Millisecond, workdir)
	if raw == "" {
		return VCSSummaryHookResult{}, false
	}
	first := ""
	for _, ln := range strings.Split(raw, "\n") {
		if t := strings.TrimSpace(ln); t != "" {
			first = t
			break
		}
	}
	if first == "" || !strings.Contains(first, "|") {
		return VCSSummaryHookResult{}, false
	}
	parts := strings.SplitN(first, "|", 4)
	branch := strings.TrimSpace(parts[0])
	if branch == "" {
		branch = "-"
	}
	dirty := false
	if len(parts) > 1 {
		switch strings.ToLower(strings.TrimSpace(parts[1])) {
		case "1", "true", "yes", "dirty", "*":
			dirty = true
		}
	}
	detail := ""
	if len(parts) > 2 {
		detail = strings.TrimSpace(parts[2])
	}
	if detail == "" {
		if dirty {
			detail = branch + " (modified)"
		} else {
			detail = branch + " (clean)"
		}
	}
	prURL := ""
	if len(parts) > 3 {
		u := strings.TrimSpace(parts[3])
		if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
			prURL = u
		}
	}
	return VCSSummaryHookResult{Branch: branch, Dirty: dirty, Detail: detail, PRURL: prURL}, true
}

// SendNotification dispatches Send-IdeNotification detached in the background when defined.
func SendNotification(state, session, agent, workdir, message string) {
	if !HasHook("Send-IdeNotification") {
		return
	}
	effCLI := agent
	if effCLI == "" {
		effCLI = "agy"
	}
	title := fmt.Sprintf("IDE [%s] · Turn complete", session)
	body := strings.TrimSpace(message)
	if state == "approval" {
		title = fmt.Sprintf("IDE [%s] · Approval needed", session)
		if body == "" {
			body = fmt.Sprintf("%s is waiting for input in %s", effCLI, session)
		}
	} else if body == "" {
		body = fmt.Sprintf("%s finished turn in %s", effCLI, session)
	}
	runner := `. $env:WS_IDE_HOOK_SCRIPT; if (Get-Command Send-IdeNotification -CommandType Function ` +
		`-ErrorAction SilentlyContinue) { Send-IdeNotification $env:WS_IDE_N_STATE $env:WS_IDE_N_SESS ` +
		`$env:WS_IDE_N_AGENT $env:WS_IDE_N_WORKDIR $env:WS_IDE_N_TITLE $env:WS_IDE_N_BODY }`
	cmd := exec.Command(envpath.ResolvePwsh(), "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", runner)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(append([]string(nil), os.Environ()...),
		"WS_IDE_HOOK_SCRIPT="+RulesPath(),
		"WS_IDE_N_STATE="+state,
		"WS_IDE_N_SESS="+session,
		"WS_IDE_N_AGENT="+effCLI,
		"WS_IDE_N_WORKDIR="+workdir,
		"WS_IDE_N_TITLE="+title,
		"WS_IDE_N_BODY="+body,
	)
	_ = cmd.Start()
}

func createTimeout() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("IDE_CREATE_TIMEOUT")); raw != "" {
		if sec, err := strconv.ParseFloat(raw, 64); err == nil && sec > 0 {
			return time.Duration(sec * float64(time.Second))
		}
	}
	return 120 * time.Second
}

// CreateWorkspaceDirectory validates rawName and creates a workspace via hook or MkdirAll.
func CreateWorkspaceDirectory(rawName string, interactiveTTY, dryRun bool) (string, error) {
	clean := strings.TrimSpace(rawName)
	if clean == "" || clean == "." || clean == ".." || clean == "/" || clean == `\` || clean == "~" {
		return "", errors.New("invalid workspace name")
	}
	for _, r := range clean {
		if r < 32 || r == 127 {
			return "", errors.New("workspace name cannot contain control characters")
		}
	}
	norm := strings.ReplaceAll(clean, "/", `\`)
	var segs []string
	for _, s := range strings.Split(norm, `\`) {
		if s == ".." {
			return "", errors.New("workspace name cannot contain '..' traversal segments")
		}
		if s != "" {
			segs = append(segs, s)
		}
	}

	parentDir := WorkspaceParent()
	isExplicitPath := filepath.IsAbs(clean) ||
		strings.HasPrefix(clean, `~\`) || strings.HasPrefix(clean, "~/") ||
		strings.HasPrefix(clean, `.\`) || strings.HasPrefix(clean, "./")
	if dryRun {
		if isExplicitPath {
			return envpath.ExpandUser(clean), nil
		}
		return filepath.Join(parentDir, filepath.Join(segs...)), nil
	}

	if HasHook("New-IdeWorkspace") {
		timeout := createTimeout()
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		runner := `. $env:WS_IDE_HOOK_SCRIPT; if (-not (Get-Command New-IdeWorkspace -CommandType Function ` +
			`-ErrorAction SilentlyContinue)) { exit 126 }; New-IdeWorkspace $env:WS_IDE_NEW_NAME`
		cmd := exec.CommandContext(ctx, envpath.ResolvePwsh(),
			"-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", runner)
		if !interactiveTTY {
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		} else {
			cmd.Stdin = os.Stdin
			cmd.Stderr = os.Stderr
		}
		cmd.Env = append(append([]string(nil), os.Environ()...),
			"WS_IDE_HOOK_SCRIPT="+RulesPath(),
			"WS_IDE_NEW_NAME="+clean,
			"IDE_WORKSPACE_PARENT="+parentDir,
		)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		if !interactiveTTY {
			cmd.Stderr = &stderr
		}
		err := cmd.Run()
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("New-IdeWorkspace timed out after %v", timeout)
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 126 {
			// Hook disappeared between check and run; fall through to MkdirAll.
		} else if err != nil {
			detail := strings.TrimSpace(stderr.String())
			if detail == "" {
				detail = err.Error()
			}
			return "", fmt.Errorf("New-IdeWorkspace failed: %s", detail)
		} else {
			lines := strings.Split(stdout.String(), "\n")
			for i := len(lines) - 1; i >= 0; i-- {
				if t := strings.TrimSpace(lines[i]); t != "" {
					cand := envpath.ExpandUser(t)
					if envpath.IsDir(cand) {
						return cand, nil
					}
				}
			}
			if ws := ResolveWorkspace(clean); envpath.IsDir(ws) {
				return ws, nil
			}
			candDef := filepath.Join(parentDir, clean)
			if envpath.IsDir(candDef) {
				return candDef, nil
			}
			return "", errors.New("New-IdeWorkspace exited 0 without printing or creating a workspace directory")
		}
	}

	var targetDir string
	if isExplicitPath {
		targetDir = envpath.ExpandUser(clean)
	} else {
		for _, s := range segs {
			if s == "." || s == ".." {
				return "", errors.New("workspace name cannot contain '.' or '..' path segments")
			}
		}
		targetDir = filepath.Join(parentDir, filepath.Join(segs...))
		normP := strings.ToLower(strings.TrimRight(parentDir, `\/`)) + `\`
		normT := strings.ToLower(strings.TrimRight(targetDir, `\/`))
		if normT == strings.TrimRight(normP, `\`) || !strings.HasPrefix(normT, normP) {
			return "", fmt.Errorf("workspace '%s' resolves outside '%s'", clean, parentDir)
		}
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("failed to create directory '%s': %w", targetDir, err)
	}
	return targetDir, nil
}
