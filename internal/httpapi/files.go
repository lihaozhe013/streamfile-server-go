package httpapi

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lihaozhe013/streamfile-server-go/internal/files"
	"github.com/lihaozhe013/streamfile-server-go/internal/media"
	"github.com/lihaozhe013/streamfile-server-go/internal/traffic"
)

func (app *App) handleFiles(writer *responseWriter, request *http.Request) error {
	rawRelativePath := strings.TrimPrefix(escapedPath(request), "/files")
	relativePath, ok := files.DecodeRoutePath(rawRelativePath)
	if !ok {
		return fail(http.StatusBadRequest, "Invalid file path")
	}

	fullPath, ok := files.ResolveWithinDirectory(app.runtime.Paths.FilesDir, relativePath)
	if !ok {
		return fail(http.StatusForbidden, "Access denied")
	}
	if files.IsIncomingPath(app.runtime.Paths, fullPath) {
		return fail(http.StatusForbidden, "Access denied")
	}
	if !app.runtime.Features.PrivateFiles && files.IsPrivatePath(app.runtime.Paths, fullPath) {
		return fail(http.StatusForbidden, "Access denied")
	}

	stats, err := os.Stat(fullPath)
	if err != nil {
		return app.sendNotFoundPage(writer, request)
	}

	if stats.IsDir() {
		blocked := app.blockedDirectories()
		if !files.IsAccessibleDirectory(app.runtime.Paths.FilesDir, fullPath, blocked) ||
			files.IsIncomingRealPath(app.runtime.Paths, fullPath) ||
			(!app.runtime.Features.PrivateFiles && files.IsPrivateRealPath(app.runtime.Paths, fullPath)) {
			return app.sendNotFoundPage(writer, request)
		}
		customIndexPath := filepath.Join(fullPath, "index.html")
		if files.IsAccessibleFilePath(app.runtime.Paths.FilesDir, customIndexPath, blocked) {
			indexStats, err := os.Stat(customIndexPath)
			if err != nil {
				return err
			}
			return app.sendDataFile(writer, request, customIndexPath, indexStats.Size())
		}
		return app.sendSpaShell(writer, request)
	}

	blocked := []string{app.runtime.Paths.IncomingDir}
	if !app.runtime.Features.PrivateFiles {
		blocked = append(blocked, app.runtime.Paths.PrivateDir)
	}
	if !files.IsAccessibleFilePath(app.runtime.Paths.FilesDir, fullPath, blocked) {
		return app.sendNotFoundPage(writer, request)
	}

	if rawValue, ok := queryString(request, "raw"); ok && rawValue == "1" {
		return app.sendDataFile(writer, request, fullPath, stats.Size())
	}

	extension := strings.ToLower(files.Extname(fullPath))
	if extension == ".md" || media.IsMediaExtension(extension) {
		return app.sendSpaShell(writer, request)
	}
	return app.sendDataFile(writer, request, fullPath, stats.Size())
}

func (app *App) sendDataFile(writer *responseWriter, request *http.Request, filePath string, fileSize int64) error {
	if app.limiter == nil || request.Method == http.MethodHead || fileSize <= traffic.LargeTransferBytes {
		return app.serveDiskFile(writer, request, filePath)
	}
	release, ok := app.limiter.AcquireTransfer(clientAddress(request))
	if !ok {
		app.sendTrafficLimitResponse(writer, request)
		return nil
	}
	defer release()
	writer.Header().Set("X-Accel-Limit-Rate", strconv.Itoa(traffic.ProxyBytesPerSecond))
	writer.Header().Set("X-Accel-Buffering", "yes")
	return app.serveDiskFile(writer, request, filePath)
}

