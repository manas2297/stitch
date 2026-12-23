package repos

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"stitch/internal/config"
	"stitch/internal/models"
	"stitch/internal/server/helpers"
	"stitch/internal/shell"
)

func HandleGetRepos(w http.ResponseWriter, r *http.Request) {
	cfg := config.Read()
	var currentGitHubUser string
	var githubRepoCount int

	userRes := shell.RunCmd("gh api user --jq '{login: .login, public_repos: .public_repos, total_private_repos: .total_private_repos}'", "")
	if userRes.Success && userRes.Stdout != "" {
		var u struct {
			Login             string `json:"login"`
			PublicRepos       int    `json:"public_repos"`
			TotalPrivateRepos int    `json:"total_private_repos"`
		}
		if err := json.Unmarshal([]byte(userRes.Stdout), &u); err == nil {
			currentGitHubUser = u.Login
			githubRepoCount = u.PublicRepos + u.TotalPrivateRepos
		}
	}

	updatedRepos := []models.Repo{}
	for _, repo := range cfg.Repos {
		isLocal := repo.Path != ""
		exists := true
		branch := "main"
		owner := repo.Owner
		name := repo.Name
		buildScripts := []string{}

		if isLocal {
			absPath, _ := filepath.Abs(repo.Path)
			if _, err := os.Stat(absPath); os.IsNotExist(err) {
				exists = false
			} else {
				branchRes := shell.RunCmd("git branch --show-current", absPath)
				if branchRes.Success {
					branch = branchRes.Stdout
				}
				if owner == "" {
					owner, name = shell.GetRepoInfoFromGit(absPath)
				}
				pkgPath := filepath.Join(absPath, "package.json")
				if _, err := os.Stat(pkgPath); err == nil {
					if data, err := os.ReadFile(pkgPath); err == nil {
						var pkg struct {
							Scripts map[string]string `json:"scripts"`
						}
						if err := json.Unmarshal(data, &pkg); err == nil {
							for s := range pkg.Scripts {
								buildScripts = append(buildScripts, s)
							}
						}
					}
				}
			}
		}

		repType := "web"
		if isLocal {
			repType = "local"
		}

		updatedRepos = append(updatedRepos, models.Repo{
			Name:           name,
			Owner:          owner,
			Path:           repo.Path,
			IsMajorProject: repo.IsMajorProject,
			Exists:         exists,
			Branch:         branch,
			Type:           repType,
			BuildScripts:   buildScripts,
		})
	}

	applyVisibility(updatedRepos)

	tabEnergies := cfg.TabEnergies
	if tabEnergies == nil {
		tabEnergies = map[string]string{
			"overview":     "all",
			"repositories": "all",
			"focus":        "high",
			"releases":     "medium",
			"pr-reviews":   "low",
			"issues":       "low",
			"builds":       "high",
			"profile":      "all",
		}
	}

	helpers.WriteJSONResponse(w, map[string]interface{}{
		"repos":           updatedRepos,
		"focusProject":    cfg.FocusProject,
		"currentUser":     currentGitHubUser,
		"tabEnergies":     tabEnergies,
		"githubRepoCount": githubRepoCount,
	})
}

// applyVisibility fills IsPrivate from the cached GitHub lookup. Repos with no GitHub slug, or whose
// visibility can't be determined, are left nil so the UI omits the badge.
func applyVisibility(list []models.Repo) {
	slugs := []string{}
	for _, r := range list {
		if r.Owner != "" && r.Name != "" {
			slugs = append(slugs, r.Owner+"/"+r.Name)
		}
	}
	if len(slugs) == 0 {
		return
	}
	vis := repoVisibility.Resolve(slugs)
	for i, r := range list {
		if priv, ok := vis[strings.ToLower(r.Owner+"/"+r.Name)]; ok {
			p := priv
			list[i].IsPrivate = &p
		}
	}
}

var errRepoNotFound = errors.New("repo not found")

func writeSaveError(w http.ResponseWriter, err error) {
	helpers.WriteJSONError(w, "Failed to save config: "+err.Error(), http.StatusInternalServerError)
}

