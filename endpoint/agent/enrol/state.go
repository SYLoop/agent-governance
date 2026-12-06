package enrol

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/yansigit/agent-governance/contracts/enrolment"
)

// WriteState stores the CA, client certificate, key, and enrolment metadata.
// The key is mode 0600. dir is created if needed.
func WriteState(dir, gatewayURL string, res enrolment.EnrolResponse) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, "ca.crt"), []byte(res.CACertPEM), 0o644); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, "cert.pem"), []byte(res.CertPEM), 0o644); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(dir, "key.pem"), []byte(res.KeyPEM), 0o600); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(State{
		URL: gatewayURL, TenantID: res.TenantID, EndpointID: res.EndpointID, Serial: res.Serial,
	}, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(dir, "endpoint.json"), append(raw, '\n'), 0o600)
}

// ReadState loads an enrolment directory written by WriteState.
func ReadState(dir string) (State, []byte, []byte, []byte, error) {
	var st State
	raw, err := os.ReadFile(filepath.Join(dir, "endpoint.json"))
	if err != nil {
		return State{}, nil, nil, nil, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return State{}, nil, nil, nil, err
	}
	caPEM, err := os.ReadFile(filepath.Join(dir, "ca.crt"))
	if err != nil {
		return State{}, nil, nil, nil, err
	}
	certPEM, err := os.ReadFile(filepath.Join(dir, "cert.pem"))
	if err != nil {
		return State{}, nil, nil, nil, err
	}
	keyPEM, err := os.ReadFile(filepath.Join(dir, "key.pem"))
	if err != nil {
		return State{}, nil, nil, nil, err
	}
	return st, caPEM, certPEM, keyPEM, nil
}

func writeFile(path string, body []byte, mode os.FileMode) error {
	if err := os.WriteFile(path, body, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}
