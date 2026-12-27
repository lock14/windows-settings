//go:build windows

package fleet

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/lock14/windows-settings/internal/ansi"
	"github.com/lock14/windows-settings/internal/hooks"
	"github.com/lock14/windows-settings/internal/nvimrpc"
	"github.com/lock14/windows-settings/internal/tty"
	"github.com/lock14/windows-settings/internal/vcs"
	"github.com/lock14/windows-settings/internal/zellij"
)

const (
	hookMaxKeep  = 1 << 20
	hookTailKeep = 64 << 10
	hookMaxDrain = 16 << 20
)

var (
	quotaExhaustedRe = regexp.MustCompile(
		`(?i)RESOURCE_EXHAUSTED|QUOTA_EXHAUSTED|Too\s+Many\s+Requests|` +
			`(?:HTTP(?:/\d(?:\.\d)?)?|code|status|error)\s*[:="'']*\s*429\b`,
	)
	quota429ContextRe = regexp.MustCompile(`(?i)quota|rate[\s_-]*limit|capacity|exhausted|resets?\s+in|reset\s+after`)
	word429Re         = regexp.MustCompile(`\b429\b`)
	appCleanRe        = regexp.MustCompile(`[^A-Za-z0-9._-]`)
	errTermRe         = regexp.MustCompile(`(?i)ERROR|FAIL|ABORT`)

	reConvID     = regexp.MustCompile(`"(?:conversationId|conversation_id)"\s*:\s*"([^"\\]+)"`)
	reParentID   = regexp.MustCompile(`"(?:parentConversationId|parent_conversation_id)"\s*:\s*"([^"\\]+)"`)
	reRootID     = regexp.MustCompile(`"(?:rootConversationId|root_conversation_id)"\s*:\s*"([^"\\]+)"`)
	reBattle     = regexp.MustCompile(`"(?:isBattleMode|is_battle_mode)"\s*:\s*true\b`)
	reFullyFalse = regexp.MustCompile(`"fullyIdle"\s*:\s*false\b`)
	reFullyTrue  = regexp.MustCompile(`"fullyIdle"\s*:\s*true\b`)
	reTermReason = regexp.MustCompile(`"terminationReason"\s*:\s*"([^"\\]+)"`)
	reErrorField = regexp.MustCompile(`"error"\s*:\s*"((?:[^"\\]|\\.)*)"`)
	rePathField  = regexp.MustCompile(`"(?:transcriptPath|artifactDirectoryPath)"\s*:\s*"((?:[^"\\]|\\.)+)"`)
	reNotifType  = regexp.MustCompile(`"(?:notification_type|type)"\s*:\s*"([^"\\]+)"`)
	reMsgFields  = []*regexp.Regexp{
		regexp.MustCompile(`"message"\s*:\s*"((?:[^"\\]|\\.)*)"`),
		regexp.MustCompile(`"last-assistant-message"\s*:\s*"((?:[^"\\]|\\.)*)"`),
		regexp.MustCompile(`"last_assistant_message"\s*:\s*"((?:[^"\\]|\\.)*)"`),
		regexp.MustCompile(`"summary"\s*:\s*"((?:[^"\\]|\\.)*)"`),
		regexp.MustCompile(`"title"\s*:\s*"((?:[^"\\]|\\.)*)"`),
		reErrorField,
	}
)

// HookEvent holds normalized metadata extracted from an AI CLI hook JSON payload.
type HookEvent struct {
	HasPayload        bool
	NotifType         string
	Msg               string
	ConversationID    string
	IsChild           bool
	HasFullyIdle      bool
	FullyIdle         bool
	TerminationReason string
	IsQuotaError      bool
	AppDataDir        string
}

