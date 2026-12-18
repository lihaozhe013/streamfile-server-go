package httpapi

import (
	"html"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/lihaozhe013/streamfile-server-go/internal/files"
)

func (app *App) tryPublicAssets(writer *responseWriter, request *http.Request) (bool, error) {
	if app.runtime.Paths.PublicEmbedded {
		return app.tryEmbeddedPublicAssets(writer, request)
	}
	return app.tryDiskPublicAssets(writer, request)
}

func (app *App) tryDiskPublicAssets(writer *responseWriter, request *http.Request) (bool, error) {
	publicDir := app.runtime.Paths.PublicDir
	requestPath := escapedPath(request)

	served, err := app.tryDiskStaticMount(writer, request, requestPath, publicDir)
	if served || err != nil {
		return served, err
	}
	if requestPath == "/public" || strings.HasPrefix(requestPath, "/public/") {
		remaining := strings.TrimPrefix(requestPath, "/public")
		if remaining == "" {
			remaining = "/"
		}
		return app.tryDiskStaticMount(writer, request, remaining, publicDir)
	}
	return false, nil
}

func (app *App) tryDiskStaticMount(writer *responseWriter, request *http.Request, mountPath, publicDir string) (bool, error) {
	decoded, err := url.PathUnescape(mountPath)
	if err != nil || !utf8.ValidString(decoded) || strings.ContainsRune(decoded, '\x00') {
		return false, fail(http.StatusBadRequest, "Invalid asset path")
	}
	if !strings.HasPrefix(decoded, "/") {
		return false, nil
	}
	for _, segment := range strings.Split(decoded, "/") {
		if segment == ".." {
			return false, nil
		}
	}
	normalized := path.Clean(decoded)
	relative := strings.TrimLeft(normalized, "/")
	if relative == "." {
		relative = ""
	}
	for _, segment := range strings.Split(relative, "/") {
		if strings.HasPrefix(segment, ".") && segment != "" {
			return false, nil
		}
	}
	fullPath := filepath.Join(publicDir, filepath.FromSlash(relative))
	if !files.IsWithinDirectory(publicDir, fullPath) {
		return false, nil
	}

	info, err := os.Stat(fullPath)
	if err != nil {
		return false, nil
	}
	if info.IsDir() {
		if !strings.HasSuffix(request.URL.Path, "/") {
			location := request.URL.EscapedPath() + "/"
			if request.URL.RawQuery != "" {
				location += "?" + request.URL.RawQuery
			}
			writer.Header().Set("Location", location)
			body := "<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<title>Redirecting</title>\n</head>\n<body>\n<pre>Redirecting to " +
				html.EscapeString(location) + "</pre>\n</body>\n</html>\n"
			writeBytes(writer, request, http.StatusMovedPermanently, "text/html; charset=UTF-8", []byte(body))
			return true, nil
		}
		indexPath := filepath.Join(fullPath, "index.html")
		indexInfo, err := os.Stat(indexPath)
		if err != nil || !indexInfo.Mode().IsRegular() {
			return false, nil
		}
		return true, app.serveDiskFile(writer, request, indexPath)
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	return true, app.serveDiskFile(writer, request, fullPath)
}

func (app *App) tryEmbeddedPublicAssets(writer *responseWriter, request *http.Request) (bool, error) {
	assets := app.runtime.Assets
	if assets == nil {
		return false, nil
	}
	requestPath := escapedPath(request)
	served, err := app.tryEmbeddedStaticMount(writer, request, requestPath, assets)
	if served || err != nil {
		return served, err
	}
	if requestPath == "/public" || strings.HasPrefix(requestPath, "/public/") {
		remaining := strings.TrimPrefix(requestPath, "/public")
		if remaining == "" {
			remaining = "/"
		}
		return app.tryEmbeddedStaticMount(writer, request, remaining, assets)
	}
	return false, nil
}

func (app *App) tryEmbeddedStaticMount(writer *responseWriter, request *http.Request, mountPath string, assets interface {
	Has(string) bool
	ReadFile(string) ([]byte, error)
}) (bool, error) {
	decoded, err := url.PathUnescape(mountPath)
	if err != nil || !utf8.ValidString(decoded) || strings.ContainsRune(decoded, '\x00') {
		return false, fail(http.StatusBadRequest, "Invalid asset path")
	}
	if !strings.HasPrefix(decoded, "/") {
		return false, fail(http.StatusBadRequest, "Invalid asset path")
	}
	normalized := path.Clean(decoded)
	if strings.Contains(normalized, "..") {
		return false, fail(http.StatusBadRequest, "Invalid asset path")
	}
	relative := strings.TrimLeft(normalized, "/")
	if relative == "." {
		relative = ""
	}

	candidate := ""
	if relative == "" {
		candidate = "index.html"
	} else if assets.Has(relative) {
		candidate = relative
	} else {
		indexCandidate := strings.TrimSuffix(relative, "/") + "/index.html"
		if assets.Has(indexCandidate) {
			candidate = indexCandidate
		}
	}
	if candidate == "" {
		return false, nil
	}
	return true, app.serveEmbeddedAsset(writer, request, http.StatusOK, candidate)
}
