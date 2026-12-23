package usage

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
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
	if err != nil || !strings.Contains(string(b), `"recentPrompts":[]`) || !strings.Contains(string(b), `"topPrompts":[]`) ||
		!strings.Contains(string(b), `"sessionFlows":[]`) {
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

func uuidLine(uuid, session, at, text string) string {
	return strings.Replace(userLine(session, at, text), `{`, fmt.Sprintf(`{"uuid":%q,`, uuid), 1)
}

func prLine(session, at, url string) string {
	return fmt.Sprintf(`{"type":"pr-link","timestamp":%q,"sessionId":%q,"prNumber":7,"prUrl":%q,"prRepository":"o/r"}`+"\n", at, session, url)
}

// clock turns a number of seconds into a time of day after 10:00.
func clock(s int) string { return fmt.Sprintf("10:%02d:%02d", s/60, s%60) }

func flowOf(t *testing.T, rep *Report, session string) Flow {
	t.Helper()
	for _, f := range rep.Flows {
		if f.SessionID == session {
			return f
		}
	}
	t.Fatalf("no flow for %s in %+v", session, rep.Flows)
	return Flow{}
}

func texts(steps []Prompt) []string {
	var out []string
	for _, p := range steps {
		out = append(out, p.Text)
	}
	return out
}

func TestFlowGivesCommandsTheirTokens(t *testing.T) {
	const slash = "<command-message>x</command-message>\n<command-name>/x</command-name>\n<command-args>go</command-args>"
	root := t.TempDir()
	write(t, root, "projects/p/s.jsonl",
		replyLine("s", "09:00:00", "r0", 3)+
			userLine("s", "10:00:00", "one")+replyLine("s", "10:00:01", "r1", 10)+
			userLine("s", "10:01:00", slash)+replyLine("s", "10:01:01", "r2", 500)+
			userLine("s", "10:02:00", "<command-name>/model</command-name>")+
			userLine("s", "10:02:01", "<local-command-stdout>ok</local-command-stdout>")+
			// A prompt and a command at the same instant: the prompt gets the reply.
			userLine("s", "10:03:00", "two")+userLine("s", "10:03:00", "<bash-input>ls</bash-input>")+replyLine("s", "10:03:01", "r3", 7))
	rep, _ := Analyze(root, time.Time{})
	f := flowOf(t, rep, "s")
	if got, want := texts(f.Steps), []string{"one", "/x go", "!ls", "two"}; !slices.Equal(got, want) {
		t.Fatalf("steps %q", got)
	}
	for i, want := range []struct {
		total   int64
		command bool
	}{{10, false}, {500, true}, {0, true}, {7, false}} {
		if s := f.Steps[i]; s.Total != want.total || s.Command != want.command {
			t.Errorf("step %d: %+v", i+1, s)
		}
	}
	if f.UnattributedTokens != 3 || f.Total != 517 || f.Total+f.UnattributedTokens != rep.Total {
		t.Fatalf("total %d, unattributed %d, report %d", f.Total, f.UnattributedTokens, rep.Total)
	}
	if rep.Prompts != 2 || len(rep.Recent) != 2 || len(rep.TopPrompts) != 2 || rep.MedianPrompt != 8.5 {
		t.Fatalf("commands leaked into the prompt figures: %+v", rep)
	}
}

func TestCommandLine(t *testing.T) {
	for _, c := range []struct{ name, content, want string }{
		{"with args", `"<command-message>x</command-message>\n<command-name>/x</command-name>\n<command-args> a b </command-args>"`, "/x a b"},
		{"without args", `"<command-name>/x</command-name>\n<command-args></command-args>"`, "/x"},
		{"no slash", `"<command-name>x</command-name>"`, "/x"},
		{"message only", `"<command-message>x</command-message>"`, "/x"},
		{"shell", `"<bash-input>ls -la</bash-input><bash-stdout>a</bash-stdout>"`, "!ls -la"},
		{"blocks", `[{"type":"text","text":"<command-name>/x</command-name>"},{"type":"text","text":"<command-args>a</command-args>"}]`, "/x a"},
		{"command inside a reminder", `"<system-reminder><command-name>/no</command-name></system-reminder><command-name>/yes</command-name>"`, "/yes"},
		{"command inside args", `"<command-name>/x</command-name><command-args>see <bash-input>ls</bash-input></command-args>"`, "/x see <bash-input>ls</bash-input>"},
	} {
		if _, kind := promptText(json.RawMessage(c.content)); kind != commandText {
			t.Errorf("%s: kind %v", c.name, kind)
		}
		if got := commandLine(json.RawMessage(c.content)); got != c.want {
			t.Errorf("%s: got %q", c.name, got)
		}
	}
}

func TestLongCommandIsShortened(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/p/s.jsonl", userLine("s", "10:00:00",
		"<command-name>/x</command-name><command-args>"+strings.Repeat("é", 600)+"</command-args>"))
	rep, _ := Analyze(root, time.Time{})
	if s := flowOf(t, rep, "s").Steps[0]; !s.Truncated || len([]rune(s.Text)) != maxPromptChars {
		t.Fatalf("%+v", s)
	}
}

