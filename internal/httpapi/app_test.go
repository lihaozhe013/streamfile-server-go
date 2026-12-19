package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/lihaozhe013/streamfile-server-go/internal/config"
	"github.com/lihaozhe013/streamfile-server-go/internal/httpapi"
	"github.com/lihaozhe013/streamfile-server-go/internal/model"
)

type fixture struct {
	rootDir string
	paths   model.RuntimePaths
	runtime model.RuntimeConfig
}

func defaultFeatures() model.Features {
	return model.Features{
		Upload:              true,
		PrivateFiles:        true,
		HomePage:            true,
		PublicTrafficLimits: false,
	}
}

func createFixture(t *testing.T, override func(*model.Features)) *fixture {
	t.Helper()
	rootDir := t.TempDir()
	publicDir := filepath.Join(rootDir, "public")
	filesDir := filepath.Join(rootDir, "files")
	incomingDir := filepath.Join(filesDir, "incoming")
	privateDir := filepath.Join(filesDir, "private-files")
	paths := model.RuntimePaths{
		DataRoot:       rootDir,
		PublicDir:      publicDir,
		PublicEmbedded: false,
		FilesDir:       filesDir,
		IncomingDir:    incomingDir,
		PrivateDir:     privateDir,
		SpaShellPath:   filepath.Join(publicDir, "index.html"),
		NotFoundPath:   filepath.Join(publicDir, "404-index.html"),
	}
	mustMkdirAll(t, filepath.Join(publicDir, "icons"))
	mustMkdirAll(t, filepath.Join(filesDir, "folder", "custom"))
	mustMkdirAll(t, filepath.Join(filesDir, "incoming-evil"))
	mustMkdirAll(t, filepath.Join(filesDir, "private-files"))
	mustWriteFile(t, paths.SpaShellPath, "<!doctype html><title>SPA</title>")
	mustWriteFile(t, paths.NotFoundPath, "<!doctype html><title>404</title>")
	mustWriteFile(t, filepath.Join(publicDir, "icons", "server.svg"), "<svg />")
	mustWriteFile(t, filepath.Join(filesDir, "folder", "hello world.md"), "# Hello world\n")
	mustWriteFile(t, filepath.Join(filesDir, "folder", "clip.mp4"), "media")
	mustWriteFile(t, filepath.Join(filesDir, "folder", "note.txt"), "plain text")
	mustWriteFile(t, filepath.Join(filesDir, "folder", "custom", "index.html"), "<!doctype html><title>Custom</title>")
	mustWriteFile(t, filepath.Join(filesDir, "private-files", "secret.txt"), "secret")
	mustWriteFile(t, filepath.Join(filesDir, "incoming-evil", "visible.txt"), "visible")
	mustWriteFile(t, filepath.Join(filesDir, ".hidden"), "hidden")

	features := defaultFeatures()
	if override != nil {
		override(&features)
	}
	runtime := model.RuntimeConfig{
		Server:     model.ServerConfig{Host: "127.0.0.1", Port: 0},
		Features:   features,
		Paths:      paths,
		ConfigPath: filepath.Join(rootDir, "config.yaml"),
	}
	if err := config.EnsureRuntimeDirectories(runtime); err != nil {
		t.Fatal(err)
	}
	return &fixture{rootDir: rootDir, paths: paths, runtime: runtime}
}

func mustMkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func withServer(t *testing.T, override func(*model.Features), callback func(baseURL string, f *fixture)) {
	t.Helper()
	f := createFixture(t, override)
	server := httptest.NewServer(httpapi.New(f.runtime))
	defer server.Close()
	callback(server.URL, f)
}

func get(t *testing.T, target string) (*http.Response, string) {
	t.Helper()
	response, err := http.Get(target)
	if err != nil {
		t.Fatalf("GET %s: %v", target, err)
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return response, string(body)
}

func decodeJSON[T any](t *testing.T, body string) T {
	t.Helper()
	var value T
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		t.Fatalf("decode JSON %q: %v", body, err)
	}
	return value
}

