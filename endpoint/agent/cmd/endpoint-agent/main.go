package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"
	"time"

	"github.com/SYLoop/agent-governance/endpoint/agent"
	"github.com/SYLoop/agent-governance/endpoint/agent/enrol"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "enrol":
		err = runEnrol(os.Args[2:])
	case "heartbeat":
		err = runHeartbeat(os.Args[2:])
	case "rotate":
		err = runRotate(os.Args[2:])
	case "check":
		err = runCheck(os.Args[2:])
	case "run":
		err = runLoop(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, "usage: endpoint-agent enrol|heartbeat|rotate|check|run [flags]\n")
}

func runEnrol(args []string) error {
	fs := flag.NewFlagSet("enrol", flag.ExitOnError)
	url := fs.String("url", "", "gateway https url")
	token := fs.String("token", "", "one-time enrolment token")
	caFile := fs.String("ca-file", "", "control-plane CA certificate")
	dir := fs.String("state-dir", defaultStateDir(), "enrolment state directory")
	hostname := fs.String("hostname", "", "machine hostname (default: this host)")
	osName := fs.String("os", runtime.GOOS, "operating system")
	_ = fs.Parse(args)
	if *url == "" || *token == "" || *caFile == "" {
		return fmt.Errorf("enrol requires -url, -token, and -ca-file")
	}
	host := *hostname
	if host == "" {
		var err error
		host, err = os.Hostname()
		if err != nil {
			return err
		}
	}
	caPEM, err := os.ReadFile(*caFile)
	if err != nil {
		return err
	}
	client := enrol.Client{BaseURL: *url, CACertPEM: caPEM}
	res, err := client.Enrol(context.Background(), *token, host, *osName, agent.Version)
	if err != nil {
		return err
	}
	if err := enrol.WriteState(*dir, *url, res); err != nil {
		return err
	}
	client.CertPEM = []byte(res.CertPEM)
	client.KeyPEM = []byte(res.KeyPEM)
	if _, err := client.Heartbeat(context.Background()); err != nil {
		return fmt.Errorf("enrolled but heartbeat failed: %w", err)
	}
	fmt.Printf("enrolled endpoint %s tenant %s\n", res.EndpointID, res.TenantID)
	return nil
}

func runHeartbeat(args []string) error {
	client, _, err := load(args, "heartbeat")
	if err != nil {
		return err
	}
	beat, err := client.Heartbeat(context.Background())
	if err != nil {
		return err
	}
	fmt.Printf("heartbeat ok endpoint %s\n", beat.EndpointID)
	return nil
}

func runRotate(args []string) error {
	client, dir, err := load(args, "rotate")
	if err != nil {
		return err
	}
	res, err := client.Rotate(context.Background())
	if err != nil {
		return err
	}
	if err := enrol.WriteState(dir, client.BaseURL, res); err != nil {
		return err
	}
	fmt.Printf("rotated serial %s\n", res.Serial)
	return nil
}

func runLoop(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	dir := fs.String("state-dir", defaultStateDir(), "enrolment state directory")
	every := fs.Duration("interval", 30*time.Second, "heartbeat interval")
	_ = fs.Parse(args)
	client, err := clientFrom(*dir)
	if err != nil {
		return err
	}
	for {
		if _, err := client.Heartbeat(context.Background()); err != nil {
			log.Printf("heartbeat: %v", err)
		}
		time.Sleep(*every)
	}
}

func load(args []string, name string) (enrol.Client, string, error) {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	dir := fs.String("state-dir", defaultStateDir(), "enrolment state directory")
	_ = fs.Parse(args)
	client, err := clientFrom(*dir)
	return client, *dir, err
}

func clientFrom(dir string) (enrol.Client, error) {
	st, caPEM, certPEM, keyPEM, err := enrol.ReadState(dir)
	if err != nil {
		return enrol.Client{}, err
	}
	return enrol.Client{BaseURL: st.URL, CACertPEM: caPEM, CertPEM: certPEM, KeyPEM: keyPEM}, nil
}

func defaultStateDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".agent-governance"
	}
	return home + "/.agent-governance"
}