func TestCommandsAreRatedOnThePromptMedian(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := range 5 {
		b.WriteString(userLine("s", clock(i), fmt.Sprint("p", i)) + replyLine("s", clock(i), fmt.Sprint("r", i), 100))
	}
	b.WriteString(userLine("s", clock(60), "<command-name>/x</command-name>") + replyLine("s", clock(61), "big", 5000))
	write(t, root, "projects/p/s.jsonl", b.String())
	rep, _ := Analyze(root, time.Time{})
	if rep.MedianPrompt != 100 || rep.HeavyPrompts != 0 || rep.HeavyTokens != 0 {
		t.Fatalf("median %v, heavy %d, %d", rep.MedianPrompt, rep.HeavyPrompts, rep.HeavyTokens)
	}
	f := flowOf(t, rep, "s")
	if f.Steps[5].Level != "veryHeavy" || f.HeavySteps != 1 || f.HeavyTokens != 5000 || rep.HeavySessions != 1 {
		t.Fatalf("%+v", f)
	}
}

func TestForkSharesStepsWithTheOriginal(t *testing.T) {
	root := t.TempDir()
	const command = "<command-name>/x</command-name>"
	shared := func(s string) string {
		return uuidLine("u1", s, "10:00:00", "one") + replyLine(s, "10:00:01", "r1", 1) + uuidLine("u2", s, "10:01:00", command)
	}
	write(t, root, "projects/p/a.jsonl", shared("a")+replyLine("a", "10:01:01", "r2", 20))
	write(t, root, "projects/p/b.jsonl", shared("b")+replyLine("b", "10:01:02", "r3", 300)+
		uuidLine("u3", "b", "10:02:00", "own")+replyLine("b", "10:02:01", "r4", 4000))
	rep, _ := Analyze(root, time.Time{})
	a, b := flowOf(t, rep, "a"), flowOf(t, rep, "b")
	if !slices.Equal(texts(a.Steps), []string{"one", "/x"}) || a.Steps[1].Total != 320 || a.SharedSteps != 0 {
		t.Fatalf("original %+v", a)
	}
	if !slices.Equal(texts(b.Steps), []string{"own"}) || b.Total != 4000 || b.SharedSteps != 2 || b.UnattributedTokens != 0 {
		t.Fatalf("fork %+v", b)
	}
	if a.Total+b.Total != rep.Total {
		t.Fatalf("flows add up to %d of %d", a.Total+b.Total, rep.Total)
	}
}

func TestForkKeepingTheOriginalSessionID(t *testing.T) {
	root := t.TempDir()
	shared := uuidLine("u1", "z", "10:00:00", "one") + replyLine("z", "10:00:01", "r1", 1)
	write(t, root, "projects/p/z.jsonl", shared)
	write(t, root, "projects/p/b.jsonl", shared+uuidLine("u2", "b", "10:02:00", "own")+replyLine("b", "10:02:01", "r2", 40))
	rep, _ := Analyze(root, time.Time{})
	if f := flowOf(t, rep, "z"); f.Total != 1 || f.SharedSteps != 0 {
		t.Errorf("original %+v", f)
	}
	if f := flowOf(t, rep, "b"); f.Total != 40 || f.SharedSteps != 1 || len(f.Steps) != 1 {
		t.Errorf("fork %+v", f)
	}
}