func sortedNames(entries []model.FileEntry) []string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name)
	}
	sort.Strings(names)
	return names
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func multipartPayload(t *testing.T, fileName, content string, destination *string, includeFile bool) (string, *bytes.Buffer) {
	t.Helper()
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	if destination != nil {
		if err := writer.WriteField("destination", *destination); err != nil {
			t.Fatal(err)
		}
	}
	if includeFile {
		part, err := writer.CreateFormFile("file", fileName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return writer.FormDataContentType(), &buffer
}

func upload(t *testing.T, baseURL, fileName, content string, destination *string) (*http.Response, string) {
	t.Helper()
	contentType, body := multipartPayload(t, fileName, content, destination, true)
	request, err := http.NewRequest(http.MethodPost, baseURL+"/upload", body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", contentType)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	responseBody, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return response, string(responseBody)
}

func postJSON(t *testing.T, baseURL, path, body string) (*http.Response, string) {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, baseURL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	responseBody, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return response, string(responseBody)
}

func findEntry(entries []model.FileEntry, name string) *model.FileEntry {
	for index := range entries {
		if entries[index].Name == name {
			return &entries[index]
		}
	}
	return nil
}

func hasEntry(entries []model.FileEntry, name string) bool {
	return findEntry(entries, name) != nil
}

func TestListsPublicFilesAndServesSpaRawCustomAndPrivateURLs(t *testing.T) {
	withServer(t, nil, func(baseURL string, _ *fixture) {
		response, body := get(t, baseURL+"/api/list-files")
		if response.StatusCode != 200 {
			t.Fatalf("list status = %d", response.StatusCode)
		}
		entries := decodeJSON[[]model.FileEntry](t, body)
		if names := sortedNames(entries); !equalStrings(names, []string{"folder", "incoming-evil"}) {
			t.Fatalf("names = %v", names)
		}

		if response, body := get(t, baseURL+"/icons/server.svg"); response.StatusCode != 200 || body != "<svg />" {
			t.Fatalf("root icon: %d %q", response.StatusCode, body)
		}
		if response, body := get(t, baseURL+"/public/icons/server.svg"); response.StatusCode != 200 || body != "<svg />" {
			t.Fatalf("public icon: %d %q", response.StatusCode, body)
		}
		if response, body := get(t, baseURL+"/files/folder/hello%20world.md"); response.StatusCode != 200 || !strings.Contains(body, "<title>SPA</title>") {
			t.Fatalf("markdown page: %d %q", response.StatusCode, body)
		}
		if response, body := get(t, baseURL+"/files/folder/hello%20world.md?raw=1"); response.StatusCode != 200 || body != "# Hello world\n" {
			t.Fatalf("raw markdown: %d %q", response.StatusCode, body)
		}
		if response, body := get(t, baseURL+"/files/folder/clip.mp4"); response.StatusCode != 200 || !strings.Contains(body, "<title>SPA</title>") {
			t.Fatalf("media page: %d %q", response.StatusCode, body)
		}
		if response, body := get(t, baseURL+"/files/folder/custom/"); response.StatusCode != 200 || !strings.Contains(body, "<title>Custom</title>") {
			t.Fatalf("custom index: %d %q", response.StatusCode, body)
		}
		if response, body := get(t, baseURL+"/files/private-files/secret.txt?raw=1"); response.StatusCode != 200 || body != "secret" {
			t.Fatalf("private raw: %d %q", response.StatusCode, body)
		}
		if response, _ := get(t, baseURL+"/files/incoming/index.html?raw=1"); response.StatusCode != 403 {
			t.Fatalf("incoming raw status = %d", response.StatusCode)
		}
		if response, body := get(t, baseURL+"/files/missing.txt"); response.StatusCode != 404 || !strings.Contains(body, "<title>404</title>") {
			t.Fatalf("missing: %d %q", response.StatusCode, body)
		}
	})
}

func TestReportsClearErrorWhenSpaShellIsMissing(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		if err := os.Remove(f.paths.SpaShellPath); err != nil {
			t.Fatal(err)
		}
		response, body := get(t, baseURL+"/")
		if response.StatusCode != 500 {
			t.Fatalf("status = %d body=%s", response.StatusCode, body)
		}
		payload := decodeJSON[map[string]string](t, body)
		if !strings.Contains(payload["error"], "SPA shell is missing") || !strings.Contains(payload["error"], "Run bun run build") {
			t.Fatalf("error = %q", payload["error"])
		}
	})
}

func TestSupportsNestedPathsMarkdownAPIAndLegacySearchURLs(t *testing.T) {
	withServer(t, nil, func(baseURL string, _ *fixture) {
		response, body := get(t, baseURL+"/api/list-files?path=folder")
		if response.StatusCode != 200 {
			t.Fatalf("list status = %d", response.StatusCode)
		}
		if !hasEntry(decodeJSON[[]model.FileEntry](t, body), "hello world.md") {
			t.Fatalf("listing missing hello world.md: %s", body)
		}

		response, body = get(t, baseURL+"/api/markdown-content?path="+url.QueryEscape("folder/hello world.md"))
		if response.StatusCode != 200 {
			t.Fatalf("markdown status = %d body=%s", response.StatusCode, body)
		}
		payload := decodeJSON[model.MarkdownResponse](t, body)
		if payload.Content != "# Hello world\n" || payload.Filename != "hello world.md" || payload.Path != "folder/hello world.md" {
			t.Fatalf("unexpected markdown payload: %+v", payload)
		}

		response, body = get(t, baseURL+"/api/search?q=hello&dir=folder")
		if response.StatusCode != 200 {
			t.Fatalf("search status = %d", response.StatusCode)
		}
		searchPayload := decodeJSON[model.SearchResponse](t, body)
		if searchPayload.Count != 1 || len(searchPayload.Results) != 1 || searchPayload.Results[0].FileName != "hello world.md" {
			t.Fatalf("unexpected search payload: %+v", searchPayload)
		}
		response, body = get(t, baseURL+"/api/search/file_name=hello/current_dir=folder")
		if response.StatusCode != 200 || decodeJSON[model.SearchResponse](t, body).Count != 1 {
			t.Fatalf("legacy search: %d %s", response.StatusCode, body)
		}
	})
}

func TestHonorsIfRangeWhenMediaRetriesWithWeakETag(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		content := []byte("0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ!!")
		if err := os.WriteFile(filepath.Join(f.paths.FilesDir, "folder", "media.mp4"), content, 0o644); err != nil {
			t.Fatal(err)
		}
		fileURL := baseURL + "/files/folder/media.mp4?raw=1"
		initial, _ := get(t, fileURL)
		etag := initial.Header.Get("ETag")
		lastModified := initial.Header.Get("Last-Modified")
		if !strings.HasPrefix(etag, "W/\"") || lastModified == "" {
			t.Fatalf("missing validators: etag=%q last-modified=%q", etag, lastModified)
		}

		cases := []struct {
			name       string
			ifRange    string
			wantStatus int
			wantBody   string
		}{
			{name: "weak etag", ifRange: etag, wantStatus: http.StatusPartialContent, wantBody: string(content[8:16])},
			{name: "stale etag", ifRange: `W/"stale"`, wantStatus: http.StatusOK, wantBody: string(content)},
			{name: "last modified", ifRange: lastModified, wantStatus: http.StatusPartialContent, wantBody: string(content[8:16])},
			{name: "old date", ifRange: "Thu, 01 Jan 1970 00:00:00 GMT", wantStatus: http.StatusOK, wantBody: string(content)},
		}
		for _, testCase := range cases {
			request, err := http.NewRequest(http.MethodGet, fileURL, nil)
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("Range", "bytes=8-15")
			request.Header.Set("If-Range", testCase.ifRange)
			response, err := http.DefaultClient.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != testCase.wantStatus || string(body) != testCase.wantBody {
				t.Fatalf("%s: status=%d body=%q, want status=%d body=%q", testCase.name, response.StatusCode, body, testCase.wantStatus, testCase.wantBody)
			}
			if testCase.wantStatus == http.StatusPartialContent &&
				response.Header.Get("Content-Range") != "bytes 8-15/64" {
				t.Fatalf("%s: Content-Range=%q", testCase.name, response.Header.Get("Content-Range"))
			}
		}

		request, err := http.NewRequest(http.MethodGet, fileURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("If-None-Match", etag)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusNotModified {
			t.Fatalf("If-None-Match status=%d, want 304", response.StatusCode)
		}
	})
}

