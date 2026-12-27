// Package theme loads the active windows-settings palette and maps semantic
// roles to terminal-capability-degraded SGR escape sequences.
package theme

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/lock14/windows-settings/internal/ansi"
	"github.com/lock14/windows-settings/internal/constants"
	"github.com/lock14/windows-settings/internal/envpath"
)

var (
	themeKVRe = regexp.MustCompile(`^([A-Z0-9_]+)="?(#[0-9A-Fa-f]{6})"?$`)
	cubeSteps = [6]int{0, 95, 135, 175, 215, 255}
)

var ansi16SGR = map[string]string{
	"BASE03":  "\x1b[30m",
	"BASE02":  "\x1b[90m",
	"BASE01":  "\x1b[90m",
	"BASE00":  "\x1b[37m",
	"BASE0":   "\x1b[37m",
	"BASE1":   "\x1b[97m",
	"BASE2":   "\x1b[97m",
	"BASE3":   "\x1b[97m",
	"YELLOW":  "\x1b[33m",
	"ORANGE":  "\x1b[91m",
	"RED":     "\x1b[31m",
	"MAGENTA": "\x1b[35m",
	"VIOLET":  "\x1b[95m",
	"BLUE":    "\x1b[34m",
	"CYAN":    "\x1b[36m",
	"GREEN":   "\x1b[32m",
}

var monoSGR = map[string]string{
	"BASE03":  "",
	"BASE02":  "\x1b[7m",
	"BASE01":  "\x1b[2m",
	"BASE00":  "\x1b[2m",
	"BASE0":   "",
	"BASE1":   "\x1b[1m",
	"BASE2":   "\x1b[1m",
	"BASE3":   "\x1b[1m",
	"YELLOW":  "\x1b[1m",
	"ORANGE":  "\x1b[1m",
	"RED":     "\x1b[1;7m",
	"MAGENTA": "\x1b[4m",
	"VIOLET":  "\x1b[4m",
	"BLUE":    "\x1b[1m",
	"CYAN":    "\x1b[4m",
	"GREEN":   "",
}

var truecolorTerms = map[string]bool{
	"xterm-256color": true,
	"tmux-256color":  true,
	"xterm-ghostty":  true,
	"xterm-kitty":    true,
	"wezterm":        true,
	"alacritty":      true,
}

// ActiveThemeSlug returns the active theme slug from windows-settings/theme (or solarized-dark).
func ActiveThemeSlug() string {
	cfgBase := envpath.XDGConfigHome()
	for _, sub := range []string{"windows-settings", "home-settings"} {
		f := filepath.Join(cfgBase, sub, "theme")
		if raw, err := os.ReadFile(f); err == nil {
			if slug := strings.TrimSpace(string(raw)); slug != "" {
				return slug
			}
		}
	}
	return "solarized-dark"
}

// DetectColorTier classifies active terminal color capability into 4 tiers.
func DetectColorTier() string {
	if os.Getenv("NO_COLOR") != "" {
		return "nocolor"
	}
	term := strings.ToLower(strings.TrimSpace(os.Getenv("TERM")))
	if term == "dumb" {
		return "mono"
	}
	ct := strings.ToLower(strings.TrimSpace(os.Getenv("COLORTERM")))
	switch ct {
	case "truecolor", "24bit":
		return "truecolor"
	case "256color", "8bit":
		return "256color"
	case "16color", "ansi", "4bit":
		return "16color"
	}
	if term == "" || truecolorTerms[term] || strings.HasPrefix(term, "foot") {
		return "truecolor"
	}
	if strings.Contains(term, "256") {
		return "256color"
	}
	return "16color"
}

func rgbToANSI256(r, g, b int) int {
	nearestCube := func(v int) int {
		bestI, bestD := 0, 999
		for i, step := range cubeSteps {
			d := v - step
			if d < 0 {
				d = -d
			}
			if d < bestD {
				bestD = d
				bestI = i
			}
		}
		return bestI
	}
	cir, cig, cib := nearestCube(r), nearestCube(g), nearestCube(b)
	cr, cg, cb := cubeSteps[cir], cubeSteps[cig], cubeSteps[cib]
	cubeDist := (r-cr)*(r-cr) + (g-cg)*(g-cg) + (b-cb)*(b-cb)
	cubeIdx := 16 + 36*cir + 6*cig + cib

	avg := (r + g + b) / 3
	var grayStep int
	switch {
	case avg <= 8:
		grayStep = 0
	case avg >= 238:
		grayStep = 23
	default:
		grayStep = (avg - 8 + 5) / 10
	}
	gv := 8 + 10*grayStep
	grayDist := (r-gv)*(r-gv) + (g-gv)*(g-gv) + (b-gv)*(b-gv)
	if grayDist < cubeDist {
		return 232 + grayStep
	}
	return cubeIdx
}

