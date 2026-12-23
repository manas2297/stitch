package hook

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const repoRoot = "../../.."

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, path))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func TestPluginFiles(t *testing.T) {
	var market struct {
		Name    string `json:"name"`
		Plugins []struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		} `json:"plugins"`
	}
	readJSON(t, ".claude-plugin/marketplace.json", &market)
	if market.Name == "" || len(market.Plugins) != 1 {
		t.Fatalf("marketplace = %+v", market)
	}
	plugin := market.Plugins[0]
	var manifest struct {
		Name string `json:"name"`
	}
	readJSON(t, filepath.Join(plugin.Source, ".claude-plugin/plugin.json"), &manifest)
	if manifest.Name != plugin.Name {
		t.Errorf("plugin names differ: %q and %q", manifest.Name, plugin.Name)
	}
	var mcp struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	readJSON(t, filepath.Join(plugin.Source, ".mcp.json"), &mcp)
	if s := mcp.MCPServers["stitch"]; !strings.HasPrefix(s.Command, "${STITCH_BIN:-/") || len(s.Args) != 1 || s.Args[0] != "mcp" {
		t.Errorf("mcp server = %+v", s)
	}
	skill, err := os.ReadFile(filepath.Join(repoRoot, plugin.Source, "skills/stitch-focus/SKILL.md"))
	if err != nil || !strings.HasPrefix(string(skill), "---\nname: stitch-focus\ndescription: ") {
		t.Errorf("skill front matter: %v", err)
	}
}

func TestPluginHookCommands(t *testing.T) {
	var file struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Type    string `json:"type"`
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	readJSON(t, "claude-plugin/hooks/hooks.json", &file)

	// A stand-in binary in a path with a space, which prints its arguments.
	bin := filepath.Join(t.TempDir(), "my stitch")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	Enable()
	home := os.Getenv("HOME")
	for event, want := range map[string]string{"SessionStart": "hook session-start", "Stop": "hook stop"} {
		if len(file.Hooks[event]) != 1 || len(file.Hooks[event][0].Hooks) != 1 {
			t.Fatalf("%s hooks = %+v", event, file.Hooks[event])
		}
		h := file.Hooks[event][0].Hooks[0]
		if h.Type != "command" || float64(h.Timeout) <= runTimeout.Seconds() {
			t.Errorf("%s hook = %+v", event, h)
		}
		for _, c := range []struct{ home, binary, out string }{
			{home, bin, want},
			{home, bin + "-missing", ""},
			{home, "", ""},
			{t.TempDir(), bin, ""}, // no marker: only an older build has run
		} {
			cmd := exec.Command("sh", "-c", h.Command)
			cmd.Env = append(os.Environ(), "HOME="+c.home, "STITCH_BIN="+c.binary)
			got, err := cmd.CombinedOutput()
			if err != nil || strings.TrimSpace(string(got)) != c.out {
				t.Errorf("%s with %+v = %q, %v", event, c, got, err)
			}
		}
	}
}