func TestSupportsFileAndDirectorySymlinks(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		response, _ := get(t, baseURL+"/api/list-files?path="+url.QueryEscape("../outside"))
		if response.StatusCode != 400 {
			t.Fatalf("traversal status = %d", response.StatusCode)
		}
		if response, _ := get(t, baseURL+"/api/list-files?path=private-files"); response.StatusCode != 403 {
			t.Fatalf("private list status = %d", response.StatusCode)
		}
		if response, _ := get(t, baseURL+"/api/list-files?path=incoming"); response.StatusCode != 403 {
			t.Fatalf("incoming list status = %d", response.StatusCode)
		}

		outsideMedia := filepath.Join(f.rootDir, "outside-clip.mp4")
		outsideMarkdown := filepath.Join(f.rootDir, "outside-note.md")
		outsideDirectory := filepath.Join(f.rootDir, "outside-directory")
		mediaLink := filepath.Join(f.paths.FilesDir, "linked-clip.mp4")
		markdownLink := filepath.Join(f.paths.FilesDir, "linked-note.md")
		directoryLink := filepath.Join(f.paths.FilesDir, "linked-directory")
		brokenLink := filepath.Join(f.paths.FilesDir, "broken.mp4")
		mustWriteFile(t, outsideMedia, "external media")
		mustWriteFile(t, outsideMarkdown, "# External note\n")
		mustMkdirAll(t, outsideDirectory)
		mustWriteFile(t, filepath.Join(outsideDirectory, "hidden.txt"), "hidden")
		mustWriteFile(t, filepath.Join(outsideDirectory, "nested-clip.mp4"), "nested media")
		if err := os.Symlink(outsideMedia, mediaLink); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := os.Symlink(outsideMarkdown, markdownLink); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := os.Symlink(outsideDirectory, directoryLink); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := os.Symlink(filepath.Join(f.rootDir, "missing.mp4"), brokenLink); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}

		response, body := get(t, baseURL+"/api/list-files")
		entries := decodeJSON[[]model.FileEntry](t, body)
		entry := findEntry(entries, "linked-clip.mp4")
		if entry == nil || entry.IsDirectory {
			t.Fatalf("linked file entry missing or wrong: %+v", entry)
		}
		directoryEntry := findEntry(entries, "linked-directory")
		if directoryEntry == nil || !directoryEntry.IsDirectory {
			t.Fatalf("linked directory entry missing or wrong: %+v", directoryEntry)
		}
		if hasEntry(entries, "broken.mp4") {
			t.Fatalf("broken link should be hidden: %+v", entries)
		}

		if response, body := get(t, baseURL+"/files/linked-clip.mp4"); response.StatusCode != 200 || !strings.Contains(body, "<title>SPA</title>") {
			t.Fatalf("media page: %d %q", response.StatusCode, body)
		}
		response, body = get(t, baseURL+"/files/linked-clip.mp4?raw=1")
		if response.StatusCode != 200 || !strings.HasPrefix(response.Header.Get("Content-Type"), "video/mp4") || body != "external media" {
			t.Fatalf("raw media: %d %q %q", response.StatusCode, response.Header.Get("Content-Type"), body)
		}
		response, body = get(t, baseURL+"/api/markdown-content?path=linked-note.md")
		if response.StatusCode != 200 {
			t.Fatalf("markdown status = %d body=%s", response.StatusCode, body)
		}
		markdown := decodeJSON[model.MarkdownResponse](t, body)
		if markdown.Content != "# External note\n" || markdown.Filename != "linked-note.md" || markdown.Path != "linked-note.md" {
			t.Fatalf("unexpected markdown: %+v", markdown)
		}
		response, body = get(t, baseURL+"/api/search?q=linked-clip&dir=")
		if response.StatusCode != 200 || decodeJSON[model.SearchResponse](t, body).Count != 1 {
			t.Fatalf("search symlink: %d %s", response.StatusCode, body)
		}
		if response, body := get(t, baseURL+"/api/list-files?path=linked-directory"); response.StatusCode != 200 || !hasEntry(decodeJSON[[]model.FileEntry](t, body), "hidden.txt") {
			t.Fatalf("directory symlink list: %d %s", response.StatusCode, body)
		}
		response, body = get(t, baseURL+"/api/search?q=nested-clip&dir=linked-directory")
		if response.StatusCode != 200 {
			t.Fatalf("search inside directory symlink: %d %s", response.StatusCode, body)
		}
		searchPayload := decodeJSON[model.SearchResponse](t, body)
		if searchPayload.Count != 1 || searchPayload.Results[0].RelativePath != "linked-directory/nested-clip.mp4" {
			t.Fatalf("unexpected directory symlink search results: %+v", searchPayload)
		}
		response, body = get(t, baseURL+"/files/linked-directory/")
		if response.StatusCode != 200 || !strings.Contains(body, "<title>SPA</title>") {
			t.Fatalf("directory symlink page: %d %q", response.StatusCode, body)
		}
		response, body = get(t, baseURL+"/files/linked-directory/hidden.txt?raw=1")
		if response.StatusCode != 200 || body != "hidden" {
			t.Fatalf("directory symlink raw file: %d %q", response.StatusCode, body)
		}
		response, body = get(t, baseURL+"/files/linked-directory/nested-clip.mp4?raw=1")
		if response.StatusCode != 200 || !strings.HasPrefix(response.Header.Get("Content-Type"), "video/mp4") || body != "nested media" {
			t.Fatalf("directory symlink raw media: %d %q %q", response.StatusCode, response.Header.Get("Content-Type"), body)
		}
		if response, _ := get(t, baseURL+"/files/linked-directory/broken-link?raw=1"); response.StatusCode != 404 {
			t.Fatalf("missing file under directory symlink status = %d", response.StatusCode)
		}
	})
}

