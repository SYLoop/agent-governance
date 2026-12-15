// Command agov is the local-first Agent Governance pack.
//
//	agov install [--harness claude-code,opencode]   register hooks, write the default policy
//	agov uninstall [--harness ...]                  remove agov's hook entries only
//	agov status                                     installed hooks, gaps, holds, kill state
//	agov hook --harness H                           (run by the harness) decide one tool call
//	agov log | verify | export                      read the ledger
//	agov holds | approve ID | deny ID               named approvals
//	agov kill [--session ID | --all] | kill --clear local kill
//	agov inventory                                  harnesses and MCP servers on this machine
//	agov sessions                                   harness sessions the hook has seen
//	agov spend | budget --session-usd N --daily-usd N  harness-reported spend and caps
//
// State lives in AGOV_HOME (default ~/.agov). Nothing here talks to a server.
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/SYProds/agent-governance/endpoint/agent/local"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "hook" {
		os.Exit(runHook(os.Args[2:]))
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// runHook must never crash open: a panic exits 2, which Claude Code treats
// as a blocking error, and the OpenCode plugin treats as deny.
func runHook(args []string) (code int) {
	defer func() {
		if r := recover(); r != nil {
			pf(os.Stderr, "agov hook: internal error: %v\n", r)
			code = 2
		}
	}()
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	harness := fs.String("harness", "", "harness id")
	if err := fs.Parse(args); err != nil || *harness == "" {
		pl(os.Stderr, "agov hook: --harness is required")
		return 2
	}
	h, err := local.DefaultHome()
	if err != nil {
		pl(os.Stderr, "agov hook:", err)
		return 2
	}
	env, _ := local.EnvFromOS()
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4<<20))
	if err != nil {
		pl(os.Stderr, "agov hook: stdin:", err)
		return 2
	}
	if dir := os.Getenv("AGOV_CAPTURE_DIR"); dir != "" {
		// Test rigs only: keep the raw payload as a fixture. Raw payloads are
		// not redacted, so this is never set by agov install.
		capture(dir, *harness, raw)
	}
	k := &local.Hook{Home: h, Harness: *harness, Env: env}
	if d := os.Getenv("AGOV_HOLD_TIMEOUT"); d != "" {
		if v, err := time.ParseDuration(d); err == nil {
			k.Timeout = v
		}
	}
	out := k.Run(context.Background(), raw)
	_, _ = os.Stdout.Write(append(out, '\n'))
	return 0
}

func capture(dir, harness string, raw []byte) {
	var m struct {
		Event string `json:"hook_event_name"`
	}
	_ = json.Unmarshal(raw, &m)
	if m.Event == "" {
		m.Event = "unknown"
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	name := fmt.Sprintf("%s-%s-%d.json", harness, m.Event, time.Now().UnixNano())
	_ = os.WriteFile(filepath.Join(dir, name), raw, 0o600)
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		pl(stderr, "usage: agov install|uninstall|status|log|verify|export|holds|approve|deny|kill|inventory|sessions|spend|budget")
		return 2
	}
	h, err := local.DefaultHome()
	if err != nil {
		pl(stderr, "agov:", err)
		return 2
	}
	env, err := local.EnvFromOS()
	if err != nil {
		pl(stderr, "agov:", err)
		return 2
	}
	c := &cli{home: h, env: env, out: stdout, errw: stderr, now: time.Now}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "install":
		return c.install(rest)
	case "uninstall":
		return c.uninstall(rest)
	case "status":
		return c.status(rest)
	case "log":
		return c.log(rest)
	case "verify":
		return c.verify(rest)
	case "export":
		return c.export(rest)
	case "holds":
		return c.holds(rest)
	case "approve", "deny":
		return c.decide(cmd, rest)
	case "kill":
		return c.kill(rest)
	case "inventory":
		return c.inventory(rest)
	case "sessions":
		return c.sessions(rest)
	case "spend":
		return c.spend(rest)
	case "budget":
		return c.budget(rest)
	}
	pf(stderr, "agov: unknown command %q\n", cmd)
	return 2
}

