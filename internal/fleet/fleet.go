//go:build windows

package fleet

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/lock14/windows-settings/internal/ansi"
	"github.com/lock14/windows-settings/internal/constants"
	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/nvimrpc"
	"github.com/lock14/windows-settings/internal/shellutil"
	"github.com/lock14/windows-settings/internal/theme"
	"github.com/lock14/windows-settings/internal/tty"
	"github.com/lock14/windows-settings/internal/vcs"
	"github.com/lock14/windows-settings/internal/zellij"
)

// Entry represents a classified IDE fleet session record.
type Entry struct {
	Session       string
	Status        string
	Layout        string
	AICLI         string
	State         string
	StateLabel    string
	StateTS       int64
	NeedsAttn     bool
	AttnTS        int64
	Tier          int
	SubTier       int
	CurSort       int
	SortTS        int64
	BranchLabel   string
	GitBranch     string
	GitDirty      bool
	GitDetail     string
	GitPRURL      string
	WorktreeRoot  string
	WorktreePeers []string
	HasPeerWarn   bool
	RawWorkdir    string
	ShortPath     string
	ActiveRole    string
	Attached      bool
	IsCurrent     bool
	Message       string
	QuitError     string
}

// ListJSONItem enforces the exact 19-key `ide list --json` contract.
type ListJSONItem struct {
	Session        string   `json:"session"`
	Agent          string   `json:"agent"`
	State          string   `json:"state"`
	StateLabel     string   `json:"state_label"`
	StateTS        int64    `json:"state_ts"`
	NeedsAttention bool     `json:"needs_attention"`
	AttentionTS    int64    `json:"attention_ts"`
	Message        string   `json:"message"`
	Workdir        string   `json:"workdir"`
	GitBranch      string   `json:"git_branch"`
	GitDirty       bool     `json:"git_dirty"`
	GitDetail      string   `json:"git_detail"`
	GitPRURL       string   `json:"git_pr_url"`
	WorktreeRoot   string   `json:"worktree_root"`
	WorktreePeers  []string `json:"worktree_peers"`
	ActiveRole     string   `json:"active_role"`
	Attached       bool     `json:"attached"`
	IsCurrent      bool     `json:"is_current"`
	QuitError      string   `json:"quit_error"`
}

// ColWidths stores calculated column widths for fleet tables.
type ColWidths struct {
	SessW   int
	CliW    int
	StateW  int
	GitW    int
	PathMax int
}

var prBadgeRe = regexp.MustCompile(`[@!][0-9]+`)

func formatElapsedAge(epochSec int64) string {
	if epochSec <= 0 {
		return ""
	}
	delta := time.Now().UTC().Unix() - epochSec
	if delta < 60 {
		return ""
	}
	if delta < 3600 {
		return fmt.Sprintf("%dm", delta/60)
	}
	if delta < 86400 {
		return fmt.Sprintf("%dh", delta/3600)
	}
	return fmt.Sprintf("%dd", delta/86400)
}

