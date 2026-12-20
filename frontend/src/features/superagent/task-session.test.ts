import assert from "node:assert/strict";
import { describe, it } from "node:test";
import type { Ticket } from "./desk-model.ts";
import { taskFiles, taskSessionItems, type TaskLine } from "./task-session.ts";

describe("task files", () => {
  /** 验收时列出的文件只来自写成功的工具回报，最近改的在前；命令行输出、失败和没改动的都不算。 */
  it("lists what the worker actually changed, newest first", () => {
    const lines: TaskLine[] = [
      { id: "1", role: "tool_result", name: "write_file", text: "wrote report.md" },
      { id: "2", role: "tool_result", name: "str_replace", text: "replaced 2 occurrence(s) in src/app.ts" },
      { id: "3", role: "tool_result", name: "shell", text: "wrote fake.txt" },
      { id: "4", role: "tool_result", name: "write_file", text: "wrote broken.md", error: true },
      { id: "5", role: "tool_result", name: "write_file", text: "unchanged same.md" },
      { id: "6", role: "tool_result", name: "write_file", text: "wrote D:\\proj\\out.html\nThis overwrote an existing page." },
      { id: "7", role: "tool_result", name: "apply_patch", text: "updated report.md" },
      { id: "8", role: "tool_call", name: "write_file", text: "{\"path\":\"draft.md\"}" },
      { id: "9", role: "tool_result", name: "write_file", text: "Created file successfully: 待填占位清单.md" },
    ];
    assert.deepEqual(taskFiles(lines), ["待填占位清单.md", "report.md", "D:\\proj\\out.html", "src/app.ts"]);
  });
});

function ticket(inputs: { id: string; text: string }[]): Ticket {
  return {
    id: "tkt-4",
    stage: "working",
    action: "",
    person: false,
    origin: "",
    title: "先定方向",
    inputs: inputs.map((row) => ({ ...row, human: true, delivered: true })),
  };
}

