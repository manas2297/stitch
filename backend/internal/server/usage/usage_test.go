package usage

import (
	"encoding/json"
	"fmt"
	"maps"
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

func TestWindowStart(t *testing.T) {
	now := time.Date(2026, 3, 10, 15, 4, 5, 0, time.UTC)
	if got := windowStart(now, 1); !got.Equal(time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("n=1: %v", got)
	}
	if got := windowStart(now, 7); !got.Equal(time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("n=7: %v", got)
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("no timezone data")
	}
	// Clocks changed on 2026-03-08, inside this window.
	got := windowStart(time.Date(2026, 3, 10, 0, 30, 0, 0, ny), 7)
	if !got.Equal(time.Date(2026, 3, 4, 0, 0, 0, 0, ny)) || got.Hour() != 0 {
		t.Fatalf("dst: %v", got)
	}
}

func TestWindowStartWhereMidnightIsSkipped(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Skip("no timezone data")
	}
	got := windowStart(time.Date(2026, 9, 8, 12, 0, 0, 0, loc), 3)
	if got.Format("2006-01-02 15") != "2026-09-06 01" {
		t.Fatalf("%v", got)
	}
}

func TestCopiedTranscriptCountsOnce(t *testing.T) {
	root := t.TempDir()
	rec := func(session string) string {
		return `{"type":"user","uuid":"u1","timestamp":"2026-12-20T10:00:00Z","sessionId":"` + session + `","message":{"content":"one"}}
{"type":"assistant","timestamp":"2026-12-20T10:00:01Z","sessionId":"` + session + `","requestId":"r","message":{"id":"m","model":"x","usage":{"output_tokens":7}}}
{"type":"user","timestamp":"2026-12-20T10:00:02Z","sessionId":"` + session + `","message":{"content":"no uuid"}}
`
	}
	write(t, root, "projects/p/a.jsonl", rec("a"))
	write(t, root, "projects/p/b.jsonl", rec("b"))
	rep, _ := Analyze(root, time.Time{})
	// Records without a uuid cannot be matched, so both copies stay.
	if rep.Prompts != 3 || rep.Messages != 1 {
		t.Fatalf("prompts %d replies %d", rep.Prompts, rep.Messages)
	}
	for _, s := range rep.BySession {
		if s.Key == "a" && (s.Total != 7 || s.Prompts != 2) || s.Key == "b" && (s.Total != 0 || s.Prompts != 1) {
			t.Fatalf("copy moved usage: %+v", rep.BySession)
		}
	}
}

func TestInjectedText(t *testing.T) {
	for _, c := range []struct{ name, content, want string }{
		{"reminder block then text", `[{"type":"text","text":"<system-reminder>x</system-reminder>"},{"type":"text","text":"typed"}]`, "typed"},
		{"reminder and text in one string", `"<system-reminder>x</system-reminder>\n\ntyped"`, "typed"},
		{"several wrappers", `"<ide_opened_file>f</ide_opened_file><ide_selection>s</ide_selection> typed"`, "typed"},
		{"task notification", `"<task-notification>\n<task-id>1</task-id></task-notification>"`, ""},
		{"wake with attributes", `"<wake reason=\"x\">go</wake>"`, ""},
		{"slash command", `"<command-message>x</command-message>\n<command-name>/x</command-name>\n<command-args>y</command-args>"`, ""},
		{"shell command", `"<bash-input>ls</bash-input><bash-stdout>a</bash-stdout><bash-stderr></bash-stderr>"`, ""},
		{"user markup", `"<div> is broken"`, "<div> is broken"},
		{"unclosed known tag", `"<task-notification> shows up as a prompt"`, "<task-notification> shows up as a prompt"},
		{"longer tag name", `"<wakeup>x</wakeup>"`, "<wakeup>x</wakeup>"},
	} {
		if got, kind := promptText(json.RawMessage(c.content)); got != c.want || (kind == typedPrompt) != (c.want != "") {
			t.Errorf("%s: got %q, %v", c.name, got, kind)
		}
	}
}

