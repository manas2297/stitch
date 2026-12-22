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
	visibilityTTL         = 10 * time.Minute
	visibilityListTimeout = 30 * time.Second
	visibilitySlugTimeout = 10 * time.Second
	// maxLazyLookups bounds per-slug `gh api` calls for repos outside the user's own list per request.
	maxLazyLookups = 15
)

var slugPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

type visibilityEntry struct {
	known   bool // false = lookup failed (negative cache)
	private bool
	at      time.Time
}

// visibilityCache resolves public/private for GitHub repos without one network call per repo:
// a single `gh repo list` covers the user's own repos, and the rest are looked up lazily.
type visibilityCache struct {
	run func(command string, d time.Duration) shell.Result
	now func() time.Time

	refreshMu sync.Mutex // serialises gh calls so concurrent requests don't stampede
	mu        sync.Mutex
	listAt    time.Time
	list      map[string]bool
	slugs     map[string]visibilityEntry
}

func newVisibilityCache() *visibilityCache {
	return &visibilityCache{
		run: func(command string, d time.Duration) shell.Result { return shell.RunCmdTimeout(command, "", d) },
		now: time.Now,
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

func (c *visibilityCache) refreshList() {
	c.mu.Lock()
	fresh := c.list != nil && c.now().Sub(c.listAt) < visibilityTTL
	c.mu.Unlock()
	if fresh {
		return
	}
	res := c.run("gh repo list --limit 300 --json nameWithOwner,isPrivate", visibilityListTimeout)
	var parsed map[string]bool
	ok := false
	if res.Success {
		parsed, ok = parseRepoList(res.Stdout)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ok {
		c.list = parsed
	}
	// On failure keep the stale list, but stamp the attempt so offline doesn't retry on every request.
	c.listAt = c.now()
	if c.list == nil {
		c.list = map[string]bool{}
	}
}

// Resolve returns slug(lowercase) -> private for every slug it could determine; unknown slugs are omitted.
func (c *visibilityCache) Resolve(slugs []string) map[string]bool {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	c.refreshList()

	out := map[string]bool{}
	lazy := 0
	for _, raw := range slugs {
		slug := strings.ToLower(raw)
		if !validSlug(slug) {
			continue
		}
		c.mu.Lock()
		priv, inList := c.list[slug]
		entry, cached := c.slugs[slug]
		c.mu.Unlock()
		if inList {
			out[slug] = priv
			continue
		}
		if cached && c.now().Sub(entry.at) < visibilityTTL {
			if entry.known {
				out[slug] = entry.private
			}
			continue
		}
		if lazy >= maxLazyLookups {
			if cached && entry.known {
				out[slug] = entry.private // stale beats nothing
			}
			continue
		}
		lazy++
		res := c.run("gh api repos/"+slug+" --jq .private", visibilitySlugTimeout)
		e := visibilityEntry{at: c.now()}
		switch strings.TrimSpace(res.Stdout) {
		case "true":
			e.known, e.private = res.Success, true
		case "false":
			e.known = res.Success
		}
		if !e.known && cached && entry.known {
			e = visibilityEntry{known: true, private: entry.private, at: c.now()} // keep stale value on failure
		}
		c.mu.Lock()
		if c.slugs == nil {
			c.slugs = map[string]visibilityEntry{}
		}
		c.slugs[slug] = e
		c.mu.Unlock()
		if e.known {
			out[slug] = e.private
		}
	}
	return out
}
