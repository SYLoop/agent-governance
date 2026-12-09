// Command latency measures one federated query against the REST calls that
// answer the same question: list endpoints, each endpoint's harnesses, and
// the spend rollup. It prints JSON with p50/p95/mean per path.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"time"
)

const query = `{"query":"{ endpoints { id hostname version harnesses { family } spend(days: 30) { costUSD inputTokens } } }"}`

func main() {
	gql := flag.String("graphql", "", "edge URL")
	cp := flag.String("control-plane", "", "control-plane base URL")
	sp := flag.String("spend", "", "spend service base URL")
	tenant := flag.String("tenant", "", "tenant id")
	n := flag.Int("n", 200, "samples per path")
	flag.Parse()
	tok := os.Getenv("TOKEN")
	c := &http.Client{Timeout: 10 * time.Second}

	fed := measure(*n, func() error {
		req, _ := http.NewRequest(http.MethodPost, *gql, bytes.NewBufferString(query))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		var out struct {
			Errors []any `json:"errors"`
		}
		if err := do(c, req, &out); err != nil {
			return err
		}
		if len(out.Errors) > 0 {
			return fmt.Errorf("graphql errors: %v", out.Errors)
		}
		return nil
	})

	rest := measure(*n, func() error {
		hdr := func(req *http.Request) { req.Header.Set("X-Tenant-ID", *tenant) }
		base := *cp + "/v1/tenants/" + url.PathEscape(*tenant)
		req, _ := http.NewRequest(http.MethodGet, base+"/endpoints", nil)
		hdr(req)
		var eps []struct {
			ID string `json:"id"`
		}
		if err := do(c, req, &eps); err != nil {
			return err
		}
		for _, e := range eps {
			req, _ := http.NewRequest(http.MethodGet, base+"/endpoints/"+url.PathEscape(e.ID)+"/harnesses", nil)
			hdr(req)
			if err := do(c, req, &[]any{}); err != nil {
				return err
			}
		}
		to := time.Now().UTC()
		q := url.Values{"tenant_id": {*tenant}, "group": {"endpoint"},
			"from": {to.Add(-30 * 24 * time.Hour).Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}}
		req, _ = http.NewRequest(http.MethodGet, *sp+"/v1/rollups?"+q.Encode(), nil)
		return do(c, req, &[]any{})
	})

	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"samples": *n, "federated_ms": fed, "rest_sequential_ms": rest,
	})
}

func do(c *http.Client, req *http.Request, dst any) error {
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %s: %d %s", req.Method, req.URL.Path, resp.StatusCode, b)
	}
	return json.Unmarshal(b, dst)
}

// measure runs f n times after 10 warmups and returns p50, p95, and mean in ms.
func measure(n int, f func() error) map[string]float64 {
	for range 10 {
		if err := f(); err != nil {
			log.Fatal(err)
		}
	}
	d := make([]float64, 0, n)
	for range n {
		t := time.Now()
		if err := f(); err != nil {
			log.Fatal(err)
		}
		d = append(d, float64(time.Since(t).Microseconds())/1000)
	}
	slices.Sort(d)
	sum := 0.0
	for _, v := range d {
		sum += v
	}
	pct := func(p int) float64 { return d[(len(d)-1)*p/100] }
	return map[string]float64{"p50": pct(50), "p95": pct(95), "mean": sum / float64(len(d))}
}