func TestFlowPullRequests(t *testing.T) {
	const day = "2026-12-20T"
	const one, two = "https://github.com/o/r/pull/7", "https://github.com/o/other/pull/7"
	root := t.TempDir()
	write(t, root, "projects/p/a.jsonl",
		prLine("a", "2026-11-01T10:00:00Z", one)+
			userLine("a", "10:00:00", "one")+
			userLine("a", "10:01:00", "two")+
			prLine("a", day+"10:01:05Z", two)+
			prLine("a", day+"10:02:05Z", one)+
			prLine("a", day+"10:02:06Z", "javascript:alert(1)")+
			prLine("a", day+"10:02:07Z", "https:///pull/1")+
			prLine("a", day+"10:02:08Z", "")+
			userLine("a", "10:02:00", "three"))
	// A copied transcript repeats the original's links under the original's id.
	write(t, root, "projects/p/b.jsonl", prLine("a", day+"10:00:30Z", two)+userLine("b", "10:05:00", "other"))
	rep, _ := Analyze(root, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	prs := flowOf(t, rep, "a").PRs
	if len(prs) != 2 || rep.Skipped != 0 {
		t.Fatalf("%d skipped, %+v", rep.Skipped, prs)
	}
	if p := prs[0]; p.URL != one || p.Step != 0 || p.Time.Month() != time.November || p.Number != 7 || p.Repository != "o/r" {
		t.Errorf("linked before the window: %+v", p)
	}
	if p := prs[1]; p.URL != two || p.Step != 1 || p.Time.Second() != 30 {
		t.Errorf("earliest link: %+v", p)
	}
	if b := flowOf(t, rep, "b"); b.PRs == nil || len(b.PRs) != 0 {
		t.Errorf("copied links moved: %+v", b.PRs)
	}
}

func TestPullRequestBelongsToTheFirstSessionThatLinkedIt(t *testing.T) {
	const url, own = "https://github.com/o/r/pull/7", "https://github.com/o/r/pull/8"
	root := t.TempDir()
	// "a" sorts first but links the PR last; its own PR is not affected.
	write(t, root, "projects/p/a.jsonl", userLine("a", "10:00:00", "look")+prLine("a", "2026-12-20T10:00:05Z", url)+
		userLine("a", "10:01:00", "open")+prLine("a", "2026-12-20T10:01:05Z", own))
	write(t, root, "projects/p/reader.jsonl", userLine("reader", "10:00:00", "look")+prLine("reader", "2026-12-20T10:00:06Z", url))
	// The opener's file is older than the window, and its unreadable line is not reported.
	write(t, root, "projects/p/z.jsonl", "not json\n"+strings.ReplaceAll(userLine("z", "10:00:00", "make"), "12-20", "11-01")+
		prLine("z", "2026-11-01T10:00:05Z", url))
	past := time.Date(2026, 11, 1, 11, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(root, "projects/p/z.jsonl"), past, past); err != nil {
		t.Fatal(err)
	}
	for _, since := range []time.Time{{}, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)} {
		rep, _ := Analyze(root, since)
		a, reader := flowOf(t, rep, "a").PRs, flowOf(t, rep, "reader").PRs
		if len(a) != 2 || !a[0].OpenedElsewhere || a[0].Step != 1 || a[1].OpenedElsewhere {
			t.Errorf("since %v: a %+v", since, a)
		}
		if len(reader) != 1 || !reader[0].OpenedElsewhere {
			t.Errorf("since %v: reader %+v", since, reader)
		}
		if since.IsZero() {
			if z := flowOf(t, rep, "z").PRs; len(z) != 1 || z[0].OpenedElsewhere {
				t.Errorf("opener %+v", z)
			}
		} else if rep.Prompts != 3 || rep.Skipped != 0 || len(rep.BySession) != 2 {
			t.Errorf("the old file leaked into the report: %+v", rep)
		}
	}
}

func TestOnlyOpenedPullRequestsCountForHeavySessions(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := range 20 {
		b.WriteString(userLine("light", clock(i), "p") + replyLine("light", clock(i), fmt.Sprint("l", i), 10))
	}
	write(t, root, "projects/p/light.jsonl", b.String())
	for i, s := range []string{"opener", "reader"} {
		write(t, root, "projects/p/"+s+".jsonl", userLine(s, "10:00:00", "big")+replyLine(s, "10:00:01", s, 500)+
			prLine(s, "2026-12-20T"+clock(10+i)+"Z", "https://x.test/1"))
	}
	rep, _ := Analyze(root, time.Time{})
	if rep.HeavySessions != 2 || rep.HeavySessionPRs != 1 {
		t.Fatalf("%d heavy sessions, %d with a PR", rep.HeavySessions, rep.HeavySessionPRs)
	}
}