// DrainHookStdin reads bounded non-blocking stdin for hook payloads when redirected.
func DrainHookStdin(envOverride string) string {
	if envOverride != "" {
		if v := os.Getenv(envOverride); v != "" {
			return v
		}
	}
	ft := tty.StdinFileType()
	if ft != tty.FileTypePipe && ft != tty.FileTypeDisk {
		return ""
	}
	ch := make(chan string, 1)
	go func() {
		buf := make([]byte, 0, 4096)
		tmp := make([]byte, 8192)
		var tail []byte
		totalRead := 0
		for totalRead < hookMaxDrain {
			n, err := os.Stdin.Read(tmp)
			if n > 0 {
				totalRead += n
				if len(buf) < hookMaxKeep {
					need := hookMaxKeep - len(buf)
					if n <= need {
						buf = append(buf, tmp[:n]...)
					} else {
						buf = append(buf, tmp[:need]...)
						tail = append(tail, tmp[need:n]...)
					}
				} else {
					tail = append(tail, tmp[:n]...)
				}
				if len(tail) > hookTailKeep {
					tail = append([]byte(nil), tail[len(tail)-hookTailKeep:]...)
				}
			}
			if err == io.EOF || err != nil {
				break
			}
		}
		if len(tail) > 0 {
			ch <- string(buf) + "\n" + string(tail)
		} else {
			ch <- string(buf)
		}
	}()
	select {
	case s := <-ch:
		return s
	case <-time.After(75 * time.Millisecond):
		return ""
	}
}

