package httpapi

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/lihaozhe013/streamfile-server-go/internal/logging"
	"github.com/lihaozhe013/streamfile-server-go/internal/model"
	"github.com/lihaozhe013/streamfile-server-go/internal/upload"
)

func removeStaged(path string) {
	if path != "" {
		_ = os.Remove(path)
	}
}

func fallbackUploadName() string {
	return fmt.Sprintf("upload-%d", time.Now().UnixMilli())
}

// latin1OriginalName mirrors Multer's file.originalname, which preserves the
// filename parameter bytes decoded as latin1. The staging filename is decoded
// to UTF-8 separately so Unicode names are stored and returned correctly.
func latin1OriginalName(name string) string {
	var builder strings.Builder
	for index := 0; index < len(name); index++ {
		builder.WriteRune(rune(name[index]))
	}
	return builder.String()
}

func safeUploadName(rawName string) string {
	name := strings.ToValidUTF8(rawName, "\uFFFD")
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(name)
	if name == "" || name == "." || name == ".." || name == "/" {
		return fallbackUploadName()
	}
	return name
}

func (app *App) handleUpload(writer *responseWriter, request *http.Request) error {
	if !app.runtime.Features.Upload {
		return fail(http.StatusForbidden, "Uploads are disabled")
	}

	mediaType := ""
	if contentType := request.Header.Get("Content-Type"); contentType != "" {
		if parsed, _, err := mime.ParseMediaType(contentType); err == nil {
			mediaType = strings.ToLower(parsed)
		}
	}
	if mediaType != "multipart/form-data" {
		return fail(http.StatusBadRequest, "No file uploaded")
	}

	reader, err := request.MultipartReader()
	if err != nil {
		return fail(http.StatusBadRequest, "No file uploaded")
	}

	destinationValue := ""
	var fileMeta model.UploadFile
	stagedPath := ""
	fileFound := false

	failParse := func(message string) error {
		removeStaged(stagedPath)
		return fail(http.StatusBadRequest, message)
	}

	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return failParse(err.Error())
		}

		fieldName := part.FormName()
		fileName := part.FileName()
		if fileName != "" {
			if fileFound || fieldName != "file" {
				_ = part.Close()
				return failParse("Unexpected field")
			}
			safeName := safeUploadName(fileName)
			targetPath := filepath.Join(app.runtime.Paths.IncomingDir, safeName)
			target, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o666)
			if err != nil {
				_ = part.Close()
				return err
			}
			written, copyErr := io.Copy(target, part)
			closeErr := target.Close()
			_ = part.Close()
			if copyErr != nil {
				_ = os.Remove(targetPath)
				return copyErr
			}
			if closeErr != nil {
				_ = os.Remove(targetPath)
				return closeErr
			}

			mimeType := part.Header.Get("Content-Type")
			if parsed, _, parseErr := mime.ParseMediaType(mimeType); parseErr == nil {
				mimeType = parsed
			}
			if mimeType == "" {
				mimeType = "application/octet-stream"
			}
			encoding := part.Header.Get("Content-Transfer-Encoding")
			if encoding == "" {
				encoding = "7bit"
			}
			fileMeta = model.UploadFile{
				FieldName:    fieldName,
				OriginalName: latin1OriginalName(safeName),
				Encoding:     encoding,
				MimeType:     mimeType,
				Destination:  app.runtime.Paths.IncomingDir,
				Filename:     safeName,
				Path:         targetPath,
				Size:         written,
			}
			stagedPath = targetPath
			fileFound = true
			continue
		}

		value, readErr := io.ReadAll(part)
		_ = part.Close()
		if readErr != nil {
			return failParse(readErr.Error())
		}
		if fieldName == "destination" {
			destinationValue = string(value)
		}
	}

	if !fileFound {
		return fail(http.StatusBadRequest, "No file uploaded")
	}

	destination := upload.ResolveDestination(app.runtime.Paths, destinationValue)
	if destination == nil {
		removeStaged(stagedPath)
		logging.AppendDebugLog(
			app.runtime.Paths.DataRoot,
			fmt.Sprintf("[upload] result=rejected status=400 bytes=%d", fileMeta.Size),
		)
		return fail(http.StatusBadRequest, "Invalid upload destination")
	}

	if destination.Mode == "incoming" {
		logging.AppendDebugLog(
			app.runtime.Paths.DataRoot,
			fmt.Sprintf("[upload] result=ok target=incoming bytes=%d", fileMeta.Size),
		)
		return writeJSON(writer, request, http.StatusOK, model.UploadResponse{
			Message: "File uploaded successfully!",
			File:    fileMeta,
		})
	}

	finalName, moveErr := upload.MoveStagedFile(stagedPath, destination.AbsolutePath, fileMeta.Filename)
	if moveErr != nil {
		removeStaged(stagedPath)
		logging.AppendDebugLog(
			app.runtime.Paths.DataRoot,
			fmt.Sprintf("[upload] result=rejected status=500 bytes=%d", fileMeta.Size),
		)
		return fail(http.StatusInternalServerError, "Failed to store the uploaded file")
	}

	originalFilename := fileMeta.Filename
	fileMeta.Destination = destination.AbsolutePath
	fileMeta.Filename = finalName
	fileMeta.Path = filepath.Join(destination.AbsolutePath, finalName)
	relativePath := finalName
	if destination.RelativePath != "" {
		relativePath = destination.RelativePath + "/" + finalName
	}
	renamed := finalName != originalFilename
	logging.AppendDebugLog(
		app.runtime.Paths.DataRoot,
		fmt.Sprintf("[upload] result=ok target=visible renamed=%t bytes=%d", renamed, fileMeta.Size),
	)
	return writeJSON(writer, request, http.StatusOK, model.UploadResponse{
		Message:      "File uploaded successfully!",
		File:         fileMeta,
		RelativePath: relativePath,
		URL:          encodeFileURL(relativePath),
	})
}