func TestUploadsUnicodeFilenamesAndReportsMalformedUploads(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		response, body := upload(t, baseURL, "中文 文件.txt", "upload content", nil)
		if response.StatusCode != 200 {
			t.Fatalf("upload status = %d body=%s", response.StatusCode, body)
		}
		if decodeJSON[model.UploadResponse](t, body).Message != "File uploaded successfully!" {
			t.Fatalf("unexpected message: %s", body)
		}
		entries, err := os.ReadDir(f.paths.IncomingDir)
		if err != nil {
			t.Fatal(err)
		}
		found := ""
		for _, entry := range entries {
			if entry.Name() != "index.html" {
				found = entry.Name()
			}
		}
		if found != "中文 文件.txt" {
			t.Fatalf("uploaded name = %q", found)
		}
		content, err := os.ReadFile(filepath.Join(f.paths.IncomingDir, found))
		if err != nil || string(content) != "upload content" {
			t.Fatalf("uploaded content = %q, err=%v", content, err)
		}

		contentType, payload := multipartPayload(t, "", "", nil, false)
		request, _ := http.NewRequest(http.MethodPost, baseURL+"/upload", payload)
		request.Header.Set("Content-Type", contentType)
		malformed, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(malformed.Body)
		_ = malformed.Body.Close()
		if malformed.StatusCode != 400 {
			t.Fatalf("malformed upload status = %d", malformed.StatusCode)
		}
	})
}

func TestUploadsToVisibleDirectoriesAndRenamesCollisions(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		folder := "folder"
		response, body := upload(t, baseURL, "greeting.txt", "hello", &folder)
		if response.StatusCode != 200 {
			t.Fatalf("first upload: %d %s", response.StatusCode, body)
		}
		first := decodeJSON[model.UploadResponse](t, body)
		if first.Message != "File uploaded successfully!" || first.RelativePath != "folder/greeting.txt" || first.URL != "/files/folder/greeting.txt" {
			t.Fatalf("unexpected first response: %+v", first)
		}
		contents, _ := os.ReadFile(filepath.Join(f.paths.FilesDir, "folder", "greeting.txt"))
		if string(contents) != "hello" {
			t.Fatalf("first content = %q", contents)
		}

		response, body = upload(t, baseURL, "greeting.txt", "again", &folder)
		if response.StatusCode != 200 {
			t.Fatalf("second upload: %d %s", response.StatusCode, body)
		}
		if decodeJSON[model.UploadResponse](t, body).RelativePath != "folder/greeting (1).txt" {
			t.Fatalf("collision name not applied: %s", body)
		}
		contents, _ = os.ReadFile(filepath.Join(f.paths.FilesDir, "folder", "greeting.txt"))
		if string(contents) != "hello" {
			t.Fatalf("original was overwritten: %q", contents)
		}

		nestedDestination := "sub dir/中文"
		response, body = upload(t, baseURL, "中文 文件.bin", "bytes", &nestedDestination)
		if response.StatusCode != 200 {
			t.Fatalf("nested upload: %d %s", response.StatusCode, body)
		}
		nested := decodeJSON[model.UploadResponse](t, body)
		if nested.RelativePath != "sub dir/中文/中文 文件.bin" {
			t.Fatalf("nested relativePath = %q", nested.RelativePath)
		}
		wantURL := "/files/sub%20dir/%E4%B8%AD%E6%96%87/%E4%B8%AD%E6%96%87%20%E6%96%87%E4%BB%B6.bin"
		if nested.URL != wantURL {
			t.Fatalf("nested url = %q, want %q", nested.URL, wantURL)
		}
		contents, _ = os.ReadFile(filepath.Join(f.paths.FilesDir, "sub dir", "中文", "中文 文件.bin"))
		if string(contents) != "bytes" {
			t.Fatalf("nested content = %q", contents)
		}

		rootDestination := "."
		response, body = upload(t, baseURL, "root-file.txt", "top", &rootDestination)
		if response.StatusCode != 200 || decodeJSON[model.UploadResponse](t, body).RelativePath != "root-file.txt" {
			t.Fatalf("root upload: %d %s", response.StatusCode, body)
		}

		emptyDestination := ""
		response, body = upload(t, baseURL, "inbox-only.txt", "hidden", &emptyDestination)
		if response.StatusCode != 200 {
			t.Fatalf("inbox upload: %d %s", response.StatusCode, body)
		}
		inboxPayload := decodeJSON[map[string]any](t, body)
		if _, exists := inboxPayload["relativePath"]; exists {
			t.Fatalf("inbox response must not include relativePath: %s", body)
		}

		response, body = get(t, baseURL+"/api/list-files?path=folder")
		names := sortedNames(decodeJSON[[]model.FileEntry](t, body))
		wantNames := []string{"clip.mp4", "custom", "greeting (1).txt", "greeting.txt", "hello world.md", "note.txt"}
		if response.StatusCode != 200 || !equalStrings(names, wantNames) {
			t.Fatalf("folder listing = %v", names)
		}
	})
}

