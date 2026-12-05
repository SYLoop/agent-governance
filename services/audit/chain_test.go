package audit

import (
	"bytes"
	"errors"
	"testing"
)

func sampleInputs() []Input {
	return []Input{
		{Actor: "ada", Action: "endpoint.enroll", Target: "host-a", Payload: []byte(`{"hostname":"host-a"}`), TSUnixNano: 100},
		{Actor: "ada", Action: "policy.version", Target: "pol-1", Payload: []byte(`{"version":1}`), TSUnixNano: 200},
		{Actor: "ada", Action: "policy.push", Target: "push-1", Payload: []byte(`{"version":1}`), TSUnixNano: 300},
	}
}

func TestVerifyIntactChain(t *testing.T) {
	entries, err := AppendChain("tenant-a", sampleInputs())
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(entries); err != nil {
		t.Fatal(err)
	}
	if entries[0].ChainSeq != 1 || entries[2].ChainSeq != 3 {
		t.Fatalf("seqs = %d %d %d", entries[0].ChainSeq, entries[1].ChainSeq, entries[2].ChainSeq)
	}
	if entries[0].PrevHash != GenesisPrev || entries[1].PrevHash != entries[0].Hash {
		t.Fatal("links do not chain from genesis")
	}
}

func TestVerifyEmptyChain(t *testing.T) {
	if err := Verify(nil); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyDetectsPayloadTamper(t *testing.T) {
	entries, err := AppendChain("tenant-a", sampleInputs())
	if err != nil {
		t.Fatal(err)
	}
	entries[1].Payload = []byte(`{"version":2}`)
	err = Verify(entries)
	if !errors.Is(err, ErrTampered) {
		t.Fatalf("err = %v, want tamper", err)
	}
}

func TestVerifyDetectsRewrittenHashWhenNextLinkRemains(t *testing.T) {
	entries, err := AppendChain("tenant-a", sampleInputs())
	if err != nil {
		t.Fatal(err)
	}
	entries[0].Payload = []byte(`{"hostname":"evil"}`)
	entries[0].Hash = Hash(entries[0])
	err = Verify(entries)
	if !errors.Is(err, ErrTampered) {
		t.Fatalf("err = %v, want tamper", err)
	}
}

func TestVerifyDetectsPrevHashSwap(t *testing.T) {
	entries, err := AppendChain("tenant-a", sampleInputs())
	if err != nil {
		t.Fatal(err)
	}
	entries[2].PrevHash = entries[0].Hash
	err = Verify(entries)
	if !errors.Is(err, ErrTampered) {
		t.Fatalf("err = %v, want tamper", err)
	}
}

func TestVerifyDifferentTenantsDoNotShareAChain(t *testing.T) {
	a, err := AppendChain("tenant-a", sampleInputs()[:1])
	if err != nil {
		t.Fatal(err)
	}
	b, err := AppendChain("tenant-b", sampleInputs()[:1])
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a[0].Hash[:], b[0].Hash[:]) {
		t.Fatal("same payload hashed equal across tenants")
	}
	if err := Verify(a); err != nil {
		t.Fatal(err)
	}
	if err := Verify(b); err != nil {
		t.Fatal(err)
	}
}
