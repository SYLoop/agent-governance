Hook payloads recorded from Claude Code 2.1.347 (npm @anthropic-ai/claude-code) by
`testrig/localpack/run-claude-code.sh` with `AGOV_CAPTURE_DIR` set. The tool calls were
proposed by the scripted fake API (`testrig/localpack/fake-anthropic.mjs`), not a model;
the payloads themselves are what the real harness sent to the hook. No secrets: the
key was a placeholder and paths are inside the rig container.
