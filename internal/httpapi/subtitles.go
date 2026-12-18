package httpapi

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"github.com/lihaozhe013/streamfile-server-go/internal/files"
	"github.com/lihaozhe013/streamfile-server-go/internal/subtitles"
	"github.com/lihaozhe013/streamfile-server-go/internal/traffic"
)

func validSubtitleEncoding(value string) bool {
	return value == string(subtitles.EncodingAuto) ||
		value == string(subtitles.EncodingUTF8) ||
		value == string(subtitles.EncodingGB18030)
}

func (app *App) handleSubtitleVTT(writer *responseWriter, request *http.Request) error {
	relativePath, pathOK := queryString(request, "path")
	encodingValue := "auto"
	encodingOK := true
	if values, exists := request.URL.Query()["encoding"]; exists {
		if len(values) != 1 {
			encodingOK = false
		} else {
			encodingValue = values[0]
		}
	}
	if !pathOK || strings.TrimSpace(relativePath) == "" || !encodingOK || !validSubtitleEncoding(encodingValue) {
		return fail(http.StatusBadRequest, "Invalid subtitle request")
	}

	fullPath, ok := files.ResolveWithinDirectory(app.runtime.Paths.FilesDir, relativePath)
	if !ok || strings.ToLower(files.Extname(fullPath)) != ".srt" {
		return fail(http.StatusBadRequest, "Invalid subtitle path")
	}
	if files.IsIncomingPath(app.runtime.Paths, fullPath) ||
		(!app.runtime.Features.PrivateFiles && files.IsPrivatePath(app.runtime.Paths, fullPath)) {
		return fail(http.StatusForbidden, "Access denied")
	}
	if !files.IsAccessibleFilePath(app.runtime.Paths.FilesDir, fullPath, app.blockedDirectories()) {
		return fail(http.StatusNotFound, "Subtitle not found")
	}

	stats, err := os.Stat(fullPath)
	if err != nil {
		return fail(http.StatusNotFound, "Subtitle not found")
	}
	if stats.Size() > subtitles.MaxSubtitleBytes {
		return fail(http.StatusRequestEntityTooLarge, "Subtitle file is too large")
	}

	writer.Header().Set("Cache-Control", "no-store")

	var release func()
	if app.limiter != nil && request.Method != http.MethodHead && stats.Size() > traffic.LargeTransferBytes {
		var acquired bool
		release, acquired = app.limiter.AcquireTransfer(clientAddress(request))
		if !acquired {
			app.sendTrafficLimitResponse(writer, request)
			return nil
		}
		defer release()
	}

	file, err := os.Open(fullPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fail(http.StatusNotFound, "Subtitle not found")
		}
		return err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, subtitles.MaxSubtitleBytes+1))
	_ = file.Close()
	if readErr != nil {
		return readErr
	}
	if len(data) > subtitles.MaxSubtitleBytes {
		return fail(http.StatusRequestEntityTooLarge, "Subtitle file is too large")
	}

	vtt := subtitles.ConvertSRTToVTT(data, subtitles.Encoding(encodingValue))
	if vtt == nil {
		return fail(http.StatusUnprocessableEntity, "Invalid subtitle file or encoding")
	}

	writer.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	if request.Method == http.MethodHead {
		writer.WriteHeader(http.StatusOK)
		return nil
	}
	if release != nil {
		writer.Header().Set("X-Accel-Limit-Rate", fmt.Sprintf("%d", traffic.ProxyBytesPerSecond))
		writer.Header().Set("X-Accel-Buffering", "yes")
	}
	writeBytes(writer, request, http.StatusOK, "text/vtt; charset=utf-8", []byte(*vtt))
	return nil
}