func TestOnlyHumanOriginIsAPrompt(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/p/a.jsonl",
		`{"type":"user","timestamp":"2026-12-20T10:00:00Z","origin":{"kind":"human"},"message":{"content":"typed"}}
{"type":"user","timestamp":"2026-12-20T10:00:01Z","origin":{"kind":"task-notification"},"message":{"content":"done"}}
{"type":"user","timestamp":"2026-12-20T10:00:02Z","message":{"content":"older format"}}
`)
	rep, _ := Analyze(root, time.Time{})
	if rep.Prompts != 2 {
		t.Fatalf("%+v", rep.Recent)
	}
}

func TestDaysAreLocal(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("IST", 5*3600+1800)
	defer func() { time.Local = old }()
	root := t.TempDir()
	write(t, root, "projects/p/a.jsonl",
		`{"type":"user","timestamp":"2026-12-20T20:00:00Z","message":{"content":"late"}}
{"type":"assistant","timestamp":"2026-12-20T20:00:01Z","requestId":"r","message":{"id":"m","model":"x","usage":{"output_tokens":7}}}
`)
	rep, _ := Analyze(root, time.Time{})
	if len(rep.ByDay) != 1 || rep.ByDay[0].Key != "2026-12-21" || rep.ByDay[0].Prompts != 1 || rep.ByDay[0].Total != 7 {
		t.Fatalf("%+v", rep.ByDay)
	}
}

func TestProjectIsWhereTheSessionStarted(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/p/s.jsonl",
		`{"type":"user","timestamp":"2026-11-01T10:00:00Z","sessionId":"s","cwd":"/r/a","message":{"content":"old"}}
{"type":"user","timestamp":"2026-12-20T10:00:00Z","sessionId":"s","cwd":"/r/a/sub","message":{"content":"first  in\nwindow"}}
{"type":"assistant","timestamp":"2026-12-20T10:00:01Z","sessionId":"s","cwd":"/r/a/sub/deep","requestId":"r","message":{"id":"m","model":"x","usage":{"output_tokens":7}}}
`)
	rep, _ := Analyze(root, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if len(rep.ByProject) != 1 || rep.ByProject[0].Key != "/r/a" || rep.Recent[0].Project != "/r/a" {
		t.Fatalf("%+v", rep.ByProject)
	}
	if s := rep.BySession[0]; s.Project != "/r/a" || s.Title != "first in window" {
		t.Fatalf("%+v", s)
	}
}

func TestSessionTitleSurvivesPromptCap(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	start := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for i := 0; i < maxPrompts+5; i++ {
		text := "later"
		if i == 0 {
			text = strings.Repeat("é", maxTitleChars+30)
		}
		fmt.Fprintf(&b, `{"type":"user","timestamp":%q,"sessionId":"s","message":{"content":%q}}`+"\n",
			start.Add(time.Duration(i)*time.Second).Format(time.RFC3339), text)
	}
	write(t, root, "projects/p/s.jsonl", b.String())
	rep, _ := Analyze(root, time.Time{})
	if len(rep.Recent) != maxPrompts || rep.Prompts != maxPrompts+5 {
		t.Fatalf("prompts: %d of %d", len(rep.Recent), rep.Prompts)
	}
	if got := rep.BySession[0].Title; got != strings.Repeat("é", maxTitleChars) {
		t.Fatalf("title %q", got)
	}
}

func TestEmptyReportHasPromptArray(t *testing.T) {
	rep, _ := Analyze(t.TempDir(), time.Time{})
	b, err := json.Marshal(rep)
	if err != nil || !strings.Contains(string(b), `"recentPrompts":[]`) || !strings.Contains(string(b), `"topPrompts":[]`) {
		t.Fatalf("%v %s", err, b)
	}
}

