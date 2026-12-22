// Package usage reads Claude Code session transcripts (~/.claude/projects/*/*.jsonl) and reports
// token usage and the prompts that were sent. It only reads local files; nothing is intercepted.
package usage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxPromptChars = 500
	maxPrompts     = 200
	maxSessions    = 200
	maxTitleChars  = 120
)

// Tokens is a token count split the way the Anthropic API reports it.
type Tokens struct {
	Input         int64 `json:"input"`
	Output        int64 `json:"output"`
	CacheCreation int64 `json:"cacheCreation"`
	CacheRead     int64 `json:"cacheRead"`
}

func (t *Tokens) add(o Tokens) {
	t.Input += o.Input
	t.Output += o.Output
	t.CacheCreation += o.CacheCreation
	t.CacheRead += o.CacheRead
}

// Total is the sum of all four buckets.
func (t Tokens) Total() int64 { return t.Input + t.Output + t.CacheCreation + t.CacheRead }

type Prompt struct {
	Time      time.Time `json:"time"`
	SessionID string    `json:"sessionId"`
	Project   string    `json:"project"`
	Text      string    `json:"text"`
	Truncated bool      `json:"truncated"`
}

type Bucket struct {
	Key      string `json:"key"`
	Tokens   Tokens `json:"tokens"`
	Total    int64  `json:"total"`
	Messages int    `json:"messages"`
	Prompts  int    `json:"prompts"`
	// Set on session buckets only.
	Project string `json:"project,omitempty"`
	Title   string `json:"title,omitempty"`
}

type Report struct {
	Exists    bool      `json:"exists"`
	Since     time.Time `json:"since"`
	Totals    Tokens    `json:"totals"`
	Total     int64     `json:"total"`
	Messages  int       `json:"messages"`
	Prompts   int       `json:"promptCount"`
	ByDay     []Bucket  `json:"byDay"`
	ByModel   []Bucket  `json:"byModel"`
	ByProject []Bucket  `json:"byProject"`
	BySession []Bucket  `json:"bySession"`
	Recent    []Prompt  `json:"recentPrompts"`
	Skipped   int       `json:"skippedLines"`
}