// HexToFG converts #RRGGBB into an SGR foreground sequence calibrated to tier.
func HexToFG(hexCode, tier, roleKey string) string {
	switch tier {
	case "nocolor":
		return ""
	case "mono":
		return monoSGR[roleKey]
	case "16color":
		return ansi16SGR[roleKey]
	}
	h := strings.TrimPrefix(strings.TrimSpace(hexCode), "#")
	if len(h) != 6 {
		return ""
	}
	rv, err1 := strconv.ParseInt(h[0:2], 16, 32)
	gv, err2 := strconv.ParseInt(h[2:4], 16, 32)
	bv, err3 := strconv.ParseInt(h[4:6], 16, 32)
	if err1 != nil || err2 != nil || err3 != nil {
		return ""
	}
	if tier == "256color" {
		return fmt.Sprintf("\x1b[38;5;%dm", rgbToANSI256(int(rv), int(gv), int(bv)))
	}
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", rv, gv, bv)
}

type paletteCacheEntry struct {
	key    string
	tier   string
	hexMap map[string]string
	escMap map[string]string
}

var (
	paletteMu    sync.RWMutex
	paletteCache *paletteCacheEntry
)

func cloneMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// LoadActivePalette loads (hexMap, escMap, tier) from active-theme.theme with mtime caching.
func LoadActivePalette(reload bool) (map[string]string, map[string]string, string) {
	tier := DetectColorTier()
	cfgBase := envpath.XDGConfigHome()
	activeFile := filepath.Join(cfgBase, "windows-settings", "active-theme.theme")
	if !envpath.IsFile(activeFile) {
		alt := filepath.Join(cfgBase, "home-settings", "active-theme.theme")
		if envpath.IsFile(alt) {
			activeFile = alt
		}
	}
	cacheKey := activeFile + "|missing|" + tier
	exists := false
	if st, err := os.Stat(activeFile); err == nil {
		exists = true
		cacheKey = fmt.Sprintf("%s|%d|%d|%s", activeFile, st.ModTime().UnixNano(), st.Size(), tier)
	}

	if !reload {
		paletteMu.RLock()
		if paletteCache != nil && paletteCache.key == cacheKey {
			hCopy := cloneMap(paletteCache.hexMap)
			eCopy := cloneMap(paletteCache.escMap)
			tCopy := paletteCache.tier
			paletteMu.RUnlock()
			return hCopy, eCopy, tCopy
		}
		paletteMu.RUnlock()
	}

	hexMap := cloneMap(constants.DefaultThemeHex)
	if exists {
		if raw, err := os.ReadFile(activeFile); err == nil {
			for _, ln := range strings.Split(string(raw), "\n") {
				if m := themeKVRe.FindStringSubmatch(strings.TrimSpace(ln)); m != nil {
					if _, ok := hexMap[m[1]]; ok {
						hexMap[m[1]] = strings.ToUpper(m[2])
					}
				}
			}
		}
	}
	escMap := make(map[string]string, len(hexMap)+1)
	for k, v := range hexMap {
		escMap[k] = HexToFG(v, tier, k)
	}
	if tier == "nocolor" {
		escMap["RESET"] = ""
	} else {
		escMap["RESET"] = "\x1b[0m"
	}

	paletteMu.Lock()
	paletteCache = &paletteCacheEntry{
		key:    cacheKey,
		tier:   tier,
		hexMap: cloneMap(hexMap),
		escMap: cloneMap(escMap),
	}
	paletteMu.Unlock()
	return hexMap, escMap, tier
}

// StateColor maps a fleet urgency state label to its semantic palette escape sequence.
func StateColor(state string, esc map[string]string) string {
	switch state {
	case "ATTN":
		return esc["ORANGE"]
	case "ERROR":
		return esc["RED"]
	case "QUOTA":
		return esc["YELLOW"]
	case "WORKING":
		return esc["CYAN"]
	case "DONE":
		return esc["GREEN"]
	case "IDLE":
		return esc["BASE0"]
	default:
		return esc["BASE01"]
	}
}

// FormatFzfColorFlag returns the fzf --color flag matched to tier and ReduceMotion.
func FormatFzfColorFlag(hexMap map[string]string, tier string) string {
	switch tier {
	case "nocolor":
		return "--no-color"
	case "mono":
		return "--color=bw"
	case "16color":
		return "--color=16"
	}
	spinHex := hexMap["CYAN"]
	if ansi.ReduceMotion() {
		spinHex = hexMap["BASE03"]
	}
	return fmt.Sprintf(
		"--color=bg+:%s,bg:%s,preview-bg:%s,gutter:%s,spinner:%s,hl:%s,fg:%s,"+
			"header:%s,border:%s,separator:%s,label:%s,info:%s,pointer:%s,marker:%s,"+
			"fg+:%s,prompt:%s,hl+:%s",
		hexMap["BASE02"], hexMap["BASE03"], hexMap["BASE03"], hexMap["BASE03"],
		spinHex, hexMap["BASE01"], hexMap["BASE0"], hexMap["BASE01"],
		hexMap["BASE01"], hexMap["BASE01"], hexMap["BASE01"], hexMap["YELLOW"],
		hexMap["GREEN"], hexMap["GREEN"], hexMap["BASE1"], hexMap["YELLOW"],
		hexMap["BLUE"],
	)
}
