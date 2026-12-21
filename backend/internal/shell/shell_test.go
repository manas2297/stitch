package shell

import (
	"testing"
	"time"
)

func TestRunCmdSuccess(t *testing.T) {
	res := RunCmd("echo hi", "")
	if !res.Success || res.Stdout != "hi" || res.Code != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestRunCmdExitCode(t *testing.T) {
	res := RunCmd("exit 3", "")
	if res.Success || res.Code != 3 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestRunCmdTimeout(t *testing.T) {
	for _, cmd := range []string{"sleep 5", "sleep 5; echo done"} {
		start := time.Now()
		res := RunCmdTimeout(cmd, "", 150*time.Millisecond)
		if res.Success || res.Stderr != "command timed out" || res.Code != 1 {
			t.Fatalf("%q: unexpected result: %+v", cmd, res)
		}
		if el := time.Since(start); el > 3*time.Second {
			t.Fatalf("%q: returned too slowly: %v", cmd, el)
		}
	}
}

func TestRunCmdTimeoutNotTriggered(t *testing.T) {
	res := RunCmdTimeout("echo ok", "", 5*time.Second)
	if !res.Success || res.Stdout != "ok" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestRunCmdTimeoutGrandchildHoldsPipes(t *testing.T) {
	start := time.Now()
	res := RunCmdTimeout("sleep 30 & wait", "", 200*time.Millisecond)
	if res.Success || res.Stderr != "command timed out" {
		t.Fatalf("expected timeout, got %+v", res)
	}
	if el := time.Since(start); el > 2500*time.Millisecond {
		t.Fatalf("took too long: %v", el)
	}
}
