// Package shellutil provides quoting, sanitization, URL validation, and
// string-token helpers shared across internal ide packages.
package shellutil

import (
	"regexp"
	"strings"
)

var (
	safeHTTPURLRe = regexp.MustCompile(`(?i)^https?://[^\s\x00-\x1f\x7f]+$`)
	nameDashRe    = regexp.MustCompile(`[.: ]`)
	nameUnsafeRe  = regexp.MustCompile(`[^A-Za-z0-9_-]`)
)

// SanitizeNameToken normalizes an arbitrary string into a safe IDE session name.
func SanitizeNameToken(raw string) string {
	if raw == "" {
		return "workspace"
	}
	cleaned := nameDashRe.ReplaceAllString(raw, "-")
	cleaned = nameUnsafeRe.ReplaceAllString(cleaned, "")
	cleaned = strings.TrimLeft(cleaned, "-")
	if cleaned == "" {
		return "workspace"
	}
	return cleaned
}

// SanitizeHTTPURL returns rawURL trimmed if it is a safe HTTP(S) URL, else empty.
func SanitizeHTTPURL(rawURL string) string {
	cand := strings.TrimSpace(rawURL)
	if cand != "" && safeHTTPURLRe.MatchString(cand) {
		return cand
	}
	return ""
}

// SanitizePasteText iteratively strips bracketed-paste sentinel escape sequences.
func SanitizePasteText(text string) string {
	if text == "" {
		return ""
	}
	markers := []string{
		"\x1b[200~",
		"\x1b[201~",
		"\x9b200~",
		"\x9b201~",
	}
	clean := text
	for {
		changed := false
		for _, m := range markers {
			if strings.Contains(clean, m) {
				clean = strings.ReplaceAll(clean, m, "")
				changed = true
			}
		}
		if !changed {
			return clean
		}
	}
}

// QuotePwshSingle wraps raw in PowerShell single quotes, escaping embedded single quotes.
func QuotePwshSingle(raw string) string {
	return "'" + strings.ReplaceAll(raw, "'", "''") + "'"
}

// CleanLinkToken strips wrapping punctuation from a clicked link token while preserving balanced pairs.
func CleanLinkToken(rawToken string) string {
	if rawToken == "" {
		return ""
	}
	s := strings.TrimSpace(rawToken)
	s = strings.TrimLeft(s, "([{\"'<`")
	for len(s) > 0 {
		if strings.HasPrefix(s, "//") && (strings.HasSuffix(s, "/...") || strings.HasSuffix(s, "/..")) {
			break
		}
		last := s[len(s)-1]
		switch last {
		case '>', '"', '\'', '`', ',', ';', '.', ':':
			s = s[:len(s)-1]
		case ')':
			if strings.Count(s, ")") > strings.Count(s, "(") {
				s = s[:len(s)-1]
			} else {
				return s
			}
		case ']':
			if strings.Count(s, "]") > strings.Count(s, "[") {
				s = s[:len(s)-1]
			} else {
				return s
			}
		case '}':
			if strings.Count(s, "}") > strings.Count(s, "{") {
				s = s[:len(s)-1]
			} else {
				return s
			}
		default:
			return s
		}
	}
	return s
}

// FirstNonEmpty returns the first non-empty string from vals, or "".
func FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// SplitPad splits s by sep and pads or truncates the slice to exactly n elements.
func SplitPad(s, sep string, n int) []string {
	parts := strings.Split(s, sep)
	for len(parts) < n {
		parts = append(parts, "")
	}
	return parts[:n]
}

// SplitPadTrim splits s by sep, pads/truncates to n elements, and trims whitespace on each.
func SplitPadTrim(s, sep string, n int) []string {
	parts := SplitPad(s, sep, n)
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}
