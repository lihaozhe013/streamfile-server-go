package httpapi_test

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestJsonEscapingDoesNotAlterMarkdownContent(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		mustWriteFile(t, filepath.Join(f.paths.FilesDir, "folder", "html.md"), "<tag> & </tag>")
		response, body := get(t, baseURL+"/api/markdown-content?path=folder/html.md")
		if response.StatusCode != 200 {
			t.Fatalf("status = %d", response.StatusCode)
		}
		if !strings.Contains(body, "<tag> & </tag>") {
			t.Fatalf("markdown content was HTML-escaped in JSON: %s", body)
		}
	})
}

func TestMkdirRejectsOversizedJsonPayload(t *testing.T) {
	withServer(t, nil, func(baseURL string, _ *fixture) {
		payload := fmt.Sprintf(`{"path":"x","padding":"%s"}`, strings.Repeat("a", 17*1024))
		response, _ := postJSON(t, baseURL, "/api/mkdir", payload)
		if response.StatusCode != 413 {
			t.Fatalf("oversized mkdir status = %d", response.StatusCode)
		}
	})
}

func TestMkdirRejectsMalformedJsonWithParseError(t *testing.T) {
	withServer(t, nil, func(baseURL string, _ *fixture) {
		response, body := postJSON(t, baseURL, "/api/mkdir", `{`)
		message := decodeJSON[map[string]string](t, body)["error"]
		if response.StatusCode != 400 || !strings.HasPrefix(message, "JSON Parse error: ") {
			t.Fatalf("malformed mkdir json: %d %s", response.StatusCode, body)
		}
	})
}
