package contributions

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"stitch/internal/shell"
)

// stubGH answers gh commands from fn and returns how often a command containing s ran.
func stubGH(t *testing.T, fn func(cmd string, call int) shell.Result) func(s string) int {
	t.Helper()
	var mu sync.Mutex
	calls := map[string]int{}
	orig := runCmd
	t.Cleanup(func() { runCmd = orig })
	runCmd = func(cmd, _ string, _ time.Duration) shell.Result {
		mu.Lock()
		calls[cmd]++
		n := calls[cmd]
		mu.Unlock()
		return fn(cmd, n)
	}
	return func(s string) int {
		mu.Lock()
		defer mu.Unlock()
		total := 0
		for cmd, n := range calls {
			if strings.Contains(cmd, s) {
				total += n
			}
		}
		return total
	}
}

var (
	okEmpty  = shell.Result{Success: true, Stdout: "[]"}
	okOne    = shell.Result{Success: true, Stdout: `[{"number":1}]`}
	dialFail = shell.Result{Code: 1, Stderr: `Post "https://api.github.com/graphql": dial tcp 140.82.121.6:443: i/o timeout`}
	authFail = shell.Result{Code: 4, Stderr: "To get started with GitHub CLI, please run:  gh auth login"}
	killed   = shell.Result{Code: 1, Stderr: "command timed out"}
)

func TestRunGHRetriesConnectionFailuresOnce(t *testing.T) {
	for name, tc := range map[string]struct {
		results []shell.Result
		calls   int
		ok      bool
	}{
		"success":                  {[]shell.Result{okOne}, 1, true},
		"connection then success":  {[]shell.Result{dialFail, okOne}, 2, true},
		"connection twice":         {[]shell.Result{dialFail, dialFail}, 2, false},
		"auth failure":             {[]shell.Result{authFail}, 1, false},
		"killed at the deadline":   {[]shell.Result{killed}, 1, false},
		"connection then deadline": {[]shell.Result{dialFail, killed}, 2, false},
	} {
		t.Run(name, func(t *testing.T) {
			count := stubGH(t, func(_ string, n int) shell.Result { return tc.results[n-1] })
			res := runGH("gh x", time.Second)
			if res.Success != tc.ok || count("gh x") != tc.calls {
				t.Errorf("success=%v calls=%d, want %v and %d", res.Success, count("gh x"), tc.ok, tc.calls)
			}
		})
	}
}

func getRecents(t *testing.T) map[string]interface{} {
	t.Helper()
	w := httptest.NewRecorder()
	HandleGetRecents(w, httptest.NewRequest("GET", "/api/recents", nil))
	var body map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestRecentsReportsFailedList(t *testing.T) {
	count := stubGH(t, func(cmd string, _ int) shell.Result {
		if strings.Contains(cmd, "search prs") {
			return dialFail
		}
		return okOne
	})
	body := getRecents(t)
	if body["prs"] != nil || !reflect.DeepEqual(body["failed"], []interface{}{"prs"}) {
		t.Errorf("failed PR query reported as %v", body)
	}
	if issues, _ := body["issues"].([]interface{}); len(issues) != 1 {
		t.Errorf("issues = %v, want the one that loaded", body["issues"])
	}
	if n := count("search prs --author"); n != 0 {
		t.Errorf("fallback ran %d times after a failure, want 0", n)
	}
}

func TestRecentsEmptyIsNotAFailure(t *testing.T) {
	count := stubGH(t, func(string, int) shell.Result { return okEmpty })
	body := getRecents(t)
	if prs, ok := body["prs"].([]interface{}); !ok || len(prs) != 0 || len(body["failed"].([]interface{})) != 0 {
		t.Errorf("empty lists reported as %v", body)
	}
	if count("search prs --author") != 1 || count("search issues --author") != 1 {
		t.Error("an empty answer should run the fallback query")
	}
}

func TestDeliveryReportsFailedQueries(t *testing.T) {
	stubGH(t, func(cmd string, _ int) shell.Result {
		if strings.Contains(cmd, "--merged") {
			return dialFail
		}
		return okEmpty
	})
	w := httptest.NewRecorder()
	HandleGetDelivery(w, httptest.NewRequest("GET", "/api/overview/delivery", nil))
	var body map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["merged"] != nil || !reflect.DeepEqual(body["failed"], []interface{}{"merged"}) {
		t.Errorf("merged=%v failed=%v", body["merged"], body["failed"])
	}
	if open, ok := body["authoredOpen"].([]interface{}); !ok || len(open) != 0 {
		t.Errorf("authoredOpen = %v, want an empty list", body["authoredOpen"])
	}
}