func userLine(session, at, text string) string {
	return fmt.Sprintf(`{"type":"user","timestamp":"2026-12-20T%sZ","sessionId":%q,"message":{"content":%q}}`+"\n", at, session, text)
}

func replyLine(session, at, id string, out int) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":"2026-12-20T%sZ","sessionId":%q,"requestId":%q,"message":{"id":%q,"model":"x","usage":{"output_tokens":%d}}}`+"\n",
		at, session, id, id, out)
}

func TestTokensGoToTheLatestPromptInTheSession(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/p/s1.jsonl",
		replyLine("s1", "09:00:00", "r0", 1000)+ // before any prompt: unattributed
			userLine("s1", "10:00:00", "one")+
			replyLine("s1", "10:00:00", "r1", 1)+ // same instant counts
			userLine("s1", "11:00:00", "two")+
			replyLine("s1", "11:00:01", "r2", 20)+
			replyLine("s1", "10:30:00", "r3", 2)) // out of order
	write(t, root, "projects/p/s2.jsonl", userLine("s2", "10:15:00", "other")+replyLine("s2", "11:30:00", "r4", 300))
	write(t, root, "projects/p/s1/subagents/agent-1.jsonl", replyLine("s1", "11:05:00", "r5", 4000))
	rep, _ := Analyze(root, time.Time{})
	got := map[string][2]int64{}
	for _, p := range rep.Recent {
		got[p.Text] = [2]int64{p.Total, int64(p.Replies)}
	}
	want := map[string][2]int64{"one": {3, 2}, "two": {4020, 2}, "other": {300, 1}}
	if !maps.Equal(got, want) {
		t.Fatalf("%v", got)
	}
	if rep.Total != 5323 {
		t.Fatalf("unattributed replies must stay in the total: %d", rep.Total)
	}
	if rep.MedianPrompt != 300 || rep.HeavyPrompts != 0 {
		t.Fatalf("median %v, heavy %d with only 3 prompts", rep.MedianPrompt, rep.HeavyPrompts)
	}
}

func TestMedian(t *testing.T) {
	if a, b, c := median(nil), median([]int64{1, 2, 9}), median([]int64{1, 2, 3, 9}); a != 0 || b != 2 || c != 2.5 {
		t.Fatal(a, b, c)
	}
}

