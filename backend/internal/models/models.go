package models

// Repo is a tracked repository (local clone or web-only remote).
type Repo struct {
	Name           string   `json:"name"`
	Owner          string   `json:"owner"`
	Path           string   `json:"path"`
	IsMajorProject bool     `json:"isMajorProject"`
	Exists         bool     `json:"exists,omitempty"`
	Branch         string   `json:"branch,omitempty"`
	Type           string   `json:"type,omitempty"`
	BuildScripts   []string `json:"buildScripts,omitempty"`
	// IsPrivate is resolved at request time from GitHub (nil = unknown, e.g. a local-only repo or gh offline).
	// It is never persisted: config writers round-trip repos read from config.json, where it is always nil.
	IsPrivate *bool `json:"isPrivate,omitempty"`
}

// Config is the persisted local Stitch workspace state.
type Config struct {
	Repos        []Repo            `json:"repos"`
	FocusProject string            `json:"focusProject"`
	TabEnergies  map[string]string `json:"tabEnergies,omitempty"`
	Goals        *Goals            `json:"goals,omitempty"`
}

// Goals are the user's consistency targets shown on the Overview.
type Goals struct {
	ActiveDaysPerWeek int `json:"activeDaysPerWeek"`
}
