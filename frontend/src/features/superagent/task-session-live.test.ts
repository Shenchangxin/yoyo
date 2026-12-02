import assert from "node:assert/strict";
import { describe, it } from "node:test";
import type { Ticket } from "./desk-model.ts";
import { taskSessionItems, type TaskLine } from "./task-session.ts";

function ticket(): Ticket {
  return {
    id: "tkt-live",
    stage: "working",
    action: "",
    person: false,
    origin: "",
    title: "写文档",
    inputs: [],
  };
}

describe("task session live line", () => {
  /** 模型还在写的那一行要当成流式条目：delta 为真并带 streaming 标记，转录才会画光标并跟随滚动。 */
  it("turns the live line into a streaming item", () => {
    const lines: TaskLine[] = [
      { id: "assistant-2", role: "assistant", text: "先看目录" },
      { id: "live-1-2", role: "assistant", text: "正在写第二段", live: true },
    ];
    const items = taskSessionItems(ticket(), lines);
    const live = items.find((item) => item.key === "live-1-2");
    assert.ok(live, "live item present");
    assert.equal(live.delta, true);
    assert.equal(live.payload?.streaming, true);
    assert.equal(live.text, "正在写第二段");
  });

  /** 已经落进日志的助手行不是流式的。 */
  it("keeps settled assistant lines static", () => {
    const items = taskSessionItems(ticket(), [{ id: "assistant-2", role: "assistant", text: "做完了" }]);
    const row = items.find((item) => item.key === "assistant-2");
    assert.ok(row, "settled item present");
    assert.equal(row.delta, false);
    assert.equal(row.payload?.streaming, undefined);
  });
});
