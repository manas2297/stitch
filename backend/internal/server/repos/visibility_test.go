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
}

func (f *fakeGH) run(cmd string, _ time.Duration) shell.Result {
	f.mu.Lock()
	f.calls = append(f.calls, cmd)
	f.mu.Unlock()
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
	c.Resolve([]string{"me/pub"})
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
