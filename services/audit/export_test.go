package audit

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
)

func TestExportJSONLCarriesChainProof(t *testing.T) {
	entries, err := AppendChain("tenant-a", sampleInputs())
	if err != nil {
		t.Fatal(err)
	}
	body, proof, err := ExportJSONL(entries)
	if err != nil {
		t.Fatal(err)
	}
	if proof.Algorithm != "sha256" || proof.Count != 3 || proof.HeadHash == "" || proof.TenantID != "tenant-a" {
		t.Fatalf("proof = %+v", proof)
	}
	lines := bytes.Split(bytes.TrimSpace(body), []byte("\n"))
	if len(lines) != 4 {
		t.Fatalf("lines = %d", len(lines))
	}
	var header struct {
		Type  string `json:"type"`
		Proof Proof  `json:"proof"`
	}
	if err := json.Unmarshal(lines[0], &header); err != nil {
		t.Fatal(err)
	}
	if header.Type != "proof" || header.Proof.HeadHash != proof.HeadHash {
		t.Fatalf("header = %+v", header)
	}
	decoded := make([]Entry, 0, 3)
	for _, line := range lines[1:] {
		var row struct {
			Type    string `json:"type"`
			Entry   Entry  `json:"entry"`
			PrevHex string `json:"prev_hash"`
			HashHex string `json:"hash"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		if row.Type != "entry" {
			t.Fatalf("type = %s", row.Type)
		}
		decoded = append(decoded, row.Entry)
	}
	if err := Verify(decoded); err != nil {
		t.Fatal(err)
	}
	if decoded[2].Hash != entries[2].Hash {
		t.Fatal("export dropped the head hash")
	}
}

func TestExportCSVCarriesChainProof(t *testing.T) {
	entries, err := AppendChain("tenant-a", sampleInputs())
	if err != nil {
		t.Fatal(err)
	}
	body, proof, err := ExportCSV(entries)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, proof.HeadHash) || !strings.Contains(text, "algorithm=sha256") {
		t.Fatalf("csv missing proof line:\n%s", text)
	}
	rest := text[strings.Index(text, "\n")+1:]
	r := csv.NewReader(strings.NewReader(rest))
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d", len(rows))
	}
	if rows[0][0] != "chain_seq" || rows[1][0] != "1" {
		t.Fatalf("header/first = %v %v", rows[0], rows[1])
	}
	if rows[3][len(rows[3])-1] != proof.HeadHash {
		t.Fatalf("last hash column = %s, proof head = %s", rows[3][len(rows[3])-1], proof.HeadHash)
	}
}
