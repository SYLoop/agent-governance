package datastore

import (
	"bufio"
	"bytes"
	"strings"
	"testing"
)

func TestEncodeAndReadRESP(t *testing.T) {
	raw := EncodeRESP([]string{"PING"})
	if string(raw) != "*1\r\n$4\r\nPING\r\n" {
		t.Fatalf("encode = %q", raw)
	}
	got, err := ReadRESP(bufio.NewReader(bytes.NewReader([]byte("+PONG\r\n"))))
	if err != nil || got != "PONG" {
		t.Fatalf("simple = %q %v", got, err)
	}
	got, err = ReadRESP(bufio.NewReader(bytes.NewReader([]byte("$3\r\nabc\r\n"))))
	if err != nil || got != "abc" {
		t.Fatalf("bulk = %q %v", got, err)
	}
	_, err = ReadRESP(bufio.NewReader(bytes.NewReader([]byte("-NOAUTH nope\r\n"))))
	if err == nil || !strings.Contains(err.Error(), "NOAUTH") {
		t.Fatalf("error = %v", err)
	}
}
