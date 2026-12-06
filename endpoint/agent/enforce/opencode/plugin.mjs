// OpenCode pre-execution plugin.
//
// OpenCode does not load a Claude-style settings command hook. v1 plugins
// return a "tool.execute.before" function and throw to stop the tool.
// v2 plugins register ctx.tool.hook("execute.before") and throw the same
// way. Both paths call decide(), which runs the governance-hook binary
// and does not run the tool command.
//
// Set GOVERNANCE_HOOK_BIN to the hook binary. The binary's other
// GOVERNANCE_* variables select the policy, the audit chain, and the
// hold directory. GOVERNANCE_HARNESS is forced to opencode for the child.

import { spawnSync } from "node:child_process";

export function decide({ bin, tool, args, sessionID, cwd, env } = {}) {
  const hook = bin || process.env.GOVERNANCE_HOOK_BIN;
  if (!hook) {
    return { deny: true, reason: "governance hook binary is not configured" };
  }
  const payload = JSON.stringify({
    hook_event_name: "tool.execute.before",
    tool_name: tool || "",
    tool_input: args || {},
    session_id: sessionID || "",
    cwd: cwd || "",
  });
  const childEnv = { ...(env || process.env), GOVERNANCE_HARNESS: "opencode" };
  const res = spawnSync(hook, [], { input: payload, encoding: "utf8", env: childEnv });
  if (res.error || res.status !== 0) {
    const reason = (res.stderr || (res.error && res.error.message) || "hook failed").trim();
    return { deny: true, reason: reason || "hook failed closed" };
  }
  let parsed;
  try {
    parsed = JSON.parse(res.stdout || "");
  } catch {
    return { deny: true, reason: "hook returned malformed output" };
  }
  const specific = parsed.hookSpecificOutput || {};
  const decision = specific.permissionDecision || parsed.permissionDecision || parsed.decision || "";
  const reason = specific.permissionDecisionReason || parsed.permissionDecisionReason || parsed.reason || "blocked by policy";
  if (decision === "deny" || decision === "block") {
    return { deny: true, reason };
  }
  if (decision === "allow") {
    return { deny: false, reason: "" };
  }
  return { deny: true, reason: "hook returned no allow or deny" };
}

async function block(input, args) {
  const result = decide({
    tool: input && input.tool,
    args: args,
    sessionID: input && (input.sessionID || input.sessionId),
    cwd: input && input.cwd,
  });
  if (result.deny) {
    throw new Error(result.reason);
  }
}

// v2: a host that calls setup(ctx) registers the same gate.
export async function setup(ctx) {
  if (!ctx || !ctx.tool || typeof ctx.tool.hook !== "function") {
    return;
  }
  await ctx.tool.hook("execute.before", (event) => block(event, event && event.input));
}

// v1: the default export returns tool.execute.before.
export default async function plugin() {
  return {
    "tool.execute.before": async (input, output) => {
      const args = output && output.args;
      await block(input, args);
    },
  };
}
