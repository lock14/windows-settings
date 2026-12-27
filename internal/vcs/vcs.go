// Package vcs provides .git layout discovery, five-forge PR/MR URL resolution,
// Tier 0.5 PR cache handling (both SHA-256 and commonDir formats), and bounded
// git status summaries shared by shell prompts and the ide CLI.
package vcs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/hooks"
)

var (
	pullMergeRefRe = regexp.MustCompile(
		`^refs/(?:(pull)/([1-9][0-9]*)/head|` +
			`(merge-requests)/([1-9][0-9]*)/head|` +
			`(pull-requests)/([1-9][0-9]*)/(?:from|head))$`,
	)
	repoKeySafeRe = regexp.MustCompile(`[^A-Za-z0-9._-]`)
)

// GitDirs holds the resolved worktree root, gitdir, and commondir for a directory.
type GitDirs struct {
	WorktreeRoot string
	GitDir       string
	CommonDir    string
}

// SummaryResult represents a workspace VCS status summary.
type SummaryResult struct {
	BranchBadge  string `json:"branch_badge"`
	Branch       string `json:"branch"`
	PRBadge      string `json:"pr_badge"`
	Dirty        bool   `json:"dirty"`
	Detail       string `json:"detail"`
	PRURL        string `json:"pr_url"`
	ForgeURL     string `json:"forge_url"`
	WorktreeRoot string `json:"worktree_root"`
}

