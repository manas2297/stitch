// Package usage reads Claude Code session transcripts (~/.claude/projects/*/*.jsonl) and reports
// token usage and the prompts that were sent. It only reads local files; nothing is intercepted.
package usage

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"net/url"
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
	maxFlows       = 20
	maxFlowSteps   = 100

	// A prompt is heavy relative to the median prompt; below minRatedPrompts a median says little.
	heavyRatio      = 3
	veryHeavyRatio  = 10
	minRatedPrompts = 5

	// Tokens of context from which a reply counts as having a large one.
	largeContext = 200_000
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
	// Usage after this prompt, until the next prompt or command in its session.
	Tokens  Tokens `json:"tokens"`
	Total   int64  `json:"total"`
	Replies int    `json:"replies"`
	Level   string `json:"level,omitempty"` // "heavy", "veryHeavy" or empty
	// A slash or shell command that started a turn. Only session flows contain these.
	Command bool `json:"command,omitempty"`
	// Largest context of a main-thread reply after this step, in this session only.
	Context int64 `json:"context,omitempty"`
	// Times the conversation was compacted between this step and the next one in its session.
	Compactions int `json:"compactions,omitempty"`

	// Every session holding a copy of this prompt: replies in any of them can belong to it.
	sessions []string
	// Every session whose transcript file holds a copy. Copied records usually keep the original's
	// session id, so only the file shows that a fork shares them.
	files []string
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

// PR is a pull request Claude Code linked to a session.
type PR struct {
	Number     int       `json:"number"`
	URL        string    `json:"url"`
	Repository string    `json:"repository"`
	Time       time.Time `json:"time"` // first linked, even if before the window
	// 1-based step of the session during which it was first linked, counting omitted steps; 0 is
	// before the first step.
	Step int `json:"step"`
	// Another session linked it first. Claude Code also links a PR whose URL shows up in the output
	// of a command that merely mentions "gh pr create", so this session did not open it.
	OpenedElsewhere bool `json:"openedElsewhere"`
}

// Flow is one session as an ordered chain of prompts and commands.
type Flow struct {
	SessionID string   `json:"sessionId"`
	Project   string   `json:"project"`
	Title     string   `json:"title"`
	Steps     []Prompt `json:"steps"` // oldest first, the latest maxFlowSteps
	// The totals below cover every step, including omitted ones.
	Total         int64 `json:"total"`
	HeavySteps    int   `json:"heavySteps"`
	HeavyTokens   int64 `json:"heavyTokens"`
	OmittedSteps  int   `json:"omittedSteps"`
	OmittedTokens int64 `json:"omittedTokens"`
	// Used in this session before its first step in the window.
	UnattributedTokens int64 `json:"unattributedTokens"`
	// Steps copied from another session, which shows them.
	SharedSteps int  `json:"sharedSteps"`
	PRs         []PR `json:"prs"` // by first link time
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

	Flows []Flow `json:"sessionFlows"`
	// Sessions with a heavy step, before the maxFlows cap, and how many of those opened a PR.
	HeavySessions   int `json:"heavySessionCount"`
	HeavySessionPRs int `json:"heavySessionPRCount"`

	// Main-thread replies with a context of at least the threshold, and the tokens they used.
	LargeContextTokens    int64 `json:"largeContextTokens"`
	LargeContextReplies   int   `json:"largeContextReplies"`
	LargeContextThreshold int64 `json:"largeContextThreshold"`
}

type line struct {
	Type      string    `json:"type"`
	Subtype   string    `json:"subtype"`
	UUID      string    `json:"uuid"`
	Timestamp time.Time `json:"timestamp"`
	SessionID string    `json:"sessionId"`
	Cwd       string    `json:"cwd"`
	IsMeta    bool      `json:"isMeta"`
	// Sidechain (subagent) and compaction records are not typed by the user.
	IsSidechain      bool   `json:"isSidechain"`
	IsCompactSummary bool   `json:"isCompactSummary"`
	RequestID        string `json:"requestId"`
	// Set on pr-link records.
	PRNumber     int    `json:"prNumber"`
	PRURL        string `json:"prUrl"`
	PRRepository string `json:"prRepository"`
	// Set on custom-title and ai-title records.
	CustomTitle string `json:"customTitle"`
	AITitle     string `json:"aiTitle"`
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
	prompts promptSet
	// Commands that started a turn.
	commands promptSet
	replies  []reply
	// Position in replies by message and request id. A streamed assistant reply is logged several
	// times with the same ids and growing usage, and counts once.
	replyAt map[string]int
	// Compactions of a main thread, each once, with their position by record uuid.
	compactions  []compaction
	compactionAt map[string]int
	// Pull requests by session and URL.
	links map[string]map[string]PR
	// The first link to each URL, over every session.
	firstLink map[string]prLink
	// Session titles, from a session's own transcript and from copies of it.
	ownTitles, copiedTitles map[string]titles

	// Prompts and commands newest first; on equal times prompts come first.
	steps []*Prompt
	// The same order per session, including steps copied from another session.
	stepsIn map[string][]*Prompt
	// Steps a session or its file holds that belong to another session.
	shared map[string]int
	// Tokens used in a session before its first step in the window.
	unattributed map[string]int64
}

