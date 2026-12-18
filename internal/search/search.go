package search

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/lihaozhe013/streamfile-server-go/internal/files"
	"github.com/lihaozhe013/streamfile-server-go/internal/model"
)

// SearchFilesInPath walks searchPath recursively without following directory
// symlinks, matching basenames case-insensitively and filtering every result
// through the same access guards used for direct file downloads.
func SearchFilesInPath(fileName, searchPath string, paths model.RuntimePaths, privateFilesEnabled bool) ([]model.SearchResult, error) {
	query := strings.ToLower(fileName)
	blocked := []string{paths.IncomingDir}
	if !privateFilesEnabled {
		blocked = append(blocked, paths.PrivateDir)
	}

	var candidates []string
	walkErr := filepath.WalkDir(searchPath, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if current == searchPath {
				return walkErr
			}
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if current == searchPath {
			return nil
		}
		if strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.Contains(strings.ToLower(entry.Name()), query) {
			return nil
		}
		candidates = append(candidates, current)
		return nil
	})
	if walkErr != nil {
		return []model.SearchResult{}, nil
	}

	results := make([]model.SearchResult, 0, len(candidates))
	for _, candidate := range candidates {
		relativeToFiles, err := filepath.Rel(paths.FilesDir, candidate)
		if err != nil || !files.IsWithinDirectory(paths.FilesDir, candidate) {
			continue
		}
		if files.IsPrivatePath(paths, candidate) || files.IsIncomingPath(paths, candidate) {
			continue
		}
		hasDotSegment := false
		for _, segment := range strings.Split(filepath.ToSlash(relativeToFiles), "/") {
			if strings.HasPrefix(segment, ".") {
				hasDotSegment = true
				break
			}
		}
		if hasDotSegment {
			continue
		}
		if !files.IsAccessibleFilePath(paths.FilesDir, candidate, blocked) {
			continue
		}
		results = append(results, model.SearchResult{
			FileName:     filepath.Base(candidate),
			FilePath:     candidate,
			RelativePath: filepath.ToSlash(relativeToFiles),
		})
	}
	sort.SliceStable(results, func(i, j int) bool {
		return results[i].RelativePath < results[j].RelativePath
	})
	return results, nil
}