// ClassifyFleet gathers, enriches, classifies, and urgency-sorts all known IDE sessions.
func ClassifyFleet(includeGit bool) []Entry {
	stateDir := envpath.StateDir()
	livePipes := nvimrpc.ListLiveIdePipes()
	liveZellij := zellij.LiveSessionMap()
	sessions := map[string]*SessionRecord{}

	if entries, err := os.ReadDir(stateDir); err == nil {
		for _, de := range entries {
			if de.IsDir() || !strings.HasSuffix(strings.ToLower(de.Name()), ".json") {
				continue
			}
			if strings.HasPrefix(strings.ToLower(de.Name()), "modal-") {
				continue
			}
			sName := strings.TrimSuffix(de.Name(), filepath.Ext(de.Name()))
			if rec := ReadSessionState(sName); rec != nil {
				sessions[sName] = rec
			}
		}
	}
	for zName := range liveZellij {
		if _, ok := sessions[zName]; !ok {
			sessions[zName] = NewSessionRecord(zName)
		}
	}
	for pName, pipePath := range livePipes {
		if _, ok := sessions[pName]; !ok {
			rec := NewSessionRecord(pName)
			rec.Pipe = pipePath
			rec.Backend = "wt"
			sessions[pName] = rec
		}
	}
	if len(sessions) == 0 {
		return nil
	}

	curSess := ""
	if orig := strings.TrimSpace(os.Getenv("IDE_ORIGIN_SESSION")); orig != "" {
		curSess = shellutil.SanitizeNameToken(orig)
	} else if z := zellij.CurrentSessionToken(); z != "" {
		curSess = z
	} else if s := strings.TrimSpace(os.Getenv("IDE_SESSION")); s != "" {
		curSess = shellutil.SanitizeNameToken(s)
	}

	gitCache := map[string]vcs.SummaryResult{}
	if includeGit {
		for _, rec := range sessions {
			wd := rec.Workdir
			if wd == "" {
				wd = rec.Root
			}
			if wd == "" {
				continue
			}
			key := strings.ToLower(strings.TrimRight(wd, `\/`))
			if _, ok := gitCache[key]; !ok {
				gitCache[key] = vcs.Summary(wd)
			}
		}
	}

	out := make([]Entry, 0, len(sessions))
	for k, m := range sessions {
		zStatus := liveZellij[k]
		_, pipeInMap := livePipes[k]
		pipeUp := pipeInMap || nvimrpc.IsPipeLive(m.Pipe)
		status := "saved"
		if zStatus == "live" || pipeUp {
			status = "live"
		} else if zStatus == "exited" {
			status = "exited"
		}

		rawState := strings.ToLower(m.AgentState)
		aiCLI := m.AICLI
		if aiCLI == "" {
			aiCLI = "agy"
		}
		atAIShell := status == "live" && envpath.IsFile(filepath.Join(stateDir, k+".ai-shell"))

		tier, subTier, dispState, needsAttn := 4, 0, "IDLE", false
		switch {
		case status != "live":
			tier, subTier, dispState = 4, 2, strings.ToUpper(status)
		case aiCLI == "shell" || atAIShell:
			tier, subTier, dispState = 4, 0, "SHELL"
		default:
			switch rawState {
			case "approval", "blocked", "question", "error", "failed":
				tier = 0
				needsAttn = true
				if rawState == "error" || rawState == "failed" {
					dispState = "ERROR"
				} else {
					dispState = "ATTN"
				}
			case "done":
				tier, dispState, needsAttn = 1, "DONE", true
			case "running", "working":
				tier, subTier, dispState = 2, 0, "WORKING"
			case "quota":
				tier, subTier, dispState = 2, 1, "QUOTA"
			default:
				tier, dispState = 3, "IDLE"
			}
		}

		age := ""
		if status == "live" && (dispState == "ATTN" || dispState == "ERROR" ||
			dispState == "DONE" || dispState == "QUOTA" || dispState == "WORKING") {
			age = formatElapsedAge(m.StateTS)
		}
		stateLabel := dispState
		if age != "" {
			stateLabel = dispState + " " + age
		}

		wdir := m.Workdir
		if wdir == "" {
			wdir = m.Root
		}
		shortPath := "-"
		if wdir != "" {
			shortPath = envpath.ShortenHome(wdir)
		}
		isCur := curSess != "" && strings.EqualFold(k, curSess)

		branchLabel := "-"
		var git vcs.SummaryResult
		if includeGit && wdir != "" {
			git = gitCache[strings.ToLower(strings.TrimRight(wdir, `\/`))]
			if git.Branch != "" {
				dirtyMark := ""
				if git.Dirty {
					dirtyMark = "*"
				}
				branchLabel = git.Branch + git.PRBadge + dirtyMark
			}
		}

		activeRole := ""
		if status == "live" {
			if isCur && os.Getenv("IDE_ROLE") != "" {
				activeRole = constants.CanonicalRole(os.Getenv("IDE_ROLE")).Pipe
			} else {
				activeRole = "ai"
			}
		}
		isAttached := status == "live" && (isCur || (m.Backend == "wt" && pipeUp))
		curSort := 1
		if isCur {
			curSort = 0
		}
		sortTS := -m.StateTS
		if tier == 0 || tier == 1 {
			if m.AttnTS > 0 {
				sortTS = m.AttnTS
			} else {
				sortTS = m.StateTS
			}
		}

		out = append(out, Entry{
			Session:      k,
			Status:       status,
			Layout:       m.Layout,
			AICLI:        aiCLI,
			State:        dispState,
			StateLabel:   stateLabel,
			StateTS:      m.StateTS,
			NeedsAttn:    needsAttn,
			AttnTS:       m.AttnTS,
			Tier:         tier,
			SubTier:      subTier,
			CurSort:      curSort,
			SortTS:       sortTS,
			BranchLabel:  branchLabel,
			GitBranch:    git.Branch,
			GitDirty:     git.Dirty,
			GitDetail:    git.Detail,
			GitPRURL:     git.PRURL,
			WorktreeRoot: git.WorktreeRoot,
			RawWorkdir:   wdir,
			ShortPath:    shortPath,
			ActiveRole:   activeRole,
			Attached:     isAttached,
			IsCurrent:    isCur,
			Message:      m.AgentMessage,
			QuitError:    m.QuitError,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Tier != b.Tier {
			return a.Tier < b.Tier
		}
		if a.SubTier != b.SubTier {
			return a.SubTier < b.SubTier
		}
		if a.CurSort != b.CurSort {
			return a.CurSort < b.CurSort
		}
		if a.SortTS != b.SortTS {
			return a.SortTS < b.SortTS
		}
		return a.Session < b.Session
	})

	if includeGit {
		groups := map[string][]int{}
		for i := range out {
			if out[i].Status != "live" {
				continue
			}
			key := out[i].WorktreeRoot
			if key == "" {
				key = out[i].RawWorkdir
			}
			key = strings.ToLower(strings.TrimRight(key, `\/`))
			if key != "" {
				groups[key] = append(groups[key], i)
			}
		}
		for _, idxs := range groups {
			if len(idxs) < 2 {
				continue
			}
			anyWorking := false
			for _, idx := range idxs {
				if out[idx].State == "WORKING" {
					anyWorking = true
					break
				}
			}
			if !anyWorking {
				continue
			}
			for _, idx := range idxs {
				var peers []string
				for _, other := range idxs {
					if other != idx {
						peers = append(peers, out[other].Session)
					}
				}
				out[idx].WorktreePeers = peers
				out[idx].HasPeerWarn = true
			}
		}
	}
	return out
}

// MeasureColumnWidths computes responsive column widths for fleet table rendering.
func MeasureColumnWidths(entries []Entry, maxCols int) ColWidths {
	w := ColWidths{SessW: 7, CliW: 5, StateW: 5, GitW: 6}
	for _, e := range entries {
		if sw := ansi.VisibleWidth(e.Session); sw > w.SessW {
			w.SessW = min(28, sw)
		}
		if cw := ansi.VisibleWidth(e.AICLI); cw > w.CliW {
			w.CliW = min(12, cw)
		}
		if stw := ansi.VisibleWidth(e.StateLabel); stw > w.StateW {
			w.StateW = min(16, stw)
		}
		if gw := ansi.VisibleWidth(e.BranchLabel); gw > w.GitW {
			w.GitW = min(28, gw)
		}
	}
	if maxCols > 0 {
		fixed := 2 + w.SessW + 2 + w.CliW + 2 + w.StateW + 2 + w.GitW + 2
		if fixed+16 > maxCols {
			overflow := (fixed + 16) - maxCols
			shrinkGit := min(overflow, max(0, w.GitW-8))
			w.GitW -= shrinkGit
			overflow -= shrinkGit
			if overflow > 0 {
				w.SessW = max(8, w.SessW-overflow)
			}
			fixed = 2 + w.SessW + 2 + w.CliW + 2 + w.StateW + 2 + w.GitW + 2
		}
		w.PathMax = max(12, maxCols-fixed)
	}
	return w
}

// FormatTableHeader returns the aligned fleet table header line.
func FormatTableHeader(w ColWidths) string {
	return fmt.Sprintf("  %s  %s  %s  %s  WORKSPACE",
		ansi.PadVisible("SESSION", w.SessW),
		ansi.PadVisible("AGENT", w.CliW),
		ansi.PadVisible("STATE", w.StateW),
		ansi.PadVisible("BRANCH", w.GitW),
	)
}

// FormatTableLine renders a single fleet table row with optional theme coloring.
func FormatTableLine(e Entry, esc map[string]string, w ColWidths, useColor bool) string {
	sPad := ansi.PadVisible(ansi.TruncVisible(e.Session, w.SessW, "…"), w.SessW)
	cPad := ansi.PadVisible(ansi.TruncVisible(e.AICLI, w.CliW, "…"), w.CliW)
	stPad := ansi.PadVisible(ansi.TruncVisible(e.StateLabel, w.StateW, "…"), w.StateW)
	gPad := ansi.PadVisible(ansi.TruncVisible(e.BranchLabel, w.GitW, "…"), w.GitW)

	pathDisp := e.ShortPath
	if w.PathMax > 0 {
		budget := w.PathMax
		if e.HasPeerWarn {
			budget -= 2
		}
		pathDisp = ansi.TruncVisible(pathDisp, max(6, budget), "…")
	}

	if !useColor {
		marker := " "
		if e.IsCurrent {
			marker = "*"
		} else if e.NeedsAttn {
			marker = "!"
		}
		sfx := ""
		if e.HasPeerWarn {
			sfx = " !"
		}
		return fmt.Sprintf("%s %s  %s  %s  %s  %s%s", marker, sPad, cPad, stPad, gPad, pathDisp, sfx)
	}

	nf := ansi.UseNerdFonts()
	curGlyph, attnGlyph := "*", "!"
	if nf {
		curGlyph, attnGlyph = "▸", "\U000F009A"
	}
	attnC := esc["ORANGE"]
	if e.State == "DONE" {
		attnC = esc["GREEN"]
	} else if e.State == "ERROR" {
		attnC = esc["RED"]
	}
	marker := " "
	if e.IsCurrent {
		marker = esc["CYAN"] + curGlyph + esc["RESET"]
	} else if e.NeedsAttn {
		marker = attnC + attnGlyph + esc["RESET"]
	}
	cSess := esc["BLUE"]
	switch {
	case e.IsCurrent:
		cSess = esc["BASE1"]
	case e.NeedsAttn:
		cSess = attnC
	case e.Status != "live":
		cSess = esc["BASE01"]
	}
	cState := theme.StateColor(e.State, esc)
	cGit := esc["GREEN"]
	switch {
	case e.BranchLabel == "-":
		cGit = esc["BASE01"]
	case e.GitDirty:
		cGit = esc["YELLOW"]
	case prBadgeRe.MatchString(e.BranchLabel):
		cGit = esc["CYAN"]
	}
	wtSfx := ""
	if e.HasPeerWarn {
		wtSfx = " " + esc["YELLOW"] + "!" + esc["RESET"]
	}
	return fmt.Sprintf("%s %s%s%s  %s%s%s  %s%s%s  %s%s%s  %s%s%s%s",
		marker, cSess, sPad, esc["RESET"], esc["BASE0"], cPad, esc["RESET"],
		cState, stPad, esc["RESET"], cGit, gPad, esc["RESET"], esc["BASE0"], pathDisp, esc["RESET"], wtSfx,
	)
}

// FormatFzfSessionRows returns tab-delimited `<session>\t<styled-row>` strings for fzf.
func FormatFzfSessionRows(entries []Entry, w ColWidths) []string {
	if len(entries) == 0 {
		return nil
	}
	_, esc, tier := theme.LoadActivePalette(false)
	useColor := tier != "nocolor"
	rows := make([]string, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, e.Session+"\t"+FormatTableLine(e, esc, w, useColor))
	}
	return rows
}

