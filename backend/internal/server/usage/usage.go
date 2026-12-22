// Package usage reads Claude Code session transcripts (~/.claude/projects/*/*.jsonl) and reports
// token usage and the prompts that were sent. It only reads local files; nothing is intercepted.
package usage

import (
	"bufio"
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
	RequestID string    `json:"requestId"`
	Message   struct {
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
	if fi, err := os.Stat(filepath.Join(root, "projects")); err == nil && fi.IsDir() {
		a.rep.Exists = true
	}
	for _, f := range files {
		if fi, err := os.Lstat(f); err != nil || !fi.Mode().IsRegular() {
			continue
		}
		a.readFile(f)
	}
	return a.finish(), nil
}

func (a *aggregator) readFile(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	fallbackSession := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	fallbackProject := filepath.Base(filepath.Dir(path))
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		b, err := r.ReadBytes('\n')
		if len(b) > 0 {
			a.handle(b, fallbackSession, fallbackProject)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				a.rep.Skipped++
			}
			return
		}
	}
}

func (a *aggregator) handle(b []byte, fbSession, fbProject string) {
	if len(strings.TrimSpace(string(b))) == 0 {
		return
	}
	var l line
	if err := json.Unmarshal(b, &l); err != nil {
		a.rep.Skipped++
		return
	}
	if l.Timestamp.IsZero() || (!a.since.IsZero() && l.Timestamp.Before(a.since)) {
		return
	}
	session := l.SessionID
	if session == "" {
		session = fbSession
	}
	project := l.Cwd
	if project == "" {
		project = fbProject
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
		a.replies[key] = reply{l.Timestamp, session, project, l.Message.Model,
			Tokens{u.In, u.Out, u.Create, u.Read}}
	case "user":
		if l.IsMeta {
			return
		}
		text, ok := promptText(l.Message.Content)
		if !ok {
			return
		}
		a.rep.Prompts++
		bucket(a.session, session).Prompts++
		bucket(a.project, project).Prompts++
		bucket(a.day, l.Timestamp.UTC().Format("2006-01-02")).Prompts++
		p := Prompt{Time: l.Timestamp, SessionID: session, Project: project, Text: text}
		if utf8.RuneCountInString(text) > maxPromptChars {
			p.Text = string([]rune(text)[:maxPromptChars])
			p.Truncated = true
		}
		a.prompts = append(a.prompts, p)
	}
}

// promptText returns the text a human typed. Tool results and system-injected blocks are not prompts.
func promptText(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		s = strings.TrimSpace(s)
		return s, s != "" && !strings.HasPrefix(s, "<")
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
	return s, s != "" && !strings.HasPrefix(s, "<")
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

func (a *aggregator) finish() *Report {
	for _, r := range a.replies {
		a.rep.Totals.add(r.tok)
		a.rep.Messages++
		for _, b := range []*Bucket{
			bucket(a.day, r.t.UTC().Format("2006-01-02")), bucket(a.model, r.model),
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
	if len(a.rep.BySession) > maxPrompts {
		a.rep.BySession = a.rep.BySession[:maxPrompts]
	}
	sort.Slice(a.prompts, func(i, j int) bool { return a.prompts[i].Time.After(a.prompts[j].Time) })
	if len(a.prompts) > maxPrompts {
		a.prompts = a.prompts[:maxPrompts]
	}
	a.rep.Recent = a.prompts
	return &a.rep
}
