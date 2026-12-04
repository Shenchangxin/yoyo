import assert from "node:assert/strict";
import { describe, it } from "node:test";
import type { Ticket } from "./desk-model.ts";
import { taskSessionItems, type TaskLine } from "./task-session.ts";

/** 输入已经被撤回或改写，工单上不再有和派工正文对得上的输入。 */
function ticket(): Ticket {
  return {
    id: "tkt-69",
    stage: "working",
    action: "",
    person: false,
    origin: "",
    title: "续接",
    inputs: [],
  };
}

describe("task session when a later assignment does not extend the earlier one", () => {
  /** 新派工和上一次对不上前缀时，已经出现过的行不能当成新消息再贴一遍。 */
  it("shows only the lines it has not shown before", () => {
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "做一个落地页\n要有价格表" },
      { id: "r1", role: "assistant", text: "写好了" },
      { id: "a2", role: "user", source: "assignment", text: "做一个落地页\n价格表改成三列\n加一个常见问题" },
      { id: "r2", role: "assistant", text: "改好了" },
    ];
    const texts = taskSessionItems(ticket(), lines).map((item) => item.text);
    assert.deepEqual(texts, ["做一个落地页\n要有价格表", "写好了", "价格表改成三列\n加一个常见问题", "改好了"]);
  });

  /** 对不上前缀、又没有新行时，不出现空气泡，也不重贴旧内容。 */
  it("adds no bubble when nothing in the rewritten body is new", () => {
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "做一个落地页\n要有价格表" },
      { id: "r1", role: "assistant", text: "写好了" },
      { id: "a2", role: "user", source: "assignment", text: "要有价格表\n做一个落地页" },
      { id: "r2", role: "assistant", text: "没变化" },
    ];
    const texts = taskSessionItems(ticket(), lines).map((item) => item.text);
    assert.deepEqual(texts, ["做一个落地页\n要有价格表", "写好了", "没变化"]);
  });
});