// PrintList renders `ide list` in plain, 19-key JSON, or aligned table format.
func PrintList(w io.Writer, plain, jsonOut, isTTY bool) int {
	if plain {
		for _, e := range ClassifyFleet(false) {
			_, _ = fmt.Fprintln(w, e.Session)
		}
		return 0
	}
	entries := ClassifyFleet(true)
	if jsonOut {
		items := make([]ListJSONItem, 0, len(entries))
		for _, e := range entries {
			peers := e.WorktreePeers
			if peers == nil {
				peers = []string{}
			}
			items = append(items, ListJSONItem{
				Session:        e.Session,
				Agent:          e.AICLI,
				State:          e.State,
				StateLabel:     e.StateLabel,
				StateTS:        e.StateTS,
				NeedsAttention: e.NeedsAttn,
				AttentionTS:    e.AttnTS,
				Message:        e.Message,
				Workdir:        e.RawWorkdir,
				GitBranch:      e.GitBranch,
				GitDirty:       e.GitDirty,
				GitDetail:      e.GitDetail,
				GitPRURL:       e.GitPRURL,
				WorktreeRoot:   e.WorktreeRoot,
				WorktreePeers:  peers,
				ActiveRole:     e.ActiveRole,
				Attached:       e.Attached,
				IsCurrent:      e.IsCurrent,
				QuitError:      e.QuitError,
			})
		}
		raw, err := json.MarshalIndent(items, "", "  ")
		if err != nil {
			_, _ = fmt.Fprintln(w, "[]")
			return 0
		}
		_, _ = fmt.Fprintln(w, string(raw))
		return 0
	}
	if len(entries) == 0 {
		_, _ = fmt.Fprintln(w, "No IDE workspace sessions found.")
		return 0
	}
	_, esc, tier := theme.LoadActivePalette(false)
	useColor := isTTY && tier != "nocolor"
	maxCols := 0
	if raw := strings.TrimSpace(os.Getenv("IDE_LIST_COLUMNS")); raw != "" {
		_, _ = fmt.Sscanf(raw, "%d", &maxCols)
	} else if isTTY {
		maxCols, _ = tty.TerminalSize()
	}
	cw := MeasureColumnWidths(entries, maxCols)
	hdr := FormatTableHeader(cw)
	if useColor {
		_, _ = fmt.Fprintln(w, esc["BASE01"]+hdr+esc["RESET"])
	} else {
		_, _ = fmt.Fprintln(w, hdr)
	}
	for _, e := range entries {
		_, _ = fmt.Fprintln(w, FormatTableLine(e, esc, cw, useColor))
	}
	return 0
}

