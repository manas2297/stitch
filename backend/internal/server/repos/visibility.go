package repos

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"

	"stitch/internal/shell"
)

const (
	visibilityTTL = 10 * time.Minute
	// visibilityFailTTL is how long a failed lookup suppresses retries (gh offline, unauthenticated, timeout).
	visibilityFailTTL = time.Minute
	// visibilityNotFoundTTL is the negative TTL for a definitive 404 (deleted, no access, not on github.com).
	visibilityNotFoundTTL = time.Hour
	visibilityListTimeout = 30 * time.Second
	visibilitySlugTimeout = 10 * time.Second
	// visibilityWait is how long a request waits for an in-flight refresh before serving what it has.
	visibilityWait = 1500 * time.Millisecond
	// maxLazyLookups bounds per-slug `gh api` calls per refresh for repos not found in any owner list.
	// Slugs skipped by the cap stay uncached and are picked up by the next refresh, in input order.
	maxLazyLookups = 15
)

var slugPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

type visibilityEntry struct {
	known    bool // false = lookup failed (negative cache)
	private  bool
	notFound bool // definitive 404, cached longer than transient failures
	at       time.Time
}

// ownerEntry is one `gh repo list <owner>` result. repos is kept (stale) when a later listing fails.
type ownerEntry struct {
	at    time.Time
	ok    bool
	repos map[string]bool
}

// visibilityCache resolves public/private for GitHub repos without blocking requests on gh: Resolve serves
// cached values, and a single background refresh (single-flight) fills in whatever is missing or stale.
// Lookups use `gh repo list` for the user and once per distinct owner, with per-slug `gh api` as a capped fallback.
type visibilityCache struct {
	run  func(command string, d time.Duration) shell.Result
	now  func() time.Time
	wait time.Duration // max time Resolve waits for an in-flight refresh

	mu       sync.Mutex // guards the fields below; never held across gh calls
	inflight chan struct{}
	listAt   time.Time
	listOK   bool
	list     map[string]bool
	owners   map[string]ownerEntry
	slugs    map[string]visibilityEntry
}

func newVisibilityCache() *visibilityCache {
	return &visibilityCache{
		run:  func(command string, d time.Duration) shell.Result { return shell.RunCmdTimeout(command, "", d) },
		now:  time.Now,
		wait: visibilityWait,
	}
}

var repoVisibility = newVisibilityCache()

func validSlug(slug string) bool {
	if !slugPattern.MatchString(slug) {
		return false
	}
	for _, part := range strings.Split(slug, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return true
}

// parseRepoList parses `gh repo list --json nameWithOwner,isPrivate` output into slug(lowercase) -> private.
func parseRepoList(out string) (map[string]bool, bool) {
	var items []struct {
		NameWithOwner string `json:"nameWithOwner"`
		IsPrivate     bool   `json:"isPrivate"`
	}
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		return nil, false
	}
	m := make(map[string]bool, len(items))
	for _, it := range items {
		if validSlug(it.NameWithOwner) {
			m[strings.ToLower(it.NameWithOwner)] = it.IsPrivate
		}
	}
	return m, true
}

func validOwner(owner string) bool {
	return validSlug(owner+"/x") && !strings.HasPrefix(owner, "-") && owner != "." && owner != ".."
}

func (c *visibilityCache) listFresh() bool {
	ttl := visibilityTTL
	if !c.listOK {
		ttl = visibilityFailTTL
	}
	return c.list != nil && c.now().Sub(c.listAt) < ttl
}

func (c *visibilityCache) ownerFresh(owner string) bool {
	e, ok := c.owners[owner]
	if !ok {
		return false
	}
	ttl := visibilityTTL
	if !e.ok {
		ttl = visibilityFailTTL
	}
	return c.now().Sub(e.at) < ttl
}

func (c *visibilityCache) slugFresh(e visibilityEntry) bool {
	ttl := visibilityTTL
	if e.notFound {
		ttl = visibilityNotFoundTTL
	} else if !e.known {
		ttl = visibilityFailTTL
	}
	return c.now().Sub(e.at) < ttl
}

// lookup returns the best cached answer for slug (stale values included). Caller holds c.mu.
func (c *visibilityCache) lookup(slug string) (priv, known, fresh bool) {
	if p, ok := c.list[slug]; ok {
		return p, true, true
	}
	if oe, ok := c.owners[strings.SplitN(slug, "/", 2)[0]]; ok {
		if p, ok := oe.repos[slug]; ok {
			return p, true, c.ownerFresh(strings.SplitN(slug, "/", 2)[0])
		}
	}
	e, ok := c.slugs[slug]
	if !ok {
		return false, false, false
	}
	return e.private, e.known, c.slugFresh(e)
}

