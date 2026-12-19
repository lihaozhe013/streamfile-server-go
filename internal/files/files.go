package files

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/lihaozhe013/streamfile-server-go/internal/model"
)

// IsWithinDirectory reports whether candidate resolves inside base. Both paths
// are interpreted relative to the current directory when not absolute, matching
// path.resolve semantics in the reference implementation.
func IsWithinDirectory(baseDirectory, candidatePath string) bool {
	base, err := filepath.Abs(baseDirectory)
	if err != nil {
		return false
	}
	candidate, err := filepath.Abs(candidatePath)
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(base, candidate)
	if err != nil {
		return false
	}
	return relative == "." ||
		(relative != ".." &&
			!strings.HasPrefix(relative, ".."+string(filepath.Separator)) &&
			!filepath.IsAbs(relative))
}

func NormalizeRelativePath(value string) string {
	value = strings.ReplaceAll(value, "\\", "/")
	return strings.TrimLeft(value, "/")
}

// DecodeRoutePath decodes one URL path component string and normalizes path
// separators. It rejects malformed escapes and invalid UTF-8.
func DecodeRoutePath(value string) (string, bool) {
	decoded, err := url.PathUnescape(value)
	if err != nil || !utf8.ValidString(decoded) {
		return "", false
	}
	return NormalizeRelativePath(decoded), true
}

func ResolveWithinDirectory(baseDirectory, relativePath string) (string, bool) {
	normalized := NormalizeRelativePath(relativePath)
	candidate := filepath.Join(baseDirectory, filepath.FromSlash(normalized))
	absolute, err := filepath.Abs(candidate)
	if err != nil || !IsWithinDirectory(baseDirectory, absolute) {
		return "", false
	}
	return absolute, true
}

func realPath(candidate string) (string, error) {
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", err
	}
	return filepath.Abs(resolved)
}

func IsSafeExistingPath(baseDirectory, candidatePath string) bool {
	if !IsWithinDirectory(baseDirectory, candidatePath) {
		return false
	}
	realBase, err := realPath(baseDirectory)
	if err != nil {
		return false
	}
	realCandidate, err := realPath(candidatePath)
	if err != nil {
		return false
	}
	return IsWithinDirectory(realBase, realCandidate)
}

func isBlockedRealPath(realCandidate string, blockedDirectories []string) bool {
	for _, directory := range blockedDirectories {
		realBlocked, err := realPath(directory)
		if err != nil || IsWithinDirectory(realBlocked, realCandidate) {
			return true
		}
	}
	return false
}

// IsAccessibleDirectory permits directory symlinks, including targets outside
// the files root, while rejecting broken entries, non-directories, loops, and
// targets inside any blocked directory.
func IsAccessibleDirectory(baseDirectory, candidatePath string, blockedDirectories []string) bool {
	if !IsWithinDirectory(baseDirectory, candidatePath) {
		return false
	}
	stats, err := os.Stat(candidatePath)
	if err != nil || !stats.IsDir() {
		return false
	}
	realCandidate, err := realPath(candidatePath)
	if err != nil {
		return false
	}
	return !isBlockedRealPath(realCandidate, blockedDirectories)
}

// IsAccessibleFilePath permits regular-file symlinks and files reached through
// directory symlinks even when their targets are outside the files root, while
// rejecting broken or non-regular entries, loops, and targets inside any
// blocked directory.
func IsAccessibleFilePath(baseDirectory, candidatePath string, blockedDirectories []string) bool {
	if !IsWithinDirectory(baseDirectory, candidatePath) {
		return false
	}
	if !IsAccessibleDirectory(baseDirectory, filepath.Dir(candidatePath), blockedDirectories) {
		return false
	}

	stats, err := os.Stat(candidatePath)
	if err != nil || !stats.Mode().IsRegular() {
		return false
	}

	realCandidate, err := realPath(candidatePath)
	if err != nil {
		return false
	}
	return !isBlockedRealPath(realCandidate, blockedDirectories)
}

func IsIncomingPath(paths model.RuntimePaths, candidatePath string) bool {
	return IsWithinDirectory(paths.IncomingDir, candidatePath)
}

func IsIncomingRealPath(paths model.RuntimePaths, candidatePath string) bool {
	realIncoming, err := realPath(paths.IncomingDir)
	if err != nil {
		return false
	}
	realCandidate, err := realPath(candidatePath)
	if err != nil {
		return false
	}
	return IsWithinDirectory(realIncoming, realCandidate)
}

func IsPrivatePath(paths model.RuntimePaths, candidatePath string) bool {
	return IsWithinDirectory(paths.PrivateDir, candidatePath)
}

func IsPrivateRealPath(paths model.RuntimePaths, candidatePath string) bool {
	realPrivate, err := realPath(paths.PrivateDir)
	if err != nil {
		return false
	}
	realCandidate, err := realPath(candidatePath)
	if err != nil {
		return false
	}
	return IsWithinDirectory(realPrivate, realCandidate)
}

func blockedDirectories(paths model.RuntimePaths, privateFilesEnabled bool) []string {
	if privateFilesEnabled {
		return []string{paths.IncomingDir}
	}
	return []string{paths.IncomingDir, paths.PrivateDir}
}

func ListPublicDirectory(directoryPath string, paths model.RuntimePaths, privateFilesEnabled bool) ([]model.FileEntry, error) {
	directory, err := os.Open(directoryPath)
	if err != nil {
		return nil, err
	}
	entries, err := directory.ReadDir(-1)
	_ = directory.Close()
	if err != nil {
		return nil, err
	}
	blocked := blockedDirectories(paths, privateFilesEnabled)
	visible := make([]model.FileEntry, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		entryPath := filepath.Join(directoryPath, name)
		if IsPrivatePath(paths, entryPath) || IsIncomingPath(paths, entryPath) {
			continue
		}
		stats, err := os.Stat(entryPath)
		if err != nil {
			continue
		}
		if stats.IsDir() {
			if !IsAccessibleDirectory(paths.FilesDir, entryPath, blocked) {
				continue
			}
			if IsPrivateRealPath(paths, entryPath) || IsIncomingRealPath(paths, entryPath) {
				continue
			}
			visible = append(visible, model.FileEntry{Name: name, IsDirectory: true})
			continue
		}
		if !IsAccessibleFilePath(paths.FilesDir, entryPath, blocked) {
			continue
		}
		if IsPrivateRealPath(paths, entryPath) || IsIncomingRealPath(paths, entryPath) {
			continue
		}
		visible = append(visible, model.FileEntry{Name: name, IsDirectory: false})
	}
	return visible, nil
}

// Extname mirrors Node's path.extname, including its handling of leading dots.
func Extname(filePath string) string {
	base := filepath.Base(filePath)
	if base == "." || base == ".." || base == string(filepath.Separator) {
		return ""
	}
	index := strings.LastIndexByte(base, '.')
	if index <= 0 {
		return ""
	}
	return base[index:]
}

func IsNotExist(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}
