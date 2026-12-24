package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"stitch/internal/config"
	"stitch/internal/models"
	store "stitch/internal/planner"
)

// repoDir is the tracked local repo (acme/widgets) that starts as the focus project.
var repoDir string

// TestMain points HOME at a temp dir once: config and planner cache their file paths on first use.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "stitch-mcp-*")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home) // HOME on Windows
	// gh is logged out under the temp HOME; the dead proxy keeps any call it makes offline.
	os.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	os.Unsetenv("GH_TOKEN")
	os.Unsetenv("GITHUB_TOKEN")

	repoDir = filepath.Join(home, "widgets")
	os.MkdirAll(repoDir, 0o755)
	err = config.Update(func(cfg *models.Config) error {
		cfg.Repos = []models.Repo{
			{Owner: "acme", Name: "widgets", Path: repoDir},
			{Owner: "acme", Name: "web"},
		}
		cfg.FocusProject = repoDir
		return nil
	})
	if err != nil {
		panic(err)
	}

	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

func session(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := NewServer().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close(); ss.Wait() })
	return cs
}

// callTool returns the tool's text output and whether it reported an error.
func callTool(t *testing.T, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := session(t).CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var out strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			out.WriteString(tc.Text)
		}
	}
	return out.String(), res.IsError
}

func mustCall(t *testing.T, name string, args map[string]any, v any) {
	t.Helper()
	out, isErr := callTool(t, name, args)
	if isErr {
		t.Fatalf("%s failed: %s", name, out)
	}
	if v != nil {
		if err := json.Unmarshal([]byte(out), v); err != nil {
			t.Fatalf("%s returned non-JSON %q: %v", name, out, err)
		}
	}
}

func TestGetFocus(t *testing.T) {
	var info struct {
		Active bool `json:"active"`
		Repo   struct {
			Owner string `json:"owner"`
			Name  string `json:"name"`
			Path  string `json:"path"`
		} `json:"repo"`
	}
	mustCall(t, "get_focus", nil, &info)
	if !info.Active || info.Repo.Name != "widgets" || info.Repo.Path != repoDir {
		t.Errorf("get_focus = %+v", info)
	}
}

func TestSetFocus(t *testing.T) {
	t.Cleanup(func() { mustCall(t, "set_focus", map[string]any{"repo": repoDir}, nil) })

	var res struct {
		FocusProject string `json:"focusProject"`
	}
	mustCall(t, "set_focus", map[string]any{"repo": "ACME/web"}, &res)
	if res.FocusProject != "acme/web" || config.Read().FocusProject != "acme/web" {
		t.Errorf("focus = %q, config = %q", res.FocusProject, config.Read().FocusProject)
	}
	if out, isErr := callTool(t, "set_focus", map[string]any{"repo": "someone/else"}); !isErr {
		t.Errorf("untracked repo should fail, got %s", out)
	}
}

func TestListRepos(t *testing.T) {
	var res struct {
		Repos []struct {
			Owner, Name, Path string
		} `json:"repos"`
		FocusProject string `json:"focusProject"`
	}
	mustCall(t, "list_repos", nil, &res)
	if len(res.Repos) != 2 || res.Repos[0].Path != repoDir || res.Repos[1].Name != "web" || res.FocusProject != repoDir {
		t.Errorf("list_repos = %+v", res)
	}
}

func TestListTasks(t *testing.T) {
	title := "listed task"
	if _, err := store.CreateTasks(repoDir, []store.TaskPatch{{Title: &title}}); err != nil {
		t.Fatal(err)
	}
	var tasks []store.Task
	mustCall(t, "list_tasks", nil, &tasks)
	found := false
	for _, task := range tasks {
		found = found || task.Title == title
	}
	if !found {
		t.Errorf("list_tasks for the focus project missed %q: %+v", title, tasks)
	}
	mustCall(t, "list_tasks", map[string]any{"repo": "acme/web"}, &tasks)
	if len(tasks) != 0 {
		t.Errorf("acme/web should have no tasks, got %+v", tasks)
	}
}

func TestCreateTasks(t *testing.T) {
	var created []store.Task
	mustCall(t, "create_tasks", map[string]any{
		"repo": "acme/web",
		"tasks": []map[string]any{
			{"title": "Ship MCP", "status": "in-progress", "priority": "high", "tags": []string{"#ai"}},
			{"title": "Write docs", "checklist": []map[string]any{{"id": "c1", "text": "README"}}},
		},
	}, &created)
	if len(created) != 2 || created[0].Project != "acme/web" || created[0].Status != "in-progress" || created[0].Tags[0] != "ai" || len(created[1].Checklist) != 1 || created[1].Checklist[0].ID != "c1" {
		t.Errorf("create_tasks = %+v", created)
	}
	if out, isErr := callTool(t, "create_tasks", map[string]any{"tasks": []map[string]any{{"title": "x", "status": "someday"}}}); !isErr {
		t.Errorf("status outside the enum should fail, got %s", out)
	}
}

