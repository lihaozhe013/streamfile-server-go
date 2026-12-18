package startup

import (
	"fmt"
	"io"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
)

const (
	indent    = "  "
	resetANSI = "\x1b[0m"
)

// Summary is the concise startup status printed after the listener binds.
type Summary struct {
	Port     int
	LocalURL string
}

type colorProfile int

const (
	colorNone colorProfile = iota
	color16
	color256
	colorTrue
)

type rgbColor struct {
	r int
	g int
	b int
}

var gradientStops = [...]rgbColor{
	{r: 6, g: 182, b: 212},
	{r: 59, g: 130, b: 246},
	{r: 139, g: 92, b: 246},
}

// Glyphs are six cells wide, except "m" at seven cells, so the wordmark stays
// within an 80-column terminal when indented.
var wordmarkGlyphs = map[rune][5]string{
	's': {"######", "##    ", "######", "    ##", "######"},
	't': {"######", "  ##  ", "  ##  ", "  ##  ", "  ##  "},
	'r': {"##### ", "##  ##", "##### ", "## ## ", "##  ##"},
	'e': {"######", "##    ", "##### ", "##    ", "######"},
	'a': {"######", "##  ##", "######", "##  ##", "##  ##"},
	'm': {"##   ##", "### ###", "## # ##", "##   ##", "##   ##"},
	'f': {"######", "##    ", "##### ", "##    ", "##    "},
	'i': {"######", "  ##  ", "  ##  ", "  ##  ", "######"},
	'l': {"##    ", "##    ", "##    ", "##    ", "######"},
}

var xtermLevels = [...]int{0, 95, 135, 175, 215, 255}

func wordmarkRows() []string {
	letters := []rune("streamfile")
	rows := make([]string, 0, 5)
	for row := 0; row < 5; row++ {
		var line strings.Builder
		for index, letter := range letters {
			if index > 0 {
				line.WriteByte(' ')
			}
			line.WriteString(wordmarkGlyphs[letter][row])
		}
		converted := strings.ReplaceAll(line.String(), "#", "█")
		rows = append(rows, strings.TrimRight(converted, " "))
	}
	return rows
}

// Render returns the startup banner and status block. When color is true it
// uses 24-bit ANSI styling; Print selects the best profile for the terminal.
func Render(summary Summary, color bool) string {
	profile := colorNone
	if color {
		profile = colorTrue
	}
	return render(summary, profile)
}

// Print writes the startup banner and status to w. Colors are used only when
// the writer and environment support them. Write errors are ignored so startup
// never fails because the console disappeared.
func Print(w io.Writer, summary Summary) {
	profile := detectColorProfile(w, os.Getenv, runtime.GOOS)
	_, _ = io.WriteString(w, render(summary, profile))
}

func render(summary Summary, profile colorProfile) string {
	rows := wordmarkRows()
	width := 0
	for _, row := range rows {
		if rowWidth := len([]rune(row)); rowWidth > width {
			width = rowWidth
		}
	}

	var output strings.Builder
	for _, row := range rows {
		output.WriteString(indent)
		if profile == colorNone {
			output.WriteString(row)
		} else {
			output.WriteString("\x1b[1m")
			column := 0
			for _, glyph := range row {
				if glyph == ' ' {
					output.WriteRune(' ')
				} else {
					position := 0.0
					if width > 1 {
						position = float64(column) / float64(width-1)
					}
					output.WriteString(colorSequence(profile, position))
					output.WriteRune(glyph)
				}
				column++
			}
			output.WriteString(resetANSI)
		}
		output.WriteByte('\n')
	}
	output.WriteByte('\n')

	port := strconv.Itoa(summary.Port)
	if profile == colorNone {
		fmt.Fprintf(&output, "%sServer started on port %s\n", indent, port)
		if summary.LocalURL != "" {
			fmt.Fprintf(&output, "%sLocal  %s\n", indent, summary.LocalURL)
		}
		return output.String()
	}
	fmt.Fprintf(&output, "%s\x1b[1;32mServer started\x1b[0m on port \x1b[1m%s\x1b[0m\n", indent, port)
	if summary.LocalURL != "" {
		fmt.Fprintf(&output, "%s\x1b[2mLocal\x1b[0m  \x1b[36m%s\x1b[0m\n", indent, summary.LocalURL)
	}
	return output.String()
}