func TestFlowStepCap(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := range maxFlowSteps + 5 {
		b.WriteString(userLine("s", clock(i*2), fmt.Sprint("p", i+1)) + replyLine("s", clock(i*2), fmt.Sprint("r", i), 10))
	}
	b.WriteString(prLine("s", "2026-12-20T"+clock(5)+"Z", "https://x.test/1"))
	b.WriteString(prLine("s", "2026-12-20T11:00:00Z", "https://x.test/2"))
	write(t, root, "projects/p/s.jsonl", b.String())
	rep, _ := Analyze(root, time.Time{})
	f := flowOf(t, rep, "s")
	if len(f.Steps) != maxFlowSteps || f.Steps[0].Text != "p6" || f.OmittedSteps != 5 || f.OmittedTokens != 50 || f.Total != 1050 {
		t.Fatalf("%d steps from %q, omitted %d (%d), total %d", len(f.Steps), f.Steps[0].Text, f.OmittedSteps, f.OmittedTokens, f.Total)
	}
	if f.PRs[0].Step != 3 || f.PRs[1].Step != maxFlowSteps+5 {
		t.Fatalf("%+v", f.PRs)
	}
}

func TestFlowSessions(t *testing.T) {
	// 60 light prompts in one session keep the median at 10.
	light := func() string {
		var b strings.Builder
		for i := range 60 {
			b.WriteString(userLine("light", clock(i), "p") + replyLine("light", clock(i), fmt.Sprint("l", i), 10))
		}
		return b.String()
	}
	root := t.TempDir()
	write(t, root, "projects/p/light.jsonl", light())
	for i := range maxFlows + 1 {
		s := fmt.Sprintf("s%02d", i)
		body := userLine(s, "10:00:00", "big") + replyLine(s, "10:00:01", s, 50+i)
		if i < 2 {
			body += prLine(s, "2026-12-20T10:00:02Z", "https://x.test/"+s)
		}
		write(t, root, "projects/p/"+s+".jsonl", body)
	}
	rep, _ := Analyze(root, time.Time{})
	if len(rep.Flows) != maxFlows || rep.Flows[0].SessionID != "s20" || rep.Flows[maxFlows-1].SessionID != "s01" {
		t.Fatalf("%d flows, first %s", len(rep.Flows), rep.Flows[0].SessionID)
	}
	// s00 is cut from the list but still counted.
	if rep.HeavySessions != maxFlows+1 || rep.HeavySessionPRs != 2 {
		t.Fatalf("%d heavy sessions, %d with a PR", rep.HeavySessions, rep.HeavySessionPRs)
	}

	root = t.TempDir()
	write(t, root, "projects/p/light.jsonl", light())
	write(t, root, "projects/p/a.jsonl", userLine("a", "10:00:00", "small")+replyLine("a", "10:00:01", "ra", 5))
	rep, _ = Analyze(root, time.Time{})
	if len(rep.Flows) != 2 || rep.Flows[0].SessionID != "light" || rep.HeavySessions != 0 {
		t.Fatalf("without heavy steps: %+v", rep.Flows)
	}
}

func TestCommandOnlySession(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/p/s.jsonl", userLine("s", "10:00:00", "<command-name>/x</command-name>")+replyLine("s", "10:00:01", "r", 5))
	write(t, root, "projects/p/quiet.jsonl", userLine("quiet", "10:00:00", "<command-name>/y</command-name>"))
	rep, _ := Analyze(root, time.Time{})
	if f := flowOf(t, rep, "s"); f.Title != "/x" || f.Project != "p" {
		t.Fatalf("%+v", f)
	}
	if f := flowOf(t, rep, "quiet"); f.Title != "/y" || f.Project != "p" {
		t.Fatalf("%+v", f)
	}
	if len(rep.BySession) != 1 || rep.BySession[0].Title != "" {
		t.Fatalf("session list changed: %+v", rep.BySession)
	}
}

func titleLine(kind, session, title string) string {
	return fmt.Sprintf(`{"type":"%s-title","sessionId":%q,"%sTitle":%q}`+"\n", kind, session, kind, title)
}

