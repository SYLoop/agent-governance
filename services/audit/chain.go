package audit

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// ErrTampered means Verify found a broken or rewritten link.
var ErrTampered = errors.New("audit chain tampered")

// ErrInvalid means an entry payload is not JSON or a field is missing.
var ErrInvalid = errors.New("audit: invalid")

// GenesisPrev is the previous hash of the first entry in a tenant chain.
var GenesisPrev [32]byte

// Input is one event to append. Payload is JSON bytes and is hashed as given.
type Input struct {
	ID         string
	Actor      string
	Action     string
	Target     string
	Payload    []byte
	TSUnixNano int64
}

// Entry is one hash-chain record. Payload is the exact bytes that were hashed.
type Entry struct {
	ID         string   `json:"id"`
	TenantID   string   `json:"tenant_id"`
	ChainSeq   int64    `json:"chain_seq"`
	TSUnixNano int64    `json:"ts_unix_nano"`
	Actor      string   `json:"actor"`
	Action     string   `json:"action"`
	Target     string   `json:"target"`
	Payload    []byte   `json:"payload"`
	PrevHash   [32]byte `json:"prev_hash"`
	Hash       [32]byte `json:"hash"`
}

type tamperError struct {
	msg string
}

func (e *tamperError) Error() string { return e.msg }

func (e *tamperError) Is(target error) bool { return target == ErrTampered }

// AppendChain links inputs into a new chain for one tenant, starting at seq 1.
func AppendChain(tenantID string, inputs []Input) ([]Entry, error) {
	if tenantID == "" {
		return nil, ErrInvalid
	}
	out := make([]Entry, 0, len(inputs))
	prev := GenesisPrev
	for i, in := range inputs {
		entry, err := seal(tenantID, int64(i+1), prev, in)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
		prev = entry.Hash
	}
	return out, nil
}

// Seal links one entry onto prev. Seq is the 1-based position in the tenant chain.
func Seal(tenantID string, seq int64, prev [32]byte, in Input) (Entry, error) {
	return seal(tenantID, seq, prev, in)
}

func seal(tenantID string, seq int64, prev [32]byte, in Input) (Entry, error) {
	if tenantID == "" || seq < 1 || in.Actor == "" || in.Action == "" || in.Target == "" {
		return Entry{}, ErrInvalid
	}
	if !json.Valid(in.Payload) {
		return Entry{}, fmt.Errorf("%w: payload is not json", ErrInvalid)
	}
	id := in.ID
	if id == "" {
		var err error
		id, err = newID()
		if err != nil {
			return Entry{}, err
		}
	}
	entry := Entry{
		ID:         id,
		TenantID:   tenantID,
		ChainSeq:   seq,
		TSUnixNano: in.TSUnixNano,
		Actor:      in.Actor,
		Action:     in.Action,
		Target:     in.Target,
		Payload:    append([]byte(nil), in.Payload...),
		PrevHash:   prev,
	}
	entry.Hash = Hash(entry)
	return entry, nil
}

// Hash is SHA-256 over a length-prefixed encoding of the entry fields.
// PrevHash is included, so rewriting a record breaks every later link.
func Hash(e Entry) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("agent-governance-audit-v1\n"))
	write := func(b []byte) {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(b)))
		_, _ = h.Write(n[:])
		_, _ = h.Write(b)
	}
	write(e.PrevHash[:])
	write([]byte(e.ID))
	write([]byte(e.TenantID))
	var seq [8]byte
	binary.BigEndian.PutUint64(seq[:], uint64(e.ChainSeq))
	write(seq[:])
	var ts [8]byte
	binary.BigEndian.PutUint64(ts[:], uint64(e.TSUnixNano))
	write(ts[:])
	write([]byte(e.Actor))
	write([]byte(e.Action))
	write([]byte(e.Target))
	write(e.Payload)
	sum := h.Sum(nil)
	var out [32]byte
	copy(out[:], sum)
	return out
}

// Verify checks that entries are one intact tenant chain.
// An empty slice is a valid empty chain.
func Verify(entries []Entry) error {
	prev := GenesisPrev
	for i, entry := range entries {
		wantSeq := int64(i + 1)
		if entry.ChainSeq != wantSeq {
			return &tamperError{msg: fmt.Sprintf("audit chain tampered: seq %d, want %d", entry.ChainSeq, wantSeq)}
		}
		if entry.PrevHash != prev {
			return &tamperError{msg: fmt.Sprintf("audit chain tampered: seq %d prev_hash mismatch", entry.ChainSeq)}
		}
		if Hash(entry) != entry.Hash {
			return &tamperError{msg: fmt.Sprintf("audit chain tampered: seq %d hash mismatch", entry.ChainSeq)}
		}
		prev = entry.Hash
	}
	return nil
}

// Hex encodes a hash for export.
func Hex(sum [32]byte) string {
	return hex.EncodeToString(sum[:])
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