describe("task session order", () => {
  /** 短句不能借旧句子里的同样几个字，插到更早的回复前面。 */
  it("keeps a shorter later instruction after the turn that came before it", () => {
    const rows = ticket([
      { id: "in-7", text: "先定方向" },
      { id: "in-12", text: "找不到的话就新建吧" },
      { id: "in-18", text: "新建吧" },
      { id: "in-19", text: "咕咕便利店改编：新建 gugu-mart 并写初始文档" },
    ]);
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "先定方向" },
      { id: "r1", role: "assistant", text: "目录是空的" },
      { id: "a2", role: "user", source: "assignment", text: "先定方向\n找不到的话就新建吧" },
      { id: "r2", role: "assistant", text: "先核对现状" },
      { id: "c2", role: "tool_call", name: "shell", text: "{}" },
      { id: "a3", role: "user", source: "assignment", text: "先定方向\n找不到的话就新建吧\n新建吧\n咕咕便利店改编：新建 gugu-mart 并写初始文档" },
      { id: "r3", role: "assistant", text: "按你的指示新建" },
    ];
    assert.deepEqual(taskSessionItems(rows, lines).map((item) => item.text), [
      "先定方向",
      "目录是空的",
      "找不到的话就新建吧",
      "先核对现状",
      "{}",
      "新建吧",
      "咕咕便利店改编：新建 gugu-mart 并写初始文档",
      "按你的指示新建",
    ]);
  });

  /** 还没写进日志的新指令留在末尾，不插进已经发生的回复中间。 */
  it("appends an instruction the worker has not read yet", () => {
    const rows = ticket([
      { id: "in-7", text: "先定方向" },
      { id: "in-20", text: "再补一张图" },
    ]);
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "先定方向" },
      { id: "r1", role: "assistant", text: "看过了" },
    ];
    assert.deepEqual(taskSessionItems(rows, lines).map((item) => item.text), [
      "先定方向",
      "看过了",
      "再补一张图",
    ]);
  });

  /** 工人已经说过话时，完成报告仍留在会话末尾。 */
  it("appends the closing report after the worker has spoken", () => {
    const rows = ticket([{ id: "in-7", text: "先定方向" }]);
    rows.assignments = [{ id: "asg-1", state: "ended", lines: [{ state: "ready", summary: "可以试玩了" }] }];
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "先定方向" },
      { id: "r1", role: "assistant", text: "先写页面" },
    ];
    assert.deepEqual(taskSessionItems(rows, lines).map((item) => item.text), [
      "先定方向",
      "先写页面",
      "可以试玩了",
    ]);
  });

  /** 派工正文和输入只差换行时，说明留在工人开口之前，不补到记录末尾。 */
  it("keeps a brief in front of the work when only whitespace differs", () => {
    const rows = ticket([{ id: "in-1", text: "背景\n\n目标产物：一份清单" }]);
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "背景\n目标产物：一份清单" },
      { id: "r1", role: "assistant", text: "开始查" },
      { id: "c1", role: "tool_call", name: "web_search", text: "{}" },
    ];
    assert.deepEqual(taskSessionItems(rows, lines).map((item) => item.text), [
      "背景\n\n目标产物：一份清单",
      "开始查",
      "{}",
    ]);
  });

  /** 对不上的新说明出现在它发生的位置，后面的回复不再跑到它前面。 */
  it("shows an unmatched assignment before the reply that followed it", () => {
    const rows = ticket([{ id: "in-1", text: "另一件还没送进日志的事" }]);
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "先去看公开的招聘页" },
      { id: "r1", role: "assistant", text: "正在打开" },
    ];
    assert.deepEqual(taskSessionItems(rows, lines).map((item) => item.text), [
      "先去看公开的招聘页",
      "正在打开",
      "另一件还没送进日志的事",
    ]);
  });

  /** 后来的派工快照又带上已经说过的那句时，不再插进后面的回复中间。 */
  it("does not repeat a line the worker was already told", () => {
    const rows = ticket([
      { id: "in-7", text: "先定方向" },
      { id: "in-23", text: "直接向下进行" },
    ]);
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "先定方向" },
      { id: "h1", role: "user", source: "human", text: "直接向下进行" },
      { id: "r1", role: "assistant", text: "继续做" },
      { id: "a2", role: "user", source: "assignment", text: "先定方向\n直接向下进行" },
      { id: "r2", role: "assistant", text: "核对现状" },
    ];
    assert.deepEqual(taskSessionItems(rows, lines).map((item) => item.text), [
      "先定方向",
      "直接向下进行",
      "继续做",
      "核对现状",
    ]);
  });

  /** 夹在两次真实说明中间、工人日志里没有的系统备注，不补到最新一句后面。 */
  it("leaves an unmatched note where it was skipped instead of after the latest line", () => {
    const rows = ticket([
      { id: "in-7", text: "先定方向" },
      { id: "in-36", text: "policy off -> observe" },
      { id: "in-42", text: "把天数延长" },
    ]);
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "先定方向" },
      { id: "r1", role: "assistant", text: "看过了" },
      { id: "h1", role: "user", source: "human", text: "把天数延长" },
    ];
    assert.deepEqual(taskSessionItems(rows, lines).map((item) => item.text), [
      "先定方向",
      "看过了",
      "把天数延长",
    ]);
  });

  /** 更早的完成报告留在它发生的位置，不再整段贴到最新一句后面。最近一次收束还在，并且日志里没有这句话时，仍留在末尾。 */
  it("keeps only the latest closing report after the log", () => {
    const rows = ticket([{ id: "in-7", text: "先定方向" }]);
    rows.assignments = [
      { id: "asg-1", state: "ended", lines: [{ state: "blocked", summary: "先确认方向" }] },
      { id: "asg-2", state: "ended", lines: [{ state: "ready", summary: "可以试玩了" }] },
      { id: "asg-3", state: "running", lines: [{ state: "failed", summary: "连接中断" }] },
    ];
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "先定方向" },
      { id: "r1", role: "assistant", text: "先写页面" },
    ];
    assert.deepEqual(taskSessionItems(rows, lines).map((item) => item.text), [
      "先定方向",
      "先写页面",
      "连接中断",
    ]);
  });

  /** 重启说明夹在两次说明中间时，后面的新句子仍然对在它发生的位置。 */
  it("peels the next instruction across a host restart note", () => {
    const rows = ticket([
      { id: "in-7", text: "先定方向" },
      { id: "in-15", text: "宿主重启了。先看工作目录、git 和 GitHub，不要重复已经做过的外部动作。" },
      { id: "in-18", text: "新建吧" },
    ]);
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "先定方向" },
      { id: "r1", role: "assistant", text: "看过了" },
      { id: "a2", role: "user", source: "assignment", text: "先定方向\n新建吧" },
      { id: "r2", role: "assistant", text: "按你的指示新建" },
    ];
    assert.deepEqual(taskSessionItems(rows, lines).map((item) => item.text), [
      "先定方向",
      "看过了",
      "新建吧",
      "按你的指示新建",
    ]);
  });

  /** 续接后新一轮还没收束时，上一轮的完成报告不再贴到新轮次的消息下面。 */
  it("does not resurface the previous round's closing report while the new round is still running", () => {
    const rows = ticket([{ id: "in-7", text: "先定方向" }, { id: "in-9", text: "接着改配色" }]);
    rows.assignments = [
      { id: "asg-1", state: "ended", lines: [{ state: "ready", summary: "可以试玩了" }] },
      { id: "asg-2", state: "running", lines: [] },
    ];
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "先定方向" },
      { id: "r1", role: "assistant", text: "先写页面" },
      { id: "a2", role: "user", source: "assignment", text: "先定方向\n接着改配色" },
      { id: "r2", role: "assistant", text: "正在调色" },
    ];
    assert.deepEqual(taskSessionItems(rows, lines).map((item) => item.text), [
      "先定方向",
      "先写页面",
      "接着改配色",
      "正在调色",
    ]);
  });

  /** 重启说明不再出现在任务会话里。 */
  it("drops the host restart note", () => {
    const rows = ticket([
      { id: "in-7", text: "先定方向" },
      { id: "in-8", text: "宿主重启了。先看工作目录、git 和 GitHub，不要重复已经做过的外部动作。" },
    ]);
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "先定方向" },
      { id: "n1", role: "user", text: "宿主重启了。先看工作目录、git 和 GitHub，不要重复已经做过的外部动作。" },
    ];
    assert.deepEqual(taskSessionItems(rows, lines).map((item) => item.text), ["先定方向"]);
  });
});