func TestRejectsTraversalProtectedAndHiddenUploadDestinations(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		if err := os.Symlink(f.rootDir, filepath.Join(f.paths.FilesDir, "link-out")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		invalidDestinations := []string{
			"../escape",
			"a/../../escape",
			"incoming",
			"incoming/sub",
			"private-files",
			"private-files/sub",
			".hidden/sub",
			"sub/.hidden",
			"link-out/outside",
		}
		for _, destination := range invalidDestinations {
			response, body := upload(t, baseURL, "rejected.txt", "nope", &destination)
			if response.StatusCode != 400 {
				t.Fatalf("destination %q status = %d body=%s", destination, response.StatusCode, body)
			}
			if decodeJSON[map[string]string](t, body)["error"] != "Invalid upload destination" {
				t.Fatalf("destination %q error = %s", destination, body)
			}
		}
		entries, _ := os.ReadDir(f.paths.IncomingDir)
		for _, entry := range entries {
			if entry.Name() != "index.html" {
				t.Fatalf("rejected upload lingered in staging: %s", entry.Name())
			}
		}
		if _, err := os.Stat(filepath.Join(f.paths.FilesDir, "escape")); err == nil {
			t.Fatal("escaped upload destination was created")
		}
	})
}

func TestCreatesVisibleDirectoriesThroughMkdirAPI(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		response, body := postJSON(t, baseURL, "/api/mkdir", `{"path":"a/b c"}`)
		if response.StatusCode != 200 {
			t.Fatalf("mkdir status = %d body=%s", response.StatusCode, body)
		}
		created := decodeJSON[model.MkdirResponse](t, body)
		if !created.Created || created.RelativePath != "a/b c" {
			t.Fatalf("unexpected mkdir response: %+v", created)
		}
		if info, err := os.Stat(filepath.Join(f.paths.FilesDir, "a", "b c")); err != nil || !info.IsDir() {
			t.Fatalf("directory not created: %v", err)
		}
		response, body = postJSON(t, baseURL, "/api/mkdir", `{"path":"a/b c"}`)
		if response.StatusCode != 200 || decodeJSON[model.MkdirResponse](t, body).Created {
			t.Fatalf("existing directory response: %d %s", response.StatusCode, body)
		}
		response, body = postJSON(t, baseURL, "/api/mkdir", `{"path":"folder/custom"}`)
		if response.StatusCode != 200 || decodeJSON[model.MkdirResponse](t, body).Created {
			t.Fatalf("pre-existing directory response: %d %s", response.StatusCode, body)
		}
		for _, rejectedPath := range []string{
			"incoming", "incoming/sub", "private-files", ".cache", "a/.hidden", "../escape", "", ".", "/",
		} {
			payload, _ := json.Marshal(map[string]string{"path": rejectedPath})
			response, body := postJSON(t, baseURL, "/api/mkdir", string(payload))
			if response.StatusCode != 400 {
				t.Fatalf("path %q status = %d body=%s", rejectedPath, response.StatusCode, body)
			}
		}
		if response, _ := postJSON(t, baseURL, "/api/mkdir", `{}`); response.StatusCode != 400 {
			t.Fatalf("missing path status = %d", response.StatusCode)
		}
		if response, _ := postJSON(t, baseURL, "/api/mkdir", `{"path":42}`); response.StatusCode != 400 {
			t.Fatalf("numeric path status = %d", response.StatusCode)
		}
		_, body = get(t, baseURL+"/api/list-files")
		if !hasEntry(decodeJSON[[]model.FileEntry](t, body), "a") {
			t.Fatalf("created directory not listed: %s", body)
		}
	})
}

func TestKeepsApi404SeparateFromSpaFallback(t *testing.T) {
	withServer(t, nil, func(baseURL string, _ *fixture) {
		response, body := get(t, baseURL+"/api/does-not-exist")
		if response.StatusCode != 404 || decodeJSON[map[string]string](t, body)["error"] != "API endpoint not found" {
			t.Fatalf("api 404: %d %s", response.StatusCode, body)
		}
		response, body = get(t, baseURL+"/client/deep/link")
		if response.StatusCode != 200 || !strings.Contains(body, "<title>SPA</title>") {
			t.Fatalf("spa fallback: %d %q", response.StatusCode, body)
		}
	})
}

func TestReportsEffectiveFeatureFlagsWithoutCaching(t *testing.T) {
	withServer(t, func(features *model.Features) {
		features.Upload = false
		features.PrivateFiles = false
		features.HomePage = false
	}, func(baseURL string, _ *fixture) {
		response, body := get(t, baseURL+"/api/features")
		if response.StatusCode != 200 || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("features response: %d cache=%q", response.StatusCode, response.Header.Get("Cache-Control"))
		}
		want := `{"upload":false,"privateFiles":false,"homePage":false,"publicTrafficLimits":false}`
		if body != want {
			t.Fatalf("features body = %s, want %s", body, want)
		}
	})
}

func TestLeavesPublicTrafficUnrestrictedWhenDisabled(t *testing.T) {
	withServer(t, nil, func(baseURL string, _ *fixture) {
		const total = 25
		var waitGroup sync.WaitGroup
		results := make(chan *http.Response, total)
		for index := 0; index < total; index++ {
			waitGroup.Add(1)
			go func() {
				defer waitGroup.Done()
				response, err := http.Get(baseURL + "/files/folder/note.txt?raw=1")
				if err != nil {
					results <- nil
					return
				}
				_, _ = io.ReadAll(response.Body)
				_ = response.Body.Close()
				results <- response
			}()
		}
		waitGroup.Wait()
		close(results)
		for response := range results {
			if response == nil || response.StatusCode != 200 {
				t.Fatalf("unexpected response: %+v", response)
			}
			if response.Header.Get("X-Robots-Tag") != "" {
				t.Fatalf("X-Robots-Tag should not be present when disabled")
			}
		}
	})
}

