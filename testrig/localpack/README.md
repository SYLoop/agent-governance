# testrig/localpack: the local pack against real harness binaries

Runs `agov` with the real Claude Code and OpenCode binaries in a container, without a model key.

- `Dockerfile`: `node:22` + `@anthropic-ai/claude-code` and `opencode-ai` (pinned), user `dev`.
- `fake-anthropic.mjs`: a scripted stand-in for the Anthropic Messages API. It is **not a model**:
  it returns the tool calls listed in `SCRIPT`, one per turn, and logs the tool results the
  harness sends back (that is how the rig checks what the agent was told).
- `run-claude-code.sh`, `run-opencode.sh`: scenarios A to E (see TEST-REPORT.md). Evidence goes
  to `/out` (mounted from `out/<harness>`, gitignored).
- `build.sh`: builds the image and a static `agov` into `out/agov` (Go runs in a container).

```sh
bash testrig/localpack/build.sh
cd testrig/localpack && mkdir -p out/claude-code && chmod 777 out/claude-code
docker run --rm --network none -v $PWD:/rig:ro -v $PWD/out/agov:/opt/agov/agov:ro \
  -v $PWD/out/claude-code:/out agov-harness-rig:local bash /rig/run-claude-code.sh
cat out/claude-code/summary.tsv
```

What this rig proves and does not prove: the harness, its hook/plugin wiring, agov, the ledger
and the processes are real; the choice of tool calls is scripted. It does not show how a real
model reacts to a deny or a hold, and it uses no provider billing. Those need the live runs with
a model key that Phase 1 still requires.

`AGOV_CAPTURE_DIR` makes the hook save raw payloads; the fixtures in
`endpoint/agent/local/testdata/` came from these runs.
