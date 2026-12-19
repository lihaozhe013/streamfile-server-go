package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/lihaozhe013/streamfile-server-go/internal/files"
	"github.com/lihaozhe013/streamfile-server-go/internal/model"
	"github.com/lihaozhe013/streamfile-server-go/internal/search"
	"github.com/lihaozhe013/streamfile-server-go/internal/traffic"
	"github.com/lihaozhe013/streamfile-server-go/internal/upload"
)

func (app *App) handleFeatures(writer *responseWriter, request *http.Request) error {
	writer.Header().Set("Cache-Control", "no-store")
	return writeJSON(writer, request, http.StatusOK, app.runtime.Features)
}

func (app *App) handleListFiles(writer *responseWriter, request *http.Request) error {
	relativePath := ""
	if value, ok := queryString(request, "path"); ok {
		relativePath = value
	}
	fullPath, ok := files.ResolveWithinDirectory(app.runtime.Paths.FilesDir, relativePath)
	if !ok {
		return fail(http.StatusBadRequest, "Invalid path")
	}
	if files.IsIncomingPath(app.runtime.Paths, fullPath) ||
		files.IsPrivatePath(app.runtime.Paths, fullPath) ||
		files.IsIncomingRealPath(app.runtime.Paths, fullPath) ||
		files.IsPrivateRealPath(app.runtime.Paths, fullPath) {
		return fail(http.StatusForbidden, "Access denied")
	}
	if !files.IsAccessibleDirectory(app.runtime.Paths.FilesDir, fullPath, app.blockedDirectories()) {
		return fail(http.StatusInternalServerError, "Failed to read directory")
	}
	entries, err := files.ListPublicDirectory(fullPath, app.runtime.Paths, app.runtime.Features.PrivateFiles)
	if err != nil {
		return err
	}
	return writeJSON(writer, request, http.StatusOK, entries)
}

func decodeLegacyParam(value string) (string, bool) {
	decoded, err := url.PathUnescape(value)
	if err != nil || !utf8.ValidString(decoded) {
		return "", false
	}
	return decoded, true
}

func (app *App) handleSearch(writer *responseWriter, request *http.Request, legacy []string) error {
	fileName := ""
	hasFileName := false
	if value, ok := queryString(request, "q"); ok {
		fileName = value
		hasFileName = true
	} else if len(legacy) >= 3 {
		decoded, ok := decodeLegacyParam(legacy[1])
		if !ok {
			return fail(http.StatusBadRequest, fmt.Sprintf("Failed to decode param '%s'", legacy[1]))
		}
		fileName = decoded
		hasFileName = true
	}
	if !hasFileName || fileName == "" {
		return fail(http.StatusBadRequest, "file_name parameter is required")
	}

	currentDir := ""
	if value, ok := queryString(request, "dir"); ok {
		currentDir = value
	} else if len(legacy) >= 3 {
		decoded, ok := decodeLegacyParam(legacy[2])
		if !ok {
			return fail(http.StatusBadRequest, fmt.Sprintf("Failed to decode param '%s'", legacy[2]))
		}
		currentDir = decoded
	}

	searchPath, ok := files.ResolveWithinDirectory(app.runtime.Paths.FilesDir, currentDir)
	if !ok {
		return writeJSON(writer, request, http.StatusOK, errorResponse{Error: "Invalid search path"})
	}
	if files.IsIncomingPath(app.runtime.Paths, searchPath) ||
		files.IsPrivatePath(app.runtime.Paths, searchPath) ||
		files.IsIncomingRealPath(app.runtime.Paths, searchPath) ||
		files.IsPrivateRealPath(app.runtime.Paths, searchPath) ||
		!files.IsAccessibleDirectory(app.runtime.Paths.FilesDir, searchPath, app.blockedDirectories()) {
		return writeJSON(writer, request, http.StatusOK, errorResponse{Error: "Invalid search path"})
	}

	results, _ := search.SearchFilesInPath(fileName, searchPath, app.runtime.Paths, app.runtime.Features.PrivateFiles)
	return writeJSON(writer, request, http.StatusOK, model.SearchResponse{
		Query: model.SearchQuery{
			FileName:   fileName,
			CurrentDir: currentDir,
		},
		Results: results,
		Count:   len(results),
	})
}