describe("task handover", () => {
  /** 改派的那一行画成分隔线，不当成人说的话，也不吃掉后面的输入；接手的 agent 按这一行记下的派工找。 */
  it("turns the handover marker into a divider for the new agent", () => {
    const rows: Ticket = {
      ...ticket([{ id: "in-1", text: "修登录页" }, { id: "in-2", text: "顺便补个测试" }]),
      agent: "claude",
      assignments: [{ id: "asg-1", state: "done", agent: "codex" }, { id: "asg-2", state: "running", agent: "claude" }],
    };
    const lines: TaskLine[] = [
      { id: "a1", role: "user", source: "assignment", text: "修登录页" },
      { id: "x1", role: "assistant", text: "在看。" },
      { id: "h1", role: "user", source: "handover", name: "asg-2", text: "改由 Claude Code 接手" },
      { id: "u1", role: "user", text: "顺便补个测试" },
    ];
    const items = taskSessionItems(rows, lines);
    assert.deepEqual(items.map((item) => [item.source, item.text]), [
      ["user", "修登录页"],
      ["worker", "在看。"],
      ["handover", "改由 Claude Code 接手"],
      ["user", "顺便补个测试"],
    ]);
    assert.equal(items[2].payload?.agent, "claude");
  });

  it("keeps reasoning as reasoning instead of assistant", () => {
    const rows = ticket([{ id: "in-1", text: "想一想" }]);
    const items = taskSessionItems(rows, [
      { id: "u1", role: "user", source: "assignment", text: "想一想" },
      { id: "r1", role: "reasoning", text: "先看目录" },
      { id: "a1", role: "assistant", text: "看过了" },
    ]);
    assert.deepEqual(items.map((item) => item.type), ["user", "reasoning", "assistant"]);
  });
});
