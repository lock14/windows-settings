//go:build windows

// Package links resolves OSC 8 hyperlinks, Markdown links, workspace-relative
// files, Git-tracked unique matches, and links.ps1 rewrites into Editor RPC or browser opens.
package links

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lock14/windows-settings/internal/ansi"
	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/fleet"
	"github.com/lock14/windows-settings/internal/hooks"
	"github.com/lock14/windows-settings/internal/nvimrpc"
	"github.com/lock14/windows-settings/internal/shellutil"
	"github.com/lock14/windows-settings/internal/zellij"
)

var (
	driveSlashRe = regexp.MustCompile(`^/+([A-Za-z]:[\\/].*)$`)
	hashLineRe   = regexp.MustCompile(`^(.+)#[Ll]?([0-9]+)(?::[0-9]+)?(?:[-:][Ll]?[0-9]+(?::[0-9]+)?)?$`)
	colonLineRe  = regexp.MustCompile(`^([A-Za-z]:[^:]+|[^:]+):[Ll]?([0-9]+)(?::[0-9]+)?(?:-[Ll]?[0-9]+(?::[0-9]+)?)?$`)
	driveOnlyRe  = regexp.MustCompile(`^[A-Za-z]:[\\/]?$`)
	mdLinkRe     = regexp.MustCompile(
		"\\[(`[^`\\r\\n]+`|[^\\[\\]\\r\\n]+)\\]\\(([^()\\s]+(?:\\([^()\\s]*\\)[^()\\s]*)*)\\)")
	toolCallRe = regexp.MustCompile(`^(?:Read|Edit|Write|View|Update|Create|Bash)\((.+)$`)
	osc8Re     = regexp.MustCompile(
		"\x1b\\]8;[^;\x1b]*;([^\x1b\x07\r\n]+)(?:\x1b\\\\|\x07)" +
			"([^\x1b\r\n]+)\x1b\\]8;;(?:\x1b\\\\|\x07)([^\\s()\\[\\]{}<>\"',;]*)")
	paneNumRe    = regexp.MustCompile(`^(?:terminal_)?[0-9]+$`)
	fragSafeRe   = regexp.MustCompile(`^[A-Za-z0-9_.:%-]+$`)
	posIntRe     = regexp.MustCompile(`^[1-9][0-9]*$`)
	httpSchemeRe = regexp.MustCompile(`(?i)^https?://\S+$`)
	fileSchemeRe = regexp.MustCompile(`(?i)^file://`)
)

// LinkTarget represents a parsed file/directory target with optional line or Markdown anchor.
type LinkTarget struct {
	Path   string
	Line   int
	Anchor string
}

