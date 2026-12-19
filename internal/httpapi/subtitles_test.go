package httpapi_test

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lihaozhe013/streamfile-server-go/internal/model"
	"github.com/lihaozhe013/streamfile-server-go/internal/subtitles"
)

func subtitleURL(baseURL, relativePath, encoding string) string {
	values := url.Values{}
	values.Set("path", relativePath)
	values.Set("encoding", encoding)
	return baseURL + "/api/subtitle-vtt?" + values.Encode()
}

func doRequest(t *testing.T, method, target string) (*http.Response, string) {
	t.Helper()
	request, err := http.NewRequest(method, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return response, string(body)
}

func TestSubtitleConvertsUTF8SrtToSafeWebVTTAndValidatesHead(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		content := "\uFEFF1\r\n00:00:01,000 --> 00:00:02,500\r\n<i>Hello</i> & bye\r\nSecond line\r\n\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\n<script>alert(1)</script>\r\n"
		mustWriteFile(t, filepath.Join(f.paths.FilesDir, "folder", "movie.srt"), content)
		target := subtitleURL(baseURL, "folder/movie.srt", "auto")

		head, headBody := doRequest(t, http.MethodHead, target)
		if head.StatusCode != 200 || !strings.HasPrefix(head.Header.Get("Content-Type"), "text/vtt") || headBody != "" {
			t.Fatalf("HEAD: %d type=%q body=%q", head.StatusCode, head.Header.Get("Content-Type"), headBody)
		}

		response, body := get(t, target)
		if response.StatusCode != 200 || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("GET: %d cache=%q body=%s", response.StatusCode, response.Header.Get("Cache-Control"), body)
		}
		want := "WEBVTT\n\n00:00:01.000 --> 00:00:02.500\n<i>Hello</i> &amp; bye\nSecond line\n\n00:00:03.000 --> 00:00:04.000\n&lt;script&gt;alert(1)&lt;/script&gt;\n"
		if body != want {
			t.Fatalf("VTT mismatch:\n got: %q\nwant: %q", body, want)
		}
	})
}

func TestSubtitleFallsBackToGB18030AndAllowsExplicitEncoding(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		var payload bytes.Buffer
		payload.WriteString("1\r\n00:00:01,000 --> 00:00:02,000\r\n")
		payload.Write([]byte{0xc4, 0xe3, 0xba, 0xc3})
		payload.WriteString("\r\n")
		path := filepath.Join(f.paths.FilesDir, "folder", "中文.srt")
		if err := os.WriteFile(path, payload.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		relative := "folder/中文.srt"
		if _, body := get(t, subtitleURL(baseURL, relative, "auto")); !strings.Contains(body, "你好") {
			t.Fatalf("auto decode failed: %s", body)
		}
		if _, body := get(t, subtitleURL(baseURL, relative, "gb18030")); !strings.Contains(body, "你好") {
			t.Fatalf("explicit GB18030 decode failed: %s", body)
		}
		response, body := get(t, subtitleURL(baseURL, relative, "utf-8"))
		if response.StatusCode != 422 || body != `{"error":"Invalid subtitle file or encoding"}` {
			t.Fatalf("wrong encoding: %d %s", response.StatusCode, body)
		}
	})
}

