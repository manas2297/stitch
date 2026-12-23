package contributions

import (
	"encoding/json"
	"strings"
	"time"

	"stitch/internal/shell"
)

// runCmd is swapped out in tests so handlers can be exercised without gh or a network.
var runCmd = shell.RunCmdTimeout

// connectionErrors are the messages gh prints when it never got an answer from GitHub.
var connectionErrors = []string{
	"error connecting to",
	"dial tcp",
	"i/o timeout",
	"tls handshake timeout",
	"connection reset",
	"connection refused",
	"no such host",
	"unexpected eof",
}

func isConnectionError(res shell.Result) bool {
	if res.Success {
		return false
	}
	msg := strings.ToLower(res.Stderr)
	for _, e := range connectionErrors {
		if strings.Contains(msg, e) {
			return true
		}
	}
	return false
}

// timedOut reports that we killed the command at its deadline.
func timedOut(res shell.Result) bool {
	return !res.Success && res.Stderr == "command timed out"
}

// runGH runs a read-only gh command, trying once more if the connection failed. A command that
// used up its whole deadline is not repeated, since that would double an already long wait.
func runGH(cmd string, timeout time.Duration) shell.Result {
	res := runCmd(cmd, "", timeout)
	if isConnectionError(res) {
		res = runCmd(cmd, "", timeout)
	}
	return res
}

// ghJSON runs a gh command that prints a JSON list. On failure the list is nil and the
// result says why; an empty answer from GitHub is a non-nil empty list.
func ghJSON(cmd string) ([]map[string]interface{}, shell.Result) {
	res := runGH(cmd, shell.DefaultTimeout)
	if !res.Success {
		return nil, res
	}
	out := []map[string]interface{}{}
	if res.Stdout != "" {
		if err := json.Unmarshal([]byte(res.Stdout), &out); err != nil {
			return nil, shell.Result{Stderr: err.Error(), Code: 1}
		}
	}
	return out, res
}