func (app *App) serveDiskFile(writer *responseWriter, request *http.Request, filePath string) error {
	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fail(http.StatusNotFound, "File not found")
	}
	writer.Header().Set("Content-Type", mimeTypeFor(filePath))
	writer.Header().Set("Cache-Control", "public, max-age=0")
	etag := fmt.Sprintf("W/\"%x-%x\"", info.Size(), info.ModTime().UnixMilli())
	lastModified := info.ModTime().UTC().Format(http.TimeFormat)
	writer.Header().Set("ETag", etag)
	originalContentType := writer.Header().Get("Content-Type")
	writer.rangeErrorBody = []byte(`{"error":"Range Not Satisfiable"}`)
	writer.rangeErrorType = originalContentType
	writer.rangeErrorCC = writer.Header().Get("Cache-Control")
	writer.rangeErrorETag = writer.Header().Get("ETag")
	writer.rangeErrorLM = lastModified
	writer.rangeErrorHead = request.Method == http.MethodHead
	defer func() {
		writer.rangeErrorBody = nil
		writer.rangeErrorType = ""
		writer.rangeErrorCC = ""
		writer.rangeErrorETag = ""
		writer.rangeErrorLM = ""
		writer.rangeErrorHead = false
	}()
	rangeRequest := prepareRangeRequest(request, etag, lastModified)
	http.ServeContent(writer, rangeRequest, filepath.Base(filePath), info.ModTime(), file)
	return nil
}

// prepareRangeRequest matches the reference send layer's If-Range behavior.
// http.ServeContent requires a strong ETag match for If-Range, but this server
// intentionally emits weak ETags and Chromium media range retries echo them
// verbatim. Without this normalization those retries fall back to a full 200
// response and large MP4 files (including HEVC) fail to load their tail
// metadata.
func prepareRangeRequest(request *http.Request, etag, lastModified string) *http.Request {
	ifRange := strings.TrimSpace(request.Header.Get("If-Range"))
	if ifRange == "" {
		return request
	}
	cloned := request.Clone(request.Context())
	cloned.Header.Del("If-Range")
	if !ifRangeMatches(ifRange, etag, lastModified) {
		cloned.Header.Del("Range")
	}
	return cloned
}

func ifRangeMatches(ifRange, etag, lastModified string) bool {
	if strings.Contains(ifRange, "\"") {
		return etag != "" && strings.Contains(ifRange, etag)
	}
	ifRangeTime, err := http.ParseTime(ifRange)
	if err != nil {
		return false
	}
	lastModifiedTime, err := http.ParseTime(lastModified)
	if err != nil {
		return false
	}
	return !lastModifiedTime.After(ifRangeTime)
}

func (app *App) sendSpaShell(writer *responseWriter, request *http.Request) error {
	if app.runtime.Paths.PublicEmbedded {
		assets := app.runtime.Assets
		if assets == nil || !assets.Has("index.html") {
			return fmt.Errorf("SPA shell is missing from embedded assets. Run bun run build before starting the production server.")
		}
		return app.serveEmbeddedAsset(writer, request, http.StatusOK, "index.html")
	}
	if _, err := os.Stat(app.runtime.Paths.SpaShellPath); err != nil {
		return fmt.Errorf(
			"SPA shell is missing at %s. Run bun run build before starting the production server.",
			app.runtime.Paths.SpaShellPath,
		)
	}
	return app.serveDiskFile(writer, request, app.runtime.Paths.SpaShellPath)
}

func (app *App) sendNotFoundPage(writer *responseWriter, request *http.Request) error {
	if app.runtime.Paths.PublicEmbedded {
		assets := app.runtime.Assets
		if assets == nil || !assets.Has("404-index.html") {
			return fmt.Errorf("404 page is missing from embedded assets. Run bun run build before starting the production server.")
		}
		return app.serveEmbeddedAsset(writer, request, http.StatusNotFound, "404-index.html")
	}
	path := app.runtime.Paths.NotFoundPath
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if info, err := os.Stat(path); err == nil {
		writer.Header().Set("Cache-Control", "public, max-age=0")
		writer.Header().Set("ETag", fmt.Sprintf("W/\"%x-%x\"", info.Size(), info.ModTime().UnixMilli()))
	}
	writer.Header().Set("Accept-Ranges", "bytes")
	writeBytes(writer, request, http.StatusNotFound, mimeTypeFor(path), data)
	return nil
}

func (app *App) serveEmbeddedAsset(writer *responseWriter, request *http.Request, status int, assetName string) error {
	data, err := app.runtime.Assets.ReadFile(assetName)
	if err != nil {
		return err
	}
	writeBytes(writer, request, status, mimeTypeFor(assetName), data)
	return nil
}

func (app *App) blockedDirectories() []string {
	paths := app.runtime.Paths
	if app.runtime.Features.PrivateFiles {
		return []string{paths.IncomingDir}
	}
	return []string{paths.IncomingDir, paths.PrivateDir}
}
