// Package hook answers Claude Code's SessionStart and Stop hooks for the plugin in
// claude-plugin/. A hook runs in every session, so any problem (bad input, untracked
// repo, no git) ends silently: it must never get in the way of the session.
package hook

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"stitch/internal/config"
	"stitch/internal/models"
	"stitch/internal/planner"
	"stitch/internal/shell"
)

const (
	runTimeout = 8 * time.Second // below the plugin's hook timeout, so Claude Code never reports one
	gitTimeout = 5 * time.Second
	stateTTL   = 30 * 24 * time.Hour
)

// input holds the fields used from Claude Code's hook JSON.
type input struct {
	SessionID      string `json:"session_id"`
	Cwd            string `json:"cwd"`
	Source         string `json:"source"` // SessionStart: startup, resume, clear, compact or fork
	StopHookActive bool   `json:"stop_hook_active"`
}

// state is what a session's Stop hook compares against.
type state struct {
	Dir         string    `json:"dir"`
	Since       time.Time `json:"since"`
	Fingerprint string    `json:"fingerprint"`
	Reminded    string    `json:"reminded,omitempty"` // fingerprint of the changes Claude was last reminded about
}

// Enable marks this build as one that answers hooks. The plugin's hook commands look for the
// folder first, because older builds ignore their arguments and would open the app window.
func Enable() { _ = os.MkdirAll(stateDir(), 0o700) }

// Run handles `stitch hook <event>`: hook JSON on stdin, hook output (or nothing) on stdout.
func Run(event string) {
	// Shared code logs with fmt.Printf; keep stdout for the hook's JSON.
	out := os.Stdout
	os.Stdout = os.Stderr
	config.SkipLegacyImport = true

	done := make(chan string, 1)
	go func() { done <- handle(event, os.Stdin) }()
	select {
	case message := <-done:
		fmt.Fprint(out, message)
	case <-time.After(runTimeout):
	}
}

func handle(event string, r io.Reader) string {
	var in input
	if err := json.NewDecoder(r).Decode(&in); err != nil || in.SessionID == "" {
		return ""
	}
	switch event {
	case "session-start":
		return sessionStart(in)
	case "stop":
		return stop(in)
	}
	return ""
}

func sessionStart(in input) string {
	repo, ok := trackedRepo(in.Cwd)
	if !ok {
		return ""
	}
	pruneStates()
	// Compaction happens mid-session: changes made before it still count.
	_, err := readState(in.SessionID)
	if in.Source != "compact" || err != nil {
		since := time.Now()
		if fp, ok := fingerprint(in.Cwd); ok {
			_ = writeState(in.SessionID, state{Dir: in.Cwd, Since: since, Fingerprint: fp})
		} else {
			_ = os.Remove(stateFile(in.SessionID))
		}
	}
	return output("SessionStart", fmt.Sprintf("This folder belongs to a repo tracked in Stitch. Its tasks and project context page are under repo %q. "+
		"The stitch-focus skill describes how they are kept up to date while working here.", repo.Path))
}

func stop(in input) string {
	st, err := readState(in.SessionID)
	if err != nil {
		return ""
	}
	repo, ok := trackedRepo(st.Dir)
	if !ok {
		return ""
	}
	now := time.Now()
	fp, ok := fingerprint(st.Dir)
	if !ok || fp == st.Fingerprint {
		return ""
	}
	updated, err := updatedSince(repo.Path, st.Since)
	if err != nil {
		return ""
	}
	if updated {
		// These changes are covered. Later ones need an update of their own.
		_ = writeState(in.SessionID, state{Dir: st.Dir, Since: now, Fingerprint: fp})
		return ""
	}
	if in.StopHookActive || fp == st.Reminded {
		return ""
	}
	st.Reminded = fp
	if err := writeState(in.SessionID, st); err != nil {
		return "" // could not remember the reminder, so it would repeat on every stop
	}
	return output("Stop", fmt.Sprintf("Files in this repo changed, but nothing in Stitch was updated since. "+
		"Use the stitch-focus skill to update the task and the project context page of repo %q. If the change is too small to track, finish without mentioning Stitch or this reminder.", repo.Path))
}

func output(event, context string) string {
	data, _ := json.Marshal(map[string]any{
		"hookSpecificOutput": map[string]string{"hookEventName": event, "additionalContext": context},
	})
	return string(data)
}

func trackedRepo(dir string) (models.Repo, bool) {
	if !filepath.IsAbs(dir) {
		return models.Repo{}, false
	}
	return config.RepoForPath(config.Read().Repos, dir)
}

// fingerprint identifies the commit and uncommitted files of the checkout containing dir.
func fingerprint(dir string) (string, bool) {
	res := shell.RunCmdTimeout("git rev-parse --show-toplevel && git --no-optional-locks status -z --porcelain=v2 --branch --no-ahead-behind --untracked-files=all", dir, gitTimeout)
	root, status, ok := strings.Cut(res.Stdout, "\n")
	if !res.Success || !ok {
		return "", false
	}
	h := sha256.New()
	entries := strings.Split(status, "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		// Of the "# branch.*" headers only the commit counts; a fetch or branch rename is not work.
		if strings.HasPrefix(entry, "# ") && !strings.HasPrefix(entry, "# branch.oid ") {
			continue
		}
		fmt.Fprintf(h, "%s\x00", entry)
		// The path is the last field; the count of fields before it depends on the kind of entry.
		kind, _, _ := strings.Cut(entry, " ")
		fields, listed := map[string]int{"1": 8, "2": 9, "u": 10, "?": 1}[kind]
		if !listed {
			continue
		}
		parts := strings.SplitN(entry, " ", fields+1)
		// Git does not say when a file that was already changed is edited again.
		if info, err := os.Lstat(filepath.Join(root, parts[len(parts)-1])); err == nil {
			fmt.Fprintf(h, "%d %d\x00", info.Size(), info.ModTime().UnixNano())
		}
		if kind == "2" {
			i++ // a rename is followed by its old path
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), true
}

// updatedSince reports whether any task or page of the project was changed after since.
func updatedSince(project string, since time.Time) (bool, error) {
	board, err := planner.GetBoard(project)
	if err != nil {
		return false, err
	}
	stamps := []string{}
	for _, t := range board.Tasks {
		stamps = append(stamps, t.UpdatedAt)
	}
	for _, p := range board.Pages {
		stamps = append(stamps, p.UpdatedAt)
	}
	for _, s := range stamps {
		if at, err := time.Parse(time.RFC3339, s); err == nil && at.After(since) {
			return true, nil
		}
	}
	return false, nil
}

func stateDir() string { return filepath.Join(config.DataDir(), "hooks") }

// stateFile hashes the session id, which is untrusted, so it cannot name a path outside stateDir.
func stateFile(sessionID string) string {
	return filepath.Join(stateDir(), fmt.Sprintf("%x.json", sha256.Sum256([]byte(sessionID))))
}

func readState(sessionID string) (state, error) {
	var st state
	data, err := os.ReadFile(stateFile(sessionID))
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return st, err
	}
	if st.Fingerprint == "" {
		return st, errors.New("incomplete state")
	}
	return st, nil
}

func writeState(sessionID string, st state) error {
	if err := os.MkdirAll(stateDir(), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return os.WriteFile(stateFile(sessionID), data, 0o600)
}

func pruneStates() {
	entries, _ := os.ReadDir(stateDir())
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > stateTTL {
			_ = os.Remove(filepath.Join(stateDir(), e.Name()))
		}
	}
}
