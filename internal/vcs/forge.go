package vcs

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/shellutil"
)

// BuildForgePRURL constructs a pull or merge request URL across GitHub, GitLab,
// Bitbucket Cloud, Bitbucket Server/Data Center, and Gitea/Forgejo/Codeberg.
func BuildForgePRURL(rawURL, prNum, forgeHint string) string {
	if rawURL == "" || !isPositiveDigits(prNum) {
		return ""
	}
	scheme := "https"
	rest := strings.TrimSpace(rawURL)
	hasScheme := false
	isHTTP := false

	switch {
	case strings.HasPrefix(rest, "http://"):
		scheme = "http"
		rest = rest[len("http://"):]
		hasScheme = true
		isHTTP = true
	case strings.HasPrefix(rest, "https://"):
		scheme = "https"
		rest = rest[len("https://"):]
		hasScheme = true
		isHTTP = true
	case strings.HasPrefix(rest, "ssh://"), strings.HasPrefix(rest, "git://"), strings.HasPrefix(rest, "git+ssh://"):
		if idx := strings.Index(rest, "://"); idx >= 0 {
			rest = rest[idx+3:]
		}
		hasScheme = true
	}

	var host, repoPath string
	switch {
	case hasScheme:
		idx := strings.IndexByte(rest, '/')
		if idx < 0 {
			return ""
		}
		host, repoPath = rest[:idx], rest[idx+1:]
		if at := strings.LastIndexByte(host, '@'); at >= 0 {
			host = host[at+1:]
		}
		if !isHTTP && strings.Contains(host, ":") && !strings.HasSuffix(host, "]") {
			if col := strings.LastIndexByte(host, ':'); col >= 0 {
				host = host[:col]
			}
		}
	case strings.Contains(rest, ":") &&
		(!strings.Contains(rest, "/") || !strings.Contains(rest[:strings.IndexByte(rest, ':')], "/")):
		idx := strings.IndexByte(rest, ':')
		host, repoPath = rest[:idx], rest[idx+1:]
		if at := strings.LastIndexByte(host, '@'); at >= 0 {
			host = host[at+1:]
		}
	case strings.Contains(rest, "/"):
		idx := strings.IndexByte(rest, '/')
		host, repoPath = rest[:idx], rest[idx+1:]
		if at := strings.LastIndexByte(host, '@'); at >= 0 {
			host = host[at+1:]
		}
	default:
		return ""
	}

	repoPath = strings.Trim(repoPath, "/")
	if strings.HasSuffix(repoPath, ".git") {
		repoPath = strings.TrimRight(repoPath[:len(repoPath)-4], "/")
	}
	if host == "" || repoPath == "" {
		return ""
	}

	hostL := strings.ToLower(host)
	forge := strings.ToLower(strings.TrimSpace(forgeHint))
	if forge == "" {
		switch {
		case strings.Contains(hostL, "github"):
			forge = "github"
		case strings.Contains(hostL, "gitlab"):
			forge = "gitlab"
		case hostL == "bitbucket.org":
			forge = "bitbucket-cloud"
		case strings.Contains(hostL, "bitbucket") || strings.Contains(hostL, "stash"):
			forge = "bitbucket-server"
		case strings.Contains(hostL, "codeberg") ||
			strings.Contains(hostL, "gitea") || strings.Contains(hostL, "forgejo"):
			forge = "gitea"
		default:
			forge = "github"
		}
	}

	switch forge {
	case "gitlab":
		return fmt.Sprintf("%s://%s/%s/-/merge_requests/%s", scheme, host, repoPath, prNum)
	case "bitbucket-cloud", "bitbucket_cloud":
		return fmt.Sprintf("https://bitbucket.org/%s/pull-requests/%s", repoPath, prNum)
	case "bitbucket-server", "bitbucket_server", "bitbucket-dc", "stash":
		bbPath := strings.TrimPrefix(repoPath, "scm/")
		if idx := strings.Index(bbPath, "/scm/"); idx >= 0 {
			bbPath = bbPath[idx+5:]
		}
		var proj, repo string
		if slash := strings.LastIndexByte(bbPath, '/'); slash >= 0 {
			rem := bbPath[:slash]
			repo = bbPath[slash+1:]
			if pSlash := strings.LastIndexByte(rem, '/'); pSlash >= 0 {
				proj = rem[pSlash+1:]
			} else {
				proj = rem
			}
		} else {
			proj, repo = bbPath, bbPath
		}
		if strings.HasPrefix(proj, "~") {
			return fmt.Sprintf("%s://%s/users/%s/repos/%s/pull-requests/%s", scheme, host, proj[1:], repo, prNum)
		}
		return fmt.Sprintf(
			"%s://%s/projects/%s/repos/%s/pull-requests/%s",
			scheme, host, strings.ToUpper(proj), repo, prNum,
		)
	case "gitea", "forgejo", "codeberg":
		return fmt.Sprintf("%s://%s/%s/pulls/%s", scheme, host, repoPath, prNum)
	default:
		return fmt.Sprintf("%s://%s/%s/pull/%s", scheme, host, repoPath, prNum)
	}
}