func (app *App) handleMarkdownContent(writer *responseWriter, request *http.Request) error {
	filePath, ok := queryString(request, "path")
	if !ok || filePath == "" {
		return fail(http.StatusBadRequest, "Path parameter is required")
	}
	fullPath, ok := files.ResolveWithinDirectory(app.runtime.Paths.FilesDir, filePath)
	if !ok {
		return fail(http.StatusBadRequest, "Invalid path")
	}
	if files.IsIncomingPath(app.runtime.Paths, fullPath) {
		return fail(http.StatusForbidden, "Access denied")
	}
	if !app.runtime.Features.PrivateFiles && files.IsPrivatePath(app.runtime.Paths, fullPath) {
		return fail(http.StatusForbidden, "Access denied")
	}
	if strings.ToLower(files.Extname(fullPath)) != ".md" {
		return fail(http.StatusNotFound, "File not found or not a markdown file")
	}
	if !files.IsAccessibleFilePath(app.runtime.Paths.FilesDir, fullPath, app.blockedDirectories()) {
		return fail(http.StatusNotFound, "File not found or not a markdown file")
	}

	if app.limiter != nil && request.Method != http.MethodHead {
		info, err := os.Stat(fullPath)
		if err != nil {
			return err
		}
		if info.Size() > traffic.LargeTransferBytes {
			release, acquired := app.limiter.AcquireTransfer(clientAddress(request))
			if !acquired {
				app.sendTrafficLimitResponse(writer, request)
				return nil
			}
			writer.Header().Set("X-Accel-Limit-Rate", fmt.Sprintf("%d", traffic.ProxyBytesPerSecond))
			writer.Header().Set("X-Accel-Buffering", "yes")
			defer release()
		}
	}

	content, err := os.ReadFile(fullPath)
	if err != nil {
		return err
	}
	return writeJSON(writer, request, http.StatusOK, model.MarkdownResponse{
		Content:  string(content),
		Filename: filepath.Base(fullPath),
		Path:     relativePathFromFiles(app.runtime.Paths.FilesDir, fullPath),
	})
}

func isJSONContentType(value string) bool {
	if strings.TrimSpace(value) == "" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(value)
	if err != nil {
		return false
	}
	mediaType = strings.ToLower(mediaType)
	return mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")
}

func parseMkdirBody(writer *responseWriter, request *http.Request) (any, error) {
	if !isJSONContentType(request.Header.Get("Content-Type")) {
		return nil, nil
	}
	reader := http.MaxBytesReader(writer, request.Body, 16*1024)
	data, err := io.ReadAll(reader)
	if err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			return nil, fail(http.StatusRequestEntityTooLarge, "request entity too large")
		}
		return nil, fail(http.StatusBadRequest, err.Error())
	}
	if len(data) == 0 {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, fail(http.StatusBadRequest, "JSON Parse error: "+err.Error())
	}
	return value, nil
}

func (app *App) handleMkdir(writer *responseWriter, request *http.Request) error {
	if !app.runtime.Features.Upload {
		return fail(http.StatusForbidden, "Uploads are disabled")
	}
	body, err := parseMkdirBody(writer, request)
	if err != nil {
		return err
	}
	var relativePath any
	if record, ok := body.(map[string]any); ok {
		relativePath = record["path"]
	}
	created, ok := upload.CreateVisibleDirectory(app.runtime.Paths, relativePath)
	if !ok {
		return fail(http.StatusBadRequest, "Invalid directory path")
	}
	return writeJSON(writer, request, http.StatusOK, created)
}
