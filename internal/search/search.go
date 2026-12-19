package search

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/lihaozhe013/streamfile-server-go/internal/files"
	"github.com/lihaozhe013/streamfile-server-go/internal/model"
)

// SearchFilesInPath walks searchPath recursively, following directory symlinks
// while guarding against cycles, matching basenames case-insensitively, and
// filtering every result through the same access guards used for direct file
// downloads.
func SearchFilesInPath(fileName, searchPath string, paths model.RuntimePaths, privateFilesEnabled bool) ([]model.SearchResult, error) {
	query := strings.ToLower(fileName)
	blocked := []string{paths.IncomingDir}
	if !privateFilesEnabled {
		blocked = append(blocked, paths.PrivateDir)
	}

	var candidates []string
	ancestors := make(map[string]bool)
	var walk func(directory string) error
	walk = func(directory string) error {
		realDirectory, err := filepath.EvalSymlinks(directory)
		if err != nil {
			return nil
		}
		realDirectory, err = filepath.Abs(realDirectory)
		if err != nil || ancestors[realDirectory] {
			return nil
		}
		ancestors[realDirectory] = true
		defer delete(ancestors, realDirectory)

		entries, err := os.ReadDir(directory)
		if err != nil {
			if directory == searchPath {
				return err
			}
			return nil
		}
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			current := filepath.Join(directory, name)
			if files.IsIncomingPath(paths, current) || files.IsPrivatePath(paths, current) {
				continue
			}
			stats, err := os.Stat(current)
			if err != nil {
				continue
			}
			if stats.IsDir() {
				if !files.IsAccessibleDirectory(paths.FilesDir, current, blocked) ||
					files.IsIncomingRealPath(paths, current) ||
					files.IsPrivateRealPath(paths, current) {
					continue
				}
				_ = walk(current)
				continue
			}
			if !strings.Contains(strings.ToLower(name), query) {
				continue
			}
			if !files.IsAccessibleFilePath(paths.FilesDir, current, blocked) ||
				files.IsIncomingRealPath(paths, current) ||
				files.IsPrivateRealPath(paths, current) {
				continue
			}
			candidates = append(candidates, current)
		}
		return nil
	}
	if walkErr := walk(searchPath); walkErr != nil {
		return []model.SearchResult{}, nil
	}

	results := make([]model.SearchResult, 0, len(candidates))
	for _, candidate := range candidates {
		relativeToFiles, err := filepath.Rel(paths.FilesDir, candidate)
		if err != nil || !files.IsWithinDirectory(paths.FilesDir, candidate) {
			continue
		}
		if files.IsPrivatePath(paths, candidate) || files.IsIncomingPath(paths, candidate) ||
			files.IsPrivateRealPath(paths, candidate) || files.IsIncomingRealPath(paths, candidate) {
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
