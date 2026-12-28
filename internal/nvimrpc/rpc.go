package nvimrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lock14/windows-settings/internal/envpath"
)

// Status classifies the outcome of a direct Neovim Named Pipe RPC call.
type Status string

// Direct Neovim MsgPack-RPC status outcomes.
const (
	StatusOK      Status = "ok"
	StatusConnErr Status = "conn_err"
	StatusRPCErr  Status = "rpc_err"
)

func asInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case uint64:
		return int64(n), true
	default:
		return 0, false
	}
}

// Call invokes method(params...) directly over a Windows Named Pipe.
func Call(pipePath, method string, params []string, timeout time.Duration) (Status, any) {
	anyParams := make([]any, len(params))
	for i, p := range params {
		anyParams[i] = p
	}
	return CallAny(pipePath, method, anyParams, timeout)
}

// CallAny invokes method(params...) with structured MsgPack arguments.
func CallAny(pipePath, method string, params []any, timeout time.Duration) (Status, any) {
	if pipePath == "" || method == "" {
		return StatusConnErr, nil
	}
	var req bytes.Buffer
	req.Write([]byte{0x94, 0x00, 0x01}) // [0 (request), 1 (msgid), method, params]
	req.Write(EncodeStr(method))
	encodeValue(&req, params)
	return DialAndExchange(pipePath, req.Bytes(), timeout)
}

// CallLua invokes nvim_exec_lua(luaCode, luaArgs) over Named Pipe, falling back to nvim --headless.
func CallLua(pipePath, luaCode string, luaArgs []any, timeout time.Duration) (string, Status) {
	if luaArgs == nil {
		luaArgs = []any{}
	}
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	st, val := CallAny(pipePath, "nvim_exec_lua", []any{luaCode, luaArgs}, timeout)
	if st == StatusOK {
		return FormatEvalResult(val), StatusOK
	}
	if st == StatusRPCErr {
		return FormatEvalResult(val), StatusRPCErr
	}
	// Headless CLI fallback when Named Pipe direct connection fails.
	out, ok := remoteExprFallback(pipePath, luaCode, luaArgs, timeout)
	if ok {
		return out, StatusOK
	}
	return "", StatusConnErr
}

func remoteExprFallback(pipePath, luaCode string, luaArgs []any, timeout time.Duration) (string, bool) {
	if !IsPipeLive(pipePath) {
		return "", false
	}
	nvimBin := envpath.ResolveNvim()
	if nvimBin == "" {
		return "", false
	}
	argJSON, _ := json.Marshal(luaArgs)
	escLua := strings.ReplaceAll(luaCode, "'", "''")
	escJSON := strings.ReplaceAll(string(argJSON), "'", "''")
	expr := `luaeval('(function(raw) local ok, a = pcall(vim.json.decode, raw); local fn = loadstring('` +
		escLua + `'); if not fn then return "" end; return fn(unpack(ok and type(a)=='table' and a or {})) ` +
		`end)(_A)', '` + escJSON + `')`

	ctx, cancel := context.WithTimeout(context.Background(), timeout+500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, nvimBin, "--headless", "--server", pipePath, "--remote-expr", expr)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return "", false
	}
	return strings.TrimSpace(stdout.String()), true
}

// RefreshEditorOnAIDone triggers Neovim checktime/image refresh on AI turn completion.
func RefreshEditorOnAIDone(pipePath string) {
	if os.Getenv("IDE_SKIP_CHECKTIME") == "1" || pipePath == "" {
		return
	}
	_, _ = CallAny(
		pipePath,
		"nvim_exec_lua",
		[]any{"return _G.hs_on_ai_done and _G.hs_on_ai_done() or 0", []any{}},
		400*time.Millisecond,
	)
}

// FileTarget represents a file path and optional 1-based line number for Editor batch open.
type FileTarget struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

// EditorBatch holds parsed editor CLI arguments suitable for Named Pipe RPC routing.
type EditorBatch struct {
	CanRouteRPC bool
	GlobalLine  int
	ExCmds      []string
	FileTargets []FileTarget
	BaseCwd     string
}

var (
	plusLineRe   = regexp.MustCompile(`^\+([0-9]+)$`)
	hashLineRe   = regexp.MustCompile(`^(.+)#[Ll]?([0-9]+)(?:-[Ll]?[0-9]+)?$`)
	colonLineRe  = regexp.MustCompile(`^([A-Za-z]:[^:]+|[^:]+):[Ll]?([0-9]+)(?::[0-9]+)?$`)
	driveOnlyRe  = regexp.MustCompile(`^[A-Za-z]:[\\/]?$`)
	driveSlashRe = regexp.MustCompile(`^/+([A-Za-z]:[\\/].*)$`)
)