func TestLimitsRepeatedContentAndSearchRequestsInPublicTrafficMode(t *testing.T) {
	withServer(t, func(features *model.Features) { features.PublicTrafficLimits = true }, func(baseURL string, _ *fixture) {
		const total = 25
		type result struct {
			status int
			header http.Header
			body   string
		}
		var waitGroup sync.WaitGroup
		results := make(chan result, total)
		for index := 0; index < total; index++ {
			waitGroup.Add(1)
			go func() {
				defer waitGroup.Done()
				response, err := http.Get(baseURL + "/files/folder/note.txt?raw=1")
				if err != nil {
					results <- result{status: -1}
					return
				}
				body, _ := io.ReadAll(response.Body)
				_ = response.Body.Close()
				results <- result{status: response.StatusCode, header: response.Header, body: string(body)}
			}()
		}
		waitGroup.Wait()
		close(results)
		limitedCount := 0
		for item := range results {
			if item.status == 429 {
				limitedCount++
				if item.header.Get("Retry-After") != "60" ||
					item.header.Get("X-Robots-Tag") != "noindex, nofollow" ||
					item.body != `{"error":"Too many requests"}` {
					t.Fatalf("unexpected limited response: %+v", item)
				}
			}
		}
		if limitedCount == 0 {
			t.Fatal("expected at least one 429 response")
		}
	})

	withServer(t, func(features *model.Features) { features.PublicTrafficLimits = true }, func(baseURL string, _ *fixture) {
		urls := []string{
			"/api/search?q=hello",
			"/api/search/file_name=hello/current_dir=folder",
			"/api/search?q=hello",
			"/api/search/file_name=hello/current_dir=folder",
		}
		limited := 0
		for _, path := range urls {
			response, _ := get(t, baseURL+path)
			if response.StatusCode == 429 {
				limited++
			}
		}
		if limited != 1 {
			t.Fatalf("limited responses = %d, want 1", limited)
		}
	})
}

func TestMarksLargeFilesAndMarkdownForProxySpeedLimiting(t *testing.T) {
	withServer(t, func(features *model.Features) { features.PublicTrafficLimits = true }, func(baseURL string, f *fixture) {
		if err := os.WriteFile(filepath.Join(f.paths.FilesDir, "folder", "large.bin"), make([]byte, 2*1024*1024), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.paths.FilesDir, "folder", "large.md"), bytes.Repeat([]byte("x"), 2*1024*1024), 0o644); err != nil {
			t.Fatal(err)
		}

		request, _ := http.NewRequest(http.MethodGet, baseURL+"/files/folder/large.bin?raw=1", nil)
		request.Header.Set("Range", "bytes=0-15")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if response.StatusCode != 206 ||
			response.Header.Get("Content-Range") != "bytes 0-15/2097152" ||
			response.Header.Get("X-Accel-Limit-Rate") != "524288" ||
			response.Header.Get("X-Accel-Buffering") != "yes" ||
			len(body) != 16 {
			t.Fatalf("range response: %d headers=%v bytes=%d", response.StatusCode, response.Header, len(body))
		}

		rangeRequest, _ := http.NewRequest(http.MethodGet, baseURL+"/files/folder/large.bin?raw=1", nil)
		rangeRequest.Header.Set("Range", "bytes=999999999-")
		rangeResponse, err := http.DefaultClient.Do(rangeRequest)
		if err != nil {
			t.Fatal(err)
		}
		rangeBody, _ := io.ReadAll(rangeResponse.Body)
		_ = rangeResponse.Body.Close()
		if rangeResponse.StatusCode != 416 ||
			string(rangeBody) != `{"error":"Range Not Satisfiable"}` ||
			rangeResponse.Header.Get("Content-Range") != "bytes */2097152" ||
			rangeResponse.Header.Get("Accept-Ranges") != "bytes" ||
			rangeResponse.Header.Get("Cache-Control") != "public, max-age=0" ||
			rangeResponse.Header.Get("Content-Type") != "application/octet-stream; charset=utf-8" ||
			rangeResponse.Header.Get("ETag") == "" ||
			rangeResponse.Header.Get("Last-Modified") == "" {
			t.Fatalf("unsatisfiable range response: %d headers=%v body=%q", rangeResponse.StatusCode, rangeResponse.Header, rangeBody)
		}

		response, bodyText := get(t, baseURL+"/api/markdown-content?path=folder/large.md")
		if response.StatusCode != 200 ||
			response.Header.Get("X-Accel-Limit-Rate") != "524288" ||
			response.Header.Get("X-Accel-Buffering") != "yes" ||
			len(bodyText) < 2*1024*1024 {
			t.Fatalf("markdown response: %d headers=%v len=%d", response.StatusCode, response.Header, len(bodyText))
		}

		response, bodyText = get(t, baseURL+"/files/folder/large.md")
		if response.Header.Get("X-Accel-Limit-Rate") != "" || response.Header.Get("X-Accel-Buffering") != "" {
			t.Fatalf("SPA shell must not carry transfer limit headers: %v", response.Header)
		}
		if response.StatusCode != 200 || !strings.Contains(bodyText, "<title>SPA</title>") {
			t.Fatalf("large.md page: %d", response.StatusCode)
		}
	})

	withServer(t, nil, func(baseURL string, f *fixture) {
		if err := os.WriteFile(filepath.Join(f.paths.FilesDir, "folder", "large.bin"), make([]byte, 2*1024*1024), 0o644); err != nil {
			t.Fatal(err)
		}
		request, _ := http.NewRequest(http.MethodGet, baseURL+"/files/folder/large.bin?raw=1", nil)
		request.Header.Set("Range", "bytes=0-15")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(response.Body)
		_ = response.Body.Close()
		if response.StatusCode != 206 ||
			response.Header.Get("X-Accel-Limit-Rate") != "" ||
			response.Header.Get("X-Robots-Tag") != "" {
			t.Fatalf("unrestricted large response: %d headers=%v", response.StatusCode, response.Header)
		}
	})
}

