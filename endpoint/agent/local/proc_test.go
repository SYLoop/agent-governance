package local

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestKillStopsTheRecordedProcess(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process discovery reads /proc")
	}
	h, _ := installed(t)
	// Stand-in harness: a real process that ignores nothing. A live harness
	// run is still required before this counts as harness evidence.
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	pid, start := HarnessProcess(cmd.Process.Pid)
	if pid != cmd.Process.Pid || start == "" {
		t.Fatalf("HarnessProcess = %d %q", pid, start)
	}
	store := SessionStore{Dir: h.Sessions()}
	if _, err := store.Update("live", func(s *Session) { s.PID, s.PIDStart, s.Harness = pid, start, "claude-code" }); err != nil {
		t.Fatal(err)
	}
	res, err := Kill(h, "live", "user:test", 2*time.Second, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Sessions["live"], "terminated") {
		t.Fatalf("kill result %+v", res)
	}
	select {
	case err := <-done:
		_ = err
	case <-time.After(3 * time.Second):
		t.Fatal("process still running")
	}
}

func TestKillRefusesReusedPID(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	cmd := exec.Command("sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	if _, err := Terminate(cmd.Process.Pid, "1", time.Second); err != ErrProcessChanged {
		t.Fatalf("got %v, want ErrProcessChanged", err)
	}
}

func TestHarnessProcessSkipsShells(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	// sh -c 'sleep 30' keeps sh as parent of sleep when sh does not exec;
	// "sleep 30; true" forces a fork.
	cmd := exec.Command("sh", "-c", "sleep 30; true")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	// Walking up from the shell must skip it and land on this test binary.
	time.Sleep(100 * time.Millisecond)
	pid, _ := HarnessProcess(cmd.Process.Pid)
	if pid == cmd.Process.Pid {
		t.Fatalf("shell %d was not skipped", pid)
	}
}
