package config

import (
	"os"
	"path/filepath"
	"testing"

	"stitch/internal/models"
)

func TestRepoForPath(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"foo/src", "foo/nested/pkg", "foobar", "other"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(filepath.Join(root, "foo", "src"), link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	repos := []models.Repo{
		{Owner: "acme", Name: "remote"},
		{Name: "foo", Path: filepath.Join(root, "foo")},
		{Name: "nested", Path: filepath.Join(root, "foo", "nested")},
	}
	for path, want := range map[string]string{
		"foo":            "foo",
		"foo/src":        "foo",
		"foo/src/new.go": "foo",
		"foo/nested":     "nested",
		"foo/nested/pkg": "nested",
		"link":           "foo",
		"foobar":         "",
		"other":          "",
		"":               "",
	} {
		got, ok := RepoForPath(repos, filepath.Join(root, path))
		if got.Name != want || ok != (want != "") {
			t.Errorf("RepoForPath(%q) = %q, %v; want %q", path, got.Name, ok, want)
		}
	}

	// The repo itself may be tracked through a symlink.
	repos = []models.Repo{{Name: "linked", Path: link}}
	if got, _ := RepoForPath(repos, filepath.Join(root, "foo", "src")); got.Name != "linked" {
		t.Errorf("repo tracked by symlink not found, got %+v", got)
	}
}

func TestSkipLegacyImport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(t.TempDir())
	if err := os.WriteFile("legacy.json", []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	SkipLegacyImport = true
	t.Cleanup(func() { SkipLegacyImport = false })
	if _, err := os.Stat(DataFile("legacy.json")); err == nil {
		t.Error("a project's own file must not be imported")
	}
	SkipLegacyImport = false
	if _, err := os.Stat(DataFile("legacy.json")); err != nil {
		t.Errorf("the app should still import legacy files: %v", err)
	}
}