func TestRejectsUploadsAndMkdirBeforeWritingWhenUploadsDisabled(t *testing.T) {
	withServer(t, func(features *model.Features) { features.Upload = false }, func(baseURL string, f *fixture) {
		before, _ := os.ReadDir(f.paths.IncomingDir)
		destination := "."
		response, body := upload(t, baseURL, "blocked.txt", "content", &destination)
		if response.StatusCode != 403 || decodeJSON[map[string]string](t, body)["error"] != "Uploads are disabled" {
			t.Fatalf("upload disabled: %d %s", response.StatusCode, body)
		}
		after, _ := os.ReadDir(f.paths.IncomingDir)
		if len(before) != len(after) {
			t.Fatalf("staging directory changed: before=%d after=%d", len(before), len(after))
		}
		if _, err := os.Stat(filepath.Join(f.paths.FilesDir, "blocked.txt")); err == nil {
			t.Fatal("blocked upload was written")
		}
		response, body = postJSON(t, baseURL, "/api/mkdir", `{"path":"blocked-folder"}`)
		if response.StatusCode != 403 || decodeJSON[map[string]string](t, body)["error"] != "Uploads are disabled" {
			t.Fatalf("mkdir disabled: %d %s", response.StatusCode, body)
		}
		if _, err := os.Stat(filepath.Join(f.paths.FilesDir, "blocked-folder")); err == nil {
			t.Fatal("blocked directory was created")
		}
	})
}

func TestBlocksDirectPrivateFilesWhileKeepingThemHiddenOnDisk(t *testing.T) {
	withServer(t, func(features *model.Features) { features.PrivateFiles = false }, func(baseURL string, f *fixture) {
		mustWriteFile(t, filepath.Join(f.paths.PrivateDir, "note.md"), "# Secret")
		mustWriteFile(t, filepath.Join(f.paths.PrivateDir, "clip.mp4"), "video")
		blockedURLs := []string{
			"/files/private-files/secret.txt",
			"/files/private-files/secret.txt?raw=1",
			"/files/private-files/note.md",
			"/files/private-files/note.md?raw=1",
			"/files/private-files/clip.mp4",
			"/files/private-files/clip.mp4?raw=1",
			"/files/private-files/",
		}
		for _, target := range blockedURLs {
			response, body := get(t, baseURL+target)
			if response.StatusCode != 403 || decodeJSON[map[string]string](t, body)["error"] != "Access denied" {
				t.Fatalf("url %s: %d %s", target, response.StatusCode, body)
			}
		}
		response, body := get(t, baseURL+"/api/markdown-content?path=private-files/note.md")
		if response.StatusCode != 403 || decodeJSON[map[string]string](t, body)["error"] != "Access denied" {
			t.Fatalf("markdown private: %d %s", response.StatusCode, body)
		}
		if response, _ := get(t, baseURL+"/api/list-files?path=private-files"); response.StatusCode != 403 {
			t.Fatalf("private list status = %d", response.StatusCode)
		}
		response, body = get(t, baseURL+"/api/search?q=secret&dir=private-files")
		if response.StatusCode != 200 || decodeJSON[map[string]string](t, body)["error"] != "Invalid search path" {
			t.Fatalf("private search: %d %s", response.StatusCode, body)
		}
		contents, _ := os.ReadFile(filepath.Join(f.paths.PrivateDir, "secret.txt"))
		if string(contents) != "secret" {
			t.Fatalf("private file changed: %q", contents)
		}
		if response, _ := get(t, baseURL+"/files/folder/note.txt"); response.StatusCode != 200 {
			t.Fatalf("regular file status = %d", response.StatusCode)
		}
	})
}

func TestBlocksSymlinkAliasesIntoDisabledPrivateFiles(t *testing.T) {
	withServer(t, func(features *model.Features) { features.PrivateFiles = false }, func(baseURL string, f *fixture) {
		fileAlias := filepath.Join(f.paths.FilesDir, "secret-alias.txt")
		markdownAlias := filepath.Join(f.paths.FilesDir, "secret-alias.md")
		directoryAlias := filepath.Join(f.paths.FilesDir, "private-alias")
		mustWriteFile(t, filepath.Join(f.paths.PrivateDir, "secret.md"), "# Secret")
		if err := os.Symlink(filepath.Join(f.paths.PrivateDir, "secret.txt"), fileAlias); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := os.Symlink(filepath.Join(f.paths.PrivateDir, "secret.md"), markdownAlias); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := os.Symlink(f.paths.PrivateDir, directoryAlias); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if response, _ := get(t, baseURL+"/files/secret-alias.txt?raw=1"); response.StatusCode != 404 {
			t.Fatalf("file alias status = %d", response.StatusCode)
		}
		if response, _ := get(t, baseURL+"/api/markdown-content?path=secret-alias.md"); response.StatusCode != 404 {
			t.Fatalf("markdown alias status = %d", response.StatusCode)
		}
		if response, _ := get(t, baseURL+"/files/private-alias/"); response.StatusCode != 404 {
			t.Fatalf("directory alias status = %d", response.StatusCode)
		}
		if response, _ := get(t, baseURL+"/files/private-alias/secret.txt?raw=1"); response.StatusCode != 404 {
			t.Fatalf("alias child status = %d", response.StatusCode)
		}
		if response, _ := get(t, baseURL+"/api/list-files?path=private-alias"); response.StatusCode != 403 {
			t.Fatalf("alias list status = %d", response.StatusCode)
		}
		_, body := get(t, baseURL+"/api/list-files")
		for _, entry := range decodeJSON[[]model.FileEntry](t, body) {
			if strings.Contains(entry.Name, "alias") {
				t.Fatalf("listing exposed alias %q", entry.Name)
			}
		}
		_, body = get(t, baseURL+"/api/search?q=secret-alias&dir=")
		if decodeJSON[model.SearchResponse](t, body).Count != 0 {
			t.Fatalf("search exposed aliases: %s", body)
		}
	})
}