// promptSet holds each prompt once. A copied or resumed transcript repeats records.
type promptSet struct {
	items []Prompt
	at    map[string]int // position in items by record uuid
}

// add keeps the earliest copy of a prompt and remembers every session that holds one.
func (s *promptSet) add(p promptRecord) {
	i, seen := s.at[p.uuid]
	if !seen || p.uuid == "" {
		s.at[p.uuid] = len(s.items)
		s.items = append(s.items, p.Prompt)
		return
	}
	sessions, files := s.items[i].sessions, s.items[i].files
	if !slices.Contains(sessions, p.SessionID) {
		sessions = append(sessions, p.SessionID)
	}
	if !slices.Contains(files, p.files[0]) {
		files = append(files, p.files[0])
	}
	if p.Time.Before(s.items[i].Time) {
		s.items[i] = p.Prompt
	}
	s.items[i].sessions, s.items[i].files = sessions, files
}

type reply struct {
	key     string
	t       time.Time
	session string
	project string
	model   string
	tok     Tokens
	// In the main conversation. A subagent has a context of its own.
	main bool
}

// context is the size of the conversation a reply was given.
func (r reply) context() int64 { return r.tok.Input + r.tok.CacheCreation + r.tok.CacheRead }

type compaction struct {
	uuid    string
	t       time.Time
	session string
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
		prompts: promptSet{at: map[string]int{}}, commands: promptSet{at: map[string]int{}},
		replyAt: map[string]int{}, compactionAt: map[string]int{}, links: map[string]map[string]PR{}, firstLink: map[string]prLink{},
		ownTitles: map[string]titles{}, copiedTitles: map[string]titles{},
		stepsIn: map[string][]*Prompt{}, shared: map[string]int{}, unattributed: map[string]int64{},
	}
	a.rep.Since = since
	a.rep.LargeContextThreshold = largeContext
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
	old := map[string]bool{}
	for _, f := range files {
		fi, err := os.Lstat(f)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		// A file not modified since the cutoff cannot hold newer records. Its links still count, or the
		// session that opened a PR would depend on the window.
		old[f] = !since.IsZero() && fi.ModTime().Before(since)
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
				if old[paths[i]] {
					parsed[i] = parseLinks(paths[i])
				} else {
					parsed[i] = parseFile(paths[i], since)
				}
			}
		})
	}
	for i := range paths {
		next <- i
	}
	close(next)
	wg.Wait()
	byPath := make(map[string]*fileRecords, len(paths))
	for i, p := range paths {
		if !old[p] {
			byPath[p] = parsed[i]
		}
	}
	for i, t := range parsed {
		a.mergeLinks(t.links)
		if !old[paths[i]] {
			a.merge(t, projectOf(paths[i], t, byPath, since))
		}
	}
	return a.finish(), nil
}

// projectOf is the first working directory a transcript records, so a session that later moves into a
// subfolder still counts as one project. A subagent belongs to its parent session's project.
func projectOf(path string, t *fileRecords, byPath map[string]*fileRecords, since time.Time) string {
	dir := filepath.Dir(path)
	if isSubagentFile(path) {
		parentPath := filepath.Dir(dir) + ".jsonl"
		parent, ok := byPath[parentPath]
		if !ok {
			// Too old for the window, or gone; a missing file has no cwd.
			parent = parseFile(parentPath, since)
			byPath[parentPath] = parent
		}
		if parent.cwd != "" {
			return parent.cwd
		}
		dir = filepath.Dir(filepath.Dir(dir))
	}
	if t.cwd != "" {
		return t.cwd
	}
	return filepath.Base(dir)
}

func isSubagentFile(path string) bool { return filepath.Base(filepath.Dir(path)) == "subagents" }