func TestUpdateTask(t *testing.T) {
	title := "to finish"
	tasks, err := store.CreateTasks(repoDir, []store.TaskPatch{{Title: &title}})
	if err != nil {
		t.Fatal(err)
	}
	var updated store.Task
	mustCall(t, "update_task", map[string]any{"id": tasks[0].ID, "patch": map[string]any{"status": "done", "priority": "low"}}, &updated)
	if updated.Status != "done" || updated.Priority != "low" || updated.CompletedAt == "" || updated.Title != title {
		t.Errorf("update_task = %+v", updated)
	}
	if out, isErr := callTool(t, "update_task", map[string]any{"id": "missing", "patch": map[string]any{"status": "done"}}); !isErr {
		t.Errorf("unknown id should fail, got %s", out)
	}
}

func TestCreatePage(t *testing.T) {
	var page store.Page
	mustCall(t, "create_page", map[string]any{"title": "Plan", "content": "<h1>Plan</h1><p>Step one</p>"}, &page)
	if page.ID == "" || page.Project != repoDir || page.Title != "Plan" {
		t.Errorf("create_page = %+v", page)
	}
	board, err := store.GetBoard(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(board.Pages) == 0 || board.Pages[0].Content != "<h1>Plan</h1><p>Step one</p>" {
		t.Errorf("page not stored: %+v", board.Pages)
	}
}

func TestListTasksStatusFilter(t *testing.T) {
	for _, status := range []string{"backlog", "blocked", "review"} {
		mustCall(t, "create_tasks", map[string]any{"tasks": []map[string]any{{"title": "filter " + status, "status": status}}}, nil)
	}
	var tasks []store.Task
	mustCall(t, "list_tasks", map[string]any{"status": []string{"blocked", "review"}}, &tasks)
	seen := map[string]bool{}
	for _, task := range tasks {
		seen[task.Status] = true
	}
	if len(seen) != 2 || !seen["blocked"] || !seen["review"] {
		t.Errorf("filtered statuses = %v", seen)
	}
	if out, isErr := callTool(t, "list_tasks", map[string]any{"status": []string{"someday"}}); !isErr {
		t.Errorf("unknown status should fail, got %s", out)
	}
}

func TestPages(t *testing.T) {
	var page store.Page
	mustCall(t, "create_page", map[string]any{"title": "Project context", "content": "secret body", "pinned": true}, &page)
	if !page.Pinned {
		t.Errorf("create_page pinned = %+v", page)
	}

	out, isErr := callTool(t, "list_pages", nil)
	if isErr || !strings.Contains(out, page.ID) || !strings.Contains(out, page.UpdatedAt) || strings.Contains(out, "secret body") || strings.Contains(out, `"content"`) {
		t.Errorf("list_pages should give metadata only, got %s", out)
	}

	var got store.Page
	mustCall(t, "get_page", map[string]any{"id": page.ID}, &got)
	if got.Content != "secret body" || got.UpdatedAt != page.UpdatedAt {
		t.Errorf("get_page = %+v", got)
	}

	var updated store.Page
	mustCall(t, "update_page", map[string]any{"id": page.ID, "content": "v2", "expectedUpdatedAt": page.UpdatedAt}, &updated)
	if updated.Content != "v2" || updated.Title != "Project context" || !updated.Pinned {
		t.Errorf("update_page changed other fields: %+v", updated)
	}
	if out, isErr := callTool(t, "update_page", map[string]any{"id": page.ID, "content": "stale", "expectedUpdatedAt": page.UpdatedAt}); !isErr || !strings.Contains(out, "changed") {
		t.Errorf("stale update should fail, got %s", out)
	}
	mustCall(t, "update_page", map[string]any{"id": page.ID, "title": "Renamed", "pinned": false}, &updated)
	if updated.Title != "Renamed" || updated.Pinned || updated.Content != "v2" {
		t.Errorf("update_page = %+v", updated)
	}

	for name, args := range map[string]map[string]any{
		"get_page":    {"id": "missing"},
		"update_page": {"id": page.ID},
	} {
		if out, isErr := callTool(t, name, args); !isErr {
			t.Errorf("%s %v should fail, got %s", name, args, out)
		}
	}
}

func TestPageDocumentIsChecked(t *testing.T) {
	const good = `{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Now"}]},` +
		`{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph","content":[{"type":"text","marks":[{"type":"bold"},{"type":"link","attrs":{"href":"https://x.dev"}}],"text":"done"}]}]}]},` +
		`{"type":"codeBlock","attrs":{"language":null},"content":[{"type":"text","text":"x := 1"}]},{"type":"horizontalRule"},{"type":"paragraph"}]}`
	var page store.Page
	mustCall(t, "create_page", map[string]any{"title": "Doc", "content": good}, &page)
	mustCall(t, "update_page", map[string]any{"id": page.ID, "content": good}, nil)

	for _, bad := range []string{
		`{"type":"doc","content":[{"type":"nope"}]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"a","marks":[{"type":"blink"}]}]}]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":""}]}]}`,
		`{"type":"doc","content":[{"type":"text","text":"loose"}]}`,
		`{"type":"doc","content":[{"type":"paragraph"`,
		`{"type":"paragraph"}`,
	} {
		if out, isErr := callTool(t, "update_page", map[string]any{"id": page.ID, "content": bad}); !isErr {
			t.Errorf("update_page accepted %s: %s", bad, out)
		}
		if out, isErr := callTool(t, "create_page", map[string]any{"title": "Bad", "content": bad}); !isErr {
			t.Errorf("create_page accepted %s: %s", bad, out)
		}
	}
	if got, err := store.GetPage(page.ID); err != nil || got.Content != good {
		t.Errorf("page changed by a rejected update: %+v, %v", got, err)
	}
}

func TestDotIDsAreErrors(t *testing.T) {
	for _, id := range []string{".", ".."} {
		for name, args := range map[string]map[string]any{
			"get_page":    {"id": id},
			"update_page": {"id": id, "title": "x"},
			"update_task": {"id": id, "patch": map[string]any{"title": "x"}},
		} {
			if out, isErr := callTool(t, name, args); !isErr {
				t.Errorf("%s with id %q should fail, got %s", name, id, out)
			}
		}
	}
}

func TestResolveRepo(t *testing.T) {
	sub := filepath.Join(repoDir, "src", "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	for in, want := range map[string]string{
		"":             "widgets",
		"Acme/Widgets": "widgets",
		"acme/web":     "web",
		repoDir:        "widgets",
		sub:            "widgets",
		".":            "widgets",
		repoDir + "-2": "",
		"someone/else": "", // not a folder inside the working directory's repo
		"/":            "",
	} {
		r, err := resolveRepo(in)
		if r.Name != want || (err == nil) != (want != "") {
			t.Errorf("resolveRepo(%q) = %q, %v; want %q", in, r.Name, err, want)
		}
	}
}

func TestCreateDiagram(t *testing.T) {
	src := "flowchart LR\n  A[Client] --> B[API]"
	mustCall(t, "create_diagram", map[string]any{"name": "System", "mermaid": src}, nil)

	data, err := os.ReadFile(filepath.Join(repoDir, "docs", "diagrams", "System.stitchdraw"))
	if err != nil {
		t.Fatal(err)
	}
	var scene struct {
		Type     string `json:"type"`
		Elements []any  `json:"elements"`
		Mermaid  string `json:"mermaid"`
	}
	if err := json.Unmarshal(data, &scene); err != nil || scene.Type != "stitchdraw" || scene.Elements == nil || len(scene.Elements) != 0 || scene.Mermaid != src {
		t.Errorf("scene = %s (%v)", data, err)
	}
	if out, isErr := callTool(t, "create_diagram", map[string]any{"name": "System", "mermaid": src}); !isErr || !strings.Contains(out, "already exists") {
		t.Errorf("duplicate name should fail, got %s", out)
	}
	elements := []map[string]any{
		{"type": "rectangle", "id": "api", "x": 0, "y": 0, "width": 180, "height": 80, "label": map[string]any{"text": "API"}},
		{"type": "rectangle", "id": "db", "x": 300, "y": 0, "width": 180, "height": 80, "backgroundColor": "#ffc9c9", "fillStyle": "solid"},
		{"type": "arrow", "x": 180, "y": 40, "start": map[string]any{"id": "api"}, "end": map[string]any{"id": "db"}},
	}
	mustCall(t, "create_diagram", map[string]any{"repo": "acme/web", "name": "Web", "elements": elements}, nil)
	data, err = os.ReadFile(filepath.Join(config.DataDir(), "diagrams", "acme-web", "Web.stitchdraw"))
	if err != nil {
		t.Fatal(fmt.Errorf("remote-only repo drawing: %w", err))
	}
	var skel struct {
		Skeleton []map[string]any `json:"skeleton"`
		Mermaid  *string          `json:"mermaid"`
	}
	if json.Unmarshal(data, &skel); len(skel.Skeleton) != 3 || skel.Skeleton[1]["backgroundColor"] != "#ffc9c9" || skel.Mermaid != nil {
		t.Errorf("skeleton scene = %s", data)
	}

	for _, args := range []map[string]any{
		{"name": "Neither"},
		{"name": "Both", "mermaid": src, "elements": elements},
		{"name": "Bad", "elements": []map[string]any{{"type": "hexagon", "x": 0, "y": 0}}},
	} {
		if out, isErr := callTool(t, "create_diagram", args); !isErr {
			t.Errorf("%v should fail, got %s", args["name"], out)
		}
	}
}