func TestSubtitleRejectsInvalidRequestsMalformedCuesAndOversizedFiles(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		mustWriteFile(t, filepath.Join(f.paths.FilesDir, "folder", "bad.srt"), "not an SRT file")
		largePath := filepath.Join(f.paths.FilesDir, "folder", "large.srt")
		if err := os.WriteFile(largePath, bytes.Repeat([]byte("A"), subtitles.MaxSubtitleBytes+1), 0o644); err != nil {
			t.Fatal(err)
		}
		if response, _ := get(t, baseURL+"/api/subtitle-vtt"); response.StatusCode != 400 {
			t.Fatalf("missing params status = %d", response.StatusCode)
		}
		if response, _ := get(t, subtitleURL(baseURL, "../escape.srt", "auto")); response.StatusCode != 400 {
			t.Fatalf("traversal status = %d", response.StatusCode)
		}
		if response, _ := get(t, subtitleURL(baseURL, "folder/movie.txt", "auto")); response.StatusCode != 400 {
			t.Fatalf("non-srt status = %d", response.StatusCode)
		}
		if response, _ := get(t, subtitleURL(baseURL, "folder/bad.srt", "latin1")); response.StatusCode != 400 {
			t.Fatalf("invalid encoding status = %d", response.StatusCode)
		}
		if response, _ := get(t, subtitleURL(baseURL, "folder/bad.srt", "")); response.StatusCode != 400 {
			t.Fatalf("empty encoding status = %d", response.StatusCode)
		}
		if response, _ := get(t, subtitleURL(baseURL, "folder/missing.srt", "auto")); response.StatusCode != 404 {
			t.Fatalf("missing file status = %d", response.StatusCode)
		}
		response, body := get(t, subtitleURL(baseURL, "folder/bad.srt", "auto"))
		if response.StatusCode != 422 ||
			!strings.HasPrefix(response.Header.Get("Content-Type"), "application/json") ||
			body != `{"error":"Invalid subtitle file or encoding"}` {
			t.Fatalf("invalid cue: %d type=%q body=%s", response.StatusCode, response.Header.Get("Content-Type"), body)
		}
		if response, _ := doRequest(t, http.MethodHead, subtitleURL(baseURL, "folder/bad.srt", "auto")); response.StatusCode != 422 {
			t.Fatalf("HEAD invalid cue status = %d", response.StatusCode)
		}
		if response, _ := get(t, subtitleURL(baseURL, "folder/large.srt", "auto")); response.StatusCode != 413 {
			t.Fatalf("large file status = %d", response.StatusCode)
		}
	})
}

func TestSubtitlePreservesIncomingAndPrivateAccessRules(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		content := "1\n00:00:01,000 --> 00:00:02,000\nHello\n"
		mustWriteFile(t, filepath.Join(f.paths.IncomingDir, "hidden.srt"), content)
		mustWriteFile(t, filepath.Join(f.paths.PrivateDir, "secret.srt"), content)
		if response, _ := get(t, subtitleURL(baseURL, "incoming/hidden.srt", "auto")); response.StatusCode != 403 {
			t.Fatalf("incoming status = %d", response.StatusCode)
		}
		if response, body := get(t, subtitleURL(baseURL, "private-files/secret.srt", "auto")); response.StatusCode != 200 || !strings.Contains(body, "Hello") {
			t.Fatalf("private enabled: %d body=%s", response.StatusCode, body)
		}
		if response, _ := get(t, baseURL+"/api/list-files?path=private-files"); response.StatusCode != 403 {
			t.Fatalf("private list status = %d", response.StatusCode)
		}
	})
	withServer(t, func(features *model.Features) { features.PrivateFiles = false }, func(baseURL string, f *fixture) {
		mustWriteFile(t, filepath.Join(f.paths.PrivateDir, "secret.srt"), "1\n00:00:01,000 --> 00:00:02,000\nHello\n")
		response, body := get(t, subtitleURL(baseURL, "private-files/secret.srt", "auto"))
		if response.StatusCode != 403 || decodeJSON[map[string]string](t, body)["error"] != "Access denied" {
			t.Fatalf("private disabled: %d %s", response.StatusCode, body)
		}
	})
}