type cli struct {
	home local.Home
	env  local.Env
	out  io.Writer
	errw io.Writer
	now  func() time.Time
}

func (c *cli) fail(err error) int {
	pl(c.errw, "agov:", err)
	return 1
}

func harnessList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (c *cli) install(args []string) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	fs.SetOutput(c.errw)
	hs := fs.String("harness", "", "comma-separated harness ids; default: the ones detected on this machine")
	bin := fs.String("bin", "", "absolute path of the agov binary the hooks run (default: this binary)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	path := *bin
	if path == "" {
		exe, err := os.Executable()
		if err != nil {
			return c.fail(err)
		}
		if exe, err = filepath.EvalSymlinks(exe); err != nil {
			return c.fail(err)
		}
		path = exe
	}
	list := harnessList(*hs)
	if len(list) == 0 {
		detected, err := local.Detect(c.env)
		if err != nil {
			return c.fail(err)
		}
		list = detected
	}
	if len(list) == 0 {
		pl(c.errw, "agov: no supported harness detected; pass --harness claude-code,opencode")
		return 1
	}
	changes, err := local.Install(c.home, c.env, path, list, c.now())
	if err != nil {
		return c.fail(err)
	}
	for _, ch := range changes {
		pf(c.out, "%-12s %-9s %s\n", ch.Harness, ch.Action, ch.ConfigPath)
	}
	if err := c.appendLedger("install", "install", map[string]any{"changes": changes, "binary": path}); err != nil {
		return c.fail(err)
	}
	pf(c.out, "policy       %s\nledger       %s\n", c.home.Policy(), c.home.Ledger())
	return 0
}

func (c *cli) uninstall(args []string) int {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(c.errw)
	hs := fs.String("harness", "", "comma-separated harness ids; default: every installed one")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	changes, err := local.Uninstall(c.home, c.env, harnessList(*hs))
	if err != nil {
		return c.fail(err)
	}
	for _, ch := range changes {
		pf(c.out, "%-12s %-9s %s\n", ch.Harness, ch.Action, ch.ConfigPath)
	}
	if _, err := os.Stat(c.home.Ledger()); err == nil {
		_ = c.appendLedger("uninstall", "uninstall", map[string]any{"changes": changes})
	}
	pf(c.out, "kept         %s (policy, ledger)\n", c.home.Root)
	return 0
}

func (c *cli) appendLedger(action, target string, body any) error {
	if err := c.home.Ensure(); err != nil {
		return err
	}
	l, err := local.OpenLedger(c.home.Ledger())
	if err != nil {
		return err
	}
	defer func() { _ = l.Close() }()
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return l.Append(context.Background(), local.TenantID, actor(), "agov."+action, target, raw, c.now())
}

// actor is the OS account running the command: the named identity agov can
// vouch for locally. It is not an authenticated team identity.
func actor() string {
	u, err := user.Current()
	if err != nil {
		return "uid:" + strconv.Itoa(os.Getuid())
	}
	return "user:" + u.Username + " uid:" + u.Uid
}

func (c *cli) status(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(c.errw)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rep, err := local.Status(c.home, c.env, c.now())
	if err != nil {
		return c.fail(err)
	}
	if *asJSON {
		return c.printJSON(rep)
	}
	tw := tabwriter.NewWriter(c.out, 0, 2, 2, ' ', 0)
	pl(tw, "HARNESS\tHOOK\tCONFIG")
	for _, hk := range rep.Hooks {
		pf(tw, "%s\t%s\t%s\n", hk.Harness, hk.State, hk.ConfigPath)
	}
	_ = tw.Flush()
	pf(c.out, "ledger: %d entries, verify %s\n", rep.Ledger.Entries, okWord(rep.Ledger.OK))
	if rep.Ledger.Problem != "" {
		pf(c.out, "  problem: %s\n", rep.Ledger.Problem)
	}
	pf(c.out, "kill: %s\n", rep.Kill)
	pf(c.out, "pending holds: %d\n", rep.PendingHolds)
	for _, g := range rep.Gaps {
		pf(c.out, "gap: %s\n", g)
	}
	return 0
}