// Resolve returns slug(lowercase) -> private for every slug it knows; unknown slugs are omitted.
// It never blocks longer than c.wait: stale or missing values trigger one background refresh.
func (c *visibilityCache) Resolve(slugs []string) map[string]bool {
	valid := make([]string, 0, len(slugs))
	for _, raw := range slugs {
		if s := strings.ToLower(raw); validSlug(s) {
			valid = append(valid, s)
		}
	}
	c.mu.Lock()
	need := !c.listFresh()
	missing := false // some requested slug has no fresh data, so waiting for a refresh may help
	for _, s := range valid {
		if _, _, fresh := c.lookup(s); !fresh {
			need, missing = true, true
			break
		}
	}
	if need && c.inflight == nil {
		c.inflight = make(chan struct{})
		go c.refresh(valid, c.inflight)
	}
	var wait chan struct{}
	if missing {
		wait = c.inflight
	}
	c.mu.Unlock()

	if wait != nil {
		timer := time.NewTimer(c.wait)
		select {
		case <-wait:
		case <-timer.C:
		}
		timer.Stop()
	}

	out := map[string]bool{}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range valid {
		if priv, known, _ := c.lookup(s); known {
			out[s] = priv
		}
	}
	return out
}

func (c *visibilityCache) refresh(slugs []string, done chan struct{}) {
	defer func() {
		c.mu.Lock()
		c.inflight = nil
		c.mu.Unlock()
		close(done)
	}()

	c.mu.Lock()
	doList := !c.listFresh()
	c.mu.Unlock()

	merged := map[string]bool{}
	listOK := false
	if doList {
		if res := c.run("gh repo list --limit 300 --json nameWithOwner,isPrivate", visibilityListTimeout); res.Success {
			if m, ok := parseRepoList(res.Stdout); ok {
				merged, listOK = m, true
			}
		}
	}

	// One `gh repo list <owner>` per distinct owner that still has unresolved slugs (covers org repos).
	var owners []string
	seen := map[string]bool{}
	c.mu.Lock()
	for _, s := range slugs {
		if _, inList := c.list[s]; inList {
			continue
		}
		if _, inNew := merged[s]; inNew {
			continue
		}
		owner := strings.SplitN(s, "/", 2)[0]
		if seen[owner] || !validOwner(owner) || c.ownerFresh(owner) {
			continue
		}
		seen[owner] = true
		owners = append(owners, owner)
	}
	c.mu.Unlock()

	ownerRes := map[string]ownerEntry{}
	for _, owner := range owners {
		e := ownerEntry{at: c.now()}
		if res := c.run("gh repo list "+owner+" --limit 300 --json nameWithOwner,isPrivate", visibilityListTimeout); res.Success {
			if m, ok := parseRepoList(res.Stdout); ok {
				e.ok, e.repos = true, m
			}
		}
		ownerRes[owner] = e
	}

	c.mu.Lock()
	if c.owners == nil {
		c.owners = map[string]ownerEntry{}
	}
	for o, e := range ownerRes {
		if !e.ok {
			e.repos = c.owners[o].repos // keep stale entries when re-listing fails
		}
		c.owners[o] = e
	}
	next := map[string]bool{}
	for k, v := range c.list { // keep stale entries; fresh data overlays them
		next[k] = v
	}
	for k, v := range merged {
		next[k] = v
	}
	c.list = next
	if doList {
		c.listAt, c.listOK = c.now(), listOK // failure stamps the attempt, retried after visibilityFailTTL
	}
	var lazy []string
	for _, s := range slugs {
		if _, inList := c.list[s]; inList {
			continue
		}
		if _, _, fresh := c.lookup(s); fresh {
			continue
		}
		lazy = append(lazy, s)
		if len(lazy) >= maxLazyLookups {
			break
		}
	}
	c.mu.Unlock()

	for _, slug := range lazy {
		res := c.run("gh api repos/"+slug+" --jq .private", visibilitySlugTimeout)
		e := visibilityEntry{at: c.now()}
		switch strings.TrimSpace(res.Stdout) {
		case "true":
			e.known, e.private = res.Success, true
		case "false":
			e.known = res.Success
		}
		if !e.known && isNotFound(res) {
			e.notFound = true
		}
		c.mu.Lock()
		if prev, ok := c.slugs[slug]; ok && !e.known && !e.notFound && prev.known {
			e = visibilityEntry{known: true, private: prev.private, at: c.now()} // keep stale value on failure
		}
		if c.slugs == nil {
			c.slugs = map[string]visibilityEntry{}
		}
		c.slugs[slug] = e
		c.mu.Unlock()
	}
}

// isNotFound reports a definitive "repo does not exist or is not visible" answer from gh (HTTP 404).
func isNotFound(res shell.Result) bool {
	if res.Success {
		return false
	}
	out := strings.ToLower(res.Stderr + res.Stdout)
	return strings.Contains(out, "http 404") || strings.Contains(out, "not found")
}