func TestPromptLevel(t *testing.T) {
	for _, c := range []struct {
		total int64
		rated int
		want  string
	}{{299, 5, ""}, {300, 5, "heavy"}, {999, 5, "heavy"}, {1000, 5, "veryHeavy"}, {1000, 4, ""}} {
		if got := promptLevel(c.total, 100, c.rated); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}

func TestHeavyPromptOlderThanTheRecentList(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := 0; i < maxPrompts+10; i++ {
		at := fmt.Sprintf("10:%02d:%02d", i/60, i%60)
		out := 10
		if i == 0 {
			out = 500
		}
		b.WriteString(userLine("s", at, fmt.Sprint("p", i)) + replyLine("s", at, fmt.Sprint("r", i), out))
	}
	write(t, root, "projects/p/s.jsonl", b.String())
	rep, _ := Analyze(root, time.Time{})
	if len(rep.TopPrompts) != maxTopPrompts || rep.TopPrompts[0].Text != "p0" || rep.TopPrompts[0].Level != "veryHeavy" {
		t.Fatalf("%+v", rep.TopPrompts)
	}
	if rep.HeavyPrompts != 1 || rep.HeavyTokens != 500 {
		t.Fatalf("%d, %d", rep.HeavyPrompts, rep.HeavyTokens)
	}
}

func TestCommandsEndAPromptsUsage(t *testing.T) {
	const slash = "<command-message>x</command-message>\n<command-name>/x</command-name>"
	const local = "<command-name>/model</command-name>\n<command-message>model</command-message>\n<command-args></command-args>"
	const printed = "<local-command-stdout>ok</local-command-stdout>"
	system := `{"type":"system","subtype":"local_command","timestamp":"2026-12-20T10:01:01Z","sessionId":"s"}` + "\n"
	toolResult := `{"type":"user","timestamp":"2026-12-20T10:01:00Z","sessionId":"s","message":{"content":[{"type":"tool_result","content":"<command-name>/x</command-name>"}]}}` + "\n"
	for _, c := range []struct {
		name, between string
		want          int64
	}{
		{"slash command", userLine("s", "10:01:00", slash), 10},
		{"shell command", userLine("s", "10:01:00", "<bash-input>ls</bash-input><bash-stdout>a</bash-stdout>"), 10},
		{"local command", userLine("s", "10:01:00", local) + userLine("s", "10:01:01", printed), 510},
		{"local command, output as a system record", userLine("s", "10:01:00", local) + system, 510},
		{"command name inside a tool result", toolResult, 510},
		{"command in another session", userLine("other", "10:01:00", slash), 510},
	} {
		root := t.TempDir()
		write(t, root, "projects/p/s.jsonl", userLine("s", "10:00:00", "one")+replyLine("s", "10:00:01", "r1", 10)+
			c.between+replyLine("s", "10:02:00", "r2", 500)+userLine("s", "10:03:00", "two")+replyLine("s", "10:03:01", "r3", 7))
		rep, _ := Analyze(root, time.Time{})
		if rep.Prompts != 2 || rep.Total != 517 || rep.Recent[1].Total != c.want || rep.Recent[0].Total != 7 {
			t.Errorf("%s: %d prompts, total %d, %+v", c.name, rep.Prompts, rep.Total, rep.Recent)
		}
	}
}

func TestForkedSessionKeepsUsageOnItsPrompt(t *testing.T) {
	root := t.TempDir()
	prompt := func(s string) string {
		return `{"type":"user","uuid":"u1","timestamp":"2026-12-20T10:00:00Z","sessionId":"` + s + `","message":{"content":"one"}}` + "\n"
	}
	write(t, root, "projects/p/a.jsonl", prompt("a")+replyLine("a", "10:00:01", "r1", 1))
	write(t, root, "projects/p/b.jsonl", prompt("b")+replyLine("b", "10:00:01", "r1", 1)+replyLine("b", "10:00:02", "r2", 700))
	rep, _ := Analyze(root, time.Time{})
	if rep.Prompts != 1 || rep.Recent[0].Total != 701 {
		t.Fatalf("%+v", rep.Recent)
	}
}

func TestSubagentBelongsToItsParentsProject(t *testing.T) {
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	const agent = `{"type":"assistant","timestamp":"2026-12-20T10:00:00Z","sessionId":"s","cwd":"/r/a/sub","requestId":"r","message":{"id":"m","model":"x","usage":{"output_tokens":7}}}`
	const parent = `{"type":"user","timestamp":"2026-11-01T10:00:00Z","sessionId":"s","cwd":"/r/a","message":{"content":"old"}}`
	for _, c := range []struct {
		name, want         string
		hasParent, expired bool
	}{{"parent in window", "/r/a", true, false}, {"parent not modified since", "/r/a", true, true}, {"no parent", "/r/a/sub", false, false}} {
		root := t.TempDir()
		write(t, root, "projects/p/s/subagents/agent-1.jsonl", agent)
		if c.hasParent {
			write(t, root, "projects/p/s.jsonl", parent)
		}
		if c.expired {
			old := since.AddDate(0, -1, 0)
			if err := os.Chtimes(filepath.Join(root, "projects/p/s.jsonl"), old, old); err != nil {
				t.Fatal(err)
			}
		}
		rep, _ := Analyze(root, since)
		if len(rep.ByProject) != 1 || rep.ByProject[0].Key != c.want {
			t.Errorf("%s: %+v", c.name, rep.ByProject)
		}
	}
}