func isPositiveDigits(s string) bool {
	if s == "" {
		return false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func unescapeGitCfgStr(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			i++
			switch raw[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'b':
				b.WriteByte('\b')
			default:
				b.WriteByte(raw[i])
			}
			continue
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

func parseGitSectionHeader(s string) (string, string, bool) {
	if !strings.HasPrefix(s, "[") {
		return "", "", false
	}
	inQuote := false
	closeIdx := -1
	for i := 1; i < len(s); i++ {
		ch := s[i]
		if inQuote {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == '"' {
				inQuote = false
			}
		} else {
			if ch == '"' {
				inQuote = true
			} else if ch == ']' {
				closeIdx = i
				break
			}
		}
	}
	if closeIdx < 0 {
		return "", "", false
	}
	hdr := strings.TrimSpace(s[1:closeIdx])
	if qStart := strings.IndexByte(hdr, '"'); qStart >= 0 {
		qEnd := strings.LastIndexByte(hdr, '"')
		if qEnd <= qStart {
			return "", "", false
		}
		return strings.ToLower(strings.TrimSpace(hdr[:qStart])), unescapeGitCfgStr(hdr[qStart+1 : qEnd]), true
	}
	if dot := strings.IndexByte(hdr, '.'); dot >= 0 {
		return strings.ToLower(strings.TrimSpace(hdr[:dot])), strings.TrimSpace(hdr[dot+1:]), true
	}
	return strings.ToLower(hdr), "", true
}

func parseGitCfgValue(vRaw string) string {
	s := strings.TrimLeft(vRaw, " \t")
	inQuote := false
	var out []byte
	lastKeep := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inQuote {
			if ch == '\\' && i+1 < len(s) {
				i++
				out = append(out, s[i])
				lastKeep = len(out)
				continue
			}
			if ch == '"' {
				inQuote = false
				lastKeep = len(out)
				continue
			}
			out = append(out, ch)
			lastKeep = len(out)
			continue
		}
		if ch == '#' || ch == ';' {
			break
		}
		if ch == '"' {
			inQuote = true
			continue
		}
		out = append(out, ch)
		if ch != ' ' && ch != '\t' && ch != '\r' && ch != '\n' {
			lastKeep = len(out)
		}
	}
	return string(out[:lastKeep])
}

func gitGlobMatch(pat, text string, icase bool) bool {
	var b strings.Builder
	if icase {
		b.WriteString("(?i)")
	}
	b.WriteByte('^')
	for i := 0; i < len(pat); {
		switch {
		case i == 0 && strings.HasPrefix(pat, "**/"):
			b.WriteString("(?:.*/)?")
			i += 3
		case strings.HasPrefix(pat[i:], "/**/"):
			b.WriteString("(?:/|/.+/)")
			i += 4
		case strings.HasPrefix(pat[i:], "**"):
			b.WriteString(".*")
			i += 2
		case pat[i] == '*':
			b.WriteString("[^/]*")
			i++
		case pat[i] == '?':
			b.WriteString("[^/]")
			i++
		default:
			b.WriteString(regexp.QuoteMeta(pat[i : i+1]))
			i++
		}
	}
	b.WriteByte('$')
	rx, err := regexp.Compile(b.String())
	return err == nil && rx.MatchString(text)
}

type cfgAccumulator struct {
	branch          string
	gitDirCands     []string
	remoteURLs      map[string]string
	remoteForges    map[string]string
	insteadOf       map[string]string
	seenCfgs        map[string]bool
	firstRemoteName string
	branchRemote    string
	branchPR        string
	branchPRURL     string
	mergeForgeHint  string
}

func (a *cfgAccumulator) evalIncludeIf(cond, cfgDir string) bool {
	if strings.HasPrefix(cond, "onbranch:") {
		bPat := cond[len("onbranch:"):]
		if strings.HasSuffix(bPat, "/") {
			bPat += "**"
		}
		return bPat != "" && gitGlobMatch(bPat, a.branch, false)
	}
	icase := false
	gPat := ""
	switch {
	case strings.HasPrefix(cond, "gitdir/i:"):
		gPat = cond[len("gitdir/i:"):]
		icase = true
	case strings.HasPrefix(cond, "gitdir:"):
		gPat = cond[len("gitdir:"):]
	default:
		return false
	}
	gPat = strings.ReplaceAll(gPat, `\`, "/")
	if strings.HasPrefix(gPat, "~/") {
		gPat = strings.TrimRight(strings.ReplaceAll(envpath.UserHomeDir(), `\`, "/"), "/") + "/" + gPat[2:]
	} else if strings.HasPrefix(gPat, "./") {
		gPat = strings.TrimRight(strings.ReplaceAll(cfgDir, `\`, "/"), "/") + "/" + gPat[2:]
	} else if !strings.HasPrefix(gPat, "/") && !strings.Contains(gPat, ":/") {
		gPat = "**/" + gPat
	}
	if strings.HasSuffix(gPat, "/") {
		gPat += "**"
	}
	for _, cand := range a.gitDirCands {
		if gitGlobMatch(gPat, cand, icase) {
			return true
		}
	}
	return false
}

func (a *cfgAccumulator) parseFile(cfgPath string, isRepoCfg bool, depth int) {
	if depth > 4 || cfgPath == "" || a.seenCfgs[strings.ToLower(cfgPath)] {
		return
	}
	st, err := os.Stat(cfgPath)
	if err != nil || !st.Mode().IsRegular() {
		return
	}
	a.seenCfgs[strings.ToLower(cfgPath)] = true
	f, err := os.Open(cfgPath)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	rawBytes, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return
	}
	absCfg, _ := filepath.Abs(cfgPath)
	cfgDir := filepath.Dir(absCfg)
	secType, secName := "", ""
	seenURLInSec := false

	for _, rawLine := range strings.Split(string(rawBytes), "\n") {
		s := strings.TrimLeft(strings.TrimRight(rawLine, "\r"), " \t")
		if s == "" || s[0] == '#' || s[0] == ';' {
			continue
		}
		if strings.HasPrefix(s, "[") {
			seenURLInSec = false
			stType, stName, ok := parseGitSectionHeader(s)
			if !ok {
				secType, secName = "", ""
				continue
			}
			secType, secName = stType, stName
			if secType == "includeif" {
				if a.evalIncludeIf(secName, cfgDir) {
					secType = "include"
				} else {
					secType = ""
				}
				secName = ""
			} else if secType != "remote" && secType != "branch" && secType != "url" && secType != "include" {
				secType, secName = "", ""
			}
			continue
		}
		eq := strings.IndexByte(s, '=')
		if secType == "" || eq < 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(s[:eq]))
		val := parseGitCfgValue(s[eq+1:])
		if val == "" {
			continue
		}
		switch secType {
		case "remote":
			if key == "url" && !seenURLInSec {
				a.remoteURLs[secName] = val
				seenURLInSec = true
				if isRepoCfg && a.firstRemoteName == "" {
					a.firstRemoteName = secName
				}
			} else if key == "forge" {
				a.remoteForges[secName] = strings.ToLower(val)
			}
		case "branch":
			if secName != a.branch {
				continue
			}
			switch key {
			case "remote":
				a.branchRemote = val
			case "pr":
				if isPositiveDigits(strings.TrimLeft(val, "#@!")) {
					a.branchPR = strings.TrimLeft(val, "#@!")
				}
			case "prurl":
				if safe := shellutil.SanitizeHTTPURL(val); safe != "" {
					a.branchPRURL = safe
				}
			case "merge":
				if m := pullMergeRefRe.FindStringSubmatch(val); m != nil {
					switch {
					case m[1] != "":
						if a.branchPR == "" {
							a.branchPR = m[2]
						}
						a.mergeForgeHint = "github"
					case m[3] != "":
						if a.branchPR == "" {
							a.branchPR = m[4]
						}
						a.mergeForgeHint = "gitlab"
					case m[5] != "":
						if a.branchPR == "" {
							a.branchPR = m[6]
						}
						a.mergeForgeHint = "bitbucket-server"
					}
				}
			}
		case "url":
			if key == "insteadof" {
				a.insteadOf[val] = secName
			}
		case "include":
			if key == "path" {
				inc := envpath.ExpandUser(val)
				if !filepath.IsAbs(val) && !strings.HasPrefix(val, "~") {
					inc = filepath.Join(cfgDir, val)
				}
				a.parseFile(inc, isRepoCfg, depth+1)
			}
		}
	}
}

// ResolveGitPRBadge resolves (prNumber, prURL) from .git/config or Tier 0.5 PR caches.
func ResolveGitPRBadge(branch, upstream, gitDir, commonDir, worktreeRoot string) (string, string) {
	if branch == "" || branch == "-" || branch == "HEAD" || branch == "(detached)" || gitDir == "" {
		return "", ""
	}
	acc := &cfgAccumulator{
		branch:       branch,
		remoteURLs:   map[string]string{},
		remoteForges: map[string]string{},
		insteadOf:    map[string]string{},
		seenCfgs:     map[string]bool{},
	}
	addCand := func(p string) {
		if p == "" {
			return
		}
		norm := strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/") + "/"
		acc.gitDirCands = append(acc.gitDirCands, norm)
	}
	addCand(gitDir)
	if worktreeRoot != "" {
		addCand(filepath.Join(worktreeRoot, ".git"))
	}
	if globalCfg := strings.TrimSpace(os.Getenv("GIT_CONFIG_GLOBAL")); globalCfg != "" {
		acc.parseFile(globalCfg, false, 0)
	} else {
		acc.parseFile(filepath.Join(envpath.XDGConfigHome(), "git", "config"), false, 0)
		acc.parseFile(filepath.Join(envpath.UserHomeDir(), ".gitconfig"), false, 0)
	}
	effCommon := commonDir
	if effCommon == "" {
		effCommon = gitDir
	}
	if !strings.EqualFold(effCommon, gitDir) {
		acc.parseFile(filepath.Join(effCommon, "config"), true, 0)
	}
	acc.parseFile(filepath.Join(gitDir, "config"), true, 0)
	acc.parseFile(filepath.Join(gitDir, "config.worktree"), true, 0)

	remoteName := "origin"
	upRemote := ""
	if idx := strings.IndexByte(upstream, '/'); idx >= 0 {
		upRemote = upstream[:idx]
	}
	if acc.branchRemote != "" && acc.branchRemote != "." {
		remoteName = acc.branchRemote
	} else if upRemote != "" {
		remoteName = upRemote
	}
	firstURL := ""
	if acc.firstRemoteName != "" {
		firstURL = acc.remoteURLs[acc.firstRemoteName]
	}
	remoteURL := shellutil.FirstNonEmpty(acc.remoteURLs[remoteName], acc.remoteURLs["origin"], firstURL)
	if remoteURL != "" && len(acc.insteadOf) > 0 {
		bestPfx := ""
		for pfx := range acc.insteadOf {
			if strings.HasPrefix(remoteURL, pfx) && len(pfx) > len(bestPfx) {
				bestPfx = pfx
			}
		}
		if bestPfx != "" {
			remoteURL = acc.insteadOf[bestPfx] + remoteURL[len(bestPfx):]
		}
	}
	forgeHint := shellutil.FirstNonEmpty(
		acc.remoteForges[remoteName],
		acc.remoteForges["origin"],
		acc.mergeForgeHint,
	)

	if isPositiveDigits(acc.branchPR) {
		rawURL := acc.branchPRURL
		if rawURL == "" && remoteURL != "" {
			rawURL = BuildForgePRURL(remoteURL, acc.branchPR, forgeHint)
		}
		return acc.branchPR, shellutil.SanitizeHTTPURL(rawURL)
	}

	switch branch {
	case "main", "master", "trunk", "develop":
		return "", ""
	}

	// Check Windows SHA-256 PR cache format first.
	if worktreeRoot != "" {
		for _, root := range uniquePaths(worktreeRoot) {
			sf := SHA256PRCachePath(root, branch)
			raw, err := os.ReadFile(sf)
			if err != nil {
				continue
			}
			var lines []string
			for _, ln := range strings.Split(string(raw), "\n") {
				if t := strings.TrimSpace(ln); t != "" {
					lines = append(lines, t)
				}
			}
			if len(lines) == 1 && strings.Contains(lines[0], "|") {
				cols := strings.Split(lines[0], "|")
				if len(cols) >= 3 && cols[0] == branch {
					num := strings.TrimLeft(strings.TrimSpace(cols[1]), "#@!")
					if isPositiveDigits(num) {
						return num, shellutil.SanitizeHTTPURL(cols[2])
					}
				}
			} else if len(lines) >= 2 {
				num := strings.TrimLeft(lines[0], "#@!")
				if isPositiveDigits(num) {
					return num, shellutil.SanitizeHTTPURL(lines[1])
				}
			}
		}
	}

	// Check commonDir sanitized-key cache format.
	cacheDir := gitPRCacheDir()
	for _, cp := range uniquePaths(effCommon) {
		repoKey := repoKeySafeRe.ReplaceAllString(cp, "_")
		raw, err := os.ReadFile(filepath.Join(cacheDir, repoKey+".state"))
		if err != nil {
			continue
		}
		for _, ln := range strings.Split(string(raw), "\n") {
			parts := strings.Split(strings.TrimRight(ln, "\r"), "|")
			if len(parts) < 2 || parts[0] != branch {
				continue
			}
			cNum := strings.TrimLeft(strings.TrimSpace(parts[1]), "#@!")
			cURL := ""
			if len(parts) > 2 {
				cURL = shellutil.SanitizeHTTPURL(parts[2])
			}
			if cNum != "NONE" && isPositiveDigits(cNum) {
				if cURL == "" && remoteURL != "" {
					cURL = BuildForgePRURL(remoteURL, cNum, forgeHint)
				}
				return cNum, shellutil.SanitizeHTTPURL(cURL)
			}
		}
	}
	return "", ""
}