// SplitLinkTarget splits file:// URIs, :line:col, #L12-L20, and #anchor fragments.
func SplitLinkTarget(rawTarget, baseCwd string) LinkTarget {
	clean := strings.TrimSpace(rawTarget)
	if clean == "" {
		return LinkTarget{}
	}
	hadFileScheme := fileSchemeRe.MatchString(clean)
	if hadFileScheme {
		clean = clean[7:]
		if strings.HasPrefix(strings.ToLower(clean), "localhost/") {
			clean = clean[9:]
		} else if !strings.HasPrefix(clean, "/") && !driveOnlyRe.MatchString(clean) &&
			len(clean) > 2 && clean[1] != ':' && strings.Contains(clean, "/") {
			clean = clean[strings.IndexByte(clean, '/'):]
		}
		if u, err := url.PathUnescape(clean); err == nil {
			clean = u
		}
		if m := driveSlashRe.FindStringSubmatch(clean); m != nil {
			clean = m[1]
		}
	} else if strings.ContainsRune(clean, '%') {
		if u, err := url.PathUnescape(clean); err == nil {
			clean = u
		}
	}

	exists := func(cand string) bool {
		if cand == "" {
			return false
		}
		exp := cand
		if exp == "~" || strings.HasPrefix(exp, "~/") || strings.HasPrefix(exp, `~\`) {
			exp = envpath.ExpandUser(exp)
		}
		if _, err := os.Stat(exp); err == nil {
			return true
		}
		if baseCwd != "" && !filepath.IsAbs(exp) {
			if _, err := os.Stat(filepath.Join(baseCwd, exp)); err == nil {
				return true
			}
		}
		return false
	}

	lineNum := 0
	anchor := ""
	if m := hashLineRe.FindStringSubmatch(clean); m != nil && !exists(clean) {
		clean = m[1]
		lineNum, _ = strconv.Atoi(m[2])
	} else if strings.ContainsRune(clean, '#') && !strings.HasPrefix(clean, "#") && !exists(clean) {
		hashIdx := strings.LastIndexByte(clean, '#')
		baseCand := clean[:hashIdx]
		fragCand := clean[hashIdx+1:]
		if exists(baseCand) || hadFileScheme || (filepath.Ext(baseCand) != "" && fragSafeRe.MatchString(fragCand)) {
			clean = baseCand
			anchor = fragCand
		}
	}
	if lineNum <= 0 && !exists(clean) {
		if m := colonLineRe.FindStringSubmatch(clean); m != nil && !driveOnlyRe.MatchString(clean) {
			clean = m[1]
			lineNum, _ = strconv.Atoi(m[2])
		}
	}
	return LinkTarget{Path: clean, Line: lineNum, Anchor: anchor}
}

func findGitTrackedUniqueMatch(searchDir, relCandidate string) string {
	if !envpath.IsDir(searchDir) || relCandidate == "" {
		return ""
	}
	gitBin := envpath.ResolveGit()
	if gitBin == "" {
		return ""
	}
	gitRoot := ""
	cur := searchDir
	for {
		dotGit := filepath.Join(cur, ".git")
		if _, err := os.Stat(dotGit); err == nil {
			gitRoot = cur
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if gitRoot == "" {
		return ""
	}
	normCand := strings.TrimLeft(strings.ReplaceAll(relCandidate, `\`, "/"), "/")
	direct := filepath.Join(gitRoot, filepath.FromSlash(normCand))
	if _, err := os.Stat(direct); err == nil {
		if abs, aerr := filepath.Abs(direct); aerr == nil {
			return abs
		}
		return direct
	}
	if idx := strings.IndexByte(normCand, '/'); idx >= 0 {
		alt := filepath.Join(gitRoot, filepath.FromSlash(normCand[idx+1:]))
		if _, err := os.Stat(alt); err == nil {
			if abs, aerr := filepath.Abs(alt); aerr == nil {
				return abs
			}
			return alt
		}
	}

	suffix := strings.ToLower("/" + normCand)
	lowCand := strings.ToLower(normCand)
	for _, subArgs := range [][]string{{"ls-files", "--cached"}, {"ls-files", "--others", "--exclude-standard"}} {
		ctx, cancel := context.WithTimeout(context.Background(), 800*time.Millisecond)
		args := append([]string{"-C", gitRoot}, subArgs...)
		cmd := exec.CommandContext(ctx, gitBin, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		var buf bytes.Buffer
		cmd.Stdout = &buf
		err := cmd.Run()
		cancel()
		if err != nil {
			continue
		}
		var hits []string
		seen := map[string]bool{}
		for _, rawRel := range strings.Split(buf.String(), "\n") {
			rel := strings.TrimRight(rawRel, "\r")
			if rel == "" {
				continue
			}
			lowRel := strings.ToLower(rel)
			if lowRel == lowCand || strings.HasSuffix(lowRel, suffix) {
				full := filepath.Join(gitRoot, filepath.FromSlash(rel))
				if abs, aerr := filepath.Abs(full); aerr == nil {
					full = abs
				}
				key := strings.ToLower(full)
				if !seen[key] && envpath.IsFile(full) {
					seen[key] = true
					hits = append(hits, full)
					if len(hits) > 1 {
						return ""
					}
				}
			}
		}
		if len(hits) == 1 {
			return hits[0]
		}
	}
	return ""
}

// FindWorkspaceLinkFile resolves candidate across direct paths, Git tracked files, and bounded BFS.
func FindWorkspaceLinkFile(candidate, paneCwd string, meta *fleet.SessionRecord) string {
	if candidate == "" || strings.HasPrefix(candidate, "//") || fileSchemeRe.MatchString(candidate) {
		return ""
	}
	if candidate == "~" || strings.HasPrefix(candidate, "~/") || strings.HasPrefix(candidate, `~\`) {
		exp := envpath.ExpandUser(candidate)
		if _, err := os.Stat(exp); err == nil {
			return exp
		}
		return ""
	}
	if filepath.IsAbs(candidate) {
		if abs, err := filepath.Abs(candidate); err == nil {
			if _, serr := os.Stat(abs); serr == nil {
				return abs
			}
		}
		return ""
	}

	wdir, root := "", ""
	if meta != nil {
		wdir = meta.Workdir
		root = meta.Root
	}
	normRel := strings.TrimLeft(filepath.FromSlash(candidate), `\`)
	for _, base := range []string{paneCwd, wdir, root} {
		if !envpath.IsDir(base) {
			continue
		}
		direct := filepath.Join(base, normRel)
		if _, err := os.Stat(direct); err == nil {
			if abs, aerr := filepath.Abs(direct); aerr == nil {
				return abs
			}
			return direct
		}
	}

	seenGit := map[string]bool{}
	for _, base := range []string{paneCwd, wdir, root} {
		if !envpath.IsDir(base) {
			continue
		}
		key := strings.ToLower(strings.TrimRight(base, `\/`))
		if seenGit[key] {
			continue
		}
		seenGit[key] = true
		if hit := findGitTrackedUniqueMatch(base, candidate); hit != "" {
			return hit
		}
	}

	segsRaw := strings.Split(strings.ReplaceAll(candidate, `\`, "/"), "/")
	var segs []string
	for _, s := range segsRaw {
		if s == ".." {
			return ""
		}
		if s != "" && s != "." {
			segs = append(segs, s)
		}
	}
	if len(segs) == 0 {
		return ""
	}
	firstSeg := segs[0]
	restRel := ""
	if len(segs) > 1 {
		restRel = filepath.Join(segs[1:]...)
	}
	skipDirs := map[string]bool{
		".git": true, ".hg": true, ".jj": true, ".svn": true,
		"node_modules": true, "__pycache__": true, "target": true,
	}

	visited := 0
	for _, base := range []string{root, wdir, paneCwd} {
		if !envpath.IsDir(base) {
			continue
		}
		rootEnts, err := os.ReadDir(base)
		if err != nil || len(rootEnts) > 128 {
			continue
		}
		var curLevel []string
		for _, re := range rootEnts {
			if re.IsDir() && !skipDirs[strings.ToLower(re.Name())] {
				curLevel = append(curLevel, filepath.Join(base, re.Name()))
			}
		}
		var found []string
		for depth := 1; depth <= 3 && len(curLevel) > 0 && visited < 128 && len(found) <= 1; depth++ {
			var nextLevel []string
			for _, dPath := range curLevel {
				if visited >= 128 || len(found) > 1 {
					break
				}
				visited++
				ents, rerr := os.ReadDir(dPath)
				if rerr != nil {
					continue
				}
				capped := len(ents) > 128
				limit := min(128, len(ents))
				for i := 0; i < limit; i++ {
					ent := ents[i]
					ePath := filepath.Join(dPath, ent.Name())
					if strings.EqualFold(ent.Name(), firstSeg) {
						if restRel == "" {
							if !ent.IsDir() {
								found = append(found, ePath)
							}
						} else if ent.IsDir() {
							cand := filepath.Join(ePath, restRel)
							if envpath.IsFile(cand) {
								found = append(found, cand)
							}
						}
						if len(found) > 1 {
							break
						}
					}
					if !capped && depth < 3 && ent.IsDir() && !skipDirs[strings.ToLower(ent.Name())] {
						nextLevel = append(nextLevel, ePath)
					}
				}
			}
			curLevel = nextLevel
		}
		if len(found) == 1 {
			if abs, aerr := filepath.Abs(found[0]); aerr == nil {
				return abs
			}
			return found[0]
		}
		break
	}
	return ""
}

type paneLinkContext struct {
	osc8Href       string
	unwrappedToken string
}

func findZellijPaneLinkContext(sess, paneID, clickedWord string) paneLinkContext {
	cleanWord := shellutil.CleanLinkToken(clickedWord)
	if cleanWord == "" {
		return paneLinkContext{}
	}
	dumpRaw := zellij.DumpScreen(sess, paneID, 1200*time.Millisecond)
	if dumpRaw == "" {
		return paneLinkContext{}
	}
	noSGR := regexp.MustCompile(`\x1b\[[0-9;:]*[ -/]*[@-~]`).ReplaceAllString(dumpRaw, "")
	matches := osc8Re.FindAllStringSubmatch(noSGR, -1)
	for i := len(matches) - 1; i >= 0; i-- {
		m := matches[i]
		href := strings.TrimSpace(m[1])
		lbl := shellutil.CleanLinkToken(m[2])
		combined := shellutil.CleanLinkToken(m[2] + m[3])
		if combined == cleanWord || lbl == cleanWord ||
			(len(cleanWord) >= 4 && strings.Contains(combined, cleanWord)) {
			return paneLinkContext{osc8Href: href}
		}
	}

	plain := ansi.StripANSI(noSGR)
	rawLines := strings.Split(strings.ReplaceAll(plain, "\r\n", "\n"), "\n")
	for i, line := range rawLines {
		if !strings.Contains(line, cleanWord) {
			continue
		}
		if i > 0 {
			prevTrim := strings.TrimRight(rawLines[i-1], " \t")
			if len(prevTrim) >= 56 && strings.TrimSpace(line) != "" {
				prevFields := strings.Fields(prevTrim)
				headFields := strings.Fields(strings.TrimSpace(line))
				if len(prevFields) > 0 && len(headFields) > 0 {
					cand := shellutil.CleanLinkToken(prevFields[len(prevFields)-1] + headFields[0])
					if len(cand) > len(cleanWord) && strings.Contains(cand, cleanWord) {
						return paneLinkContext{unwrappedToken: cand}
					}
				}
			}
		}
		joined := strings.TrimRight(line, " \t")
		if i+1 < len(rawLines) && (len(joined) >= 56 ||
			strings.HasSuffix(cleanWord, "/") ||
			strings.HasSuffix(cleanWord, `\`) ||
			strings.HasSuffix(cleanWord, "-")) {
			nextTrim := strings.TrimLeft(rawLines[i+1], " \t")
			nextFields := strings.Fields(nextTrim)
			if len(nextFields) > 0 {
				nextHead := shellutil.CleanLinkToken(nextFields[0])
				if nextHead != "" && !httpSchemeRe.MatchString(nextHead) && !fileSchemeRe.MatchString(nextHead) {
					return paneLinkContext{unwrappedToken: shellutil.CleanLinkToken(cleanWord + nextHead)}
				}
			}
		}
	}
	return paneLinkContext{}
}

// JumpMarkdownAnchor jumps Neovim's active Markdown buffer to heading slug.
func JumpMarkdownAnchor(anchorSlug, sessArg string, focusEditor bool) bool {
	slug := strings.TrimPrefix(strings.TrimSpace(anchorSlug), "#")
	if slug == "" {
		return false
	}
	if u, err := url.PathUnescape(slug); err == nil {
		slug = u
	}
	sess := fleet.ResolveTargetSession(sessArg)
	meta := fleet.ReadSessionState(sess)
	pipe := envpath.SessionPipePath(sess)
	if meta != nil && meta.Pipe != "" {
		pipe = meta.Pipe
	}
	if !nvimrpc.IsPipeLive(pipe) {
		return false
	}
	lua := `local slug = ...
local ok_l, links = pcall(require, "solarized.links")
if not ok_l or not links or not links.find_markdown_anchor_line then return 0 end
local lnum = links.find_markdown_anchor_line(0, slug)
if lnum and lnum > 0 then
    vim.schedule(function()
        pcall(vim.cmd, "silent! normal! m'")
        pcall(vim.cmd, string.format("keepjumps call cursor(%d, 1) | normal! ^zz", lnum))
    end)
    return lnum
end
return 0`
	out, st := nvimrpc.CallLua(pipe, lua, []any{slug}, 1500*time.Millisecond)
	if st == nvimrpc.StatusOK && posIntRe.MatchString(strings.TrimSpace(out)) {
		if focusEditor {
			zellij.SelectRolePane(sess, "editor", true)
		}
		return true
	}
	return false
}

func openExternalURL(rawURL string) {
	u := shellutil.SanitizeHTTPURL(rawURL)
	if u == "" {
		return
	}
	if os.Getenv("WS_IDE_DRY_OPEN_URL") == "1" {
		fmt.Println(u)
		return
	}
	fleet.OpenURL(u)
}

func openResolvedTarget(targetPath string, lineNum int, anchorSlug, sess string, meta *fleet.SessionRecord,
	openCd func(string, string) int, openIdle func(string, string, string, int, bool) bool) bool {
	if envpath.IsDir(targetPath) {
		if openCd != nil {
			openCd(targetPath, sess)
		}
		return true
	}
	if !envpath.IsFile(targetPath) {
		return false
	}
	full := targetPath
	if abs, err := filepath.Abs(targetPath); err == nil {
		full = abs
	}
	pipe := envpath.SessionPipePath(sess)
	healDir := filepath.Dir(full)
	syncCwd := false
	if meta != nil {
		if meta.Pipe != "" {
			pipe = meta.Pipe
		}
		if envpath.IsDir(meta.Workdir) {
			healDir = meta.Workdir
			syncCwd = true
		} else if envpath.IsDir(meta.Root) {
			healDir = meta.Root
		}
	}
	batch := nvimrpc.EditorBatch{
		CanRouteRPC: true,
		GlobalLine:  lineNum,
		FileTargets: []nvimrpc.FileTarget{{Path: full, Line: lineNum}},
		BaseCwd:     healDir,
	}
	opened := nvimrpc.SendEditorBatch(pipe, healDir, syncCwd, batch, anchorSlug)
	if opened {
		if os.Getenv("ZELLIJ") != "" || sess != "" {
			zellij.SelectRolePane(sess, "editor", true)
		}
		return true
	}
	if openIdle != nil {
		opened = openIdle(sess, pipe, full, lineNum, true)
		if opened && lineNum <= 0 && anchorSlug != "" {
			JumpMarkdownAnchor(anchorSlug, sess, false)
		}
	}
	return opened
}

// OpenLink routes `ide _internal open-link` calls (4-arg ws-bar or home-settings forms).
func OpenLink(linkArgs []string, openCd func(string, string) int,
	openIdle func(string, string, string, int, bool) bool) int {
	var pos []string
	afterSep := false
	for _, a := range linkArgs {
		if !afterSep && a == "--" {
			afterSep = true
			continue
		}
		pos = append(pos, a)
	}
	if len(pos) == 0 {
		return 0
	}

	hrefArg, wordArg, cwdArg, sessArg, paneArg := "", "", "", "", ""
	if len(pos) >= 4 && paneNumRe.MatchString(pos[3]) &&
		(pos[1] == "" || filepath.IsAbs(pos[1]) || strings.HasPrefix(pos[1], "~")) {
		wordArg, cwdArg, sessArg, paneArg = pos[0], pos[1], pos[2], pos[3]
	} else if len(pos) >= 3 && (pos[0] == "" || httpSchemeRe.MatchString(pos[0]) ||
		fileSchemeRe.MatchString(pos[0]) || strings.HasPrefix(pos[0], "#")) &&
		(pos[2] == "" || filepath.IsAbs(pos[2]) || strings.HasPrefix(pos[2], "~") || envpath.IsDir(pos[2])) {
		hrefArg, wordArg, cwdArg = pos[0], pos[1], pos[2]
		if len(pos) >= 4 {
			sessArg = pos[3]
		}
		if len(pos) >= 5 {
			paneArg = pos[4]
		}
	} else {
		wordArg = pos[0]
		if len(pos) >= 2 {
			cwdArg = pos[1]
		}
		if len(pos) >= 3 {
			sessArg = pos[2]
		}
		if len(pos) >= 4 {
			paneArg = pos[3]
		}
	}

	sess := fleet.ResolveTargetSession(sessArg)
	meta := fleet.ReadSessionState(sess)
	effCwd := envpath.SafeGetwd()
	if cwdArg != "" && envpath.IsDir(cwdArg) {
		effCwd = envpath.ExpandUser(cwdArg)
	} else if meta != nil && envpath.IsDir(meta.Workdir) {
		effCwd = meta.Workdir
	} else if meta != nil && envpath.IsDir(meta.Root) {
		effCwd = meta.Root
	}

	rawWord := strings.TrimSpace(wordArg)
	labelTarget := ""
	labelLine := 0
	if m := mdLinkRe.FindStringSubmatch(rawWord); m != nil {
		lblSpec := SplitLinkTarget(shellutil.CleanLinkToken(m[1]), effCwd)
		labelTarget = lblSpec.Path
		labelLine = lblSpec.Line
		rawWord = shellutil.CleanLinkToken(m[2])
	} else if m := toolCallRe.FindStringSubmatch(rawWord); m != nil {
		inner := strings.TrimSuffix(m[1], ")")
		rawWord = shellutil.CleanLinkToken(inner)
	} else {
		rawWord = shellutil.CleanLinkToken(rawWord)
	}

	primary := rawWord
	if strings.TrimSpace(hrefArg) != "" {
		primary = shellutil.CleanLinkToken(hrefArg)
	}
	if primary == "" {
		return 0
	}

	// 1. Pure #anchor jump in active Markdown buffer.
	if strings.HasPrefix(primary, "#") {
		JumpMarkdownAnchor(primary, sess, true)
		return 0
	}

	// 2. Custom links.ps1 rewrite.
	if !fileSchemeRe.MatchString(primary) {
		if rewritten := hooks.ResolveLink(primary, effCwd); rewritten != "" {
			if fileSchemeRe.MatchString(rewritten) {
				primary = rewritten
			} else if httpSchemeRe.MatchString(rewritten) {
				openExternalURL(rewritten)
				return 0
			}
		}
	}

	// 3. Direct web URL.
	if httpSchemeRe.MatchString(primary) {
		if paneArg != "" {
			if ctx := findZellijPaneLinkContext(sess, paneArg, primary); httpSchemeRe.MatchString(ctx.unwrappedToken) {
				primary = ctx.unwrappedToken
			}
		}
		openExternalURL(primary)
		return 0
	}

	// 4. Local or workspace file/dir target.
	spec := SplitLinkTarget(primary, effCwd)
	lineToUse := spec.Line
	if lineToUse <= 0 && labelLine > 0 &&
		(labelTarget == "" || strings.EqualFold(filepath.Base(spec.Path), filepath.Base(labelTarget))) {
		lineToUse = labelLine
	}

	var cachedCtx *paneLinkContext
	if paneArg != "" && hrefArg == "" && lineToUse <= 0 && spec.Anchor == "" &&
		!strings.ContainsAny(spec.Path, `\/`) {
		c := findZellijPaneLinkContext(sess, paneArg, primary)
		cachedCtx = &c
		if c.osc8Href != "" {
			if httpSchemeRe.MatchString(c.osc8Href) {
				openExternalURL(c.osc8Href)
				return 0
			}
			oscSpec := SplitLinkTarget(c.osc8Href, effCwd)
			oscLine := oscSpec.Line
			if oscLine <= 0 {
				oscLine = lineToUse
			}
			if oscFile := FindWorkspaceLinkFile(oscSpec.Path, effCwd, meta); oscFile != "" {
				if openResolvedTarget(oscFile, oscLine, oscSpec.Anchor, sess, meta, openCd, openIdle) {
					return 0
				}
			}
		}
	}

	if resolved := FindWorkspaceLinkFile(spec.Path, effCwd, meta); resolved != "" {
		if openResolvedTarget(resolved, lineToUse, spec.Anchor, sess, meta, openCd, openIdle) {
			return 0
		}
	}

	// 5. OSC 8 / soft-wrapped path recovery from clicked Zellij pane.
	if paneArg != "" || os.Getenv("ZELLIJ") != "" {
		var ctx paneLinkContext
		if cachedCtx != nil {
			ctx = *cachedCtx
		} else {
			ctx = findZellijPaneLinkContext(sess, paneArg, primary)
		}
		if ctx.osc8Href != "" {
			if httpSchemeRe.MatchString(ctx.osc8Href) {
				openExternalURL(ctx.osc8Href)
				return 0
			}
			oscSpec := SplitLinkTarget(ctx.osc8Href, effCwd)
			oscLine := oscSpec.Line
			if oscLine <= 0 {
				oscLine = lineToUse
			}
			if oscFile := FindWorkspaceLinkFile(oscSpec.Path, effCwd, meta); oscFile != "" {
				if openResolvedTarget(oscFile, oscLine, oscSpec.Anchor, sess, meta, openCd, openIdle) {
					return 0
				}
			}
		}
		if ctx.unwrappedToken != "" && ctx.unwrappedToken != primary {
			if httpSchemeRe.MatchString(ctx.unwrappedToken) {
				openExternalURL(ctx.unwrappedToken)
				return 0
			}
			wrapSpec := SplitLinkTarget(ctx.unwrappedToken, effCwd)
			if wrapFile := FindWorkspaceLinkFile(wrapSpec.Path, effCwd, meta); wrapFile != "" {
				if openResolvedTarget(wrapFile, wrapSpec.Line, wrapSpec.Anchor, sess, meta, openCd, openIdle) {
					return 0
				}
			}
		}
	}

	// 6. Fallback to Markdown bracket label.
	if labelTarget != "" && labelTarget != spec.Path {
		if lblResolved := FindWorkspaceLinkFile(labelTarget, effCwd, meta); lblResolved != "" {
			openResolvedTarget(lblResolved, labelLine, "", sess, meta, openCd, openIdle)
		}
	}
	return 0
}