// LocateGitDirs walks upward to locate .git directories or gitdir files and commondir.
func LocateGitDirs(workdir string) GitDirs {
	if workdir == "" {
		return GitDirs{}
	}
	cur, err := filepath.Abs(workdir)
	if err != nil {
		return GitDirs{}
	}
	if _, err := os.Stat(cur); err != nil {
		return GitDirs{}
	}
	var wtRoot, gitDir string
	for depth := 0; depth < 64; depth++ {
		dotGit := filepath.Join(cur, ".git")
		if st, err := os.Stat(dotGit); err == nil {
			if st.IsDir() {
				wtRoot = cur
				gitDir = dotGit
				break
			}
			if st.Mode().IsRegular() {
				if raw, err := os.ReadFile(dotGit); err == nil {
					first := strings.TrimSpace(firstLine(string(raw)))
					if strings.HasPrefix(strings.ToLower(first), "gitdir:") {
						gdRaw := strings.TrimSpace(first[len("gitdir:"):])
						if gdRaw != "" {
							if filepath.IsAbs(gdRaw) {
								gitDir = filepath.Clean(gdRaw)
							} else {
								gitDir = filepath.Clean(filepath.Join(cur, gdRaw))
							}
							wtRoot = cur
							break
						}
					}
				}
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if gitDir == "" {
		return GitDirs{}
	}
	commonDir := gitDir
	commonFile := filepath.Join(gitDir, "commondir")
	if st, err := os.Stat(commonFile); err == nil && st.Mode().IsRegular() {
		if f, oerr := os.Open(commonFile); oerr == nil {
			raw, rerr := io.ReadAll(io.LimitReader(f, 64<<10))
			_ = f.Close()
			if rerr == nil {
				commonRel := strings.TrimRight(strings.TrimSpace(firstLine(string(raw))), `\/`)
				if commonRel != "" && commonRel != "." {
					if filepath.IsAbs(commonRel) {
						commonDir = filepath.Clean(commonRel)
					} else {
						commonDir = filepath.Clean(filepath.Join(gitDir, commonRel))
					}
				}
			}
		}
	}
	return GitDirs{WorktreeRoot: wtRoot, GitDir: gitDir, CommonDir: commonDir}
}

func firstLine(s string) string {
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return strings.TrimRight(s[:idx], "\r")
	}
	return strings.TrimRight(s, "\r")
}

func gitPRCacheDir() string {
	if d := strings.TrimSpace(os.Getenv("GIT_PR_CACHE_DIR")); d != "" {
		return d
	}
	return filepath.Join(envpath.UserHomeDir(), ".cache", "git-pr-prompt")
}

// SHA256PRCachePath returns the Windows SHA-256 PR cache path for (repoRoot, branch).
func SHA256PRCachePath(repoRoot, branch string) string {
	sum := sha256.Sum256([]byte(repoRoot + "|" + branch))
	key := hex.EncodeToString(sum[:8])
	return filepath.Join(gitPRCacheDir(), key+".state")
}

func uniquePaths(p string) []string {
	out := []string{p}
	if rp, err := filepath.EvalSymlinks(p); err == nil && !strings.EqualFold(rp, p) {
		out = append(out, rp)
	}
	return out
}

// MarkGitPRCacheStale marks both Windows SHA-256 and commonDir PR cache entries stale and removes locks.
func MarkGitPRCacheStale(workdir string) bool {
	if !envpath.IsDir(workdir) {
		return false
	}
	dirs := LocateGitDirs(workdir)
	if dirs.GitDir == "" {
		return false
	}
	cacheDir := gitPRCacheDir()
	if !envpath.IsDir(cacheDir) {
		return false
	}
	touched := false

	// 1. Windows SHA-256 cache format (<sha256[:8]>.state + .lock)
	headFile := filepath.Join(dirs.GitDir, "HEAD")
	if rawHead, err := os.ReadFile(headFile); err == nil {
		line := strings.TrimSpace(string(rawHead))
		if strings.HasPrefix(line, "ref: refs/heads/") {
			branch := strings.TrimSpace(strings.TrimPrefix(line, "ref: refs/heads/"))
			if branch != "" {
				for _, root := range uniquePaths(dirs.WorktreeRoot) {
					stateFile := SHA256PRCachePath(root, branch)
					lockFile := strings.TrimSuffix(stateFile, ".state") + ".lock"
					if envpath.IsFile(stateFile) {
						old := time.Now().UTC().Add(-2 * time.Hour)
						if os.Chtimes(stateFile, old, old) == nil {
							touched = true
						}
					}
					if os.Remove(lockFile) == nil {
						touched = true
					}
				}
			}
		}
	}

	// 2. commonDir sanitized-key cache format (branch|num|url|ts)
	for _, cp := range uniquePaths(dirs.CommonDir) {
		repoKey := repoKeySafeRe.ReplaceAllString(cp, "_")
		stateFile := filepath.Join(cacheDir, repoKey+".state")
		if os.Remove(stateFile+".lock") == nil {
			touched = true
		}
		raw, err := os.ReadFile(stateFile)
		if err != nil {
			continue
		}
		lines := strings.Split(string(raw), "\n")
		var out []string
		changed := false
		for i, rawL := range lines {
			if i == len(lines)-1 && rawL == "" {
				continue
			}
			lineS := strings.TrimRight(rawL, "\r")
			if lineS == "" || !strings.Contains(lineS, "|") {
				out = append(out, lineS)
				continue
			}
			parts := strings.Split(lineS, "|")
			switch {
			case len(parts) >= 4:
				if strings.TrimSpace(parts[3]) != "0" {
					parts[3] = "0"
					changed = true
				}
				out = append(out, strings.Join(parts, "|"))
			case len(parts) == 3:
				out = append(out, parts[0]+"|"+parts[1]+"|"+parts[2]+"|0")
				changed = true
			default:
				out = append(out, lineS)
			}
		}
		if changed {
			if envpath.WriteFileAtomic(stateFile, []byte(strings.Join(out, "\n")+"\n")) == nil {
				touched = true
			}
		}
	}
	return touched
}

// Summary computes the VCS status summary via custom hook or bounded git status.
func Summary(workdir string) SummaryResult {
	if !envpath.IsDir(workdir) {
		return SummaryResult{BranchBadge: "-", Detail: "not a repository"}
	}
	dirs := LocateGitDirs(workdir)
	if custom, ok := hooks.GetVCSSummary(workdir); ok {
		return SummaryResult{
			BranchBadge:  custom.Branch,
			Branch:       custom.Branch,
			Dirty:        custom.Dirty,
			Detail:       custom.Detail,
			PRURL:        custom.PRURL,
			WorktreeRoot: dirs.WorktreeRoot,
		}
	}
	effGitDir := dirs.GitDir
	if effGitDir == "" {
		return SummaryResult{BranchBadge: "-", Detail: "not a repository"}
	}
	effCommon := dirs.CommonDir
	if effCommon == "" {
		effCommon = effGitDir
	}
	gitBin := envpath.ResolveGit()
	if gitBin == "" {
		return SummaryResult{BranchBadge: "-", Detail: "not a repository"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, gitBin, "-C", workdir,
		"--no-optional-locks", "status", "--porcelain=v2", "--branch")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return SummaryResult{BranchBadge: "-", Detail: "unavailable"}
		}
		return summaryFromHeadFile(dirs)
	}
	outStr := stdout.String()
	if outStr == "" {
		return summaryFromHeadFile(dirs)
	}
	var branch, oid, upstream string
	var staged, modified, untracked int
	for _, rawLine := range strings.Split(outStr, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		switch {
		case strings.HasPrefix(line, "# branch.head "):
			branch = strings.TrimSpace(line[len("# branch.head "):])
		case strings.HasPrefix(line, "# branch.oid "):
			oid = strings.TrimSpace(line[len("# branch.oid "):])
		case strings.HasPrefix(line, "# branch.upstream "):
			upstream = strings.TrimSpace(line[len("# branch.upstream "):])
		case strings.HasPrefix(line, "? "):
			untracked++
		case strings.HasPrefix(line, "1 "), strings.HasPrefix(line, "2 "), strings.HasPrefix(line, "u "):
			parts := strings.SplitN(line, " ", 3)
			if len(parts) > 1 && len(parts[1]) >= 2 {
				if parts[1][0] != '.' {
					staged++
				}
				if parts[1][1] != '.' {
					modified++
				}
			}
		}
	}
	if branch == "" || branch == "(detached)" {
		if oid != "" && oid != "(initial)" {
			if len(oid) > 7 {
				oid = oid[:7]
			}
			branch = oid
		} else {
			branch = "HEAD"
		}
	}
	prNum, prURL := ResolveGitPRBadge(branch, upstream, effGitDir, effCommon, dirs.WorktreeRoot)
	sym := "@"
	if strings.Contains(strings.ToLower(prURL), "gitlab") {
		sym = "!"
	}
	prBadge := ""
	if prNum != "" {
		prBadge = sym + prNum
	}
	badge := branch + prBadge
	dirty := (staged + modified + untracked) > 0
	var detail string
	if !dirty {
		detail = badge + " (clean)"
	} else {
		var counts []string
		if staged > 0 {
			counts = append(counts, fmt.Sprintf("+%d staged", staged))
		}
		if modified > 0 {
			counts = append(counts, fmt.Sprintf("~%d modified", modified))
		}
		if untracked > 0 {
			counts = append(counts, fmt.Sprintf("?%d untracked", untracked))
		}
		detail = fmt.Sprintf("%s (%s)", badge, strings.Join(counts, ", "))
	}
	return SummaryResult{
		BranchBadge:  badge,
		Branch:       branch,
		PRBadge:      prBadge,
		Dirty:        dirty,
		Detail:       detail,
		PRURL:        prURL,
		WorktreeRoot: dirs.WorktreeRoot,
	}
}

func summaryFromHeadFile(dirs GitDirs) SummaryResult {
	raw, err := os.ReadFile(filepath.Join(dirs.GitDir, "HEAD"))
	if err != nil {
		return SummaryResult{BranchBadge: "-", Detail: "not a repository"}
	}
	head := strings.TrimSpace(string(raw))
	branch := ""
	if strings.HasPrefix(head, "ref: refs/heads/") {
		branch = strings.TrimSpace(strings.TrimPrefix(head, "ref: refs/heads/"))
	} else if len(head) >= 7 {
		branch = head[:7]
	}
	if branch == "" {
		return SummaryResult{BranchBadge: "-", Detail: "not a repository"}
	}
	prNum, prURL := ResolveGitPRBadge(branch, "", dirs.GitDir, dirs.CommonDir, dirs.WorktreeRoot)
	sym := "@"
	if strings.Contains(strings.ToLower(prURL), "gitlab") {
		sym = "!"
	}
	prBadge := ""
	if prNum != "" {
		prBadge = sym + prNum
	}
	badge := branch + prBadge
	return SummaryResult{
		BranchBadge:  badge,
		Branch:       branch,
		PRBadge:      prBadge,
		Detail:       badge,
		PRURL:        prURL,
		WorktreeRoot: dirs.WorktreeRoot,
	}
}