func HandlePostTabEnergies(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		helpers.WriteJSONError(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	err := config.Update(func(cfg *models.Config) error {
		cfg.TabEnergies = body
		return nil
	})
	if err != nil {
		writeSaveError(w, err)
		return
	}

	helpers.WriteJSONResponse(w, map[string]interface{}{
		"success":     true,
		"tabEnergies": body,
	})
}

func HandlePostRepos(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path           string `json:"path"`
		Owner          string `json:"owner"`
		Name           string `json:"name"`
		IsMajorProject bool   `json:"isMajorProject"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Path == "" {
		helpers.WriteJSONError(w, "Repository path or owner/repo string is required.", http.StatusBadRequest)
		return
	}

	var repoData models.Repo
	var addErr error
	err := config.Update(func(cfg *models.Config) error {
		repoData, addErr = addRepoToConfig(cfg, body.Path, body.Owner, body.Name, body.IsMajorProject)
		return addErr
	})
	if addErr != nil {
		helpers.WriteJSONError(w, addErr.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		writeSaveError(w, err)
		return
	}
	helpers.WriteJSONResponse(w, map[string]interface{}{"success": true, "repo": repoData})
}

func HandleDeleteRepos(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path  string `json:"path"`
		Owner string `json:"owner"`
		Name  string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		helpers.WriteJSONError(w, "Request parsing failed.", http.StatusBadRequest)
		return
	}

	err := config.Update(func(cfg *models.Config) error {
		if !removeRepoFromConfig(cfg, body.Path, body.Owner, body.Name) {
			return errRepoNotFound
		}
		return nil
	})
	if errors.Is(err, errRepoNotFound) {
		helpers.WriteJSONError(w, "Repository not found in config.", http.StatusNotFound)
		return
	}
	if err != nil {
		writeSaveError(w, err)
		return
	}
	helpers.WriteJSONResponse(w, map[string]interface{}{"success": true})
}

func HandleToggleMajor(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path  string `json:"path"`
		Owner string `json:"owner"`
		Name  string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		helpers.WriteJSONError(w, "Request parsing failed.", http.StatusBadRequest)
		return
	}

	var repo models.Repo
	err := config.Update(func(cfg *models.Config) error {
		index := findRepo(cfg.Repos, body.Path, body.Owner, body.Name)
		if index == -1 {
			return errRepoNotFound
		}
		cfg.Repos[index].IsMajorProject = !cfg.Repos[index].IsMajorProject
		repo = cfg.Repos[index]
		return nil
	})
	if errors.Is(err, errRepoNotFound) {
		helpers.WriteJSONError(w, "Repo not found", http.StatusNotFound)
		return
	}
	if err != nil {
		writeSaveError(w, err)
		return
	}
	helpers.WriteJSONResponse(w, map[string]interface{}{"success": true, "repo": repo})
}

// findRepo returns the index of the local repo at path, or of the web-only owner/name, or -1.
func findRepo(repos []models.Repo, path, owner, name string) int {
	absPath, _ := filepath.Abs(path)
	for i, r := range repos {
		if path != "" {
			if rAbs, _ := filepath.Abs(r.Path); r.Path != "" && strings.EqualFold(rAbs, absPath) {
				return i
			}
		} else if owner != "" && name != "" && r.Path == "" && strings.EqualFold(r.Owner, owner) && strings.EqualFold(r.Name, name) {
			return i
		}
	}
	return -1
}

func HandleSetFocus(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path  string `json:"path"`
		Owner string `json:"owner"`
		Name  string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		helpers.WriteJSONError(w, "Request parsing failed.", http.StatusBadRequest)
		return
	}

	focus := ""
	if body.Path != "" {
		focus, _ = filepath.Abs(body.Path)
	} else if body.Owner != "" && body.Name != "" {
		focus = fmt.Sprintf("%s/%s", body.Owner, body.Name)
	}

	err := config.Update(func(cfg *models.Config) error {
		cfg.FocusProject = focus
		return nil
	})
	if err != nil {
		writeSaveError(w, err)
		return
	}
	helpers.WriteJSONResponse(w, map[string]interface{}{"success": true, "focusProject": focus})
}
