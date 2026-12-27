//go:build windows

// Package fleet manages IDE session metadata, hook event parsing, OSC 7501
// attention state, urgency-ranked fleet listings, and live pane previews.
package fleet

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lock14/windows-settings/internal/envpath"
	"github.com/lock14/windows-settings/internal/shellutil"
	"github.com/lock14/windows-settings/internal/zellij"
)

// SessionRecord matches the on-disk ~/.cache/windows-settings/ide/<sess>.json schema.
type SessionRecord struct {
	Session      string `json:"session"`
	Root         string `json:"root"`
	Workdir      string `json:"workdir"`
	PrevWorkdir  string `json:"prev_workdir"`
	Pipe         string `json:"pipe"`
	Layout       string `json:"layout"`
	Backend      string `json:"backend"`
	AICLI        string `json:"ai_cli"`
	AgentState   string `json:"agent_state"`
	AgentMessage string `json:"agent_message"`
	StateTS      int64  `json:"state_ts"`
	AttnTS       int64  `json:"attn_ts"`
	QuitError    string `json:"quit_error"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// NewSessionRecord constructs a normalized SessionRecord with defaults filled in.
func NewSessionRecord(sess string) *SessionRecord {
	aiCLI := strings.TrimSpace(os.Getenv("IDE_AI_CLI"))
	if aiCLI == "" {
		aiCLI = "agy"
	}
	return &SessionRecord{
		Session:    sess,
		Pipe:       envpath.SessionPipePath(sess),
		Layout:     "3pane",
		Backend:    "zellij",
		AICLI:      aiCLI,
		AgentState: "idle",
	}
}

// ReadSessionState loads <sess>.json and merges any newer <sess>.state sidecar.
func ReadSessionState(sess string) *SessionRecord {
	metaPath := envpath.SessionStatePath(sess)
	st, err := os.Stat(metaPath)
	if err != nil || st.IsDir() {
		return nil
	}
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return nil
	}
	var rec SessionRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil
	}
	if rec.Session == "" {
		rec.Session = sess
	}
	if rec.Pipe == "" {
		rec.Pipe = envpath.SessionPipePath(sess)
	}
	if rec.Layout == "" {
		rec.Layout = "3pane"
	}
	if rec.Backend == "" {
		rec.Backend = "zellij"
	}
	if rec.AICLI == "" {
		rec.AICLI = "agy"
	}
	if rec.AgentState == "" {
		rec.AgentState = "idle"
	}

	sidecarPath := filepath.Join(envpath.StateDir(), sess+".state")
	if sst, serr := os.Stat(sidecarPath); serr == nil && !sst.IsDir() && !sst.ModTime().Before(st.ModTime()) {
		if sb, rerr := os.ReadFile(sidecarPath); rerr == nil {
			fast := strings.TrimSpace(string(sb))
			if fast != "" {
				if fast != rec.AgentState {
					rec.StateTS = sst.ModTime().UTC().Unix()
					if fast == "approval" || fast == "done" || fast == "error" {
						rec.AttnTS = rec.StateTS
					} else {
						rec.AttnTS = 0
					}
				}
				rec.AgentState = fast
			}
		}
	}
	return &rec
}

// SaveSessionState atomically writes <sess>.json and removes any stale <sess>.state sidecar.
func SaveSessionState(rec *SessionRecord) error {
	if rec == nil || rec.Session == "" {
		return nil
	}
	nowStr := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	rec.UpdatedAt = nowStr
	if rec.CreatedAt == "" {
		rec.CreatedAt = nowStr
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := envpath.WriteFileAtomic(envpath.SessionStatePath(rec.Session), data); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(envpath.StateDir(), rec.Session+".state"))
	return nil
}

// ClearSessionArtifacts removes all session metadata, sidecars, launch scripts, and modal files.
func ClearSessionArtifacts(sess string) {
	dir := envpath.StateDir()
	exact := []string{
		sess + ".json",
		sess + ".state",
		sess + ".send.txt",
		sess + ".quit-check",
		sess + ".ai-active",
		sess + ".ai-shell",
		sess + ".ai-supervisor",
		sess + ".ai-switch",
		sess + ".pane-ai",
		sess + ".pane-editor",
		sess + ".pane-term",
		"launch-" + sess + "-ai.ps1",
		"launch-" + sess + "-editor.ps1",
		"launch-" + sess + "-term.ps1",
	}
	for _, m := range []string{"monitor", "keys", "sessions", "new", "dir", "agent"} {
		exact = append(exact, m+"-"+sess+".pane", m+"-"+sess+".lock", "modal-"+m+"-"+sess+".json")
	}
	for _, name := range exact {
		_ = os.Remove(filepath.Join(dir, name))
	}
}

// ResolveTargetSession resolves an explicit session/dir argument or active environment session.
func ResolveTargetSession(arg string) string {
	if trimmed := strings.TrimSpace(arg); trimmed != "" {
		if ReadSessionState(trimmed) != nil {
			return trimmed
		}
		if envpath.IsDir(trimmed) {
			return envpath.SanitizeSessionFromDir(envpath.ExpandUser(trimmed))
		}
		return shellutil.SanitizeNameToken(trimmed)
	}
	if orig := strings.TrimSpace(os.Getenv("IDE_ORIGIN_SESSION")); orig != "" {
		return shellutil.SanitizeNameToken(orig)
	}
	if z := zellij.CurrentSessionToken(); z != "" {
		return z
	}
	if s := strings.TrimSpace(os.Getenv("IDE_SESSION")); s != "" {
		return shellutil.SanitizeNameToken(s)
	}
	return envpath.SanitizeSessionFromDir(envpath.SafeGetwd())
}
