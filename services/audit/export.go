package audit

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
)

// Proof is the chain head committed to an export.
type Proof struct {
	Algorithm   string `json:"algorithm"`
	TenantID    string `json:"tenant_id"`
	Count       int    `json:"count"`
	FirstSeq    int64  `json:"first_seq"`
	LastSeq     int64  `json:"last_seq"`
	GenesisPrev string `json:"genesis_prev"`
	HeadHash    string `json:"head_hash"`
}

// ExportJSONL writes a proof line and then one entry line per record.
func ExportJSONL(entries []Entry) ([]byte, Proof, error) {
	proof, err := proofFor(entries)
	if err != nil {
		return nil, Proof{}, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	if err := enc.Encode(struct {
		Type  string `json:"type"`
		Proof Proof  `json:"proof"`
	}{Type: "proof", Proof: proof}); err != nil {
		return nil, Proof{}, err
	}
	for _, entry := range entries {
		if err := enc.Encode(struct {
			Type    string `json:"type"`
			Entry   Entry  `json:"entry"`
			PrevHex string `json:"prev_hash"`
			HashHex string `json:"hash"`
		}{
			Type:    "entry",
			Entry:   entry,
			PrevHex: Hex(entry.PrevHash),
			HashHex: Hex(entry.Hash),
		}); err != nil {
			return nil, Proof{}, err
		}
	}
	return buf.Bytes(), proof, nil
}

// ExportCSV writes a proof comment line, then a header and one row per record.
// The last column is the row hash. The proof line carries the chain head.
func ExportCSV(entries []Entry) ([]byte, Proof, error) {
	proof, err := proofFor(entries)
	if err != nil {
		return nil, Proof{}, err
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# proof algorithm=%s tenant_id=%s count=%d first_seq=%d last_seq=%d genesis_prev=%s head=%s\n",
		proof.Algorithm, proof.TenantID, proof.Count, proof.FirstSeq, proof.LastSeq, proof.GenesisPrev, proof.HeadHash)
	w := csv.NewWriter(&buf)
	header := []string{"chain_seq", "id", "tenant_id", "ts_unix_nano", "actor", "action", "target", "payload", "prev_hash", "hash"}
	if err := w.Write(header); err != nil {
		return nil, Proof{}, err
	}
	for _, entry := range entries {
		row := []string{
			strconv.FormatInt(entry.ChainSeq, 10),
			entry.ID,
			entry.TenantID,
			strconv.FormatInt(entry.TSUnixNano, 10),
			entry.Actor,
			entry.Action,
			entry.Target,
			string(entry.Payload),
			Hex(entry.PrevHash),
			Hex(entry.Hash),
		}
		if err := w.Write(row); err != nil {
			return nil, Proof{}, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, Proof{}, err
	}
	return buf.Bytes(), proof, nil
}

func proofFor(entries []Entry) (Proof, error) {
	if err := Verify(entries); err != nil {
		return Proof{}, err
	}
	proof := Proof{
		Algorithm:   "sha256",
		Count:       len(entries),
		GenesisPrev: Hex(GenesisPrev),
	}
	if len(entries) == 0 {
		return proof, nil
	}
	proof.TenantID = entries[0].TenantID
	proof.FirstSeq = entries[0].ChainSeq
	proof.LastSeq = entries[len(entries)-1].ChainSeq
	proof.HeadHash = Hex(entries[len(entries)-1].Hash)
	return proof, nil
}