func TestSessionTitles(t *testing.T) {
	root := t.TempDir()
	say := func(s, text string) string { return userLine(s, "10:00:00", text) + replyLine(s, "10:00:01", s, 5) }
	write(t, root, "projects/p/custom.jsonl", say("custom", "yes")+titleLine("custom", "custom", "Old")+
		titleLine("custom", "custom", "New\n name")+titleLine("ai", "custom", "Generated")+titleLine("custom", "custom", ""))
	write(t, root, "projects/p/ai.jsonl", say("ai", "yes")+titleLine("ai", "ai", "First")+titleLine("ai", "ai", "Generated"))
	write(t, root, "projects/p/plain.jsonl", say("plain", "first prompt")+titleLine("custom", "plain", " "))
	write(t, root, "projects/p/command.jsonl", say("command", "<command-name>/x</command-name>")+titleLine("ai", "command", "Named"))
	// Copies on both sides of the originals in path order; "gone" only survives as a copy.
	for _, f := range []string{"a-copy", "z-copy"} {
		write(t, root, "projects/p/"+f+".jsonl", titleLine("custom", "custom", "Stale")+titleLine("custom", "ai", "Stale")+
			titleLine("custom", "unknown", "No activity")+say("gone", "yes")+titleLine("ai", "gone", "From a copy"))
	}
	rep, _ := Analyze(root, time.Time{})
	want := map[string]string{"custom": "New name", "ai": "Generated", "plain": "first prompt", "command": "Named", "gone": "From a copy"}
	got := map[string]string{}
	for _, b := range rep.BySession {
		got[b.Key] = b.Title
		if f := flowOf(t, rep, b.Key); f.Title != b.Title {
			t.Errorf("%s: flow %q, session list %q", b.Key, f.Title, b.Title)
		}
	}
	if !maps.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
}

// contextLine is a reply whose context is input + write + read tokens.
func contextLine(session, at, id string, input, write, read int) string {
	usage := fmt.Sprintf(`"usage":{"input_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d,`, input, write, read)
	return strings.Replace(replyLine(session, at, id, 1), `"usage":{`, usage, 1)
}

func sidechain(line string) string { return strings.Replace(line, `{`, `{"isSidechain":true,`, 1) }

func compactLine(uuid, session, at string) string {
	return fmt.Sprintf(`{"type":"system","subtype":"compact_boundary","uuid":%q,"timestamp":"2026-12-20T%sZ","sessionId":%q}`+"\n", uuid, at, session)
}

func TestContextPerStep(t *testing.T) {
	root := t.TempDir()
	forked := contextLine("s", "10:00:01", "r1", 1, 20, 300)
	write(t, root, "projects/p/s.jsonl",
		userLine("s", "10:00:00", "one")+forked+
			contextLine("s", "10:00:02", "r2", 1, 2, 3)+
			sidechain(contextLine("s", "10:00:03", "r3", 9000, 0, 0))+
			userLine("s", "10:01:00", "two")+
			// One streamed reply: the merged usage counts.
			contextLine("s", "10:01:01", "r4", 5, 100, 0)+contextLine("s", "10:01:02", "r4", 5, 0, 50)+
			userLine("s", "10:02:00", "three"))
	// Some subagent records lack the sidechain flag. This one also repeats a reply of its parent.
	write(t, root, "projects/p/s/subagents/agent-1.jsonl", sidechain(forked)+contextLine("s", "10:02:01", "r5", 8000, 0, 0))
	rep, _ := Analyze(root, time.Time{})
	steps := flowOf(t, rep, "s").Steps
	for i, want := range []int64{321, 155, 0} {
		if steps[i].Context != want {
			t.Errorf("step %d: context %d, want %d", i+1, steps[i].Context, want)
		}
	}
	if steps[2].Total != 8001 || rep.Recent[2].Context != 321 {
		t.Fatalf("%+v", rep.Recent)
	}
}

