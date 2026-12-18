package upload

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lihaozhe013/streamfile-server-go/internal/files"
	"github.com/lihaozhe013/streamfile-server-go/internal/model"
)

type Destination struct {
	Mode         string
	AbsolutePath string
	RelativePath string
}

var incomingDestination = &Destination{Mode: "incoming"}

func hasVisibleSegment(normalizedPath string) bool {
	for _, segment := range strings.Split(normalizedPath, "/") {
		if segment == "" || segment == "." {
			continue
		}
		if strings.HasPrefix(segment, ".") {
			return false
		}
	}
	return true
}

func pathExists(candidate string) bool {
	_, err := os.Stat(candidate)
	return err == nil
}

func realPathInsideBlockedDirectories(paths model.RuntimePaths, realCandidate string) (bool, error) {
	realIncoming, err := filepath.EvalSymlinks(paths.IncomingDir)
	if err != nil {
		return false, err
	}
	realPrivate, err := filepath.EvalSymlinks(paths.PrivateDir)
	if err != nil {
		return false, err
	}
	return files.IsWithinDirectory(realIncoming, realCandidate) ||
		files.IsWithinDirectory(realPrivate, realCandidate), nil
}

// ResolveDestination maps a user-supplied upload destination to a directory
// inside the visible files area. A nil result means the destination is invalid.
func ResolveDestination(paths model.RuntimePaths, destination string) *Destination {
	normalized := files.NormalizeRelativePath(destination)
	if normalized == "" {
		return incomingDestination
	}
	if !hasVisibleSegment(normalized) {
		return nil
	}

	resolved, ok := files.ResolveWithinDirectory(paths.FilesDir, normalized)
	if !ok {
		return nil
	}

	realFilesDir, err := filepath.EvalSymlinks(paths.FilesDir)
	if err != nil {
		return nil
	}

	ancestor := resolved
	for !pathExists(ancestor) {
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return nil
		}
		ancestor = parent
	}
	realAncestor, err := filepath.EvalSymlinks(ancestor)
	if err != nil || !files.IsWithinDirectory(realFilesDir, realAncestor) {
		return nil
	}
	blocked, err := realPathInsideBlockedDirectories(paths, realAncestor)
	if err != nil || blocked {
		return nil
	}

	if err := os.MkdirAll(resolved, 0o777); err != nil {
		return nil
	}
	realResolved, err := filepath.EvalSymlinks(resolved)
	if err != nil || !files.IsWithinDirectory(realFilesDir, realResolved) {
		return nil
	}
	blocked, err = realPathInsideBlockedDirectories(paths, realResolved)
	if err != nil || blocked {
		return nil
	}

	relative, err := filepath.Rel(paths.FilesDir, resolved)
	if err != nil {
		return nil
	}
	if relative == "." {
		relative = ""
	}
	return &Destination{
		Mode:         "directory",
		AbsolutePath: resolved,
		RelativePath: filepath.ToSlash(relative),
	}
}

func buildCandidateName(name string, attempt int) string {
	if attempt == 0 {
		return name
	}
	extension := files.Extname(name)
	stem := name[:len(name)-len(extension)]
	suffix := fmt.Sprintf(" (%d)", attempt)
	maxStemLength := 200 - len(extension) - len(suffix)
	if maxStemLength < 1 {
		maxStemLength = 1
	}
	if utf8.RuneCountInString(stem) > maxStemLength {
		runes := []rune(stem)
		stem = string(runes[:maxStemLength])
	}
	return stem + suffix + extension
}

func copyExclusive(sourcePath, targetPath string) error {
	source, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return err
	}
	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0o666
	}
	target, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(target, source)
	closeErr := target.Close()
	if copyErr != nil {
		_ = os.Remove(targetPath)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(targetPath)
		return closeErr
	}
	return nil
}

// MoveStagedFile moves a staged upload without ever overwriting an existing
// entry. Hard links provide atomic collision detection; exclusive copy is used
// when linking is unavailable across filesystems.
func MoveStagedFile(stagedPath, targetDirectory, desiredName string) (string, error) {
	const maxAttempts = 1000
	for attempt := 0; attempt < maxAttempts; attempt++ {
		candidate := buildCandidateName(desiredName, attempt)
		target := filepath.Join(targetDirectory, candidate)

		err := os.Link(stagedPath, target)
		if err == nil {
			_ = os.Remove(stagedPath)
			return candidate, nil
		}
		if errors.Is(err, fs.ErrExist) {
			continue
		}

		if copyErr := copyExclusive(stagedPath, target); copyErr != nil {
			if errors.Is(copyErr, fs.ErrExist) {
				continue
			}
			return "", copyErr
		}
		if removeErr := os.Remove(stagedPath); removeErr != nil {
			return "", removeErr
		}
		return candidate, nil
	}

	fallback := fmt.Sprintf("%d-%s", time.Now().UnixMilli(), desiredName)
	fallbackPath := filepath.Join(targetDirectory, fallback)
	if pathExists(fallbackPath) {
		return "", errors.New("Too many files with the same name in the destination")
	}
	if err := os.Rename(stagedPath, fallbackPath); err != nil {
		return "", err
	}
	return fallback, nil
}

// CreateVisibleDirectory creates a directory in the visible files area. An
// already-existing directory succeeds with Created=false.
func CreateVisibleDirectory(paths model.RuntimePaths, relativePath any) (*model.MkdirResponse, bool) {
	value, ok := relativePath.(string)
	if !ok {
		return nil, false
	}
	normalized := files.NormalizeRelativePath(value)
	if normalized == "" || !hasVisibleSegment(normalized) {
		return nil, false
	}
	resolved, ok := files.ResolveWithinDirectory(paths.FilesDir, normalized)
	if !ok {
		return nil, false
	}
	absFiles, err := filepath.Abs(paths.FilesDir)
	if err != nil || resolved == absFiles {
		return nil, false
	}

	preStats, statErr := os.Stat(resolved)
	alreadyExists := statErr == nil && preStats.IsDir()

	destination := ResolveDestination(paths, normalized)
	if destination == nil || destination.Mode != "directory" {
		return nil, false
	}
	return &model.MkdirResponse{
		Created:      !alreadyExists,
		RelativePath: destination.RelativePath,
	}, true
}