type line struct {
	Type      string    `json:"type"`
	Timestamp time.Time `json:"timestamp"`
	SessionID string    `json:"sessionId"`
	Cwd       string    `json:"cwd"`
	IsMeta    bool      `json:"isMeta"`
	// Sidechain (subagent) and compaction records are not typed by the user.
	IsSidechain      bool   `json:"isSidechain"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	RequestID        string `json:"requestId"`
	Message          struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			In     int64 `json:"input_tokens"`
			Out    int64 `json:"output_tokens"`
			Create int64 `json:"cache_creation_input_tokens"`
			Read   int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

type aggregator struct {
	since   time.Time
	rep     Report
	day     map[string]*Bucket
	model   map[string]*Bucket
	project map[string]*Bucket
	session map[string]*Bucket
	prompts []Prompt
	// A streamed assistant reply is logged several times with the same ids and growing usage.
	// Keep only the last record per reply.
	replies map[string]reply
}

type reply struct {
	t       time.Time
	session string
	project string
	model   string
	tok     Tokens
}

// dayKey is the calendar day in the machine's timezone: Stitch runs locally, so that is the user's day.
func dayKey(t time.Time) string { return t.Local().Format("2006-01-02") }

// windowStart is the local midnight that begins a window of n calendar days ending on now's day.
func windowStart(now time.Time, n int) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d-(n-1), 0, 0, 0, 0, now.Location())
}

func bucket(m map[string]*Bucket, k string) *Bucket {
	b, ok := m[k]
	if !ok {
		b = &Bucket{Key: k}
		m[k] = b
	}
	return b
}

// Analyze reads every transcript under root (the ~/.claude directory) and aggregates activity at or
// after since (zero means all time). A missing root yields an empty report, not an error.
func Analyze(root string, since time.Time) (*Report, error) {
	a := &aggregator{
		since: since, day: map[string]*Bucket{}, model: map[string]*Bucket{},
		project: map[string]*Bucket{}, session: map[string]*Bucket{}, replies: map[string]reply{},
	}
	a.rep.Since = since
	files, err := filepath.Glob(filepath.Join(root, "projects", "*", "*.jsonl"))
	if err != nil {
		return nil, err
	}
	// Newer Claude Code versions keep subagent transcripts under <session>/subagents/.
	sub, _ := filepath.Glob(filepath.Join(root, "projects", "*", "*", "subagents", "*.jsonl"))
	files = append(files, sub...)
	if fi, err := os.Stat(filepath.Join(root, "projects")); err == nil && fi.IsDir() {
		a.rep.Exists = true
	}
	for _, f := range files {
		fi, err := os.Lstat(f)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		// A file not modified since the cutoff cannot hold newer records.
		if !since.IsZero() && fi.ModTime().Before(since) {
			continue
		}
		a.readFile(f)
	}
	return a.finish(), nil
}

// source is the transcript file being read. cwd is the first working directory it records, so a
// session that later moves into a subfolder still counts as one project.
type source struct {
	session, fallbackProject, cwd string
}

func (a *aggregator) readFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	src := source{
		session:         strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		fallbackProject: filepath.Base(filepath.Dir(path)),
	}
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		b, err := r.ReadBytes('\n')
		if len(b) > 0 {
			a.handle(b, &src)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				a.rep.Skipped++
			}
			return
		}
	}
}

func (a *aggregator) handle(b []byte, src *source) {
	if len(bytes.TrimSpace(b)) == 0 {
		return
	}
	var l line
	if err := json.Unmarshal(b, &l); err != nil {
		a.rep.Skipped++
		return
	}
	if src.cwd == "" {
		src.cwd = l.Cwd
	}
	if l.Timestamp.IsZero() || (!a.since.IsZero() && l.Timestamp.Before(a.since)) {
		return
	}
	session := l.SessionID
	if session == "" {
		session = src.session
	}
	project := src.cwd
	if project == "" {
		project = src.fallbackProject
	}
	switch l.Type {
	case "assistant":
		u := l.Message.Usage
		if u == nil || l.Message.Model == "<synthetic>" {
			return
		}
		key := l.Message.ID + "|" + l.RequestID
		if l.Message.ID == "" && l.RequestID == "" {
			key = session + "|" + l.Timestamp.String()
		}
		// Streamed chunks share ids and usage only grows: keep the per-field max, and the
		// earliest timestamp/session so a copied or resumed transcript cannot move the spend.
		cur, seen := a.replies[key]
		nt := Tokens{u.In, u.Out, u.Create, u.Read}
		if seen {
			nt = Tokens{max(cur.tok.Input, nt.Input), max(cur.tok.Output, nt.Output),
				max(cur.tok.CacheCreation, nt.CacheCreation), max(cur.tok.CacheRead, nt.CacheRead)}
			if !l.Timestamp.After(cur.t) {
				cur.t, cur.session, cur.project = l.Timestamp, session, project
			}
			cur.tok = nt
			a.replies[key] = cur
			return
		}
		a.replies[key] = reply{l.Timestamp, session, project, l.Message.Model, nt}
	case "user":
		if l.IsMeta || l.IsSidechain || l.IsCompactSummary {
			return
		}
		text, ok := promptText(l.Message.Content)
		if !ok {
			return
		}
		a.rep.Prompts++
		bucket(a.session, session).Prompts++
		bucket(a.project, project).Prompts++
		bucket(a.day, dayKey(l.Timestamp)).Prompts++
		p := Prompt{Time: l.Timestamp, SessionID: session, Project: project, Text: text}
		if utf8.RuneCountInString(text) > maxPromptChars {
			p.Text = string([]rune(text)[:maxPromptChars])
			p.Truncated = true
		}
		a.prompts = append(a.prompts, p)
	}
}

var injectedPrefixes = []string{"<command-name>", "<command-message>", "<local-command-",
	"<system-reminder>", "<user-prompt-submit-hook>", "[Request interrupted"}

func isInjected(s string) bool {
	for _, p := range injectedPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// promptText returns the text a human typed. Tool results and system-injected blocks are not prompts.
func promptText(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		s = strings.TrimSpace(s)
		return s, s != "" && !isInjected(s)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return "", false
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, strings.TrimSpace(b.Text))
		}
	}
	s = strings.Join(parts, "\n")
	return s, s != "" && !isInjected(s)
}

func sorted(m map[string]*Bucket, byKey bool) []Bucket {
	out := make([]Bucket, 0, len(m))
	for _, b := range m {
		b.Total = b.Tokens.Total()
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool {
		if byKey || out[i].Total == out[j].Total {
			return out[i].Key < out[j].Key
		}
		return out[i].Total > out[j].Total
	})
	return out
}

func sessionTitle(prompt string) string {
	t := []rune(strings.Join(strings.Fields(prompt), " "))
	if len(t) > maxTitleChars {
		t = t[:maxTitleChars]
	}
	return string(t)
}

// labelSessions names each session after its earliest prompt, and gives it the project of its
// earliest record. It needs every prompt, sorted newest first.
func (a *aggregator) labelSessions() {
	first := map[string]time.Time{}
	place := func(session, project string, t time.Time) {
		if cur, ok := first[session]; !ok || t.Before(cur) {
			first[session] = t
			bucket(a.session, session).Project = project
		}
	}
	for _, p := range a.prompts {
		bucket(a.session, p.SessionID).Title = sessionTitle(p.Text)
		place(p.SessionID, p.Project, p.Time)
	}
	for _, r := range a.replies {
		place(r.session, r.project, r.t)
	}
}

func (a *aggregator) finish() *Report {
	sort.Slice(a.prompts, func(i, j int) bool { return a.prompts[i].Time.After(a.prompts[j].Time) })
	a.labelSessions()
	for _, r := range a.replies {
		a.rep.Totals.add(r.tok)
		a.rep.Messages++
		for _, b := range []*Bucket{
			bucket(a.day, dayKey(r.t)), bucket(a.model, r.model),
			bucket(a.project, r.project), bucket(a.session, r.session),
		} {
			b.Tokens.add(r.tok)
			b.Messages++
		}
	}
	a.rep.Total = a.rep.Totals.Total()
	a.rep.ByDay = sorted(a.day, true)
	a.rep.ByModel = sorted(a.model, false)
	a.rep.ByProject = sorted(a.project, false)
	a.rep.BySession = sorted(a.session, false)
	if len(a.rep.BySession) > maxSessions {
		a.rep.BySession = a.rep.BySession[:maxSessions]
	}
	if len(a.prompts) > maxPrompts {
		a.prompts = a.prompts[:maxPrompts]
	}
	if a.prompts == nil {
		a.prompts = []Prompt{}
	}
	a.rep.Recent = a.prompts
	return &a.rep
}
