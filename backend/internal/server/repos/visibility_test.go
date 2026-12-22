package repos

import (
	"strings"
	"testing"
	"time"

	"stitch/internal/shell"
)

type fakeGH struct {
	calls  []string
	listFn func() shell.Result
	apiFn  func(slug string) shell.Result
}

func (f *fakeGH) run(cmd string, _ time.Duration) shell.Result {
	f.calls = append(f.calls, cmd)
	if strings.HasPrefix(cmd, "gh repo list") {
		return f.listFn()
	}
	return f.apiFn(strings.TrimSuffix(strings.TrimPrefix(cmd, "gh api repos/"), " --jq .private"))
}

func newTestCache(f *fakeGH, clock *time.Time) *visibilityCache {
	return &visibilityCache{run: f.run, now: func() time.Time { return *clock }}
}

const listJSON = `[{"nameWithOwner":"Me/Pub","isPrivate":false},{"nameWithOwner":"Me/Secret","isPrivate":true}]`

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
