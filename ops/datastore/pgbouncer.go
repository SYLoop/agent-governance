package datastore

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Bouncer is a short-lived PgBouncer in transaction pooling mode.
// Its auth file is mode 0600 and is removed by Close. The password is not logged.
type Bouncer struct {
	cmd  *exec.Cmd
	dir  string
	port int
	dsn  string
	done chan struct{}
}

// StartBouncer launches pgbouncer in front of databaseDSN.
// The pgbouncer binary must already be on PATH.
func StartBouncer(ctx context.Context, databaseDSN string) (*Bouncer, error) {
	bin, err := exec.LookPath("pgbouncer")
	if err != nil {
		return nil, fmt.Errorf("pgbouncer is not on PATH")
	}
	u, err := url.Parse(databaseDSN)
	if err != nil {
		return nil, err
	}
	user := u.User.Username()
	password, _ := u.User.Password()
	if user == "" || password == "" {
		return nil, fmt.Errorf("database URL is missing a user or password")
	}
	db := strings.Trim(u.Path, "/")
	if !dbNameRe.MatchString(db) {
		return nil, fmt.Errorf("invalid database name")
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "5432"
	}

	dir, err := os.MkdirTemp("", "governance-pgbouncer-")
	if err != nil {
		return nil, err
	}
	authPath := filepath.Join(dir, "userlist.txt")
	auth := fmt.Sprintf("%q %q\n", user, password)
	if err := os.WriteFile(authPath, []byte(auth), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	listen, err := freePort()
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	iniPath := filepath.Join(dir, "pgbouncer.ini")
	ini := fmt.Sprintf(`
[databases]
%s = host=%s port=%s dbname=%s

[pgbouncer]
listen_addr = 127.0.0.1
listen_port = %d
unix_socket_dir = %s
auth_type = plain
auth_file = %s
pool_mode = transaction
max_client_conn = 200
default_pool_size = 8
min_pool_size = 1
ignore_startup_parameters = extra_float_digits,search_path
admin_users = %s
stats_users = %s
pidfile = %s
logfile = %s
`, db, host, port, db, listen, dir, authPath, user, user, filepath.Join(dir, "pgbouncer.pid"), filepath.Join(dir, "pgbouncer.log"))
	if err := os.WriteFile(iniPath, []byte(ini), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}

	cmd := exec.Command(bin, iniPath)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	client, err := withDatabase(databaseDSN, db)
	if err != nil {
		_ = cmd.Process.Kill()
		<-done
		_ = os.RemoveAll(dir)
		return nil, err
	}
	cu, err := url.Parse(client)
	if err != nil {
		_ = cmd.Process.Kill()
		<-done
		_ = os.RemoveAll(dir)
		return nil, err
	}
	cu.Host = fmt.Sprintf("127.0.0.1:%d", listen)
	b := &Bouncer{cmd: cmd, dir: dir, port: listen, dsn: cu.String(), done: done}
	if err := waitPort(ctx, listen); err != nil {
		logTail := redact(readLog(filepath.Join(dir, "pgbouncer.log")), password)
		b.Close()
		if logTail != "" {
			return nil, fmt.Errorf("pgbouncer did not listen: %s", logTail)
		}
		return nil, err
	}
	return b, nil
}

// DSN is the pooled connection string. Callers must not log it.
func (b *Bouncer) DSN() string { return b.dsn }

// Port is the local listen port.
func (b *Bouncer) Port() int { return b.port }

// Close stops the process and deletes the auth file.
func (b *Bouncer) Close() {
	if b == nil || b.cmd == nil || b.cmd.Process == nil {
		return
	}
	_ = b.cmd.Process.Kill()
	if b.done != nil {
		<-b.done
	}
	_ = os.RemoveAll(b.dir)
}

func freePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		return 0, err
	}
	return port, nil
}

func waitPort(ctx context.Context, port int) error {
	deadline := time.Now().Add(5 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		last = err
		time.Sleep(50 * time.Millisecond)
	}
	if last == nil {
		last = fmt.Errorf("timeout")
	}
	return last
}

func readLog(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	if len(b) > 500 {
		b = b[len(b)-500:]
	}
	return string(b)
}

func redact(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "[redacted]")
}
