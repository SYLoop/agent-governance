package local

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// procRoot is /proc; tests point it at a fake tree.
var procRoot = "/proc"

// shells are skipped when walking up from the hook to the harness process.
var shells = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "env": true, "timeout": true}

// procStat returns (comm, ppid, starttime) from /proc/<pid>/stat.
func procStat(pid int) (string, int, string, error) {
	raw, err := os.ReadFile(fmt.Sprintf("%s/%d/stat", procRoot, pid))
	if err != nil {
		return "", 0, "", err
	}
	s := string(raw)
	open, closeIdx := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || closeIdx < open {
		return "", 0, "", errors.New("proc stat: malformed")
	}
	comm := s[open+1 : closeIdx]
	fields := strings.Fields(s[closeIdx+1:])
	// fields[0] is state (field 3); ppid is field 4, starttime field 22.
	if len(fields) < 20 {
		return "", 0, "", errors.New("proc stat: short")
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return "", 0, "", err
	}
	return comm, ppid, fields[19], nil
}

// HarnessProcess walks up from pid past shells and returns the first other
// process: the harness that ran the hook. Linux only (/proc); elsewhere it
// returns pid's parent unverified, with an empty start time.
func HarnessProcess(pid int) (int, string) {
	cur := pid
	for i := 0; i < 8 && cur > 1; i++ {
		comm, ppid, start, err := procStat(cur)
		if err != nil {
			if i == 0 {
				return pid, ""
			}
			return cur, ""
		}
		if !shells[comm] {
			return cur, start
		}
		cur = ppid
	}
	return cur, ""
}

// descendants lists every process below pid (children, grandchildren, ...)
// by scanning /proc. OpenCode 1.19.6 leaves its running tool commands behind
// when it is terminated (seen in the live run), so kill must stop them too.
func descendants(pid int) []int {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil
	}
	children := map[int][]int{}
	for _, e := range entries {
		n, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if _, ppid, _, err := procStat(n); err == nil {
			children[ppid] = append(children[ppid], n)
		}
	}
	var out []int
	queue := []int{pid}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, c := range children[cur] {
			out = append(out, c)
			queue = append(queue, c)
		}
	}
	return out
}

// ErrProcessChanged means the pid now belongs to a different process.
var ErrProcessChanged = errors.New("process changed since it was recorded")

// Terminate stops the recorded harness process: SIGTERM, then SIGKILL after
// grace. It refuses when the pid's start time no longer matches, so a reused
// pid is never signalled. It returns how the process ended.
func Terminate(pid int, start string, grace time.Duration) (string, error) {
	if pid <= 1 {
		return "", errors.New("no process recorded for this session")
	}
	if start != "" {
		_, _, now, err := procStat(pid)
		if err != nil {
			return "already-exited", nil
		}
		if now != start {
			return "", ErrProcessChanged
		}
	}
	// Collect the tree first: once the harness exits, its children are
	// re-parented and can no longer be found from its pid.
	tree := descendants(pid)
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return "already-exited", nil
		}
		return "", err
	}
	for _, c := range tree {
		_ = syscall.Kill(c, syscall.SIGTERM)
	}
	how := "terminated"
	deadline := time.Now().Add(grace)
	for alive(pid, start) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if alive(pid, start) {
		how = "killed"
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			return "", err
		}
	}
	left := 0
	for _, c := range tree {
		if alive(c, "") {
			_ = syscall.Kill(c, syscall.SIGKILL)
			left++
		}
	}
	for i := 0; i < 40; i++ {
		if !alive(pid, start) {
			if len(tree) > 0 {
				how += fmt.Sprintf(" (+%d child processes", len(tree))
				if left > 0 {
					how += fmt.Sprintf(", %d needed SIGKILL", left)
				}
				how += ")"
			}
			return how, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return "", errors.New("process still running after SIGKILL")
}

func alive(pid int, start string) bool {
	_, _, now, err := procStat(pid)
	if err == nil {
		if start != "" && now != start {
			return false
		}
		// A zombie still has a stat entry; treat state Z as gone.
		raw, _ := os.ReadFile(fmt.Sprintf("%s/%d/stat", procRoot, pid))
		if i := strings.LastIndexByte(string(raw), ')'); i > 0 && strings.HasPrefix(strings.TrimSpace(string(raw[i+1:])), "Z") {
			return false
		}
		return true
	}
	if _, statErr := os.Stat(procRoot); statErr == nil {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}