func okWord(ok bool) string {
	if ok {
		return "ok"
	}
	return "FAILED"
}

func (c *cli) printJSON(v any) int {
	enc := json.NewEncoder(c.out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return c.fail(err)
	}
	return 0
}

func (c *cli) openLedger() (*local.Ledger, error) {
	if _, err := os.Stat(c.home.Ledger()); err != nil {
		return nil, fmt.Errorf("no ledger at %s (run agov install)", c.home.Ledger())
	}
	return local.OpenLedger(c.home.Ledger())
}

func (c *cli) log(args []string) int {
	fs := flag.NewFlagSet("log", flag.ContinueOnError)
	fs.SetOutput(c.errw)
	n := fs.Int("n", 30, "last N records (0 = all)")
	target := fs.String("target", "", "only records for this target (session, tool use, or hold id)")
	action := fs.String("action", "", "only actions with this prefix")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	l, err := c.openLedger()
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = l.Close() }()
	recs, err := l.Records(context.Background(), *target, *action)
	if err != nil {
		return c.fail(err)
	}
	if *n > 0 && len(recs) > *n {
		recs = recs[len(recs)-*n:]
	}
	tw := tabwriter.NewWriter(c.out, 0, 2, 2, ' ', 0)
	pl(tw, "SEQ\tTIME\tACTOR\tACTION\tTARGET\tSUMMARY")
	for _, r := range recs {
		pf(tw, "%d\t%s\t%s\t%s\t%s\t%s\n", r.Seq, r.At.Local().Format("01-02 15:04:05"), r.Actor, r.Action, short(r.Target), summary(r.Payload))
	}
	_ = tw.Flush()
	return 0
}

func short(s string) string {
	if len(s) > 14 {
		return s[:14] + "…"
	}
	return s
}

func summary(payload string) string {
	var m map[string]any
	if json.Unmarshal([]byte(payload), &m) != nil {
		return ""
	}
	var parts []string
	if d, ok := m["decision"].(string); ok {
		parts = append(parts, d)
	}
	if p, ok := m["proposal"].(map[string]any); ok {
		if t, _ := p["tool"].(string); t != "" {
			parts = append(parts, t)
		}
		if cl, _ := p["command_class"].(string); cl != "" {
			parts = append(parts, "["+cl+"]")
		}
		if cmd, _ := p["command_redacted"].(string); cmd != "" {
			if len(cmd) > 50 {
				cmd = cmd[:50] + "…"
			}
			parts = append(parts, strconv.Quote(cmd))
		}
	}
	if a, ok := m["approver"].(string); ok {
		parts = append(parts, "by "+a)
	}
	if r, ok := m["reason"].(string); ok && r != "" {
		parts = append(parts, "— "+r)
	}
	if o, ok := m["outcome"].(map[string]any); ok {
		b, _ := json.Marshal(o)
		parts = append(parts, string(b))
	}
	return strings.Join(parts, " ")
}

func (c *cli) verify([]string) int {
	l, err := c.openLedger()
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = l.Close() }()
	res, err := l.Verify(context.Background())
	if err != nil {
		return c.fail(err)
	}
	c.printJSON(res)
	if !res.OK {
		return 1
	}
	return 0
}