func TestSubtitleSupportsSymlinksAndBlocksProtectedTargets(t *testing.T) {
	withServer(t, nil, func(baseURL string, f *fixture) {
		outsideDir := t.TempDir()
		outsideFile := filepath.Join(outsideDir, "external.srt")
		mustWriteFile(t, outsideFile, "1\n00:00:01,000 --> 00:00:02,000\nExternal\n")
		mustWriteFile(t, filepath.Join(f.paths.IncomingDir, "hidden.srt"), "1\n00:00:01,000 --> 00:00:02,000\nHidden\n")
		if err := os.Symlink(outsideFile, filepath.Join(f.paths.FilesDir, "folder", "linked.srt")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := os.Symlink(outsideDir, filepath.Join(f.paths.FilesDir, "folder", "linked-dir")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := os.Symlink(filepath.Join(f.paths.IncomingDir, "hidden.srt"), filepath.Join(f.paths.FilesDir, "folder", "blocked.srt")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := os.Symlink(f.paths.IncomingDir, filepath.Join(f.paths.FilesDir, "folder", "linked-incoming")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if response, _ := get(t, subtitleURL(baseURL, "folder/linked.srt", "auto")); response.StatusCode != 200 {
			t.Fatalf("file symlink status = %d", response.StatusCode)
		}
		response, body := get(t, subtitleURL(baseURL, "folder/linked-dir/external.srt", "auto"))
		if response.StatusCode != 200 || !strings.Contains(body, "External") {
			t.Fatalf("directory symlink status = %d body=%s", response.StatusCode, body)
		}
		if response, _ := get(t, subtitleURL(baseURL, "folder/blocked.srt", "auto")); response.StatusCode != 404 {
			t.Fatalf("blocked target status = %d", response.StatusCode)
		}
		if response, _ := get(t, subtitleURL(baseURL, "folder/linked-incoming/hidden.srt", "auto")); response.StatusCode != 404 {
			t.Fatalf("directory symlink into incoming status = %d", response.StatusCode)
		}
	})
}

func TestSubtitleCountsAgainstPublicContentLimits(t *testing.T) {
	withServer(t, func(features *model.Features) { features.PublicTrafficLimits = true }, func(baseURL string, f *fixture) {
		mustWriteFile(t, filepath.Join(f.paths.FilesDir, "folder", "movie.srt"), "1\n00:00:01,000 --> 00:00:02,000\nHello\n")
		target := subtitleURL(baseURL, "folder/movie.srt", "auto")
		for index := 0; index < 20; index++ {
			if response, _ := doRequest(t, http.MethodHead, target); response.StatusCode != 200 {
				t.Fatalf("request %d status = %d", index, response.StatusCode)
			}
		}
		response, body := doRequest(t, http.MethodHead, target)
		if response.StatusCode != 429 || response.Header.Get("Retry-After") != "60" || body != "" {
			t.Fatalf("21st request: %d retry=%q body=%q", response.StatusCode, response.Header.Get("Retry-After"), body)
		}
	})
}

func TestSubtitleConversionRejectsNonIncreasingCuesAndSanitizesFormatting(t *testing.T) {
	invalid := "1\n00:00:02,000 --> 00:00:03,000\nA\n\n2\n00:00:01,000 --> 00:00:04,000\nB\n"
	if result := subtitles.ConvertSRTToVTT([]byte(invalid), subtitles.EncodingAuto); result != nil {
		t.Fatalf("non-increasing cue accepted: %q", *result)
	}
	invalidDuration := "1\n00:00:02,000 --> 00:00:02,000\nA\n"
	if result := subtitles.ConvertSRTToVTT([]byte(invalidDuration), subtitles.EncodingAuto); result != nil {
		t.Fatalf("zero-duration cue accepted: %q", *result)
	}
	source := "1\n00:00:01,000 --> 00:00:02,000\n{\\an8}<font color=\"red\">Hi <b>there</b></font> & <u>you</u>\n"
	result := subtitles.ConvertSRTToVTT([]byte(source), subtitles.EncodingAuto)
	if result == nil {
		t.Fatal("valid cue rejected")
	}
	want := "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nHi <b>there</b> &amp; <u>you</u>\n"
	if *result != want {
		t.Fatalf("sanitized cue = %q, want %q", *result, want)
	}
}
