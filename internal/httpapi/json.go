package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type httpError struct {
	status  int
	message string
}

func (e *httpError) Error() string {
	return e.message
}

func fail(status int, message string) error {
	return &httpError{status: status, message: message}
}

type errorResponse struct {
	Error string `json:"error"`
}

type responseWriter struct {
	http.ResponseWriter
	wroteHeader    bool
	suppressBody   bool
	rangeErrorBody []byte
	rangeErrorType string
	rangeErrorCC   string
	rangeErrorETag string
	rangeErrorLM   string
	rangeErrorHead bool
}

func (writer *responseWriter) WriteHeader(status int) {
	if writer.wroteHeader {
		return
	}
	if status == http.StatusRequestedRangeNotSatisfiable && writer.rangeErrorBody != nil {
		writer.wroteHeader = true
		writer.Header().Del("X-Content-Type-Options")
		writer.Header().Set("Content-Type", withUTF8Charset(writer.rangeErrorType))
		if writer.rangeErrorCC != "" {
			writer.Header().Set("Cache-Control", writer.rangeErrorCC)
		}
		if writer.rangeErrorETag != "" {
			writer.Header().Set("ETag", writer.rangeErrorETag)
		}
		if writer.rangeErrorLM != "" {
			writer.Header().Set("Last-Modified", writer.rangeErrorLM)
		}
		writer.Header().Set("Accept-Ranges", "bytes")
		writer.Header().Set("Content-Length", strconv.Itoa(len(writer.rangeErrorBody)))
		writer.ResponseWriter.WriteHeader(status)
		writer.suppressBody = true
		if !writer.rangeErrorHead {
			_, _ = writer.ResponseWriter.Write(writer.rangeErrorBody)
		}
		return
	}
	writer.wroteHeader = true
	writer.ResponseWriter.WriteHeader(status)
}

func (writer *responseWriter) Write(data []byte) (int, error) {
	writer.wroteHeader = true
	if writer.suppressBody {
		return len(data), nil
	}
	return writer.ResponseWriter.Write(data)
}

func withUTF8Charset(contentType string) string {
	if contentType == "" {
		return "text/plain; charset=utf-8"
	}
	if strings.Contains(strings.ToLower(contentType), "charset=") {
		return contentType
	}
	return contentType + "; charset=utf-8"
}

func writeJSON(writer *responseWriter, request *http.Request, status int, payload any) error {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(payload); err != nil {
		return err
	}
	data := bytes.TrimSuffix(buffer.Bytes(), []byte("\n"))
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Content-Length", strconv.Itoa(len(data)))
	writer.WriteHeader(status)
	if request.Method != http.MethodHead {
		_, _ = writer.Write(data)
	}
	return nil
}

func writeBytes(writer *responseWriter, request *http.Request, status int, contentType string, data []byte) {
	if contentType != "" {
		writer.Header().Set("Content-Type", contentType)
	}
	writer.Header().Set("Content-Length", strconv.Itoa(len(data)))
	writer.WriteHeader(status)
	if request.Method != http.MethodHead {
		_, _ = writer.Write(data)
	}
}

func (app *App) handleError(writer *responseWriter, request *http.Request, err error) {
	status := http.StatusInternalServerError
	message := "Internal server error"
	var typed *httpError
	if errors.As(err, &typed) {
		status = typed.status
		message = typed.message
	} else if err != nil {
		message = err.Error()
	}
	if status < 400 || status >= 600 {
		status = http.StatusInternalServerError
	}
	if status >= 500 {
		fmt.Fprintf(os.Stderr, "[backend_error] %s\n", message)
	}
	if writer.wroteHeader {
		return
	}
	_ = writeJSON(writer, request, status, errorResponse{Error: message})
}

func queryString(request *http.Request, key string) (string, bool) {
	values, ok := request.URL.Query()[key]
	if !ok || len(values) != 1 {
		return "", false
	}
	return values[0], true
}

func escapedPath(request *http.Request) string {
	path := request.URL.EscapedPath()
	if path == "" {
		return "/"
	}
	return path
}

func clientAddress(request *http.Request) string {
	socketAddress := request.RemoteAddr
	if host, _, err := net.SplitHostPort(request.RemoteAddr); err == nil {
		socketAddress = host
	}
	forwarded := request.Header.Values("X-Forwarded-For")
	if len(forwarded) == 0 {
		return socketAddress
	}
	joined := strings.Join(forwarded, ",")
	parts := strings.Split(joined, ",")
	for index := len(parts) - 1; index >= 0; index-- {
		candidate := strings.TrimSpace(parts[index])
		if candidate != "" {
			return candidate
		}
	}
	return socketAddress
}

func encodeURIComponent(value string) string {
	const unreserved = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_.!~*'()"
	var builder strings.Builder
	for index := 0; index < len(value); index++ {
		character := value[index]
		if strings.IndexByte(unreserved, character) >= 0 {
			builder.WriteByte(character)
		} else {
			fmt.Fprintf(&builder, "%%%02X", character)
		}
	}
	return builder.String()
}

func encodeFileURL(relativePath string) string {
	segments := strings.Split(relativePath, "/")
	encoded := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment == "" {
			continue
		}
		encoded = append(encoded, encodeURIComponent(segment))
	}
	return "/files/" + strings.Join(encoded, "/")
}

func relativePathFromFiles(filesDir, fullPath string) string {
	relative, err := filepath.Rel(filesDir, fullPath)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(relative)
}