// fileRecords is what one file contributes, before records repeated across files are dropped.
type fileRecords struct {
	session, cwd string
	subagent     bool

	prompts     []promptRecord
	replies     []reply
	commands    []promptRecord
	compactions []compaction
	links       []prLink
	titles      map[string]titles // by session
	// The last command has neither produced output nor been answered yet.
	commandOpen bool
	skipped     int
}

// titles holds the last name the user gave a session and the last one Claude Code generated.
type titles struct{ custom, ai string }

func (t titles) best() string { return cmp.Or(t.custom, t.ai) }

type prLink struct {
	session string
	PR
}

type promptRecord struct {
	uuid string
	Prompt
}

func newRecord(l *line, session, text string, command bool) promptRecord {
	p := Prompt{Time: l.Timestamp, SessionID: session, Text: text, Command: command, sessions: []string{session}}
	if utf8.RuneCountInString(text) > maxPromptChars {
		p.Text = string([]rune(text)[:maxPromptChars])
		p.Truncated = true
	}
	return promptRecord{l.UUID, p}
}

// isWebURL gates the links the client renders.
func isWebURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

func parseFile(path string, since time.Time) *fileRecords {
	t := newFileRecords(path)
	if !eachLine(path, func(b []byte) { t.handle(b, since) }) {
		t.skipped++
	}
	return t
}

// parseLinks reads only the pull request links of a file, which is much cheaper than decoding it.
func parseLinks(path string) *fileRecords {
	t := newFileRecords(path)
	eachLine(path, func(b []byte) {
		var l line
		if bytes.Contains(b, []byte(`"pr-link"`)) && json.Unmarshal(b, &l) == nil && l.Type == "pr-link" {
			t.addLink(&l)
		}
	})
	return t
}

func newFileRecords(path string) *fileRecords {
	return &fileRecords{session: strings.TrimSuffix(filepath.Base(path), ".jsonl"), subagent: isSubagentFile(path),
		titles: map[string]titles{}}
}

// eachLine calls fn for every line of a file and reports whether all of it could be read. A file that
// is missing or cannot be opened has no lines.
func eachLine(path string, fn func([]byte)) bool {
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		b, err := r.ReadBytes('\n')
		if len(b) > 0 {
			fn(b)
		}
		if err != nil {
			return errors.Is(err, io.EOF)
		}
	}
}

