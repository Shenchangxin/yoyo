import assert from "node:assert/strict";
import test from "node:test";
import { assistantMarker, captureOutcome, replyAfter, speakable, splitTtsChunks } from "./talk-text.ts";

test("long Chinese is split into chunks the sidecar can speak", () => {
  assert.deepEqual(splitTtsChunks("你好"), ["你好"]);
  const parts = splitTtsChunks("你".repeat(100));
  assert.ok(parts.length >= 2);
  assert.equal(parts.join(""), "你".repeat(100));
});

test("speakable drops code and links and keeps the sentence", () => {
  const line = speakable("看这里 [文档](https://example.com)\n```ts\nconst a = 1\n```\n下一句");
  assert.equal(line.includes("const"), false);
  assert.equal(line.includes("https"), false);
  assert.match(line, /看这里/);
  assert.match(line, /文档/);
  assert.match(line, /下一句/);
});

test("a second click keeps the recording, and abort throws it away", () => {
  assert.equal(captureOutcome("finish", false, 2000), "blob");
  assert.equal(captureOutcome("run", true, 2000), "blob");
  assert.equal(captureOutcome("run", false, 2000), "quiet");
  assert.equal(captureOutcome("finish", true, 100), "quiet");
  assert.equal(captureOutcome("abort", true, 2000), "cancelled");
});

test("replyAfter reads the assistant text after the latest user line", () => {
  const items = [
    { key: "a0", type: "assistant", text: "旧的" },
    { key: "u1", type: "user", text: "你好" },
    { key: "a1", type: "assistant", text: "在。" },
    { key: "t1", type: "tool_result", text: "忽略" },
  ];
  assert.equal(assistantMarker(items), "a1");
  assert.equal(replyAfter([...items, { key: "u2", type: "user", text: "再说" }, { key: "a2", type: "assistant", text: "好。" }], "a1"), "好。");
  assert.equal(replyAfter(items, "a1"), "");
});
