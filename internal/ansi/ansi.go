// Package ansi provides ANSI escape handling, terminal cell-width math,
// sanitization, SGR carry-over, and Nerd Font display gating for the ide CLI.
package ansi

import (
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	sgrRe       = regexp.MustCompile(`\x1b\[[0-9;:]*m`)
	sgrParamsRe = regexp.MustCompile(`\x1b\[([0-9;:]*)m`)
	ansiEscRe   = regexp.MustCompile(
		`(?s)\x1b(?:\][^\x07\x1b]*(?:\x07|\x1b\\)|[P^_].*?\x1b\\|` +
			`\[[0-?]*[ -/]*[@-~]|[@-_])|\x9b[0-?]*[ -/]*[@-~]`,
	)
	ctlWsRe = regexp.MustCompile(`[\x00-\x1f\x7f-\x9f]`)
)

// SanitizeAgentMsg strips ANSI/control sequences, collapses whitespace, and caps rune length.
func SanitizeAgentMsg(raw string, maxChars int) string {
	if raw == "" {
		return ""
	}
	if maxChars <= 0 {
		maxChars = 160
	}
	stripped := ctlWsRe.ReplaceAllString(ansiEscRe.ReplaceAllString(raw, " "), " ")
	collapsed := strings.Join(strings.Fields(stripped), " ")
	runes := []rune(collapsed)
	if len(runes) > maxChars {
		return string(runes[:maxChars-1]) + "…"
	}
	return collapsed
}

// SanitizeTerminalText strips all ANSI/CSI/OSC escape sequences and replaces control bytes with spaces.
func SanitizeTerminalText(raw string) string {
	if raw == "" {
		return ""
	}
	return ctlWsRe.ReplaceAllString(ansiEscRe.ReplaceAllString(raw, ""), " ")
}

// StripANSI removes all ANSI/CSI/OSC escape sequences from text.
func StripANSI(text string) string {
	return ansiEscRe.ReplaceAllString(text, "")
}

// CharCellWidth returns the terminal column width of a rune (Nerd Font PUA = 1 cell).
func CharCellWidth(r rune) int {
	if r < 0x20 || (r >= 0x7F && r < 0xA0) {
		return 0
	}
	if r < 0x7F {
		return 1
	}
	if (r >= 0xE000 && r <= 0xF8FF) || (r >= 0xF0000 && r <= 0x10FFFF) {
		return 1
	}
	if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) || unicode.Is(unicode.Cf, r) {
		return 0
	}
	if r >= 0x1F300 || isWideEastAsian(r) {
		return 2
	}
	return 1
}

// FindSGRMatches returns all SGR escape sequences (ESC[...m) inside text in order.
func FindSGRMatches(text string) []string {
	return sgrRe.FindAllString(text, -1)
}

// MatchSGRPrefix returns the leading SGR escape sequence at s[0:], or empty if none.
func MatchSGRPrefix(s string) string {
	loc := sgrRe.FindStringIndex(s)
	if loc != nil && loc[0] == 0 {
		return s[:loc[1]]
	}
	return ""
}

func isWideEastAsian(r rune) bool {
	return (r >= 0x1100 && r <= 0x115F) ||
		(r >= 0x2329 && r <= 0x232A) ||
		(r >= 0x2E80 && r <= 0xA4CF && r != 0x303F) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE10 && r <= 0xFE19) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x20000 && r <= 0x3FFFD)
}

// VisibleWidth returns terminal column width after stripping SGR escape sequences.
func VisibleWidth(text string) int {
	clean := sgrRe.ReplaceAllString(text, "")
	w := 0
	for _, r := range clean {
		w += CharCellWidth(r)
	}
	return w
}

// PadVisible right-pads text with spaces to width visible terminal columns.
func PadVisible(text string, width int) string {
	pad := width - VisibleWidth(text)
	if pad <= 0 {
		return text
	}
	return text + strings.Repeat(" ", pad)
}

// TruncVisible truncates text to at most maxW visible terminal columns, preserving SGR escapes.
func TruncVisible(text string, maxW int, suffix string) string {
	if maxW <= 0 {
		return ""
	}
	if strings.ContainsAny(text, "\x1b\x9b\x00\x01\x02\x03\x04\x05\x06\x07\x08\x0b\x0c\x0d\x0e\x0f") {
		var sb strings.Builder
		sb.Grow(len(text))
		for pos := 0; pos < len(text); {
			if text[pos] == '\x1b' {
				if m := MatchSGRPrefix(text[pos:]); m != "" {
					sb.WriteString(m)
					pos += len(m)
					continue
				}
				if loc := ansiEscRe.FindStringIndex(text[pos:]); loc != nil && loc[0] == 0 {
					pos += loc[1]
					continue
				}
				pos++
				continue
			}
			r, sz := utf8.DecodeRuneInString(text[pos:])
			pos += sz
			if r < 0x20 || (r >= 0x7F && r < 0xA0) {
				continue
			}
			sb.WriteRune(r)
		}
		text = sb.String()
	}
	if VisibleWidth(text) <= maxW {
		return text
	}
	budget := maxW - VisibleWidth(suffix)
	if budget < 0 {
		budget = 0
	}
	var b strings.Builder
	used := 0
	for pos := 0; pos < len(text); {
		if text[pos] == '\x1b' {
			if m := MatchSGRPrefix(text[pos:]); m != "" {
				b.WriteString(m)
				pos += len(m)
				continue
			}
		}
		r, sz := utf8.DecodeRuneInString(text[pos:])
		pos += sz
		if r < 0x20 || (r >= 0x7F && r < 0xA0) {
			continue
		}
		cw := CharCellWidth(r)
		if cw == 0 && used == 0 && budget == 0 {
			continue
		}
		if used+cw > budget {
			break
		}
		b.WriteRune(r)
		used += cw
	}
	b.WriteString(suffix)
	return b.String()
}