// addLink keeps a pull request link, whatever its age: links are logged again and again, so the first
// one can be older than the window.
func (t *fileRecords) addLink(l *line) {
	if !l.Timestamp.IsZero() && isWebURL(l.PRURL) {
		t.links = append(t.links, prLink{cmp.Or(l.SessionID, t.session),
			PR{Number: l.PRNumber, URL: l.PRURL, Repository: l.PRRepository, Time: l.Timestamp}})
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
	switch l.Type {
	case "pr-link":
		t.addLink(&l)
		return
	case "custom-title", "ai-title":
		// These have no timestamp. A cleared title is logged as an empty one.
		id := cmp.Or(l.SessionID, t.session)
		cur := t.titles[id]
		t.titles[id] = titles{cmp.Or(sessionTitle(l.CustomTitle), cur.custom), cmp.Or(sessionTitle(l.AITitle), cur.ai)}
		return
	}
	if l.Timestamp.IsZero() {
		return
	}
	session := cmp.Or(l.SessionID, t.session)
	if !since.IsZero() && l.Timestamp.Before(since) {
		return
	}
	main := !l.IsSidechain && !t.subagent
	switch l.Type {
	case "system":
		switch {
		case l.Subtype == "local_command":
			t.dropOpenCommand()
		case l.Subtype == "compact_boundary" && main:
			t.compactions = append(t.compactions, compaction{l.UUID, l.Timestamp, session})
		}
	case "assistant":
		u := l.Message.Usage
		if u == nil || l.Message.Model == "<synthetic>" {
			return
		}
		key := l.Message.ID + "|" + l.RequestID
		if l.Message.ID == "" && l.RequestID == "" {
			key = session + "|" + l.Timestamp.String()
		}
		t.commandOpen = false
		t.replies = append(t.replies, reply{key: key, t: l.Timestamp, session: session, model: l.Message.Model,
			tok: Tokens{u.In, u.Out, u.Create, u.Read}, main: main})
	case "user":
		if l.IsMeta || l.IsSidechain || l.IsCompactSummary || (l.Origin.Kind != "" && l.Origin.Kind != "human") {
			return
		}
		text, kind := promptText(l.Message.Content)
		switch kind {
		case commandText:
			t.commands = append(t.commands, newRecord(&l, session, commandLine(l.Message.Content), true))
			t.commandOpen = true
			return
		case localOutput:
			t.dropOpenCommand()
			return
		case notTyped:
			return
		}
		t.prompts = append(t.prompts, newRecord(&l, session, text, false))
	}
}

// dropOpenCommand forgets a command that only ran locally, like /model: it printed output before any
// reply, so it started no turn.
func (t *fileRecords) dropOpenCommand() {
	if t.commandOpen {
		t.commands = t.commands[:len(t.commands)-1]
		t.commandOpen = false
	}
}

// mergeLinks keeps the first link to each pull request, per session and overall. On equal times the
// first file wins, as for prompts.
func (a *aggregator) mergeLinks(links []prLink) {
	for _, l := range links {
		prs := a.links[l.session]
		if prs == nil {
			prs = map[string]PR{}
			a.links[l.session] = prs
		}
		if cur, seen := prs[l.URL]; !seen || l.Time.Before(cur.Time) {
			prs[l.URL] = l.PR
		}
		if cur, seen := a.firstLink[l.URL]; !seen || l.Time.Before(cur.Time) {
			a.firstLink[l.URL] = l
		}
	}
}

// merge adds a transcript, dropping records already seen. The earliest copy of a prompt or reply
// decides its session, so a copied or resumed transcript cannot move the spend.
func (a *aggregator) merge(t *fileRecords, project string) {
	a.rep.Skipped += t.skipped
	for id, title := range t.titles {
		if id == t.session {
			a.ownTitles[id] = title
		} else if a.copiedTitles[id].best() == "" {
			a.copiedTitles[id] = title
		}
	}
	for _, r := range t.replies {
		r.project = project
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
		// A subagent can start from a copy of its parent's replies, which stay the parent's.
		cur.main = cur.main || r.main
		if r.t.Before(cur.t) {
			cur.t, cur.session, cur.project = r.t, r.session, r.project
		}
	}
	for _, c := range t.compactions {
		i, seen := a.compactionAt[c.uuid]
		if !seen || c.uuid == "" {
			a.compactionAt[c.uuid] = len(a.compactions)
			a.compactions = append(a.compactions, c)
		} else if c.t.Before(a.compactions[i].t) {
			a.compactions[i] = c
		}
	}
	for _, p := range t.prompts {
		p.Project, p.files = project, []string{t.session}
		a.prompts.add(p)
	}
	for _, c := range t.commands {
		c.Project, c.files = project, []string{t.session}
		a.commands.add(c)
	}
}

// injectedTags wrap text that Claude Code or an editor puts into user records: context, notifications,
// slash commands and shell output.
var injectedTags = []string{"system-reminder", "user-prompt-submit-hook", "ide_opened_file", "ide_selection",
	"task-notification", "wake", "side-sessions-event", "command-name", "command-message", "command-args",
	"local-command-caveat", "local-command-stdout", "local-command-stderr", "bash-input", "bash-stdout", "bash-stderr"}

// textKind says what a user record holds.
type textKind int

const (
	notTyped    textKind = iota // tool results, notifications, context
	typedPrompt                 // text a human wrote
	commandText                 // a slash or shell command; it starts a turn unless it only runs locally
	localOutput                 // what a local command printed
)

func kindOfTag(tag string) textKind {
	switch tag {
	case "command-name", "command-message", "bash-input":
		return commandText
	case "local-command-stdout", "local-command-stderr":
		return localOutput
	}
	return notTyped
}

// typedText strips the injected elements at the start of a text block and returns what follows, with
// the kind of the most telling element removed. An unclosed or unknown tag is left alone: the user may
// be writing about markup.
func typedText(s string) (string, textKind) {
	kind := notTyped
	for {
		s = strings.TrimSpace(s)
		tag, _, rest, ok := cutInjected(s)
		if !ok {
			break
		}
		s = rest
		if kind == notTyped {
			kind = kindOfTag(tag)
		}
	}
	if s == "" || strings.HasPrefix(s, "[Request interrupted") {
		return "", kind
	}
	return s, typedPrompt
}

// cutInjected splits an injected element off the start of s.
func cutInjected(s string) (tag, body, rest string, ok bool) {
	if !strings.HasPrefix(s, "<") {
		return "", "", "", false
	}
	for _, tag = range injectedTags {
		after, found := strings.CutPrefix(s[1:], tag)
		if !found || after == "" || !strings.ContainsRune("> \t\n", rune(after[0])) {
			continue
		}
		body, rest, ok = strings.Cut(after, "</"+tag+">")
		_, body, _ = strings.Cut(body, ">")
		return tag, body, rest, ok
	}
	return "", "", "", false
}

// contentTexts returns the text blocks of a message, whose content is a string or a list of blocks.
func contentTexts(raw json.RawMessage) []string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []string{s}
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	var texts []string
	for _, b := range blocks {
		if b.Type == "text" {
			texts = append(texts, b.Text)
		}
	}
	return texts
}

