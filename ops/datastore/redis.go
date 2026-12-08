package datastore

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// EncodeRESP writes a Redis array of bulk strings.
func EncodeRESP(args []string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, arg := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(arg), arg)
	}
	return []byte(b.String())
}

// ReadRESP reads one simple string, error, integer, or bulk string.
func ReadRESP(r *bufio.Reader) (string, error) {
	prefix, err := r.ReadByte()
	if err != nil {
		return "", err
	}
	line, err := r.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimRight(line, "\r\n")
	switch prefix {
	case '+', ':':
		return line, nil
	case '-':
		return "", fmt.Errorf("redis: %s", line)
	case '$':
		n, err := strconv.Atoi(line)
		if err != nil {
			return "", err
		}
		if n < 0 {
			return "", nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", err
		}
		return string(buf[:n]), nil
	default:
		return "", fmt.Errorf("redis: unsupported prefix %q", prefix)
	}
}

// RedisLoad XADDs endpoint events until duration elapses.
func RedisLoad(ctx context.Context, addr string, concurrency int, duration time.Duration) (LoadResult, error) {
	if concurrency < 1 {
		return LoadResult{}, fmt.Errorf("concurrency must be >= 1")
	}
	runCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()
	var requests atomic.Int64
	var failures atomic.Int64
	var seq atomic.Int64
	latencies := make([][]float64, concurrency)
	var wg sync.WaitGroup
	start := time.Now()
	errCh := make(chan error, concurrency)
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			dialer := net.Dialer{}
			conn, err := dialer.DialContext(runCtx, "tcp", addr)
			if err != nil {
				if runCtx.Err() != nil {
					return
				}
				errCh <- err
				return
			}
			defer func() { _ = conn.Close() }()
			rw := bufio.NewReader(conn)
			for {
				if runCtx.Err() != nil {
					return
				}
				n := seq.Add(1)
				payload := fmt.Sprintf(`{"n":%d}`, n)
				cmd := EncodeRESP([]string{"XADD", "governance:endpoint-events", "*", "tenant", SeedTenants[0], "endpoint", labEndpoint, "kind", "heartbeat", "payload", payload})
				began := time.Now()
				_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
				if _, err := conn.Write(cmd); err != nil {
					if runCtx.Err() != nil {
						return
					}
					failures.Add(1)
					requests.Add(1)
					return
				}
				if _, err := ReadRESP(rw); err != nil {
					if runCtx.Err() != nil {
						return
					}
					failures.Add(1)
					requests.Add(1)
					return
				}
				latencies[id] = append(latencies[id], float64(time.Since(began).Microseconds())/1000)
				requests.Add(1)
			}
		}(w)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return LoadResult{}, err
		}
	}
	elapsed := time.Since(start).Seconds()
	var merged []float64
	for _, part := range latencies {
		merged = append(merged, part...)
	}
	reqs := requests.Load()
	errs := failures.Load()
	return LoadResult{
		Name:            "redis_endpoint_events",
		Concurrency:     concurrency,
		DurationSeconds: elapsed,
		Requests:        reqs,
		Errors:          errs,
		RPS:             ComputeRPS(reqs, errs, elapsed),
		P50Millis:       Percentile(merged, 0.50),
		P99Millis:       Percentile(merged, 0.99),
	}, nil
}