// WrappedRowCount returns how many terminal rows line occupies at wrapColumns width.
func WrappedRowCount(line string, wrapColumns int) int {
	if wrapColumns <= 0 {
		return 1
	}
	vis := VisibleWidth(line)
	if vis <= 0 {
		return 1
	}
	return int(math.Ceil(float64(vis) / float64(wrapColumns)))
}

// SGRCarryPrefix replays SGR escape sequences across skippedLines and emits the active style prefix.
func SGRCarryPrefix(skippedLines []string) string {
	var fg, bg, ulColor, bold, italic, underline, reverse, strike string
	for _, ln := range skippedLines {
		if !strings.ContainsRune(ln, '\x1b') {
			continue
		}
		for _, m := range sgrParamsRe.FindAllStringSubmatch(ln, -1) {
			rawParams := strings.ReplaceAll(m[1], ":", ";")
			parts := []string{"0"}
			if rawParams != "" {
				parts = strings.Split(rawParams, ";")
			}
			for i := 0; i < len(parts); i++ {
				code, err := strconv.Atoi(parts[i])
				if err != nil {
					continue
				}
				switch {
				case code == 0:
					fg, bg, ulColor, bold, italic, underline, reverse, strike = "", "", "", "", "", "", "", ""
				case code == 1:
					bold = "1"
				case code == 2:
					bold = "2"
				case code == 22:
					bold = ""
				case code == 3:
					italic = "3"
				case code == 23:
					italic = ""
				case code == 4:
					underline = "4"
				case code == 24:
					underline = ""
				case code == 7:
					reverse = "7"
				case code == 27:
					reverse = ""
				case code == 9:
					strike = "9"
				case code == 29:
					strike = ""
				case code == 39:
					fg = ""
				case code == 49:
					bg = ""
				case code == 59:
					ulColor = ""
				case (code >= 30 && code <= 37) || (code >= 90 && code <= 97):
					fg = strconv.Itoa(code)
				case (code >= 40 && code <= 47) || (code >= 100 && code <= 107):
					bg = strconv.Itoa(code)
				case code == 38 || code == 48 || code == 58:
					seq := ""
					if i+2 < len(parts) && parts[i+1] == "5" {
						seq = strconv.Itoa(code) + ";5;" + parts[i+2]
						i += 2
					} else if i+4 < len(parts) && parts[i+1] == "2" {
						seq = strconv.Itoa(code) + ";2;" + parts[i+2] + ";" + parts[i+3] + ";" + parts[i+4]
						i += 4
					}
					if seq != "" {
						switch code {
						case 38:
							fg = seq
						case 48:
							bg = seq
						default:
							ulColor = seq
						}
					}
				}
			}
		}
	}
	var active []string
	for _, s := range []string{bold, italic, underline, reverse, strike, fg, bg, ulColor} {
		if s != "" {
			active = append(active, s)
		}
	}
	if len(active) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(active, ";") + "m"
}

// SelectPreviewTail returns the trailing lines that fit within maxRows at wrapColumns, carrying SGR state.
func SelectPreviewTail(lines []string, maxRows, wrapColumns int) []string {
	if len(lines) == 0 || maxRows <= 0 {
		return nil
	}
	budget := maxRows
	start := len(lines)
	for i := len(lines) - 1; i >= 0; i-- {
		cost := WrappedRowCount(lines[i], wrapColumns)
		if cost > budget && start < len(lines) {
			break
		}
		start = i
		budget -= cost
		if budget <= 0 {
			break
		}
	}
	tail := append([]string(nil), lines[start:]...)
	if start > 0 && len(tail) > 0 {
		if carry := SGRCarryPrefix(lines[:start]); carry != "" {
			tail[0] = carry + tail[0]
		}
	}
	return tail
}

// UseNerdFonts returns false when Nerd Font icons are disabled or TERM=dumb.
func UseNerdFonts() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("IDE_NERD_FONTS"))) {
	case "0", "false", "off", "no", "ascii":
		return false
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("IDE_ASCII"))) {
	case "1", "true", "on", "yes":
		return false
	}
	return strings.ToLower(strings.TrimSpace(os.Getenv("TERM"))) != "dumb"
}

// ReduceMotion returns true when NO_MOTION or REDUCE_MOTION is set to a truthy value.
func ReduceMotion() bool {
	for _, key := range []string{"NO_MOTION", "REDUCE_MOTION"} {
		v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
		if v != "" && v != "0" && v != "false" && v != "off" && v != "no" {
			return true
		}
	}
	return false
}
