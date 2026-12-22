package usage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const transcript = `{"type":"user","timestamp":"2026-12-20T10:00:00Z","sessionId":"s1","cwd":"/r/a","message":{"content":"fix the bug"}}
{"type":"assistant","timestamp":"2026-12-20T10:00:01Z","sessionId":"s1","cwd":"/r/a","requestId":"q1","message":{"id":"m1","model":"claude-opus","usage":{"input_tokens":5,"output_tokens":1,"cache_creation_input_tokens":100,"cache_read_input_tokens":0}}}
{"type":"assistant","timestamp":"2026-12-20T10:00:02Z","sessionId":"s1","cwd":"/r/a","requestId":"q1","message":{"id":"m1","model":"claude-opus","usage":{"input_tokens":5,"output_tokens":40,"cache_creation_input_tokens":100,"cache_read_input_tokens":10}}}
{"type":"user","timestamp":"2026-12-20T10:00:03Z","sessionId":"s1","cwd":"/r/a","message":{"content":[{"type":"tool_result","content":"ok"}]}}
{"type":"user","timestamp":"2026-12-20T10:00:04Z","sessionId":"s1","cwd":"/r/a","isMeta":true,"message":{"content":"meta"}}
{"type":"user","timestamp":"2026-12-20T10:00:05Z","sessionId":"s1","cwd":"/r/a","message":{"content":[{"type":"text","text":"now add tests"}]}}
{"type":"assistant","timestamp":"2026-12-20T10:00:06Z","sessionId":"s1","cwd":"/r/a","message":{"id":"m0","model":"<synthetic>","usage":{"input_tokens":0,"output_tokens":0}}}
not json
{"type":"assistant","timestamp":"2026-11-01T10:00:00Z","sessionId":"s0","cwd":"/r/b","requestId":"q9","message":{"id":"m9","model":"claude-haiku","usage":{"input_tokens":7,"output_tokens":3}}}
`

func TestAnalyze(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/-r-a/s1.jsonl", transcript)
	rep, err := Analyze(root, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Exists || rep.Messages != 2 || rep.Prompts != 2 || rep.Skipped != 1 {
		t.Fatalf("counts: %+v", rep)
	}
	want := Tokens{Input: 12, Output: 43, CacheCreation: 100, CacheRead: 10}
	if rep.Totals != want || rep.Total != 165 {
		t.Fatalf("totals %+v", rep.Totals)
	}
	if len(rep.ByModel) != 2 || rep.ByModel[0].Key != "claude-opus" {
		t.Fatalf("models %+v", rep.ByModel)
	}
	if len(rep.Recent) != 2 || rep.Recent[0].Text != "now add tests" {
		t.Fatalf("prompts %+v", rep.Recent)
	}
}

func TestAnalyzeSince(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/-r-a/s1.jsonl", transcript)
	since, _ := time.Parse(time.RFC3339, "2026-12-01T00:00:00Z")
	rep, _ := Analyze(root, since)
	if rep.Messages != 1 || rep.Totals.Input != 5 {
		t.Fatalf("since filter: %+v", rep.Totals)
	}
}

func TestAnalyzeTruncatesAndMissingRoot(t *testing.T) {
	root := t.TempDir()
	long := strings.Repeat("é", 600)
	write(t, root, "projects/p/a.jsonl",
		`{"type":"user","timestamp":"2026-12-20T10:00:00Z","message":{"content":"`+long+`"}}`+"\n")
	rep, _ := Analyze(root, time.Time{})
	if len(rep.Recent) != 1 || !rep.Recent[0].Truncated || len([]rune(rep.Recent[0].Text)) != maxPromptChars {
		t.Fatalf("truncate: %+v", rep.Recent)
	}
	if rep.Recent[0].SessionID != "a" || rep.Recent[0].Project != "p" {
		t.Fatalf("fallbacks: %+v", rep.Recent[0])
	}
	rep, err := Analyze(filepath.Join(root, "nope"), time.Time{})
	if err != nil || rep.Exists {
		t.Fatalf("missing: %v %+v", err, rep)
	}
}

func TestSidechainCompactAndAngleBracketPrompts(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/p/a.jsonl",
		`{"type":"user","timestamp":"2026-12-20T10:00:00Z","isSidechain":true,"message":{"content":"sub"}}
{"type":"user","timestamp":"2026-12-20T10:00:01Z","isCompactSummary":true,"message":{"content":"summary"}}
{"type":"user","timestamp":"2026-12-20T10:00:02Z","message":{"content":"[Request interrupted by user]"}}
{"type":"user","timestamp":"2026-12-20T10:00:03Z","message":{"content":"<command-name>/x</command-name>"}}
{"type":"user","timestamp":"2026-12-20T10:00:04Z","message":{"content":"<div> is broken"}}
`)
	rep, _ := Analyze(root, time.Time{})
	if rep.Prompts != 1 || rep.Recent[0].Text != "<div> is broken" {
		t.Fatalf("%+v", rep.Recent)
	}
}

func TestSubagentFilesAndOutOfOrderChunks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/p/s.jsonl",
		`{"type":"assistant","timestamp":"2026-12-20T10:00:05Z","sessionId":"s","requestId":"r","message":{"id":"m","model":"x","usage":{"output_tokens":1}}}
{"type":"assistant","timestamp":"2026-12-20T10:00:09Z","sessionId":"s","requestId":"r","message":{"id":"m","model":"x","usage":{"output_tokens":50}}}
{"type":"assistant","timestamp":"2026-12-20T10:00:06Z","sessionId":"s","requestId":"r","message":{"id":"m","model":"x","usage":{"output_tokens":9}}}`)
	write(t, root, "projects/p/s/subagents/agent-1.jsonl",
		`{"type":"assistant","timestamp":"2026-12-20T10:00:00Z","isSidechain":true,"requestId":"r2","message":{"id":"m2","model":"x","usage":{"output_tokens":7}}}
`)
	rep, _ := Analyze(root, time.Time{})
	if rep.Messages != 2 || rep.Totals.Output != 57 {
		t.Fatalf("%+v", rep.Totals)
	}
}
