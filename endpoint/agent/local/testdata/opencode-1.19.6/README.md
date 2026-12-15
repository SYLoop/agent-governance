Payloads the agov OpenCode plugin (written by `agov install`) built inside OpenCode 1.19.6
(npm opencode-ai) and sent to `agov hook`, recorded by `testrig/localpack/run-opencode.sh`
with `AGOV_CAPTURE_DIR` set. The plugin maps OpenCode's `tool.execute.before/after`
arguments into this shape, so these pin both OpenCode's hook arguments (tool, sessionID,
callID, args, output.metadata) and agov's plugin. Tool calls came from the scripted fake
API, not a model. No secrets.
