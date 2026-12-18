package media

import "strings"

// IsMediaExtension reports whether ext is one of the browser media extensions
// handled by the SPA media player. Keep in sync with the frontend path helpers.
func IsMediaExtension(ext string) bool {
	switch strings.ToLower(ext) {
	case ".mp4", ".webm", ".ogv", ".mov", ".m4v", ".mkv", ".avi":
		return true
	case ".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac":
		return true
	default:
		return false
	}
}