func appDataDirFromPath(rawPath, convID string) string {
	norm := strings.ReplaceAll(strings.TrimSpace(rawPath), `\`, "/")
	if norm == "" {
		return ""
	}
	if convID != "" {
		marker := "/brain/" + convID
		if idx := strings.Index(norm, marker); idx > 0 {
			end := idx + len(marker)
			if end == len(norm) || norm[end] == '/' {
				return norm[:idx]
			}
		}
	}
	if idx := strings.Index(norm, "/brain/"); idx > 0 {
		return norm[:idx]
	}
	return ""
}

// IsQuotaError reports whether errText describes an API quota or HTTP 429 rate limit.
func IsQuotaError(errText string) bool {
	if errText == "" {
		return false
	}
	if quotaExhaustedRe.MatchString(errText) {
		return true
	}
	return word429Re.MatchString(errText) && quota429ContextRe.MatchString(errText)
}

func jsonStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprint(v))
			if s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

// ParseHookEvent parses hook JSON (with regex fallback for oversized truncated payloads).
func ParseHookEvent(stdinRaw string, jsonArgs []string) HookEvent {
	ev := HookEvent{}
	var parentID, rootID, errText string
	isBattle := false

	cands := append([]string(nil), jsonArgs...)
	if trimmed := strings.TrimSpace(stdinRaw); trimmed != "" {
		cands = append(cands, trimmed)
	}
	for _, raw := range cands {
		s := strings.TrimSpace(raw)
		if !strings.HasPrefix(s, "{") {
			continue
		}
		ev.HasPayload = true
		var obj map[string]any
		if strings.HasSuffix(s, "}") && json.Unmarshal([]byte(s), &obj) == nil && obj != nil {
			if ev.ConversationID == "" {
				ev.ConversationID = jsonStr(obj, "conversationId", "conversation_id")
			}
			if parentID == "" {
				parentID = jsonStr(obj, "parentConversationId", "parent_conversation_id")
			}
			if rootID == "" {
				rootID = jsonStr(obj, "rootConversationId", "root_conversation_id")
			}
			if b, ok := obj["isBattleMode"].(bool); ok && b {
				isBattle = true
			}
			if b, ok := obj["is_battle_mode"].(bool); ok && b {
				isBattle = true
			}
			if !ev.HasFullyIdle {
				if b, ok := obj["fullyIdle"].(bool); ok {
					ev.HasFullyIdle = true
					ev.FullyIdle = b
				}
			}
			if ev.TerminationReason == "" {
				ev.TerminationReason = strings.ToUpper(jsonStr(obj, "terminationReason"))
			}
			if errText == "" {
				errText = jsonStr(obj, "error")
			}
			if ev.AppDataDir == "" {
				if p := jsonStr(obj, "transcriptPath", "artifactDirectoryPath"); p != "" {
					ev.AppDataDir = appDataDirFromPath(p, ev.ConversationID)
				}
			}
			if ev.NotifType == "" {
				if nt := jsonStr(obj, "notification_type", "type"); nt != "" {
					ev.NotifType = strings.ToLower(nt)
				} else if ev.TerminationReason == "USER_CANCELED" {
					ev.NotifType = "user_canceled"
				}
			}
			if ev.Msg == "" {
				if m := jsonStr(obj, "message", "last-assistant-message", "last_assistant_message",
					"summary", "title", "error"); m != "" {
					ev.Msg = ansi.SanitizeAgentMsg(m, 160)
				}
			}
			continue
		}

		// Regex fallback for truncated/oversized payloads.
		if ev.ConversationID == "" {
			if m := reConvID.FindStringSubmatch(s); m != nil {
				ev.ConversationID = strings.TrimSpace(m[1])
			}
		}
		if parentID == "" {
			if m := reParentID.FindStringSubmatch(s); m != nil {
				parentID = strings.TrimSpace(m[1])
			}
		}
		if rootID == "" {
			if m := reRootID.FindStringSubmatch(s); m != nil {
				rootID = strings.TrimSpace(m[1])
			}
		}
		if reBattle.MatchString(s) {
			isBattle = true
		}
		if !ev.HasFullyIdle {
			if reFullyFalse.MatchString(s) {
				ev.HasFullyIdle = true
				ev.FullyIdle = false
			} else if reFullyTrue.MatchString(s) {
				ev.HasFullyIdle = true
				ev.FullyIdle = true
			}
		}
		if ev.TerminationReason == "" {
			if m := reTermReason.FindStringSubmatch(s); m != nil {
				ev.TerminationReason = strings.ToUpper(strings.TrimSpace(m[1]))
			}
		}
		if errText == "" {
			if m := reErrorField.FindStringSubmatch(s); m != nil {
				errText = strings.TrimSpace(m[1])
			}
		}
		if ev.AppDataDir == "" {
			if m := rePathField.FindStringSubmatch(s); m != nil {
				ev.AppDataDir = appDataDirFromPath(m[1], ev.ConversationID)
			}
		}
		if ev.NotifType == "" {
			if m := reNotifType.FindStringSubmatch(s); m != nil {
				ev.NotifType = strings.ToLower(strings.TrimSpace(m[1]))
			} else if ev.TerminationReason == "USER_CANCELED" ||
				(strings.Contains(s, `"terminationReason"`) && strings.Contains(s, "USER_CANCELED")) {
				ev.NotifType = "user_canceled"
			}
		}
		if ev.Msg == "" {
			for _, re := range reMsgFields {
				if m := re.FindStringSubmatch(s); m != nil && strings.TrimSpace(m[1]) != "" {
					ev.Msg = ansi.SanitizeAgentMsg(m[1], 160)
					break
				}
			}
		}
	}
	if ev.AppDataDir == "" {
		ev.AppDataDir = strings.TrimSpace(os.Getenv("ANTIGRAVITY_APP_DATA_DIR"))
	}
	ev.IsChild = parentID != "" || isBattle || (rootID != "" && ev.ConversationID != "" && rootID != ev.ConversationID)
	ev.IsQuotaError = ev.TerminationReason == "ERROR" && errText != "" && IsQuotaError(errText)
	return ev
}

// IsNonForegroundConversation probes presence/<convID>.lock to suppress background conversations.
func IsNonForegroundConversation(convID, appDataDir string) bool {
	if convID == "" || appDataDir == "" {
		return false
	}
	if strings.ContainsAny(convID, `/\`) || strings.Contains(convID, "..") {
		return false
	}
	presenceDir := filepath.Join(appDataDir, "presence")
	st, err := os.Stat(presenceDir)
	if err != nil || !st.IsDir() {
		return false
	}
	lockPath := filepath.Join(presenceDir, convID+".lock")
	if _, err := os.Stat(lockPath); err != nil {
		return true
	}
	ptr, err := syscall.UTF16PtrFromString(lockPath)
	if err != nil {
		return false
	}
	h, err := syscall.CreateFile(
		ptr,
		syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0,
		nil,
		syscall.OPEN_EXISTING,
		syscall.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		return false // locked by foreground process
	}
	_ = syscall.CloseHandle(h)
	return true
}

// FormatOSC7501Spec encodes an agent state, optional app name, and base64 message.
func FormatOSC7501Spec(stateName, message, appName string) string {
	spec := "state=clear"
	switch strings.ToLower(stateName) {
	case "running", "working":
		spec = "state=working"
	case "approval", "blocked":
		spec = "state=blocked:kind=permission"
	case "question":
		spec = "state=blocked:kind=question"
	case "quota":
		spec = "state=blocked:kind=auth"
	case "done":
		spec = "state=done"
	case "error", "failed":
		spec = "state=error"
	}
	if cleanApp := appCleanRe.ReplaceAllString(appName, ""); cleanApp != "" {
		spec += ":app=" + cleanApp
	}
	if msg := strings.TrimSpace(message); msg != "" {
		spec += ":msg=" + base64.StdEncoding.EncodeToString([]byte(msg))
	}
	return spec
}

// RunAgyHook handles `ide _internal agy-hook <EVENT>` for Antigravity lifecycle events.
func RunAgyHook(eventArg string) int {
	stdinRaw := DrainHookStdin("WS_HOOK_STDIN")
	ev := ParseHookEvent(stdinRaw, nil)
	eventName := strings.TrimSpace(eventArg)
	if eventName == "" && strings.HasPrefix(strings.TrimSpace(stdinRaw), "{") {
		var obj map[string]any
		if json.Unmarshal([]byte(stdinRaw), &obj) == nil {
			eventName = jsonStr(obj, "hookEventName")
		}
	}

	reply := "{}"
	switch eventName {
	case "PreToolUse":
		reply = `{"decision":"allow"}`
	case "Stop":
		reply = `{"decision":"stop"}`
	}

	role := strings.ToLower(strings.TrimSpace(os.Getenv("WS_IDE_PANE_ROLE")))
	if ev.NotifType == "idle_prompt" || ev.IsChild ||
		IsNonForegroundConversation(ev.ConversationID, ev.AppDataDir) ||
		(ev.HasPayload && role != "" && role != "ai") {
		fmt.Println(reply)
		return 0
	}

	mappedState := "idle"
	hookMsg := ""
	oscSpec := ""
	switch eventName {
	case "SessionStart":
		mappedState = "idle"
		oscSpec = "state=idle:app=agy"
	case "PreInvocation", "PostToolUse":
		mappedState = "running"
		oscSpec = "state=working:app=agy"
	case "PreToolUse":
		mappedState = "approval"
		hookMsg = "Waiting for user answer"
		oscSpec = FormatOSC7501Spec("approval", hookMsg, "agy")
	case "Stop":
		switch {
		case ev.IsQuotaError:
			mappedState = "quota"
			hookMsg = ev.Msg
			oscSpec = FormatOSC7501Spec("quota", hookMsg, "agy")
		case ev.HasFullyIdle && !ev.FullyIdle:
			mappedState = "running"
			oscSpec = "state=working:app=agy"
		case ev.TerminationReason == "USER_CANCELED":
			mappedState = "idle"
			oscSpec = "state=clear:app=agy"
		case errTermRe.MatchString(ev.TerminationReason):
			mappedState = "error"
			hookMsg = ev.Msg
			oscSpec = FormatOSC7501Spec("error", hookMsg, "agy")
		default:
			mappedState = "done"
			hookMsg = ev.Msg
			oscSpec = "state=done:app=agy"
		}
	}

	if oscSpec != "" {
		tty.WriteOSC7501(oscSpec)
	}
	if oscSpec != "" && (os.Getenv("IDE_SESSION") != "" || os.Getenv("ZELLIJ_SESSION_NAME") != "") {
		sess := ResolveTargetSession("")
		if meta := ReadSessionState(sess); meta != nil {
			now := time.Now().UTC().Unix()
			prev := strings.ToLower(meta.AgentState)
			meta.AgentState = mappedState
			if mappedState == "approval" || mappedState == "quota" || mappedState == "done" || mappedState == "error" {
				meta.AgentMessage = hookMsg
			} else {
				meta.AgentMessage = ""
			}
			if prev != mappedState || meta.StateTS <= 0 {
				meta.StateTS = now
			}
			if mappedState == "approval" || mappedState == "done" || mappedState == "error" {
				if prev != mappedState || meta.AttnTS <= 0 {
					meta.AttnTS = now
				}
			} else {
				meta.AttnTS = 0
			}
			_ = SaveSessionState(meta)
			if mappedState == "done" {
				wd := meta.Workdir
				if wd == "" {
					wd = meta.Root
				}
				nvimrpc.RefreshEditorOnAIDone(meta.Pipe)
				vcs.MarkGitPRCacheStale(wd)
			}
		}
	}
	fmt.Println(reply)
	return 0
}

// SetAgentState updates agent lifecycle state for `ide state`.
func SetAgentState(rawState, sessArg, explicitMsg string, jsonArgs []string, stdinRaw string, stderr io.Writer) int {
	state := strings.ToLower(strings.TrimSpace(rawState))
	switch state {
	case "running", "approval", "quota", "done", "idle":
	default:
		_, _ = fmt.Fprintf(stderr,
			"Error: Invalid 'ide state' value '%s'. Expected: running, approval, quota, done, or idle.\n", rawState)
		return 1
	}

	ev := ParseHookEvent(stdinRaw, jsonArgs)
	if ev.NotifType == "idle_prompt" || ev.IsChild || IsNonForegroundConversation(ev.ConversationID, ev.AppDataDir) {
		return 0
	}
	if state == "done" {
		switch {
		case ev.IsQuotaError:
			state = "quota"
		case ev.HasFullyIdle && !ev.FullyIdle:
			state = "running"
		case ev.NotifType == "user_canceled":
			state = "idle"
		}
	}

	rawMsg := strings.TrimSpace(explicitMsg)
	if rawMsg == "" {
		rawMsg = ev.Msg
	}
	cleanMsg := ansi.SanitizeAgentMsg(rawMsg, 160)
	msgPersist := ""
	if state == "approval" || state == "quota" || state == "done" {
		msgPersist = cleanMsg
	}

	if sessArg == "" && os.Getenv("ZELLIJ_SESSION_NAME") == "" && os.Getenv("IDE_SESSION") == "" {
		return 0
	}
	role := strings.ToLower(strings.TrimSpace(os.Getenv("WS_IDE_PANE_ROLE")))
	if sessArg == "" && ev.HasPayload && role != "" && role != "ai" {
		return 0
	}

	tty.WriteOSC7501(FormatOSC7501Spec(state, msgPersist, ""))

	sess := ResolveTargetSession(sessArg)
	meta := ReadSessionState(sess)
	if meta == nil {
		if sessArg != "" {
			_, _ = fmt.Fprintf(stderr, "Error: No active IDE session named '%s'.\n", sess)
			return 1
		}
		return 0
	}

	now := time.Now().UTC().Unix()
	prevState := strings.ToLower(meta.AgentState)
	prevStateTS := meta.StateTS
	prevAttnTS := meta.AttnTS
	prevMsg := meta.AgentMessage

	nextStateTS := now
	if prevState == state && prevStateTS > 0 {
		nextStateTS = prevStateTS
	}
	nextAttnTS := int64(0)
	if state == "approval" || state == "done" {
		nextAttnTS = now
		if prevState == state && prevAttnTS > 0 {
			nextAttnTS = prevAttnTS
		}
	}
	if msgPersist == "" && (state == "approval" || state == "quota" || state == "done") && prevState == state {
		msgPersist = prevMsg
	}

	meta.AgentState = state
	meta.AgentMessage = msgPersist
	meta.StateTS = nextStateTS
	meta.AttnTS = nextAttnTS
	_ = SaveSessionState(meta)

	if state == "done" {
		wd := meta.Workdir
		if wd == "" {
			wd = meta.Root
		}
		nvimrpc.RefreshEditorOnAIDone(meta.Pipe)
		vcs.MarkGitPRCacheStale(wd)
	}
	if nextAttnTS > 0 && (state == "approval" || state == "done") && (prevState != state || prevAttnTS <= 0) {
		wd := meta.Workdir
		if wd == "" {
			wd = meta.Root
		}
		hooks.SendNotification(state, sess, meta.AICLI, wd, msgPersist)
	}
	return 0
}

// AckAttention clears unseen AI attention badges and resets done sessions back to idle.
func AckAttention(targetArgs []string) int {
	if os.Getenv("ZELLIJ") != "" {
		_, _ = zellij.SessionAction("", 1000*time.Millisecond, "mark-all-seen")
	}
	targets := targetArgs
	if len(targets) == 0 {
		targets = []string{ResolveTargetSession("")}
	}
	now := time.Now().UTC().Unix()
	for _, t := range targets {
		if strings.TrimSpace(t) == "" {
			continue
		}
		sess := ResolveTargetSession(t)
		meta := ReadSessionState(sess)
		if meta == nil {
			continue
		}
		if strings.EqualFold(meta.AgentState, "done") {
			meta.AgentState = "idle"
			meta.AgentMessage = ""
			meta.StateTS = now
		}
		meta.AttnTS = 0
		_ = SaveSessionState(meta)
	}
	return 0
}
