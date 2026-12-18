package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lihaozhe013/streamfile-server-go/internal/config"
	"github.com/lihaozhe013/streamfile-server-go/internal/httpapi"
	"github.com/lihaozhe013/streamfile-server-go/internal/model"
	"github.com/lihaozhe013/streamfile-server-go/internal/webui"
)

func TestServesEmbeddedAssetsSpaShellAndNotFoundPage(t *testing.T) {
	rootDir := t.TempDir()
	filesDir := filepath.Join(rootDir, "files")
	incomingDir := filepath.Join(filesDir, "incoming")
	privateDir := filepath.Join(filesDir, "private-files")
	mustMkdirAll(t, filepath.Join(filesDir, "folder", "custom"))
	mustWriteFile(t, filepath.Join(filesDir, "folder", "custom", "index.html"), "<title>Custom</title>")
	mustWriteFile(t, filepath.Join(filesDir, "folder", "note.md"), "# Note")

	assets := webui.NewAssets(fstest.MapFS{
		"index.html":               {Data: []byte("<title>Embedded SPA</title>")},
		"404-index.html":           {Data: []byte("<title>Embedded 404</title>")},
		"assets/app.js":            {Data: []byte("console.log('embedded');")},
		"icons/server.svg":         {Data: []byte("<svg />")},
		"folder/index.html":        {Data: []byte("<title>Folder index</title>")},
		"assets/nested/index.html": {Data: []byte("<title>Nested index</title>")},
	})
	runtime := model.RuntimeConfig{
		Server:   model.ServerConfig{Host: "127.0.0.1", Port: 0},
		Features: defaultFeatures(),
		Paths: model.RuntimePaths{
			DataRoot:       rootDir,
			PublicDir:      filepath.Join(rootDir, "public"),
			PublicEmbedded: true,
			FilesDir:       filesDir,
			IncomingDir:    incomingDir,
			PrivateDir:     privateDir,
			SpaShellPath:   filepath.Join(rootDir, "public", "index.html"),
			NotFoundPath:   filepath.Join(rootDir, "public", "404-index.html"),
		},
		Assets: assets,
	}
	if err := config.EnsureRuntimeDirectories(runtime); err != nil {
		t.Fatal(err)
	}
	for _, directory := range []string{incomingDir, privateDir} {
		contents, err := os.ReadFile(filepath.Join(directory, "index.html"))
		if err != nil || !strings.Contains(string(contents), "Embedded 404") {
			t.Fatalf("embedded 404 page was not copied into %s: %v %q", directory, err, contents)
		}
	}

	server := httptest.NewServer(httpapi.New(runtime))
	defer server.Close()
	baseURL := server.URL

	if response, body := get(t, baseURL+"/"); response.StatusCode != 200 || !strings.Contains(body, "Embedded SPA") {
		t.Fatalf("root: %d %q", response.StatusCode, body)
	}
	if response, body := get(t, baseURL+"/assets/app.js"); response.StatusCode != 200 ||
		!strings.HasPrefix(response.Header.Get("Content-Type"), "text/javascript") ||
		body != "console.log('embedded');" {
		t.Fatalf("asset: %d %q %q", response.StatusCode, response.Header.Get("Content-Type"), body)
	}
	if response, body := get(t, baseURL+"/public/icons/server.svg"); response.StatusCode != 200 || body != "<svg />" {
		t.Fatalf("public mount asset: %d %q", response.StatusCode, body)
	}
	if response, body := get(t, baseURL+"/assets/nested/"); response.StatusCode != 200 || !strings.Contains(body, "Nested index") {
		t.Fatalf("nested directory index: %d %q", response.StatusCode, body)
	}
	if response, body := get(t, baseURL+"/files/missing.txt"); response.StatusCode != 404 || !strings.Contains(body, "Embedded 404") {
		t.Fatalf("embedded 404: %d %q", response.StatusCode, body)
	}
	if response, body := get(t, baseURL+"/files/folder/note.md"); response.StatusCode != 200 || !strings.Contains(body, "Embedded SPA") {
		t.Fatalf("embedded SPA shell: %d %q", response.StatusCode, body)
	}
	if response, body := get(t, baseURL+"/files/folder/custom/"); response.StatusCode != 200 || !strings.Contains(body, "Custom") {
		t.Fatalf("disk custom index should still win: %d %q", response.StatusCode, body)
	}
	if response, body := get(t, baseURL+"/client/deep/link"); response.StatusCode != 200 || !strings.Contains(body, "Embedded SPA") {
		t.Fatalf("embedded fallback: %d %q", response.StatusCode, body)
	}
	if response, body := get(t, baseURL+"/assets/%2e%2e/secret"); response.StatusCode != 200 || !strings.Contains(body, "Embedded SPA") {
		t.Fatalf("normalized traversal should fall back safely: %d %q", response.StatusCode, body)
	}
	if response, _ := get(t, baseURL+"/assets/foo..bar.js"); response.StatusCode != 400 {
		t.Fatalf("ambiguous embedded asset path status = %d", response.StatusCode)
	}
}

func TestEmbeddedSourceReportsMissingShellClearly(t *testing.T) {
	runtime := model.RuntimeConfig{
		Features: defaultFeatures(),
		Paths: model.RuntimePaths{
			DataRoot:       t.TempDir(),
			PublicEmbedded: true,
			FilesDir:       filepath.Join(t.TempDir(), "files"),
			IncomingDir:    filepath.Join(t.TempDir(), "incoming"),
			PrivateDir:     filepath.Join(t.TempDir(), "private"),
			SpaShellPath:   filepath.Join(t.TempDir(), "index.html"),
			NotFoundPath:   filepath.Join(t.TempDir(), "404-index.html"),
		},
		Assets: webui.NewAssets(fstest.MapFS{}),
	}
	server := httptest.NewServer(httpapi.New(runtime))
	defer server.Close()
	response, body := get(t, server.URL+"/client/link")
	if response.StatusCode != http.StatusInternalServerError ||
		!strings.Contains(body, "SPA shell is missing from embedded assets") {
		t.Fatalf("missing embedded shell: %d %s", response.StatusCode, body)
	}
}