func existsAny(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// SplitFileAndLine splits file:line:col or file#L12 specifications cleanly on Windows.
func SplitFileAndLine(rawFile, explicitLine string) (filePart string, lineNum int) {
	clean := strings.TrimSpace(rawFile)
	if strings.HasPrefix(strings.ToLower(clean), "file://") {
		clean = clean[7:]
		if m := driveSlashRe.FindStringSubmatch(clean); m != nil {
			clean = m[1]
		}
	}
	filePart = clean
	if exp := strings.TrimPrefix(strings.TrimSpace(explicitLine), "+"); exp != "" {
		if n, err := strconv.Atoi(exp); err == nil && n > 0 {
			return filePart, n
		}
	}
	if m := hashLineRe.FindStringSubmatch(clean); m != nil && !existsAny(clean) {
		n, _ := strconv.Atoi(m[2])
		return m[1], n
	}
	if m := colonLineRe.FindStringSubmatch(clean); m != nil && !driveOnlyRe.MatchString(clean) {
		if !existsAny(clean) && (existsAny(m[1]) || !filepath.IsAbs(clean)) {
			n, _ := strconv.Atoi(m[2])
			return m[1], n
		}
	}
	return filePart, 0
}

// ParseEditorCLIArgs parses `v [+line|+cmd] [-c cmd] [--] <file>...` arguments.
func ParseEditorCLIArgs(rawArgs []string, baseCwd string) EditorBatch {
	if baseCwd == "" {
		baseCwd = envpath.SafeGetwd()
	}
	b := EditorBatch{CanRouteRPC: true, BaseCwd: baseCwd}
	afterDD := false
	for i := 0; i < len(rawArgs); i++ {
		s := rawArgs[i]
		if !afterDD {
			if s == "--" {
				afterDD = true
				continue
			}
			if s == "-c" {
				if i+1 >= len(rawArgs) {
					b.CanRouteRPC = false
					return b
				}
				i++
				b.ExCmds = append(b.ExCmds, rawArgs[i])
				continue
			}
			if m := plusLineRe.FindStringSubmatch(s); m != nil {
				b.GlobalLine, _ = strconv.Atoi(m[1])
				continue
			}
			if s == "+" {
				b.ExCmds = append(b.ExCmds, "$")
				continue
			}
			if strings.HasPrefix(s, "+") {
				b.ExCmds = append(b.ExCmds, s[1:])
				continue
			}
			if strings.HasPrefix(s, "-") {
				b.CanRouteRPC = false
				return b
			}
		}
		fp, ln := SplitFileAndLine(s, "")
		if !filepath.IsAbs(fp) {
			fp = filepath.Join(baseCwd, fp)
		}
		if abs, err := filepath.Abs(fp); err == nil {
			fp = abs
		}
		b.FileTargets = append(b.FileTargets, FileTarget{Path: fp, Line: ln})
	}
	b.CanRouteRPC = b.CanRouteRPC && len(b.FileTargets) >= 1
	return b
}

const batchOpenLua = `
local raw = ...
vim.schedule(function()
    local ok, p = pcall(vim.json.decode, raw)
    if not ok or type(p) ~= "table" then return end
    pcall(function() require("mini.files").close() end)
    local uv = vim.uv or vim.loop
    if type(p.workdir) == "string" and p.workdir ~= "" and uv.fs_stat(p.workdir) then
        local no_cwd = (uv.fs_stat(vim.fn.getcwd()) == nil)
        local can_sync = (p.sync_cwd and vim.fn.haslocaldir() == 0 and vim.fn.haslocaldir(-1, 0) == 0)
        if no_cwd or can_sync then
            pcall(vim.fn.chdir, p.workdir)
        end
    end
    pcall(vim.cmd, "silent! checktime")
    local gl = tonumber(p.line) or 0
    local files = type(p.files) == "table" and p.files or {}
    for _, it in ipairs(files) do
        if type(it) == "table" and type(it.path) == "string" and it.path ~= "" then
            pcall(vim.cmd, "silent! normal! m'")
            vim.cmd("silent! keepjumps edit " .. vim.fn.fnameescape(it.path))
            local fl = tonumber(it.line) or 0
            if fl > 0 then pcall(vim.api.nvim_win_set_cursor, 0, { fl, 0 }) end
        end
    end
    if gl > 0 then
        pcall(vim.api.nvim_win_set_cursor, 0, { gl, 0 })
    elseif type(p.anchor) == "string" and p.anchor ~= "" then
        local ok_l, links = pcall(require, "solarized.links")
        if ok_l and links and links.find_markdown_anchor_line then
            local al = links.find_markdown_anchor_line(0, p.anchor)
            if al and al > 0 then
                pcall(vim.api.nvim_win_set_cursor, 0, { al, 0 })
                pcall(vim.cmd, "silent! normal! ^zz")
            end
        end
    end
    local cmds = type(p.cmds) == "table" and p.cmds or {}
    for _, ex in ipairs(cmds) do
        if type(ex) == "string" and ex ~= "" then pcall(vim.cmd, ex) end
    end
    if gl > 0 or #cmds > 0 then pcall(vim.cmd, "silent! normal! zz") end
end)
return "OK"
`

func marshalEditorBatchPayload(healDir string, syncCwd bool, batch EditorBatch, anchorSlug string) ([]byte, error) {
	files := batch.FileTargets
	if files == nil {
		files = []FileTarget{}
	}
	cmds := batch.ExCmds
	if cmds == nil {
		cmds = []string{}
	}
	payload := map[string]any{
		"workdir":  healDir,
		"sync_cwd": syncCwd,
		"files":    files,
		"line":     batch.GlobalLine,
		"anchor":   strings.TrimPrefix(strings.TrimSpace(anchorSlug), "#"),
		"cmds":     cmds,
	}
	return json.Marshal(payload)
}

// SendEditorBatch dispatches a file-open batch payload to a live Neovim Named Pipe server.
func SendEditorBatch(pipePath, healDir string, syncCwd bool, batch EditorBatch, anchorSlug string) bool {
	if !IsPipeLive(pipePath) || len(batch.FileTargets) == 0 {
		return false
	}
	rawJSON, err := marshalEditorBatchPayload(healDir, syncCwd, batch, anchorSlug)
	if err != nil {
		return false
	}
	out, st := CallLua(pipePath, batchOpenLua, []any{string(rawJSON)}, 1500*time.Millisecond)
	return st == StatusOK && strings.Contains(out, "OK")
}
