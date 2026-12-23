package shell

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Result holds output from a shell command.
type Result struct {
	Success bool
	Stdout  string
	Stderr  string
	Code    int
}

// DefaultTimeout is the deadline RunCmd applies to every command.
const DefaultTimeout = 30 * time.Second

// waitDelay bounds how long we wait for output pipes to close after a kill,
// so grandchildren holding them cannot block the caller.
const waitDelay = time.Second

// RunCmd executes a shell command, optionally in workingDir, killing it
// after DefaultTimeout.
func RunCmd(command string, workingDir string) Result {
	return RunCmdTimeout(command, workingDir, DefaultTimeout)
}

// RunCmdTimeout is RunCmd with a caller-chosen timeout.
func RunCmdTimeout(command string, workingDir string, d time.Duration) Result {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()

	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.WaitDelay = waitDelay
	setProcessGroup(cmd)
	if workingDir != "" {
		cmd.Dir = workingDir
	}

	env := os.Environ()
	pathVar := ""
	pathIdx := -1
	for i, e := range env {
		if strings.HasPrefix(e, "PATH=") {
			pathVar = strings.TrimPrefix(e, "PATH=")
			pathIdx = i
			break
		}
	}

	macPaths := "/opt/homebrew/bin:/usr/local/bin"
	if pathVar != "" {
		pathVar = macPaths + ":" + pathVar
	} else {
		pathVar = macPaths
	}

	envEntry := "PATH=" + pathVar
	if pathIdx >= 0 {
		env[pathIdx] = envEntry
	} else {
		env = append(env, envEntry)
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		return Result{Success: false, Stderr: "command timed out", Code: 1}
	}
	code := 0
	if err != nil {
		if exitError, ok := err.(*exec.ExitError); ok {
			code = exitError.ExitCode()
		} else {
			code = 1
		}
	}

	return Result{
		Success: err == nil,
		Stdout:  strings.TrimSpace(stdout.String()),
		Stderr:  strings.TrimSpace(stderr.String()),
		Code:    code,
	}
}

// GetRepoInfoFromGit resolves GitHub owner and repo name from a local clone.
func GetRepoInfoFromGit(repoPath string) (string, string) {
	res := RunCmd("git remote get-url origin", repoPath)
	if res.Success {
		url := res.Stdout
		re := regexp.MustCompile(`github\.com[:/]([^/]+)\/([^.]+)(?:\.git)?`)
		match := re.FindStringSubmatch(url)
		if len(match) >= 3 {
			return match[1], match[2]
		}
	}
	return "", filepath.Base(repoPath)
}
