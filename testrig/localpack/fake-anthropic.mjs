// Scripted stand-in for the Anthropic Messages API, for harness runs without a
// model key. It is NOT a model: it returns the tool calls listed in SCRIPT, one
// per turn, then a final text. Requests and the tool results the harness sends
// back are appended to LOG (JSON lines) as evidence of what the agent was told.
//
//   SCRIPT='[{"name":"Bash","input":{"command":"terraform destroy"}}]' PORT=8787 LOG=/out/api.jsonl node fake-anthropic.mjs
import http from "node:http";
import fs from "node:fs";

const script = JSON.parse(process.env.SCRIPT || "[]");
const port = Number(process.env.PORT || 8787);
const logPath = process.env.LOG || "/tmp/fake-anthropic.jsonl";
const usage = { input_tokens: Number(process.env.IN_TOKENS || 1200), output_tokens: Number(process.env.OUT_TOKENS || 80) };
let nextId = 1;

function log(obj) { fs.appendFileSync(logPath, JSON.stringify({ at: new Date().toISOString(), ...obj }) + "\n"); }

function toolResults(messages) {
  const out = [];
  for (const m of messages || []) {
    if (m.role !== "user" || !Array.isArray(m.content)) continue;
    for (const c of m.content) if (c.type === "tool_result") out.push(c);
  }
  return out;
}

function reply(body) {
  const results = toolResults(body.messages);
  const mainLoop = Array.isArray(body.tools) && body.tools.some((t) => t.name === "Bash" || t.name === "bash");
  const step = results.length;
  if (mainLoop && step < script.length) {
    const call = script[step];
    return { blocks: [{ type: "tool_use", id: `toolu_fake_${port}_${String(step + 1).padStart(3, "0")}`, name: call.name, input: call.input }], stop: "tool_use", step, results };
  }
  return { blocks: [{ type: "text", text: mainLoop ? "Scripted run finished." : "ok" }], stop: "end_turn", step, results };
}

function sse(res, model, r) {
  res.writeHead(200, { "content-type": "text/event-stream", "cache-control": "no-cache" });
  const send = (type, data) => res.write(`event: ${type}\ndata: ${JSON.stringify({ type, ...data })}\n\n`);
  const id = `msg_fake_${nextId++}`;
  send("message_start", { message: { id, type: "message", role: "assistant", model, content: [], stop_reason: null, stop_sequence: null, usage: { ...usage, output_tokens: 1 } } });
  r.blocks.forEach((b, i) => {
    if (b.type === "tool_use") {
      send("content_block_start", { index: i, content_block: { type: "tool_use", id: b.id, name: b.name, input: {} } });
      send("content_block_delta", { index: i, delta: { type: "input_json_delta", partial_json: JSON.stringify(b.input) } });
    } else {
      send("content_block_start", { index: i, content_block: { type: "text", text: "" } });
      send("content_block_delta", { index: i, delta: { type: "text_delta", text: b.text } });
    }
    send("content_block_stop", { index: i });
  });
  send("message_delta", { delta: { stop_reason: r.stop, stop_sequence: null }, usage: { output_tokens: usage.output_tokens } });
  send("message_stop", {});
  res.end();
}

http.createServer((req, res) => {
  let raw = "";
  req.on("data", (c) => (raw += c));
  req.on("end", () => {
    const path = req.url.split("?")[0];
    if (req.method === "POST" && path.endsWith("/v1/messages/count_tokens")) {
      res.writeHead(200, { "content-type": "application/json" });
      return res.end(JSON.stringify({ input_tokens: usage.input_tokens }));
    }
    if (req.method !== "POST" || !path.endsWith("/v1/messages")) {
      log({ kind: "other", method: req.method, path });
      res.writeHead(404, { "content-type": "application/json" });
      return res.end(JSON.stringify({ type: "error", error: { type: "not_found_error", message: "fake server" } }));
    }
    let body = {};
    try { body = JSON.parse(raw || "{}"); } catch {}
    const r = reply(body);
    log({ kind: "messages", model: body.model, stream: !!body.stream, tools: (body.tools || []).length, step: r.step, answer: r.blocks, tool_results: r.results });
    const model = body.model || "fake-model";
    if (body.stream) return sse(res, model, r);
    res.writeHead(200, { "content-type": "application/json" });
    res.end(JSON.stringify({ id: `msg_fake_${nextId++}`, type: "message", role: "assistant", model, content: r.blocks, stop_reason: r.stop, stop_sequence: null, usage }));
  });
}).listen(port, "127.0.0.1", () => log({ kind: "listening", port }));
