package contributions

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"stitch/internal/config"
	"stitch/internal/models"
	"stitch/internal/server/helpers"
	"stitch/internal/shell"
)

const defaultActiveDaysPerWeek = 5

// focusRepoTarget resolves the configured focus project to a GitHub repo and branch.
func focusRepoTarget(cfg models.Config) (repo string, branch string) {
	focus := cfg.FocusProject
	if focus == "" {
		return "", ""
	}
	if strings.Contains(focus, "/") && !strings.HasPrefix(focus, "/") && !strings.HasPrefix(focus, ".") {
		return focus, ""
	}
	absPath, _ := filepath.Abs(focus)
	owner, name := shell.GetRepoInfoFromGit(absPath)
	if owner == "" || name == "" {
		return "", ""
	}
	if res := shell.RunCmd("git branch --show-current", absPath); res.Success {
		branch = strings.TrimSpace(res.Stdout)
	}
	return owner + "/" + name, branch
}

// HandleGetDelivery gathers what's waiting on the user and how fast their PRs ship.
// Queries fail independently: a failed one is null and named in "failed", so it can't pass for an empty answer.
func HandleGetDelivery(w http.ResponseWriter, r *http.Request) {
	cfg := config.Read()
	since := time.Now().AddDate(-1, 0, 0).Format("2006-01-02")

	focusRepo, focusBranch := focusRepoTarget(cfg)
	queries := map[string]string{
		"authoredOpen":   `gh search prs --author=@me --state=open --limit=50 --json number,title,repository,url,createdAt,updatedAt,isDraft`,
		"reviewRequests": `gh search prs --review-requested=@me --state=open --limit=30 --json number,title,repository,url,createdAt,author`,
		"merged":         fmt.Sprintf(`gh search prs --author=@me --merged --merged-at=">=%s" --limit=200 --json number,title,repository,url,createdAt,closedAt`, since),
		"assignedIssues": `gh search issues --assignee=@me --state=open --limit=50 --json number,title,repository,url,createdAt,updatedAt`,
	}
	if focusRepo != "" {
		queries["focus"] = fmt.Sprintf(`gh run list -R "%s" --limit 10 --json status,conclusion,workflowName,displayTitle,url,headBranch,createdAt`, focusRepo)
	}

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed = []string{}
		lists  = map[string][]map[string]interface{}{}
	)
	for key, cmd := range queries {
		wg.Add(1)
		go func(key, cmd string) {
			defer wg.Done()
			list, res := ghJSON(cmd)
			mu.Lock()
			defer mu.Unlock()
			lists[key] = list
			// A focus repo can be permanently unreadable (deleted, no access), which a retry
			// won't fix, so its runs only count as failed when GitHub couldn't be reached.
			if list == nil && (key != "focus" || isConnectionError(res) || timedOut(res)) {
				failed = append(failed, key)
			}
		}(key, cmd)
	}
	wg.Wait()
	sort.Strings(failed)

	helpers.WriteJSONResponse(w, map[string]interface{}{
		"authoredOpen":   lists["authoredOpen"],
		"reviewRequests": lists["reviewRequests"],
		"merged":         lists["merged"],
		"assignedIssues": lists["assignedIssues"],
		"focus": map[string]interface{}{
			"repo":   focusRepo,
			"branch": focusBranch,
			"runs":   lists["focus"],
		},
		"failed": failed,
	})
}

func goalsOrDefault(cfg models.Config) models.Goals {
	if cfg.Goals == nil || cfg.Goals.ActiveDaysPerWeek < 1 || cfg.Goals.ActiveDaysPerWeek > 7 {
		return models.Goals{ActiveDaysPerWeek: defaultActiveDaysPerWeek}
	}
	return *cfg.Goals
}

func HandleGetGoals(w http.ResponseWriter, r *http.Request) {
	helpers.WriteJSONResponse(w, goalsOrDefault(config.Read()))
}

func HandlePostGoals(w http.ResponseWriter, r *http.Request) {
	var body models.Goals
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		helpers.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if body.ActiveDaysPerWeek < 1 || body.ActiveDaysPerWeek > 7 {
		helpers.WriteJSONError(w, "activeDaysPerWeek must be between 1 and 7", http.StatusBadRequest)
		return
	}

	err := config.Update(func(cfg *models.Config) error {
		cfg.Goals = &body
		return nil
	})
	if err != nil {
		helpers.WriteJSONError(w, "Failed to save goals: "+err.Error(), http.StatusInternalServerError)
		return
	}
	helpers.WriteJSONResponse(w, body)
}
