package hook

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"stitch/internal/config"
	"stitch/internal/models"
	"stitch/internal/planner"
)

// TestMain points HOME at a temp dir once: config and planner cache their file paths on first use.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "stitch-hook-*")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home) // HOME on Windows
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

// newRepo makes a git repo with one commit and tracks it as the only repo.
func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	commit(t, dir, "first")
	err := config.Update(func(cfg *models.Config) error {
		cfg.Repos = []models.Repo{{Name: "demo", Path: dir}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func commit(t *testing.T, dir, message string) {
	t.Helper()
	git(t, dir, "commit", "-q", "--allow-empty", "-m", message)
}

func change(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// run sends one hook event and returns the context it gives Claude ("" when silent).
func run(t *testing.T, event string, in map[string]any) string {
	t.Helper()
	data, _ := json.Marshal(in)
	out := handle(event, strings.NewReader(string(data)))
	if out == "" {
		return ""
	}
	var res struct {
		HookSpecificOutput struct {
			HookEventName, AdditionalContext string
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%s printed %q: %v", event, out, err)
	}
	want := map[string]string{"session-start": "SessionStart", "stop": "Stop"}[event]
	if res.HookSpecificOutput.HookEventName != want {
		t.Errorf("%s hookEventName = %q", event, res.HookSpecificOutput.HookEventName)
	}
	return res.HookSpecificOutput.AdditionalContext
}

func session(t *testing.T, dir string) map[string]any {
	return map[string]any{"session_id": t.Name(), "cwd": dir, "source": "startup"}
}

func TestSessionStart(t *testing.T) {
	dir := newRepo(t)
	sub := filepath.Join(dir, "src")
	os.Mkdir(sub, 0o755)
	if got := run(t, "session-start", session(t, sub)); !strings.Contains(got, dir) || !strings.Contains(got, "stitch-focus") {
		t.Errorf("note = %q", got)
	}
}

func TestUntrackedIsSilent(t *testing.T) {
	newRepo(t)
	other := t.TempDir()
	git(t, other, "init", "-q")
	if got := run(t, "session-start", session(t, other)); got != "" {
		t.Errorf("session-start = %q", got)
	}
	change(t, other, "a.txt")
	if got := run(t, "stop", session(t, other)); got != "" {
		t.Errorf("stop = %q", got)
	}
}

func TestStopWithoutChanges(t *testing.T) {
	dir := newRepo(t)
	change(t, dir, "dirty-before.txt")
	run(t, "session-start", session(t, dir))
	if got := run(t, "stop", session(t, dir)); got != "" {
		t.Errorf("stop = %q", got)
	}
}

func TestStopRemindsOncePerChange(t *testing.T) {
	dir := newRepo(t)
	in := session(t, dir)
	title := "older task"
	if _, err := planner.CreateTasks(dir, []planner.TaskPatch{{Title: &title}}); err != nil {
		t.Fatal(err)
	}
	run(t, "session-start", in)

	change(t, dir, "a.txt")
	active := session(t, dir)
	active["stop_hook_active"] = true
	if got := run(t, "stop", active); got != "" {
		t.Errorf("stop_hook_active must stay silent, got %q", got)
	}
	if got := run(t, "stop", in); !strings.Contains(got, dir) {
		t.Errorf("first stop = %q", got)
	}
	if got := run(t, "stop", in); got != "" {
		t.Errorf("second stop = %q", got)
	}
	// A new commit is a new set of changes, also across a compaction.
	compact := session(t, dir)
	compact["source"] = "compact"
	commit(t, dir, "second")
	if got := run(t, "session-start", compact); got == "" {
		t.Error("compaction should repeat the note")
	}
	if got := run(t, "stop", in); got == "" {
		t.Error("a new commit should remind again")
	}
}

func TestStopAfterStitchUpdate(t *testing.T) {
	for _, kind := range []string{"task", "page"} {
		t.Run(kind, func(t *testing.T) {
			dir := newRepo(t)
			run(t, "session-start", session(t, dir))
			change(t, dir, "a.txt")
			title := "worked on"
			var err error
			if kind == "task" {
				_, err = planner.CreateTasks(dir, []planner.TaskPatch{{Title: &title}})
			} else {
				_, err = planner.CreatePage(dir, planner.PagePatch{Title: &title})
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := run(t, "stop", session(t, dir)); got != "" {
				t.Errorf("stop = %q", got)
			}
		})
	}
}

func TestStopNeedsAnUpdatePerChange(t *testing.T) {
	dir := newRepo(t)
	in := session(t, dir)
	run(t, "session-start", in)
	title := "in progress"
	if _, err := planner.CreateTasks(dir, []planner.TaskPatch{{Title: &title}}); err != nil {
		t.Fatal(err)
	}
	change(t, dir, "a.txt")
	if got := run(t, "stop", in); got != "" {
		t.Errorf("updated: stop = %q", got)
	}
	change(t, dir, "b.txt")
	if got := run(t, "stop", in); got == "" {
		t.Error("changes after the update should remind")
	}
	// Claude acts on the reminder; that update must not also cover the next changes.
	if _, err := planner.CreatePage(dir, planner.PagePatch{Title: &title}); err != nil {
		t.Fatal(err)
	}
	active := session(t, dir)
	active["stop_hook_active"] = true
	if got := run(t, "stop", active); got != "" {
		t.Errorf("after acting: stop = %q", got)
	}
	change(t, dir, "c.txt")
	if got := run(t, "stop", in); got == "" {
		t.Error("the next changes should remind")
	}
}

func TestEditsToChangedFilesAreNoticed(t *testing.T) {
	dir := newRepo(t)
	for _, name := range []string{"tracked file.txt", "old name.txt"} {
		change(t, dir, name)
	}
	git(t, dir, "add", ".")
	commit(t, dir, "files")
	change(t, dir, "tracked file.txt")
	os.WriteFile(filepath.Join(dir, "tracked file.txt"), []byte("dirty"), 0o644)
	git(t, dir, "mv", "old name.txt", "new name.txt")
	os.MkdirAll(filepath.Join(dir, "new dir", "sub"), 0o755)
	change(t, dir, "new dir/sub/a.txt")

	last, ok := fingerprint(dir)
	if !ok {
		t.Fatal("no fingerprint")
	}
	if again, _ := fingerprint(dir); again != last {
		t.Error("fingerprint should be stable")
	}
	for _, name := range []string{"tracked file.txt", "new name.txt", "new dir/sub/a.txt", "new dir/sub/b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("edited again"), 0o644); err != nil {
			t.Fatal(err)
		}
		fp, _ := fingerprint(dir)
		if fp == last {
			t.Errorf("edit of %q not noticed", name)
		}
		last = fp
	}
}

func TestBadInputIsSilent(t *testing.T) {
	dir := newRepo(t)
	for _, event := range []string{"session-start", "stop", "unknown"} {
		for _, in := range []string{"", "not json", "[]", "{}", `{"session_id":"x"}`, `{"session_id":"x","cwd":"relative"}`} {
			if out := handle(event, strings.NewReader(in)); out != "" {
				t.Errorf("%s with %q = %q", event, in, out)
			}
		}
	}
	if err := os.MkdirAll(stateDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(stateFile(t.Name()), []byte("broken"), 0o600)
	change(t, dir, "a.txt")
	if got := run(t, "stop", session(t, dir)); got != "" {
		t.Errorf("stop with broken state = %q", got)
	}
}

func TestSessionIDStaysInStateDir(t *testing.T) {
	dir := newRepo(t)
	id := "../../escape"
	run(t, "session-start", map[string]any{"session_id": id, "cwd": dir})
	if filepath.Dir(stateFile(id)) != stateDir() {
		t.Errorf("state file = %s", stateFile(id))
	}
	if _, err := os.Stat(stateFile(id)); err != nil {
		t.Error(err)
	}
}

func TestOldStatesArePruned(t *testing.T) {
	dir := newRepo(t)
	run(t, "session-start", map[string]any{"session_id": "old", "cwd": dir})
	past := time.Now().Add(-stateTTL - time.Hour)
	if err := os.Chtimes(stateFile("old"), past, past); err != nil {
		t.Fatal(err)
	}
	run(t, "session-start", session(t, dir))
	if _, err := os.Stat(stateFile("old")); !os.IsNotExist(err) {
		t.Error("old state should be removed")
	}
	if _, err := os.Stat(stateFile(t.Name())); err != nil {
		t.Error("current state should stay")
	}
}