func (c *cli) export(args []string) int {
	fs := flag.NewFlagSet("export", flag.ContinueOnError)
	fs.SetOutput(c.errw)
	format := fs.String("format", "jsonl", "jsonl or csv")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	l, err := c.openLedger()
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = l.Close() }()
	recs, err := l.Records(context.Background(), "", "")
	if err != nil {
		return c.fail(err)
	}
	switch *format {
	case "jsonl":
		enc := json.NewEncoder(c.out)
		for _, r := range recs {
			if err := enc.Encode(r); err != nil {
				return c.fail(err)
			}
		}
	case "csv":
		w := csv.NewWriter(c.out)
		_ = w.Write([]string{"seq", "id", "at", "actor", "action", "target", "payload", "prev_hash", "hash"})
		for _, r := range recs {
			_ = w.Write([]string{strconv.FormatInt(r.Seq, 10), r.ID, r.At.Format(time.RFC3339Nano), r.Actor, r.Action, r.Target, r.Payload, r.PrevHash, r.Hash})
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return c.fail(err)
		}
	default:
		pl(c.errw, "agov export: --format is jsonl or csv")
		return 2
	}
	return 0
}

func (c *cli) holds([]string) int {
	pending, err := local.PendingHolds(c.home)
	if err != nil {
		return c.fail(err)
	}
	if len(pending) == 0 {
		pl(c.out, "no pending holds")
		return 0
	}
	tw := tabwriter.NewWriter(c.out, 0, 2, 2, ' ', 0)
	pl(tw, "ID\tAGE\tHARNESS\tTOOL\tCLASS\tCOMMAND\tREASON")
	for _, hd := range pending {
		pf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", hd.ID, c.now().Sub(hd.Requested).Round(time.Second), hd.Harness, hd.Tool, hd.Class, strconv.Quote(hd.Command), hd.Reason)
	}
	_ = tw.Flush()
	return 0
}

func (c *cli) decide(verb string, args []string) int {
	fs := flag.NewFlagSet(verb, flag.ContinueOnError)
	fs.SetOutput(c.errw)
	note := fs.String("note", "", "optional note recorded with the decision")
	if err := fs.Parse(reorder(args)); err != nil || fs.NArg() != 1 {
		pf(c.errw, "usage: agov %s HOLD_ID [--note TEXT]\n", verb)
		return 2
	}
	decision := "approve"
	if verb == "deny" {
		decision = "deny"
	}
	if err := local.Decide(c.home, fs.Arg(0), decision, actor(), *note, c.now()); err != nil {
		return c.fail(err)
	}
	pf(c.out, "%s %s as %s\n", verb, fs.Arg(0), actor())
	return 0
}

// reorder lets flags follow the positional argument (agov approve ID --note x).
func reorder(args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			flags = append(flags, args[i])
			if !strings.Contains(args[i], "=") && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		pos = append(pos, args[i])
	}
	return append(flags, pos...)
}

func (c *cli) kill(args []string) int {
	fs := flag.NewFlagSet("kill", flag.ContinueOnError)
	fs.SetOutput(c.errw)
	session := fs.String("session", "", "kill one session")
	all := fs.Bool("all", false, "kill every known session and block all tool calls")
	clear := fs.Bool("clear", false, "clear the kill and allow tool calls again")
	grace := fs.Duration("grace", 3*time.Second, "time between SIGTERM and SIGKILL")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var (
		res local.KillResult
		err error
	)
	switch {
	case *clear:
		res, err = local.ClearKill(c.home, actor(), c.now())
	case *all:
		res, err = local.Kill(c.home, "", actor(), *grace, c.now())
	case *session != "":
		res, err = local.Kill(c.home, *session, actor(), *grace, c.now())
	default:
		pl(c.errw, "usage: agov kill --session ID | --all | --clear")
		return 2
	}
	if err != nil {
		return c.fail(err)
	}
	return c.printJSON(res)
}

func (c *cli) sessions([]string) int {
	list, err := local.SessionStore{Dir: c.home.Sessions()}.List()
	if err != nil {
		return c.fail(err)
	}
	tw := tabwriter.NewWriter(c.out, 0, 2, 2, ' ', 0)
	pl(tw, "SESSION\tHARNESS\tPID\tMODEL\tTOOL CALLS\tLAST SEEN")
	for _, s := range list {
		pf(tw, "%s\t%s\t%d\t%s\t%d\t%s\n", s.ID, s.Harness, s.PID, s.Model, s.ToolCalls, s.LastSeen.Local().Format("01-02 15:04:05"))
	}
	_ = tw.Flush()
	return 0
}

