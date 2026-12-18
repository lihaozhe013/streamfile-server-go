package startup

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
)

var ansiSequence = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(text string) string {
	return ansiSequence.ReplaceAllString(text, "")
}

func TestRenderPlainIncludesBannerAndStatus(t *testing.T) {
	summary := Summary{Port: 3000, LocalURL: "http://192.168.1.20:3000"}
	output := Render(summary, false)
	if strings.Contains(output, "\x1b[") {
		t.Fatalf("plain output unexpectedly contains ANSI escapes: %q", output)
	}
	for _, wanted := range []string{
		"█",
		"Server started on port 3000",
		"Local  http://192.168.1.20:3000",
	} {
		if !strings.Contains(output, wanted) {
			t.Fatalf("plain output missing %q:\n%s", wanted, output)
		}
	}

	lines := strings.Split(strings.TrimSuffix(output, "\n"), "\n")
	if len(lines) != 8 {
		t.Fatalf("expected 5 banner rows, blank line, and 2 status lines; got %d lines:\n%s", len(lines), output)
	}
	for index, line := range lines[:5] {
		if !strings.HasPrefix(line, indent) {
			t.Fatalf("banner row %d is not indented: %q", index, line)
		}
		if width := len([]rune(line)); width > 72 {
			t.Fatalf("banner row %d is %d columns wide, expected at most 72: %q", index, width, line)
		}
	}
	if lines[5] != "" {
		t.Fatalf("expected blank line after banner, got %q", lines[5])
	}
}

func TestRenderColorPreservesVisibleText(t *testing.T) {
	summary := Summary{Port: 8080, LocalURL: "http://127.0.0.1:8080"}
	plain := Render(summary, false)
	colored := Render(summary, true)
	if !strings.Contains(colored, "\x1b[38;2;") {
		t.Fatalf("colored output does not contain 24-bit ANSI codes: %q", colored)
	}
	if visible := stripANSI(colored); visible != plain {
		t.Fatalf("stripping colors changed output:\nwant:\n%s\ngot:\n%s", plain, visible)
	}

	for _, profile := range []colorProfile{color16, color256} {
		output := render(summary, profile)
		if !strings.Contains(output, "\x1b[") {
			t.Fatalf("profile %d output has no ANSI codes: %q", profile, output)
		}
		if visible := stripANSI(output); visible != plain {
			t.Fatalf("profile %d changed visible output:\nwant:\n%s\ngot:\n%s", profile, plain, visible)
		}
	}
}

func TestRenderOmitsEmptyLocalURL(t *testing.T) {
	output := Render(Summary{Port: 4321}, false)
	if strings.Contains(output, "Local") {
		t.Fatalf("output should omit an empty local URL:\n%s", output)
	}
	if !strings.Contains(output, "Server started on port 4321") {
		t.Fatalf("output missing port status:\n%s", output)
	}
}

func TestResolveColorProfile(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(key string) string { return values[key] }
	}
	cases := []struct {
		name     string
		values   map[string]string
		goos     string
		terminal bool
		want     colorProfile
	}{
		{
			name:     "redirected output has no color",
			values:   map[string]string{"TERM": "xterm-256color"},
			goos:     "darwin",
			terminal: false,
			want:     colorNone,
		},
		{
			name:     "truecolor terminal",
			values:   map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor"},
			goos:     "darwin",
			terminal: true,
			want:     colorTrue,
		},
		{
			name:     "256 color terminal",
			values:   map[string]string{"TERM": "xterm-256color"},
			goos:     "darwin",
			terminal: true,
			want:     color256,
		},
		{
			name:     "basic color terminal",
			values:   map[string]string{"TERM": "xterm"},
			goos:     "darwin",
			terminal: true,
			want:     color16,
		},
		{
			name:     "no color overrides force color",
			values:   map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "1", "TERM": "xterm-256color"},
			goos:     "darwin",
			terminal: true,
			want:     colorNone,
		},
		{
			name:     "dumb terminal",
			values:   map[string]string{"TERM": "dumb"},
			goos:     "darwin",
			terminal: true,
			want:     colorNone,
		},
		{
			name:     "force color when redirected",
			values:   map[string]string{"FORCE_COLOR": "1", "TERM": "xterm-256color"},
			goos:     "darwin",
			terminal: false,
			want:     color256,
		},
		{
			name:     "force color disabled",
			values:   map[string]string{"FORCE_COLOR": "0", "TERM": "xterm-256color"},
			goos:     "darwin",
			terminal: true,
			want:     colorNone,
		},
		{
			name:     "clicolor disabled",
			values:   map[string]string{"CLICOLOR": "0", "TERM": "xterm-256color"},
			goos:     "darwin",
			terminal: true,
			want:     colorNone,
		},
		{
			name:     "legacy windows console",
			values:   map[string]string{},
			goos:     "windows",
			terminal: true,
			want:     colorNone,
		},
		{
			name:     "windows terminal",
			values:   map[string]string{"WT_SESSION": "1"},
			goos:     "windows",
			terminal: true,
			want:     color256,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := resolveColorProfile(env(testCase.values), testCase.goos, testCase.terminal)
			if got != testCase.want {
				t.Fatalf("resolveColorProfile() = %d, want %d", got, testCase.want)
			}
		})
	}
}

func TestPrintWritesVisibleStartupSummary(t *testing.T) {
	var buffer bytes.Buffer
	Print(&buffer, Summary{Port: 9000, LocalURL: "http://127.0.0.1:9000"})
	visible := stripANSI(buffer.String())
	if !strings.Contains(visible, "Server started on port 9000") {
		t.Fatalf("printed output missing status line:\n%s", visible)
	}
	if !strings.Contains(visible, "Local  http://127.0.0.1:9000") {
		t.Fatalf("printed output missing local URL:\n%s", visible)
	}
}