// OpenSessionPR opens the cached or live PR/MR URL for sessArg.
func OpenSessionPR(sessArg string, stdout, stderr io.Writer) int {
	sess := ResolveTargetSession(sessArg)
	meta := ReadSessionState(sess)
	wdir := ""
	if meta != nil {
		wdir = shellutil.FirstNonEmpty(meta.Workdir, meta.Root)
	} else if sessArg == "" {
		wdir = envpath.SafeGetwd()
	}
	if wdir == "" || !envpath.IsDir(wdir) {
		_, _ = fmt.Fprintf(stderr, "Error: No active IDE session or workspace directory for '%s'.\n", sess)
		return 1
	}

	git := vcs.Summary(wdir)
	prURL := shellutil.SanitizeHTTPURL(git.PRURL)
	if prURL == "" {
		prLabel := ""
		isGitLab := strings.Contains(strings.ToLower(git.ForgeURL), "gitlab")
		if !isGitLab {
			if ghBin, err := exec.LookPath("gh"); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				cmd := exec.CommandContext(ctx, ghBin, "pr", "view", "--json", "number,url,state")
				cmd.Dir = wdir
				cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
				var buf bytes.Buffer
				cmd.Stdout = &buf
				if cmd.Run() == nil {
					var obj map[string]any
					if json.Unmarshal(buf.Bytes(), &obj) == nil {
						if u := shellutil.SanitizeHTTPURL(fmt.Sprint(obj["url"])); u != "" {
							prURL = u
							if n := obj["number"]; n != nil {
								prLabel = fmt.Sprintf("@%v", n)
							}
						}
					}
				}
				cancel()
			}
		}
		if prURL == "" {
			if glBin, err := exec.LookPath("glab"); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				cmd := exec.CommandContext(ctx, glBin, "mr", "view", "-F", "json")
				cmd.Dir = wdir
				cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
				var buf bytes.Buffer
				cmd.Stdout = &buf
				if cmd.Run() == nil {
					var obj map[string]any
					if json.Unmarshal(buf.Bytes(), &obj) == nil {
						if u := shellutil.SanitizeHTTPURL(fmt.Sprint(obj["web_url"])); u != "" {
							prURL = u
							if n := obj["iid"]; n != nil {
								prLabel = fmt.Sprintf("!%v", n)
							}
						}
					}
				}
				cancel()
			}
		}
		if prURL != "" && prLabel != "" && git.WorktreeRoot != "" &&
			git.Branch != "" && git.Branch != "main" && git.Branch != "master" && git.Branch != "trunk" {
			cachePath := vcs.SHA256PRCachePath(git.WorktreeRoot, git.Branch)
			_ = envpath.WriteFileAtomic(cachePath, []byte(prLabel+"\n"+prURL+"\n"))
		}
	}

	if prURL == "" {
		_, _ = fmt.Fprintf(stderr, "No pull or merge request found for session '%s'.\n", sess)
		return 1
	}
	if os.Getenv("WS_IDE_DRY_OPEN_PR") == "1" {
		_, _ = fmt.Fprintln(stdout, prURL)
		return 0
	}
	OpenURL(prURL)
	return 0
}

// OpenURL opens an HTTP(S) URL in IDE_BROWSER or the default Windows browser.
func OpenURL(rawURL string) {
	u := shellutil.SanitizeHTTPURL(rawURL)
	if u == "" {
		return
	}
	if browser := strings.TrimSpace(os.Getenv("IDE_BROWSER")); browser != "" {
		cmd := exec.Command(browser, u)
		_ = cmd.Start()
		return
	}
	cmd := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", u)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Start()
}

// NextAttention returns the oldest live session needing attention (preferring non-origin sessions).
func NextAttention(targetArg string) string {
	entries := ClassifyFleet(false)
	origin := zellij.CurrentSessionToken()
	if targetArg != "" {
		origin = ResolveTargetSession(targetArg)
	}
	for _, e := range entries {
		if e.Status == "live" && e.NeedsAttn && e.Session != origin {
			return e.Session
		}
	}
	for _, e := range entries {
		if e.Status == "live" && e.NeedsAttn {
			return e.Session
		}
	}
	return ""
}