func (c *cli) spend([]string) int {
	if _, err := os.Stat(c.home.Ledger()); err != nil {
		return c.fail(fmt.Errorf("no ledger at %s (run agov install)", c.home.Ledger()))
	}
	sp, err := local.OpenSpend(c.home.Ledger())
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = sp.Close() }()
	list, err := sp.Sessions(context.Background())
	if err != nil {
		return c.fail(err)
	}
	b, err := local.LoadBudget(c.home)
	if err != nil {
		return c.fail(err)
	}
	tw := tabwriter.NewWriter(c.out, 0, 2, 2, ' ', 0)
	pl(tw, "SESSION\tHARNESS\tMODEL\tIN TOKENS\tOUT TOKENS\tCOST USD (EST)\tSOURCE")
	total := 0.0
	for _, t := range list {
		total += t.CostUSD
		pf(tw, "%s\t%s\t%s\t%d\t%d\t%.4f\t%s\n", t.SessionID, t.Harness, t.Model, t.InputTokens, t.OutputTokens, t.CostUSD, t.Source)
	}
	_ = tw.Flush()
	pf(c.out, "total %.4f USD across %d sessions\n", total, len(list))
	pf(c.out, "budget: session %s / %s, daily %s / %s (warn at 80%%, hold at 100%%)\n", capText(b.SessionUSD), tokText(b.SessionTokens), capText(b.DailyUSD), tokText(b.DailyTokens))
	pl(c.out, "costs are the harnesses' own estimates from their price tables, not an invoice; subscription plans are not billed per token")
	return 0
}

func capText(v float64) string {
	if v <= 0 {
		return "none"
	}
	return fmt.Sprintf("$%.2f", v)
}

func tokText(v int64) string {
	if v <= 0 {
		return "no token cap"
	}
	return fmt.Sprintf("%d tokens", v)
}

func (c *cli) budget(args []string) int {
	fs := flag.NewFlagSet("budget", flag.ContinueOnError)
	fs.SetOutput(c.errw)
	sess := fs.Float64("session-usd", -1, "per-session cap in USD (0 removes it)")
	day := fs.Float64("daily-usd", -1, "per-day cap in USD (0 removes it)")
	sessTok := fs.Int64("session-tokens", -1, "per-session cap in tokens (0 removes it)")
	dayTok := fs.Int64("daily-tokens", -1, "per-day cap in tokens (0 removes it)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	b, err := local.LoadBudget(c.home)
	if err != nil {
		return c.fail(err)
	}
	if *sess >= 0 {
		b.SessionUSD = *sess
	}
	if *day >= 0 {
		b.DailyUSD = *day
	}
	if *sessTok >= 0 {
		b.SessionTokens = *sessTok
	}
	if *dayTok >= 0 {
		b.DailyTokens = *dayTok
	}
	if err := local.SaveBudget(c.home, b); err != nil {
		return c.fail(err)
	}
	if err := c.appendLedger("budget", "budget", b); err != nil {
		return c.fail(err)
	}
	return c.printJSON(b)
}

func (c *cli) inventory(args []string) int {
	fs := flag.NewFlagSet("inventory", flag.ContinueOnError)
	fs.SetOutput(c.errw)
	project := fs.String("project", "", "also scan this project directory (default: current directory)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir := *project
	if dir == "" {
		dir, _ = os.Getwd()
	}
	rep, err := local.Inventory(c.home, c.env, []string{dir}, c.now())
	if err != nil {
		return c.fail(err)
	}
	return c.printJSON(rep)
}

// pf and pl write to a terminal stream; a failed write there has no better
// place to be reported.
func pf(w io.Writer, format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }

func pl(w io.Writer, a ...any) { _, _ = fmt.Fprintln(w, a...) }
