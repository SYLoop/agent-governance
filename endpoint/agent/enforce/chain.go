package enforce

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"time"

	auditlog "github.com/yansigit/agent-governance/services/audit"
)

// ChainFile is an append-only hash chain on disk.
// Each line is one services/audit entry. Verify uses the same Seal hash
// as the control-plane log. Payload bytes are stored as a JSON string so
// a reload hashes the same bytes that were sealed.
type ChainFile struct {
	Path string

	mu sync.Mutex
}

type storedEntry struct {
	ID         string `json:"id"`
	TenantID   string `json:"tenant_id"`
	ChainSeq   int64  `json:"chain_seq"`
	TSUnixNano int64  `json:"ts_unix_nano"`
	Actor      string `json:"actor"`
	Action     string `json:"action"`
	Target     string `json:"target"`
	Payload    string `json:"payload"`
	PrevHash   string `json:"prev_hash"`
	Hash       string `json:"hash"`
}

// Append seals one event onto the tenant chain.
// It implements contracts/audit.Writer.
func (c *ChainFile) Append(_ context.Context, tenantID, actor, action, target string, payload []byte, at time.Time) error {
	if c.Path == "" {
		return errors.New("audit path is empty")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	lock, err := os.OpenFile(c.Path+".lock", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	if err := lockFile(lock); err != nil {
		return err
	}
	defer func() { _ = unlockFile(lock) }()

	entries, err := readChain(c.Path)
	if err != nil {
		return err
	}
	if err := auditlog.Verify(entries); err != nil {
		return err
	}
	prev := auditlog.GenesisPrev
	seq := int64(1)
	if n := len(entries); n > 0 {
		prev = entries[n-1].Hash
		seq = entries[n-1].ChainSeq + 1
	}
	entry, err := auditlog.Seal(tenantID, seq, prev, auditlog.Input{
		Actor:      actor,
		Action:     action,
		Target:     target,
		Payload:    payload,
		TSUnixNano: at.UTC().UnixNano(),
	})
	if err != nil {
		return err
	}
	entries = append(entries, entry)
	return writeChain(c.Path, entries)
}

// Load reads the chain and checks every link.
func (c *ChainFile) Load() ([]auditlog.Entry, error) {
	entries, err := readChain(c.Path)
	if err != nil {
		return nil, err
	}
	if err := auditlog.Verify(entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func readChain(path string) ([]auditlog.Entry, error) {
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []auditlog.Entry
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 0, 64*1024), 2<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var stored storedEntry
		if err := json.Unmarshal(line, &stored); err != nil {
			return nil, err
		}
		entry, err := fromStored(stored)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, sc.Err()
}

func writeChain(path string, entries []auditlog.Entry) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, entry := range entries {
		if err := enc.Encode(toStored(entry)); err != nil {
			return err
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func toStored(e auditlog.Entry) storedEntry {
	return storedEntry{
		ID:         e.ID,
		TenantID:   e.TenantID,
		ChainSeq:   e.ChainSeq,
		TSUnixNano: e.TSUnixNano,
		Actor:      e.Actor,
		Action:     e.Action,
		Target:     e.Target,
		Payload:    string(e.Payload),
		PrevHash:   auditlog.Hex(e.PrevHash),
		Hash:       auditlog.Hex(e.Hash),
	}
}

func fromStored(s storedEntry) (auditlog.Entry, error) {
	prev, err := decodeHash(s.PrevHash)
	if err != nil {
		return auditlog.Entry{}, err
	}
	sum, err := decodeHash(s.Hash)
	if err != nil {
		return auditlog.Entry{}, err
	}
	return auditlog.Entry{
		ID:         s.ID,
		TenantID:   s.TenantID,
		ChainSeq:   s.ChainSeq,
		TSUnixNano: s.TSUnixNano,
		Actor:      s.Actor,
		Action:     s.Action,
		Target:     s.Target,
		Payload:    []byte(s.Payload),
		PrevHash:   prev,
		Hash:       sum,
	}, nil
}

func decodeHash(s string) ([32]byte, error) {
	var out [32]byte
	raw, err := hex.DecodeString(s)
	if err != nil || len(raw) != 32 {
		return out, errors.New("audit hash is not 32 bytes")
	}
	copy(out[:], raw)
	return out, nil
}