func TestCompactions(t *testing.T) {
	root := t.TempDir()
	old := strings.ReplaceAll(compactLine("c0", "s", "10:00:00"), "12-20", "11-01")
	body := func(s string) string {
		return old + compactLine("c1", s, "09:00:00") + // before the first step
			uuidLine("u1", s, "10:00:00", "one") + compactLine("c2", s, "10:00:00") + compactLine("c3", s, "10:00:30") +
			uuidLine("u2", s, "10:01:00", "two") + sidechain(compactLine("c4", s, "10:01:30")) +
			uuidLine("u3", s, "10:02:00", "three") + compactLine("c5", s, "10:02:30")
	}
	write(t, root, "projects/p/s.jsonl", body("s"))
	write(t, root, "projects/p/copy.jsonl", body("copy"))
	write(t, root, "projects/p/s/subagents/agent-1.jsonl", compactLine("c6", "s", "10:01:40"))
	rep, _ := Analyze(root, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if rep.Prompts != 3 {
		t.Fatalf("%d prompts", rep.Prompts)
	}
	for i, want := range []int{1, 0, 2} { // newest first
		if got := rep.Recent[i].Compactions; got != want {
			t.Errorf("%s: %d compactions, want %d", rep.Recent[i].Text, got, want)
		}
	}

	root = t.TempDir()
	write(t, root, "projects/p/s.jsonl", strings.ReplaceAll(userLine("s", "10:00:00", "old"), "12-20", "11-01")+old)
	rep, _ = Analyze(root, time.Time{})
	if rep.Recent[0].Compactions != 1 {
		t.Fatalf("without a window: %+v", rep.Recent)
	}
}

func TestForkKeepsItsContextOffTheOriginal(t *testing.T) {
	root := t.TempDir()
	shared := func(s string) string {
		return uuidLine("u1", s, "10:00:00", "one") + contextLine(s, "10:00:01", "r1", 0, 0, 100)
	}
	write(t, root, "projects/p/a.jsonl", shared("a"))
	// The fork replies and compacts before its first own prompt.
	write(t, root, "projects/p/b.jsonl", shared("b")+
		contextLine("b", "10:00:02", "r2", 0, 0, 900)+compactLine("c1", "b", "10:00:03")+
		uuidLine("u2", "b", "10:01:00", "own")+contextLine("b", "10:01:01", "r3", 0, 0, 50)+compactLine("c2", "b", "10:01:02"))
	rep, _ := Analyze(root, time.Time{})
	if s := flowOf(t, rep, "a").Steps[0]; s.Context != 100 || s.Compactions != 0 || s.Total != 1002 || s.Replies != 2 {
		t.Errorf("original %+v", s)
	}
	if s := flowOf(t, rep, "b").Steps[0]; s.Context != 50 || s.Compactions != 1 || s.Total != 51 {
		t.Errorf("fork %+v", s)
	}
}

func TestLargeContextTotals(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/p/s.jsonl",
		contextLine("s", "09:00:00", "r0", 0, 0, largeContext)+ // before any step still counts
			userLine("s", "10:00:00", "one")+
			contextLine("s", "10:00:01", "r1", 1, largeContext-2, 0)+
			contextLine("s", "10:00:02", "r2", 1, 1, largeContext-2)+
			sidechain(contextLine("s", "10:00:03", "r3", largeContext, 0, 0)))
	write(t, root, "projects/p/s/subagents/agent-1.jsonl", contextLine("s", "10:00:04", "r4", largeContext, 0, 0))
	rep, _ := Analyze(root, time.Time{})
	if rep.LargeContextReplies != 2 || rep.LargeContextTokens != 2*(largeContext+1) || rep.LargeContextThreshold != largeContext {
		t.Fatalf("%d replies, %d tokens, threshold %d", rep.LargeContextReplies, rep.LargeContextTokens, rep.LargeContextThreshold)
	}
}

func TestFlowsFillUpWithLightSessions(t *testing.T) {
	root := t.TempDir()
	// The light sessions use more in total than the heavy one, but none of their steps is heavy.
	for i := range maxFlows + 2 {
		s := fmt.Sprintf("s%02d", i)
		var b strings.Builder
		for j := range 10 + i {
			b.WriteString(userLine(s, clock(j), "p") + replyLine(s, clock(j), fmt.Sprint(s, "-", j), 10))
		}
		write(t, root, "projects/p/"+s+".jsonl", b.String())
	}
	write(t, root, "projects/p/heavy.jsonl", userLine("heavy", "10:00:00", "big")+replyLine("heavy", "10:00:01", "h", 50))
	rep, _ := Analyze(root, time.Time{})
	if len(rep.Flows) != maxFlows || rep.HeavySessions != 1 {
		t.Fatalf("%d flows, %d heavy", len(rep.Flows), rep.HeavySessions)
	}
	first, second, last := rep.Flows[0].SessionID, rep.Flows[1].SessionID, rep.Flows[maxFlows-1].SessionID
	if first != "heavy" || second != "s21" || last != "s03" {
		t.Fatalf("order: %s, %s … %s", first, second, last)
	}
}