func detectColorProfile(w io.Writer, getenv func(string) string, goos string) colorProfile {
	isTerminal := false
	if file, ok := w.(*os.File); ok {
		if info, err := file.Stat(); err == nil {
			isTerminal = info.Mode()&os.ModeCharDevice != 0
		}
	}
	return resolveColorProfile(getenv, goos, isTerminal)
}

func resolveColorProfile(getenv func(string) string, goos string, isTerminal bool) colorProfile {
	if getenv("NO_COLOR") != "" {
		return colorNone
	}
	term := strings.ToLower(strings.TrimSpace(getenv("TERM")))
	if term == "dumb" {
		return colorNone
	}

	forced := false
	for _, name := range []string{"FORCE_COLOR", "CLICOLOR_FORCE"} {
		value := strings.TrimSpace(getenv(name))
		if value == "" {
			continue
		}
		if !colorFlagEnabled(value) {
			return colorNone
		}
		forced = true
	}
	if !forced {
		if getenv("CLICOLOR") == "0" || !isTerminal {
			return colorNone
		}
		if goos == "windows" && !windowsConsoleSupportsANSI(getenv) {
			return colorNone
		}
	}

	colorterm := strings.ToLower(strings.TrimSpace(getenv("COLORTERM")))
	if strings.Contains(colorterm, "truecolor") || strings.Contains(colorterm, "24bit") {
		return colorTrue
	}
	if strings.Contains(term, "256color") || strings.Contains(term, "kitty") ||
		strings.Contains(term, "alacritty") || strings.Contains(term, "wezterm") ||
		strings.Contains(term, "ghostty") || strings.Contains(term, "truecolor") ||
		strings.Contains(colorterm, "yes") {
		return color256
	}
	if goos == "windows" && (getenv("WT_SESSION") != "" || strings.EqualFold(getenv("ConEmuANSI"), "ON")) {
		return color256
	}
	return color16
}

func colorFlagEnabled(value string) bool {
	switch strings.ToLower(value) {
	case "0", "false", "no", "off":
		return false
	default:
		return true
	}
}

func windowsConsoleSupportsANSI(getenv func(string) string) bool {
	if getenv("WT_SESSION") != "" || getenv("TERM") != "" || getenv("ANSICON") != "" || getenv("COLORTERM") != "" {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(getenv("ConEmuANSI")), "ON")
}

func colorSequence(profile colorProfile, position float64) string {
	color := gradientColor(position)
	switch profile {
	case colorTrue:
		return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", color.r, color.g, color.b)
	case color256:
		return fmt.Sprintf("\x1b[38;5;%dm", nearestXterm256(color))
	case color16:
		switch {
		case position < 1.0/3.0:
			return "\x1b[36m"
		case position < 2.0/3.0:
			return "\x1b[34m"
		default:
			return "\x1b[35m"
		}
	default:
		return ""
	}
}

func gradientColor(position float64) rgbColor {
	if position <= 0 {
		return gradientStops[0]
	}
	if position >= 1 {
		return gradientStops[len(gradientStops)-1]
	}
	segments := len(gradientStops) - 1
	scaled := position * float64(segments)
	index := int(scaled)
	if index >= segments {
		index = segments - 1
	}
	fraction := scaled - float64(index)
	start := gradientStops[index]
	end := gradientStops[index+1]
	return rgbColor{
		r: int(math.Round(float64(start.r) + float64(end.r-start.r)*fraction)),
		g: int(math.Round(float64(start.g) + float64(end.g-start.g)*fraction)),
		b: int(math.Round(float64(start.b) + float64(end.b-start.b)*fraction)),
	}
}

func nearestXterm256(color rgbColor) int {
	return 16 + 36*nearestXtermLevel(color.r) + 6*nearestXtermLevel(color.g) + nearestXtermLevel(color.b)
}

func nearestXtermLevel(value int) int {
	bestIndex := 0
	bestDistance := absInt(value - xtermLevels[0])
	for index := 1; index < len(xtermLevels); index++ {
		distance := absInt(value - xtermLevels[index])
		if distance < bestDistance {
			bestIndex = index
			bestDistance = distance
		}
	}
	return bestIndex
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
