package httpapi

import (
	"path/filepath"
	"strings"
)

var mimeTypes = map[string]string{
	".avif":        "image/avif",
	".css":         "text/css; charset=utf-8",
	".gif":         "image/gif",
	".html":        "text/html; charset=utf-8",
	".ico":         "image/x-icon",
	".jpeg":        "image/jpeg",
	".jpg":         "image/jpeg",
	".js":          "text/javascript; charset=utf-8",
	".json":        "application/json; charset=utf-8",
	".map":         "application/json; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".otf":         "font/otf",
	".png":         "image/png",
	".svg":         "image/svg+xml",
	".ttf":         "font/ttf",
	".txt":         "text/plain; charset=utf-8",
	".wasm":        "application/wasm",
	".webmanifest": "application/manifest+json",
	".webp":        "image/webp",
	".woff":        "font/woff",
	".woff2":       "font/woff2",
	".xml":         "application/xml; charset=utf-8",
	".md":          "text/markdown; charset=utf-8",
	".pdf":         "application/pdf",
	".zip":         "application/zip",
	".gz":          "application/gzip",
	".tar":         "application/x-tar",
	".mp4":         "video/mp4",
	".webm":        "video/webm",
	".ogv":         "video/ogg",
	".mov":         "video/quicktime",
	".m4v":         "video/x-m4v",
	".mkv":         "video/x-matroska",
	".avi":         "video/x-msvideo",
	".mp3":         "audio/mpeg",
	".wav":         "audio/wav",
	".ogg":         "audio/ogg",
	".m4a":         "audio/mp4",
	".flac":        "audio/flac",
	".aac":         "audio/aac",
	".bmp":         "image/bmp",
	".apng":        "image/apng",
	".tif":         "image/tiff",
	".tiff":        "image/tiff",
	".heic":        "image/heic",
	".heif":        "image/heif",
	".eot":         "application/vnd.ms-fontobject",
}

func mimeTypeFor(filePath string) string {
	extension := strings.ToLower(filepath.Ext(filePath))
	if value, ok := mimeTypes[extension]; ok {
		return value
	}
	return "application/octet-stream"
}