// promptText returns the text a human typed, or what the record holds instead.
func promptText(raw json.RawMessage) (string, textKind) {
	var parts []string
	kind := notTyped
	for _, s := range contentTexts(raw) {
		t, k := typedText(s)
		if k == typedPrompt {
			parts = append(parts, t)
		} else if kind == notTyped {
			kind = k
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\n"), typedPrompt
	}
	return "", kind
}

// commandLine returns a command as the user typed it: "/name args" or "!cmd".
func commandLine(raw json.RawMessage) string {
	found := map[string]string{}
	for _, s := range contentTexts(raw) {
		for {
			tag, body, rest, ok := cutInjected(strings.TrimSpace(s))
			if !ok {
				break
			}
			if found[tag] == "" {
				found[tag] = strings.TrimSpace(body)
			}
			s = rest
		}
	}
	name := found["command-name"]
	if name == "" {
		name = found["command-message"]
	}
	if name == "" {
		return "!" + found["bash-input"]
	}
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	return strings.TrimSpace(name + " " + found["command-args"])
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

// sessionTitle puts text on one line and shortens it.
func sessionTitle(text string) string {
	t := []rune(strings.Join(strings.Fields(text), " "))
	if len(t) > maxTitleChars {
		t = t[:maxTitleChars]
	}
	return string(t)
}

// labelSessions names each session by its title, or else its earliest prompt, and gives it the project
// of its earliest record. It needs every prompt, sorted newest first.
func (a *aggregator) labelSessions() {
	first := map[string]time.Time{}
	place := func(session, project string, t time.Time) {
		if cur, ok := first[session]; !ok || t.Before(cur) {
			first[session] = t
			bucket(a.session, session).Project = project
		}
	}
	for _, p := range a.prompts.items {
		bucket(a.session, p.SessionID).Title = sessionTitle(p.Text)
		place(p.SessionID, p.Project, p.Time)
	}
	for _, r := range a.replies {
		place(r.session, r.project, r.t)
	}
	for id, b := range a.session {
		b.Title = cmp.Or(a.title(id), b.Title)
	}
}

// title is the name a session was given, or empty.
func (a *aggregator) title(id string) string {
	return cmp.Or(a.ownTitles[id].best(), a.copiedTitles[id].best())
}

// stepAt is the latest prompt or command of a session at or before t, or nil.
func (a *aggregator) stepAt(session string, t time.Time) *Prompt {
	steps := a.stepsIn[session]
	i := sort.Search(len(steps), func(i int) bool { return !steps[i].Time.After(t) })
	if i == len(steps) {
		return nil
	}
	return steps[i]
}

// attribute credits each reply and compaction to the latest step in its session at or before it. A
// fork's step can be another session's: that step gets the fork's tokens, but not its context or
// compactions, which describe a different conversation. Prompts must be sorted newest first.
func (a *aggregator) attribute() {
	for _, set := range []*promptSet{&a.prompts, &a.commands} {
		for i := range set.items {
			a.steps = append(a.steps, &set.items[i])
		}
	}
	slices.SortStableFunc(a.steps, func(x, y *Prompt) int { return y.Time.Compare(x.Time) })
	for _, p := range a.steps {
		for _, s := range p.sessions {
			a.stepsIn[s] = append(a.stepsIn[s], p)
			if s != p.SessionID {
				a.shared[s]++
			}
		}
		for _, f := range p.files {
			if !slices.Contains(p.sessions, f) {
				a.shared[f]++
			}
		}
	}
	for _, r := range a.replies {
		step := a.stepAt(r.session, r.t)
		if step == nil {
			a.unattributed[r.session] += r.tok.Total()
			continue
		}
		step.Tokens.add(r.tok)
		step.Replies++
		if r.main && r.session == step.SessionID {
			step.Context = max(step.Context, r.context())
		}
	}
	for _, c := range a.compactions {
		if step := a.stepAt(c.session, c.t); step != nil && c.session == step.SessionID {
			step.Compactions++
		}
	}
	for _, p := range a.steps {
		p.Total = p.Tokens.Total()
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

// ratePrompts sets levels and the heavy totals, and picks the most expensive prompts. Commands are
// rated against the prompt median but count toward nothing else.
func (a *aggregator) ratePrompts() {
	var totals []int64
	for _, p := range a.prompts.items {
		if p.Total > 0 {
			totals = append(totals, p.Total)
		}
	}
	slices.Sort(totals)
	a.rep.MedianPrompt = median(totals)
	top := []Prompt{}
	for i := range a.prompts.items {
		p := &a.prompts.items[i]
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
	for i := range a.commands.items {
		c := &a.commands.items[i]
		c.Level = promptLevel(c.Total, a.rep.MedianPrompt, len(totals))
	}
}

// buildFlows turns sessions into chains of steps, most heavy spend first, then most spend. It needs
// attributed and rated steps, and labelled sessions.
func (a *aggregator) buildFlows() {
	own := map[string][]Prompt{}
	for _, p := range slices.Backward(a.steps) {
		own[p.SessionID] = append(own[p.SessionID], *p)
	}
	flows := []Flow{}
	for id, steps := range own {
		f := a.flow(id, steps)
		flows = append(flows, f)
		if f.HeavySteps > 0 {
			a.rep.HeavySessions++
			if slices.ContainsFunc(f.PRs, func(pr PR) bool { return !pr.OpenedElsewhere }) {
				a.rep.HeavySessionPRs++
			}
		}
	}
	slices.SortFunc(flows, func(x, y Flow) int {
		return cmp.Or(cmp.Compare(y.HeavyTokens, x.HeavyTokens), cmp.Compare(y.Total, x.Total),
			cmp.Compare(x.SessionID, y.SessionID))
	})
	a.rep.Flows = flows[:min(len(flows), maxFlows)]
}

// flow describes one session from its own steps, oldest first.
func (a *aggregator) flow(id string, steps []Prompt) Flow {
	f := Flow{SessionID: id, Project: steps[0].Project, Title: cmp.Or(a.title(id), sessionTitle(steps[0].Text)),
		UnattributedTokens: a.unattributed[id], SharedSteps: a.shared[id], PRs: []PR{}}
	if b := a.session[id]; b != nil {
		f.Project = b.Project
		// An untitled session that only holds commands keeps its first step as the title.
		f.Title = cmp.Or(b.Title, f.Title)
	}
	omitted := max(0, len(steps)-maxFlowSteps)
	for i, p := range steps {
		f.Total += p.Total
		if p.Level != "" {
			f.HeavySteps++
			f.HeavyTokens += p.Total
		}
		if i < omitted {
			f.OmittedTokens += p.Total
		}
	}
	for _, pr := range a.links[id] {
		pr.Step = sort.Search(len(steps), func(i int) bool { return steps[i].Time.After(pr.Time) })
		// A PR is opened once, so the first session to link it is taken to have opened it.
		pr.OpenedElsewhere = a.firstLink[pr.URL].session != id
		f.PRs = append(f.PRs, pr)
	}
	slices.SortFunc(f.PRs, func(x, y PR) int { return cmp.Or(x.Time.Compare(y.Time), cmp.Compare(x.URL, y.URL)) })
	f.OmittedSteps, f.Steps = omitted, steps[omitted:]
	return f
}

func (a *aggregator) finish() *Report {
	a.rep.Prompts = len(a.prompts.items)
	for _, p := range a.prompts.items {
		bucket(a.session, p.SessionID).Prompts++
		bucket(a.project, p.Project).Prompts++
		bucket(a.day, dayKey(p.Time)).Prompts++
	}
	slices.SortStableFunc(a.prompts.items, func(x, y Prompt) int { return y.Time.Compare(x.Time) })
	a.labelSessions()
	a.attribute()
	a.ratePrompts()
	a.buildFlows()
	for _, r := range a.replies {
		a.rep.Totals.add(r.tok)
		a.rep.Messages++
		if r.main && r.context() >= largeContext {
			a.rep.LargeContextTokens += r.tok.Total()
			a.rep.LargeContextReplies++
		}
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
	a.rep.Recent = a.prompts.items[:min(len(a.prompts.items), maxPrompts)]
	if a.rep.Recent == nil {
		a.rep.Recent = []Prompt{}
	}
	return &a.rep
}
