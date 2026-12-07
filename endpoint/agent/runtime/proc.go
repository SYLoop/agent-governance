package runtime

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// processStamp is the kernel start time of pid. A later start time means the
// numeric pid was reused, and the kill switch must not signal that process.
func processStamp(pid int) (string, error) {
	if pid <= 1 || pid == os.Getpid() {
		return "", errors.New("refusing pid")
	}
	if runtime.GOOS != "linux" {
		return "", errors.New("process identity requires linux")
	}
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", err
	}
	text := string(raw)
	end := strings.LastIndex(text, ")")
	if end < 0 || end+2 >= len(text) {
		return "", errors.New("unreadable stat")
	}
	fields := strings.Fields(text[end+2:])
	// Field 22 of /proc/pid/stat is starttime. Field 3 (state) is fields[0].
	if len(fields) < 20 {
		return "", errors.New("short stat")
	}
	if _, err := strconv.ParseUint(fields[19], 10, 64); err != nil {
		return "", errors.New("starttime")
	}
	return fields[19], nil
}

// signalRecorded sends SIGTERM only when pid is still the process that was
// registered. A mismatched or missing stamp is not signalled.
func signalRecorded(pid int, stamp string) {
	if pid <= 1 || stamp == "" {
		return
	}
	now, err := processStamp(pid)
	if err != nil || now != stamp {
		return
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)
}
