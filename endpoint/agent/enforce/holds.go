package enforce

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// ErrHoldTimeout means the approver did not decide before the deadline.
// The gate denies the call.
var ErrHoldTimeout = errors.New("approval hold timed out")

// Hold is a paused tool call waiting for an approver.
type Hold struct {
	ID        string    `json:"id"`
	Class     string    `json:"command_class,omitempty"`
	Tool      string    `json:"tool,omitempty"`
	Command   string    `json:"command_redacted,omitempty"`
	SessionID string    `json:"session_id,omitempty"`
	Harness   string    `json:"harness,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	Requested time.Time `json:"requested_at"`
}

// Approval is an approver's decision for one hold.
// Decision is approve or deny. Approver is required so an empty file
// cannot release a hold.
type Approval struct {
	Decision string `json:"decision"`
	Approver string `json:"approver"`
	Note     string `json:"note,omitempty"`
}

// HoldStore pauses a call until Decide is written or the timeout elapses.
type HoldStore interface {
	Begin(h Hold) error
	Wait(id string, timeout time.Duration) (Approval, error)
}

// FileHolds stores pending calls and decisions as JSON files.
// Layout: <dir>/pending/<id>.json and <dir>/decisions/<id>.json.
type FileHolds struct {
	Dir string
}

// Begin writes the pending record. It does not overwrite a decision.
func (s FileHolds) Begin(h Hold) error {
	if h.ID == "" {
		return errors.New("hold id is required")
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, "pending"), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, "decisions"), 0o700); err != nil {
		return err
	}
	body, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return writeNew(filepath.Join(s.Dir, "pending", h.ID+".json"), body)
}

// Decide records an approver decision. The waiting hook reads it.
func (s FileHolds) Decide(a Approval, id string) error {
	if id == "" {
		return errors.New("hold id is required")
	}
	if a.Decision != "approve" && a.Decision != "deny" {
		return errors.New("decision must be approve or deny")
	}
	if a.Approver == "" {
		return errors.New("approver is required")
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, "decisions"), 0o700); err != nil {
		return err
	}
	body, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return writeNew(filepath.Join(s.Dir, "decisions", id+".json"), body)
}

// Wait polls until a valid decision appears or the timeout elapses.
// A file that is not approve or deny, or that omits the approver, is ignored.
func (s FileHolds) Wait(id string, timeout time.Duration) (Approval, error) {
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	deadline := time.Now().Add(timeout)
	path := filepath.Join(s.Dir, "decisions", id+".json")
	for {
		if a, ok := readApproval(path); ok {
			return a, nil
		}
		if time.Now().After(deadline) {
			return Approval{}, ErrHoldTimeout
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func readApproval(path string) (Approval, bool) {
	body, err := os.ReadFile(path)
	if err != nil {
		return Approval{}, false
	}
	var a Approval
	if err := json.Unmarshal(body, &a); err != nil {
		return Approval{}, false
	}
	if (a.Decision != "approve" && a.Decision != "deny") || a.Approver == "" {
		return Approval{}, false
	}
	return a, true
}

func writeNew(path string, body []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(body, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
