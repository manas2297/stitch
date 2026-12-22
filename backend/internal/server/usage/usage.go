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
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxPromptChars = 500
	maxPrompts     = 200
	maxSessions    = 200
	maxTitleChars  = 120
	maxTopPrompts  = 20

	// A prompt is heavy relative to the median prompt; below minRatedPrompts a median says little.
	heavyRatio      = 3
	veryHeavyRatio  = 10
	minRatedPrompts = 5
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
	// Usage after this prompt, until the next one in its session.
	Tokens  Tokens `json:"tokens"`
	Total   int64  `json:"total"`
	Replies int    `json:"replies"`
	Level   string `json:"level,omitempty"` // "heavy", "veryHeavy" or empty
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

	TopPrompts []Prompt `json:"topPrompts"`
	// Median of the prompts that used any tokens.
	MedianPrompt float64 `json:"medianPromptTokens"`
	// Prompts rated heavy or above, over the whole window rather than the capped lists.
	HeavyPrompts int   `json:"heavyPromptCount"`
	HeavyTokens  int64 `json:"heavyPromptTokens"`
}

type line struct {
	Type      string    `json:"type"`
	UUID      string    `json:"uuid"`
	Timestamp time.Time `json:"timestamp"`
	SessionID string    `json:"sessionId"`
	Cwd       string    `json:"cwd"`
	IsMeta    bool      `json:"isMeta"`
	// Sidechain (subagent) and compaction records are not typed by the user.
	IsSidechain      bool   `json:"isSidechain"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	RequestID        string `json:"requestId"`
	// Origin says who produced a user record; older transcripts leave it out.
	Origin struct {
		Kind string `json:"kind"`
	} `json:"origin"`
	Message struct {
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
	rep     Report
	day     map[string]*Bucket
	model   map[string]*Bucket
	project map[string]*Bucket
	session map[string]*Bucket
	prompts []Prompt
	// Position in prompts by record uuid. A copied or resumed transcript repeats records.
	promptAt map[string]int
	replies  []reply
	// Position in replies by message and request id. A streamed assistant reply is logged several
	// times with the same ids and growing usage, and counts once.
	replyAt map[string]int
}

type reply struct {
	key     string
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
	d -= n - 1
	start := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	// Where clocks change at midnight, 00:00 may not exist and Go can answer 23:00 the day before.
	if start.Day() != time.Date(y, m, d, 12, 0, 0, 0, now.Location()).Day() {
		start = start.Add(time.Hour)
	}
	return start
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
		day: map[string]*Bucket{}, model: map[string]*Bucket{},
		project: map[string]*Bucket{}, session: map[string]*Bucket{},
		promptAt: map[string]int{}, replyAt: map[string]int{},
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
	var paths []string
	for _, f := range files {
		fi, err := os.Lstat(f)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		// A file not modified since the cutoff cannot hold newer records.
		if !since.IsZero() && fi.ModTime().Before(since) {
			continue
		}
		paths = append(paths, f)
	}
	// Decoding dominates the cost, so files are parsed in parallel, then merged in path order to keep
	// the result the same on every run.
	parsed := make([]*fileRecords, len(paths))
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(len(paths), runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			for i := range next {
				parsed[i] = parseFile(paths[i], since)
			}
		})
	}
	for i := range paths {
		next <- i
	}
	close(next)
	wg.Wait()
	for _, t := range parsed {
		a.merge(t)
	}
	return a.finish(), nil
}

// fileRecords is what one file contributes, before records repeated across files are dropped. cwd is
// the first working directory it records, so a session that later moves into a subfolder still counts
// as one project.
type fileRecords struct {
	session, fallbackProject, cwd string

	prompts []promptRecord
	replies []reply
	skipped int
}

type promptRecord struct {
	uuid string
	Prompt
}

func parseFile(path string, since time.Time) *fileRecords {
	t := &fileRecords{
		session:         strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		fallbackProject: filepath.Base(filepath.Dir(path)),
	}
	f, err := os.Open(path)
	if err != nil {
		return t
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		b, err := r.ReadBytes('\n')
		if len(b) > 0 {
			t.handle(b, since)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				t.skipped++
			}
			return t
		}
	}
}

func (t *fileRecords) handle(b []byte, since time.Time) {
	if len(bytes.TrimSpace(b)) == 0 {
		return
	}
	var l line
	if err := json.Unmarshal(b, &l); err != nil {
		t.skipped++
		return
	}
	if t.cwd == "" {
		t.cwd = l.Cwd
	}
	if l.Timestamp.IsZero() || (!since.IsZero() && l.Timestamp.Before(since)) {
		return
	}
	session := l.SessionID
	if session == "" {
		session = t.session
	}
	project := t.cwd
	if project == "" {
		project = t.fallbackProject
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
		t.replies = append(t.replies, reply{key, l.Timestamp, session, project, l.Message.Model,
			Tokens{u.In, u.Out, u.Create, u.Read}})
	case "user":
		if l.IsMeta || l.IsSidechain || l.IsCompactSummary || (l.Origin.Kind != "" && l.Origin.Kind != "human") {
			return
		}
		text, ok := promptText(l.Message.Content)
		if !ok {
			return
		}
		p := Prompt{Time: l.Timestamp, SessionID: session, Project: project, Text: text}
		if utf8.RuneCountInString(text) > maxPromptChars {
			p.Text = string([]rune(text)[:maxPromptChars])
			p.Truncated = true
		}
		t.prompts = append(t.prompts, promptRecord{l.UUID, p})
	}
}

// merge adds a transcript, dropping records already seen. The earliest copy of a prompt or reply
// decides its session, so a copied or resumed transcript cannot move the spend.
func (a *aggregator) merge(t *fileRecords) {
	a.rep.Skipped += t.skipped
	for _, r := range t.replies {
		i, seen := a.replyAt[r.key]
		if !seen {
			a.replyAt[r.key] = len(a.replies)
			a.replies = append(a.replies, r)
			continue
		}
		cur := &a.replies[i]
		// Usage only grows while a reply streams: keep the per-field max.
		cur.tok = Tokens{max(cur.tok.Input, r.tok.Input), max(cur.tok.Output, r.tok.Output),
			max(cur.tok.CacheCreation, r.tok.CacheCreation), max(cur.tok.CacheRead, r.tok.CacheRead)}
		if r.t.Before(cur.t) {
			cur.t, cur.session, cur.project = r.t, r.session, r.project
		}
	}
	for _, p := range t.prompts {
		if i, seen := a.promptAt[p.uuid]; seen && p.uuid != "" {
			if p.Time.Before(a.prompts[i].Time) {
				a.prompts[i] = p.Prompt
			}
			continue
		}
		a.promptAt[p.uuid] = len(a.prompts)
		a.prompts = append(a.prompts, p.Prompt)
	}
}

// injectedTags wrap text that Claude Code or an editor puts into user records: context, notifications,
// slash commands and shell output.
var injectedTags = []string{"system-reminder", "user-prompt-submit-hook", "ide_opened_file", "ide_selection",
	"task-notification", "wake", "side-sessions-event", "command-name", "command-message", "command-args",
	"local-command-caveat", "local-command-stdout", "local-command-stderr", "bash-input", "bash-stdout", "bash-stderr"}

// typedText strips the injected elements at the start of a text block and returns what follows. An
// unclosed or unknown tag is left alone: the user may be writing about markup.
func typedText(s string) string {
	for {
		s = strings.TrimSpace(s)
		rest, ok := cutInjected(s)
		if !ok {
			break
		}
		s = rest
	}
	if strings.HasPrefix(s, "[Request interrupted") {
		return ""
	}
	return s
}

func cutInjected(s string) (rest string, ok bool) {
	if !strings.HasPrefix(s, "<") {
		return "", false
	}
	for _, tag := range injectedTags {
		after, found := strings.CutPrefix(s[1:], tag)
		if !found || after == "" || !strings.ContainsRune("> \t\n", rune(after[0])) {
			continue
		}
		_, rest, ok = strings.Cut(after, "</"+tag+">")
		return rest, ok
	}
	return "", false
}

// promptText returns the text a human typed. Tool results and injected text are not prompts.
func promptText(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		s = typedText(s)
		return s, s != ""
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
		if b.Type != "text" {
			continue
		}
		if t := typedText(b.Text); t != "" {
			parts = append(parts, t)
		}
	}
	s = strings.Join(parts, "\n")
	return s, s != ""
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

// attribute credits each reply to the latest prompt in its session at or before it. Replies with no
// earlier prompt in the window stay out. Prompts must be sorted newest first.
func (a *aggregator) attribute() {
	bySession := map[string][]*Prompt{}
	for i := range a.prompts {
		p := &a.prompts[i]
		bySession[p.SessionID] = append(bySession[p.SessionID], p)
	}
	for _, r := range a.replies {
		ps := bySession[r.session]
		i := sort.Search(len(ps), func(i int) bool { return !ps[i].Time.After(r.t) })
		if i < len(ps) {
			ps[i].Tokens.add(r.tok)
			ps[i].Replies++
		}
	}
	for i := range a.prompts {
		a.prompts[i].Total = a.prompts[i].Tokens.Total()
	}
}

func median(sorted []int64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return float64(sorted[n/2])
	}
	return (float64(sorted[n/2-1]) + float64(sorted[n/2])) / 2
}

// promptLevel rates a prompt against the median of rated prompts.
func promptLevel(total int64, median float64, rated int) string {
	t := float64(total)
	switch {
	case rated < minRatedPrompts || median <= 0:
		return ""
	case t >= veryHeavyRatio*median:
		return "veryHeavy"
	case t >= heavyRatio*median:
		return "heavy"
	}
	return ""
}

// ratePrompts sets levels and the heavy totals, and picks the most expensive prompts.
func (a *aggregator) ratePrompts() {
	var totals []int64
	for _, p := range a.prompts {
		if p.Total > 0 {
			totals = append(totals, p.Total)
		}
	}
	slices.Sort(totals)
	a.rep.MedianPrompt = median(totals)
	top := []Prompt{}
	for i := range a.prompts {
		p := &a.prompts[i]
		p.Level = promptLevel(p.Total, a.rep.MedianPrompt, len(totals))
		if p.Level != "" {
			a.rep.HeavyPrompts++
			a.rep.HeavyTokens += p.Total
		}
		if p.Total > 0 {
			top = append(top, *p)
		}
	}
	sort.SliceStable(top, func(i, j int) bool { return top[i].Total > top[j].Total })
	a.rep.TopPrompts = top[:min(len(top), maxTopPrompts)]
}

func (a *aggregator) finish() *Report {
	a.rep.Prompts = len(a.prompts)
	for _, p := range a.prompts {
		bucket(a.session, p.SessionID).Prompts++
		bucket(a.project, p.Project).Prompts++
		bucket(a.day, dayKey(p.Time)).Prompts++
	}
	sort.SliceStable(a.prompts, func(i, j int) bool { return a.prompts[i].Time.After(a.prompts[j].Time) })
	a.labelSessions()
	a.attribute()
	a.ratePrompts()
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
