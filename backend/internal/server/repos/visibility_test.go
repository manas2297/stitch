package repos

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"stitch/internal/models"
	"stitch/internal/shell"
)

type fakeGH struct {
	mu     sync.Mutex
	calls  []string
	listFn func() shell.Result
	apiFn  func(slug string) shell.Result
	// ownerFn, when set, answers `gh repo list <owner>`; listFn answers the user's own list.
	ownerFn func() shell.Result
}

func (c *visibilityCache) waitIdle() {
	for i := 0; i < 1000; i++ {
		c.mu.Lock()
		idle := c.inflight == nil
		c.mu.Unlock()
		if idle {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

func (f *fakeGH) run(cmd string, _ time.Duration) shell.Result {
	f.mu.Lock()
	f.calls = append(f.calls, cmd)
	f.mu.Unlock()
	if f.ownerFn != nil && strings.HasPrefix(cmd, "gh repo list ") && !strings.HasPrefix(cmd, "gh repo list --limit") {
		return f.ownerFn()
	}
	if strings.HasPrefix(cmd, "gh repo list") {
		return f.listFn()
	}
	return f.apiFn(strings.TrimSuffix(strings.TrimPrefix(cmd, "gh api repos/"), " --jq .private"))
}

func newTestCache(f *fakeGH, clock *time.Time) *visibilityCache {
	return &visibilityCache{run: f.run, now: func() time.Time { return *clock }, wait: 5 * time.Second}
}

const listJSON = `[{"nameWithOwner":"Me/Pub","isPrivate":false},{"nameWithOwner":"Me/Secret","isPrivate":true}]`

func (f *fakeGH) callCount(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func ok(s string) shell.Result { return shell.Result{Success: true, Stdout: s} }

func TestParseRepoList(t *testing.T) {
	m, good := parseRepoList(listJSON)
	if !good || m["me/pub"] || !m["me/secret"] || len(m) != 2 {
		t.Fatalf("unexpected parse: %v %v", m, good)
	}
	if _, good := parseRepoList("not json"); good {
		t.Fatal("bad json should fail")
	}
}

func TestResolveCachesList(t *testing.T) {
	f := &fakeGH{listFn: func() shell.Result { return ok(listJSON) }}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	got := c.Resolve([]string{"me/pub", "ME/SECRET"})
	if got["me/pub"] || !got["me/secret"] {
		t.Fatalf("got %v", got)
	}
	c.Resolve([]string{"me/pub"})
	if len(f.calls) != 1 {
		t.Fatalf("expected 1 gh call (cache hit), got %v", f.calls)
	}
	now = now.Add(visibilityTTL + time.Second)
	c.Resolve([]string{"me/pub"}) // slug is still served from cache; the refresh runs in the background
	c.waitIdle()
	if len(f.calls) != 2 {
		t.Fatalf("expected refresh after TTL, got %v", f.calls)
	}
}

func TestResolveLazyLookupAndNegativeCache(t *testing.T) {
	f := &fakeGH{
		listFn: func() shell.Result { return ok(listJSON) },
		apiFn: func(slug string) shell.Result {
			if slug == "other/priv" {
				return ok("true\n")
			}
			return shell.Result{Success: false}
		},
	}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	got := c.Resolve([]string{"other/priv", "other/missing"})
	if !got["other/priv"] {
		t.Fatalf("got %v", got)
	}
	if _, present := got["other/missing"]; present {
		t.Fatal("failed lookup must be unknown")
	}
	n := len(f.calls)
	c.Resolve([]string{"other/priv", "other/missing"})
	if len(f.calls) != n {
		t.Fatalf("failures and hits should be cached, calls: %v", f.calls)
	}
}

func TestResolveFailureKeepsStaleAndNeverPanics(t *testing.T) {
	fail := false
	f := &fakeGH{listFn: func() shell.Result {
		if fail {
			return shell.Result{Success: false}
		}
		return ok(listJSON)
	}}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	c.Resolve([]string{"me/secret"})
	fail = true
	now = now.Add(visibilityTTL + time.Second)
	f.apiFn = func(string) shell.Result { return shell.Result{} }
	if !c.Resolve([]string{"me/secret"})["me/secret"] {
		t.Fatal("stale cache should be kept when gh fails")
	}
}

func TestResolveOfflineFromStartIsUnknown(t *testing.T) {
	f := &fakeGH{
		listFn: func() shell.Result { return shell.Result{} },
		apiFn:  func(string) shell.Result { return shell.Result{} },
	}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	if got := c.Resolve([]string{"me/pub"}); len(got) != 0 {
		t.Fatalf("expected unknown, got %v", got)
	}
}

func TestResolveRejectsInvalidSlugs(t *testing.T) {
	f := &fakeGH{
		listFn: func() shell.Result { return ok("[]") },
		apiFn:  func(string) shell.Result { return ok("false") },
	}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	bad := []string{"a/b; rm -rf ~", "a/b$(id)", "a b/c", "../etc", "a/b/c", "a/", "", "a/b`x`"}
	if got := c.Resolve(bad); len(got) != 0 {
		t.Fatalf("expected none, got %v", got)
	}
	c.waitIdle()
	for _, call := range f.calls {
		if strings.HasPrefix(call, "gh api") {
			t.Fatalf("invalid slug reached shell: %s", call)
		}
	}
}

func TestResolveLazyCap(t *testing.T) {
	f := &fakeGH{
		listFn: func() shell.Result { return ok("[]") },
		apiFn:  func(string) shell.Result { return ok("true") },
	}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	var slugs []string
	for i := 0; i < maxLazyLookups+5; i++ {
		slugs = append(slugs, fmt.Sprintf("o/r%02d", i))
	}
	got := c.Resolve(slugs)
	if n := f.callCount("gh api"); n != maxLazyLookups || len(got) != maxLazyLookups {
		t.Fatalf("expected cap of %d lookups, got %d calls, %d results", maxLazyLookups, n, len(got))
	}
	// The next request resolves the remainder; earlier ones are cached.
	got = c.Resolve(slugs)
	if n := f.callCount("gh api"); n != len(slugs) || len(got) != len(slugs) {
		t.Fatalf("expected remainder resolved, got %d calls, %d results", n, len(got))
	}
}

func TestResolveListsEachOwnerOnce(t *testing.T) {
	f := &fakeGH{
		listFn: func() shell.Result { return ok(`[{"nameWithOwner":"Acme/Hidden","isPrivate":true}]`) },
		apiFn:  func(string) shell.Result { return shell.Result{} },
	}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	got := c.Resolve([]string{"acme/hidden", "acme/other", "acme/third"})
	if !got["acme/hidden"] {
		t.Fatalf("org repo should resolve via owner list: %v", got)
	}
	if n := f.callCount("gh repo list acme "); n != 1 {
		t.Fatalf("expected one list call for the owner, got %d (%v)", n, f.calls)
	}
}

func TestResolveFailureRetriesAfterShortTTL(t *testing.T) {
	f := &fakeGH{
		listFn: func() shell.Result { return shell.Result{} },
		apiFn:  func(string) shell.Result { return shell.Result{} },
	}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	c.Resolve([]string{"me/pub"})
	n := len(f.calls)
	c.Resolve([]string{"me/pub"})
	if len(f.calls) != n {
		t.Fatal("failure should not be retried immediately")
	}
	now = now.Add(visibilityFailTTL + time.Second)
	f.listFn = func() shell.Result { return ok(listJSON) }
	if got := c.Resolve([]string{"me/secret"}); !got["me/secret"] {
		t.Fatalf("should retry after the short failure TTL, got %v", got)
	}
}

func TestResolveDoesNotBlockAndSingleFlights(t *testing.T) {
	release := make(chan struct{})
	f := &fakeGH{
		listFn: func() shell.Result { <-release; return ok(listJSON) },
		apiFn:  func(string) shell.Result { return shell.Result{} },
	}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	c.wait = 20 * time.Millisecond

	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := c.Resolve([]string{"me/secret"}); len(got) != 0 {
				t.Errorf("expected unknown while gh is slow, got %v", got)
			}
		}()
	}
	wg.Wait()
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("Resolve blocked on slow gh for %v", d)
	}
	close(release)
	c.wait = 5 * time.Second
	if got := c.Resolve([]string{"me/secret"}); !got["me/secret"] {
		t.Fatalf("background refresh should populate the cache, got %v", got)
	}
	if n := f.callCount("gh repo list --limit"); n != 1 {
		t.Fatalf("expected a single user-list call across concurrent requests, got %d", n)
	}
}

func TestRepoIsPrivateNotPersisted(t *testing.T) {
	b, err := json.Marshal(models.Repo{Owner: "o", Name: "n"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "isPrivate") {
		t.Fatalf("nil IsPrivate must be omitted: %s", b)
	}
	priv := false
	b, _ = json.Marshal(models.Repo{Owner: "o", Name: "n", IsPrivate: &priv})
	if !strings.Contains(string(b), `"isPrivate":false`) {
		t.Fatalf("false must be emitted when known: %s", b)
	}
	// Config round trip as the config package writes it: repos loaded from disk never carry visibility.
	var cfg models.Config
	if err := json.Unmarshal([]byte(`{"repos":[{"owner":"o","name":"n"}]}`), &cfg); err != nil {
		t.Fatal(err)
	}
	b, _ = json.Marshal(cfg)
	if strings.Contains(string(b), "isPrivate") {
		t.Fatalf("config round trip leaked isPrivate: %s", b)
	}
}

func TestOwnerListExpiresAndIsRequeried(t *testing.T) {
	visibility := "true"
	f := &fakeGH{
		listFn: func() shell.Result { return ok(`[]`) },
		ownerFn: func() shell.Result {
			return ok(`[{"nameWithOwner":"Acme/Hidden","isPrivate":` + visibility + `}]`)
		},
		apiFn: func(string) shell.Result { return shell.Result{} },
	}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	if got := c.Resolve([]string{"acme/hidden"}); !got["acme/hidden"] {
		t.Fatalf("got %v", got)
	}
	visibility = "false"
	now = now.Add(visibilityTTL + time.Second)
	if got := c.Resolve([]string{"acme/hidden"}); got["acme/hidden"] {
		t.Fatalf("org visibility change should be picked up after TTL, got %v", got)
	}
}

func TestOwnerListDeletionDropsRepo(t *testing.T) {
	body := `[{"nameWithOwner":"Acme/Hidden","isPrivate":true}]`
	f := &fakeGH{
		listFn:  func() shell.Result { return ok(`[]`) },
		ownerFn: func() shell.Result { return ok(body) },
		apiFn:   func(string) shell.Result { return shell.Result{} },
	}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	c.Resolve([]string{"acme/hidden"})
	body = `[]`
	now = now.Add(visibilityTTL + time.Second)
	if got := c.Resolve([]string{"acme/hidden"}); len(got) != 0 {
		t.Fatalf("deleted org repo should become unknown, got %v", got)
	}
}

func TestResolveDoesNotWaitWhenSlugsFresh(t *testing.T) {
	release := make(chan struct{})
	f := &fakeGH{
		listFn: func() shell.Result { return ok(listJSON) },
		apiFn:  func(string) shell.Result { return shell.Result{} },
	}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	c.Resolve([]string{"me/pub"})
	// Expire the list so a refresh starts, but block it; a fresh-slug request must still return fast.
	f.listFn = func() shell.Result { <-release; return ok(listJSON) }
	now = now.Add(visibilityTTL + time.Second)
	c.wait = 5 * time.Second
	c.mu.Lock()
	c.list = map[string]bool{"me/pub": false} // slug stays "fresh" in c.list, only the list TTL lapsed
	c.mu.Unlock()
	start := time.Now()
	got := c.Resolve([]string{"me/pub"})
	close(release)
	if time.Since(start) > time.Second {
		t.Fatal("Resolve waited on a refresh although its slugs were fresh")
	}
	if _, ok := got["me/pub"]; !ok {
		t.Fatalf("got %v", got)
	}
}

func TestNotFoundHasLongerNegativeTTL(t *testing.T) {
	f := &fakeGH{
		listFn: func() shell.Result { return ok(listJSON) },
		apiFn: func(slug string) shell.Result {
			if slug == "other/gone" {
				return shell.Result{Stderr: "gh: Not Found (HTTP 404)"}
			}
			return shell.Result{Stderr: "timeout"}
		},
	}
	now := time.Unix(1000, 0)
	c := newTestCache(f, &now)
	c.Resolve([]string{"other/gone", "other/flaky"})
	if f.callCount("gh api") != 2 {
		t.Fatalf("calls: %v", f.calls)
	}
	now = now.Add(visibilityFailTTL + time.Second)
	c.Resolve([]string{"other/gone", "other/flaky"})
	if n := f.callCount("gh api repos/other/gone"); n != 1 {
		t.Fatalf("404 should not be retried after the short TTL, calls=%d", n)
	}
	if n := f.callCount("gh api repos/other/flaky"); n != 2 {
		t.Fatalf("transient failure should retry after the short TTL, calls=%d", n)
	}
	now = now.Add(visibilityNotFoundTTL)
	c.Resolve([]string{"other/gone"})
	if n := f.callCount("gh api repos/other/gone"); n != 2 {
		t.Fatalf("404 should be retried after the long TTL, calls=%d", n)
	}
}
