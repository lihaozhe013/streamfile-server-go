package httpapi

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/lihaozhe013/streamfile-server-go/internal/model"
	"github.com/lihaozhe013/streamfile-server-go/internal/traffic"
)

var legacySearchPattern = regexp.MustCompile(`^/api/search/file_name=([^/]+)/current_dir=(.*)$`)

type App struct {
	runtime model.RuntimeConfig
	limiter *traffic.Limiter
}

func New(runtime model.RuntimeConfig) http.Handler {
	app := &App{runtime: runtime}
	if runtime.Features.PublicTrafficLimits {
		app.limiter = traffic.NewLimiter()
	}
	return app
}

func (app *App) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	writer := &responseWriter{ResponseWriter: response}
	defer func() {
		if recovered := recover(); recovered != nil {
			if recovered == http.ErrAbortHandler {
				panic(recovered)
			}
			app.handleError(writer, request, fmt.Errorf("%v", recovered))
		}
	}()

	if app.limiter != nil {
		writer.Header().Set("X-Robots-Tag", "noindex, nofollow")
		if !app.limiter.Allow(clientAddress(request), request.Method, escapedPath(request)) {
			app.sendTrafficLimitResponse(writer, request)
			return
		}
	}

	if err := app.dispatch(writer, request); err != nil {
		app.handleError(writer, request, err)
	}
}

func (app *App) sendTrafficLimitResponse(writer *responseWriter, request *http.Request) {
	writer.Header().Set("Cache-Control", "no-store")
	writer.Header().Set("Retry-After", fmt.Sprintf("%d", traffic.RetryAfterSeconds))
	_ = writeJSON(writer, request, http.StatusTooManyRequests, errorResponse{Error: "Too many requests"})
}

func (app *App) dispatch(writer *responseWriter, request *http.Request) error {
	method := request.Method
	path := escapedPath(request)
	isRead := method == http.MethodGet || method == http.MethodHead

	if isRead && (path == "/files" || strings.HasPrefix(path, "/files/")) {
		return app.handleFiles(writer, request)
	}

	if isRead {
		switch path {
		case "/api/features":
			return app.handleFeatures(writer, request)
		case "/api/markdown-content":
			return app.handleMarkdownContent(writer, request)
		case "/api/list-files":
			return app.handleListFiles(writer, request)
		case "/api/search":
			return app.handleSearch(writer, request, nil)
		case "/api/subtitle-vtt":
			return app.handleSubtitleVTT(writer, request)
		}
		if matches := legacySearchPattern.FindStringSubmatch(path); matches != nil {
			return app.handleSearch(writer, request, matches)
		}
	}

	if method == http.MethodPost && path == "/api/mkdir" {
		return app.handleMkdir(writer, request)
	}
	if method == http.MethodPost && path == "/upload" {
		return app.handleUpload(writer, request)
	}

	if isRead && path == "/" && !app.runtime.Features.HomePage {
		writer.Header().Set("Location", "/files/")
		writer.WriteHeader(http.StatusFound)
		return nil
	}

	if isRead {
		served, err := app.tryPublicAssets(writer, request)
		if err != nil {
			return err
		}
		if served {
			return nil
		}
	}

	if path == "/api" || strings.HasPrefix(path, "/api/") {
		return fail(http.StatusNotFound, "API endpoint not found")
	}
	if isRead {
		return app.sendSpaShell(writer, request)
	}

	writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
	writeBytes(writer, request, http.StatusNotFound, "text/plain; charset=utf-8", []byte(fmt.Sprintf("Cannot %s %s\n", method, request.URL.Path)))
	return nil
}
