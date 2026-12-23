package usage

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"stitch/internal/server/helpers"
)

// HandleGetClaudeUsage returns token and prompt usage from local Claude Code transcripts.
// Optional query param days=N limits the window to the last N local calendar days, today included (1..3650); default is all time.
func HandleGetClaudeUsage(w http.ResponseWriter, r *http.Request) {
	var since time.Time
	if d := r.URL.Query().Get("days"); d != "" {
		n, err := strconv.Atoi(d)
		if err != nil || n < 1 || n > 3650 {
			helpers.WriteJSONError(w, "days must be between 1 and 3650", http.StatusBadRequest)
			return
		}
		since = windowStart(time.Now(), n)
	}
	root := os.Getenv("CLAUDE_CONFIG_DIR")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			helpers.WriteJSONError(w, "Cannot resolve home dir", http.StatusInternalServerError)
			return
		}
		root = filepath.Join(home, ".claude")
	}
	rep, err := Analyze(root, since)
	if err != nil {
		helpers.WriteJSONError(w, "Failed to read usage", http.StatusInternalServerError)
		return
	}
	helpers.WriteJSONResponse(w, rep)
}