func TestHidesSymlinkAliasesIntoPrivateFilesWhileEnabled(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		fileAlias := filepath.Join(f.paths.FilesDir, "secret-alias.txt")
		directoryAlias := filepath.Join(f.paths.FilesDir, "private-alias")
		mustWriteFile(t, filepath.Join(f.paths.PrivateDir, "secret.txt"), "secret")
		if err := os.Symlink(filepath.Join(f.paths.PrivateDir, "secret.txt"), fileAlias); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := os.Symlink(f.paths.PrivateDir, directoryAlias); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		_, body := get(t, baseURL+"/api/list-files")
		for _, entry := range decodeJSON[[]model.FileEntry](t, body) {
			if strings.Contains(entry.Name, "alias") {
				t.Fatalf("listing exposed private alias %q", entry.Name)
			}
		}
		if response, _ := get(t, baseURL+"/api/list-files?path=private-alias"); response.StatusCode != 403 {
			t.Fatalf("private directory alias list status = %d", response.StatusCode)
		}
		_, body = get(t, baseURL+"/api/search?q=secret-alias&dir=")
		if decodeJSON[model.SearchResponse](t, body).Count != 0 {
			t.Fatalf("search exposed private aliases: %s", body)
		}
		if response, body := get(t, baseURL+"/files/secret-alias.txt?raw=1"); response.StatusCode != 200 || body != "secret" {
			t.Fatalf("direct private alias raw file: %d %q", response.StatusCode, body)
		}
	})
}

func TestRedirectsRootToFilesWhenHomePageDisabled(t *testing.T) {
	withServer(t, func(features *model.Features) { features.HomePage = false }, func(baseURL string, f *fixture) {
		mustWriteFile(t, filepath.Join(f.paths.FilesDir, "index.html"), "<title>Custom root</title>")
		client := &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		}}
		response, err := client.Get(baseURL + "/")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.ReadAll(response.Body)
		_ = response.Body.Close()
		if response.StatusCode != 302 || response.Header.Get("Location") != "/files/" {
			t.Fatalf("root redirect: %d location=%q", response.StatusCode, response.Header.Get("Location"))
		}
		response, body := get(t, baseURL+"/files/")
		if response.StatusCode != 200 || !strings.Contains(body, "Custom root") {
			t.Fatalf("files root: %d %q", response.StatusCode, body)
		}
		response, body = get(t, baseURL+"/api/missing")
		if response.StatusCode != 404 || decodeJSON[map[string]string](t, body)["error"] != "API endpoint not found" {
			t.Fatalf("missing api: %d %s", response.StatusCode, body)
		}
	})
}

func TestServesPathsThroughDotDirectoriesAndDirectDotFiles(t *testing.T) {
	rootDir := t.TempDir()
	homeDir := filepath.Join(rootDir, ".home")
	publicDir := filepath.Join(homeDir, ".local", "stream-file-server", "public")
	filesDir := filepath.Join(homeDir, ".local", "stream-file-server", "files")
	mustMkdirAll(t, filepath.Join(publicDir, "assets"))
	mustMkdirAll(t, filesDir)
	mustWriteFile(t, filepath.Join(publicDir, "index.html"), "<!doctype html><title>SPA</title>")
	mustWriteFile(t, filepath.Join(publicDir, "404-index.html"), "<!doctype html><title>404</title>")
	mustWriteFile(t, filepath.Join(publicDir, "assets", "app.js"), "console.log(\"app\");\n")
	mustWriteFile(t, filepath.Join(filesDir, ".hidden"), "hidden")
	mustWriteFile(t, filepath.Join(filesDir, "note.txt"), "plain text")
	runtime := model.RuntimeConfig{
		Server:   model.ServerConfig{Host: "127.0.0.1", Port: 0},
		Features: defaultFeatures(),
		Paths: model.RuntimePaths{
			DataRoot:       homeDir,
			PublicDir:      publicDir,
			PublicEmbedded: false,
			FilesDir:       filesDir,
			IncomingDir:    filepath.Join(filesDir, "incoming"),
			PrivateDir:     filepath.Join(filesDir, "private-files"),
			SpaShellPath:   filepath.Join(publicDir, "index.html"),
			NotFoundPath:   filepath.Join(publicDir, "404-index.html"),
		},
		ConfigPath: filepath.Join(homeDir, ".config", "stream-file-server", "config.yaml"),
	}
	if err := config.EnsureRuntimeDirectories(runtime); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(runtime))
	defer server.Close()
	baseURL := server.URL

	if response, body := get(t, baseURL+"/client/deep/link"); response.StatusCode != 200 || !strings.Contains(body, "<title>SPA</title>") {
		t.Fatalf("spa: %d %q", response.StatusCode, body)
	}
	if response, body := get(t, baseURL+"/files/missing.txt"); response.StatusCode != 404 || !strings.Contains(body, "<title>404</title>") {
		t.Fatalf("not found: %d %q", response.StatusCode, body)
	}
	if response, body := get(t, baseURL+"/files/note.txt?raw=1"); response.StatusCode != 200 || body != "plain text" {
		t.Fatalf("raw: %d %q", response.StatusCode, body)
	}
	if response, body := get(t, baseURL+"/files/.hidden"); response.StatusCode != 200 || body != "hidden" {
		t.Fatalf("dot file: %d %q", response.StatusCode, body)
	}
	if response, body := get(t, baseURL+"/assets/app.js"); response.StatusCode != 200 || body != "console.log(\"app\");\n" {
		t.Fatalf("asset: %d %q", response.StatusCode, body)
	}
}
