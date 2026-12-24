package config

import (
	"os"
	"path/filepath"

	"stitch/internal/models"
)

// RepoForPath returns the tracked local repo that contains path, the deepest one if they nest.
func RepoForPath(repos []models.Repo, path string) (models.Repo, bool) {
	for dir := realPath(path); ; dir = filepath.Dir(dir) {
		info, statErr := os.Stat(dir)
		for _, r := range repos {
			if r.Path == "" {
				continue
			}
			if filepath.Clean(r.Path) == dir {
				return r, true
			}
			// SameFile sees through symlinks and case-insensitive file systems.
			if repoInfo, err := os.Stat(r.Path); err == nil && statErr == nil && os.SameFile(info, repoInfo) {
				return r, true
			}
		}
		if filepath.Dir(dir) == dir {
			return models.Repo{}, false
		}
	}
}

// realPath resolves symlinks in path, including when its last parts do not exist yet.
func realPath(path string) string {
	path = filepath.Clean(path)
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(realPath(parent), filepath.Base(path))
}
