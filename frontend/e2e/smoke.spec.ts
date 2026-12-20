/**
 * 拥有：桌面壳层的冒烟用例，从启动、会话、审查窗到陪伴窗。
 * 不拥有：这些界面的实现。每条 test 的标题就是这则用例在断言什么。
 */

import { expect, test } from "@playwright/test";
import { mockApi } from "./mock";

test("opens the agent without a setup dialog", async ({ page }) => {
  await mockApi(page, "");
  await page.goto("/");
  await expect(page.getByRole("dialog", { name: /Set up this workstation/i })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "New chat", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Sessions", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Continue last" })).toHaveCount(0);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeEnabled();
});

test("new chat is available on first launch", async ({ page }) => {
  await mockApi(page, "");
  await page.goto("/");
  await expect(page.getByRole("button", { name: "New chat", exact: true })).toBeVisible();
});

test("skip link focuses the main stage", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws");
  await page.goto("/");
  await expect(page.getByRole("button", { name: "New chat", exact: true })).toBeVisible();
  await page.keyboard.press("Tab");
  const skip = page.getByRole("link", { name: "Skip to conversation" });
  await expect(skip).toBeFocused();
  await skip.press("Enter");
  await expect(page.locator("#main-stage")).toBeFocused();
});

test("command palette opens", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws");
  await page.goto("/");
  await expect(page.getByRole("button", { name: "New chat", exact: true })).toBeVisible();
  await page.keyboard.press("Control+k");
  await expect(page.getByPlaceholder("Jump to a thread or action…")).toBeVisible();
});

test("review sheet stays closed on a narrow viewport until opened", async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 800 });
  await mockApi(page, "C:/tmp/ws");
  await page.goto("/");
  await expect(page.getByRole("dialog", { name: /Set up this workstation/i })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "New chat", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Toggle review" })).toHaveAttribute("aria-pressed", "false");
  await expect(page.getByRole("tablist", { name: "Review" })).toHaveCount(0);
  await page.getByRole("button", { name: "Toggle review" }).click();
  await expect(page.getByRole("tablist", { name: "Review" })).toBeVisible();
});

test("slash plan is not a mode", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws");
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "What are we doing today?" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Mode" })).toHaveCount(0);
  await expect(page.getByTestId("profile-chip")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Where it runs" })).toHaveCount(0);
  const box = page.getByTestId("composer-input");
  await expect(box).toBeVisible();
  await box.click();
  await page.keyboard.type("/pl");
  await expect(page.getByRole("option", { name: "/plan" })).toHaveCount(0);
});

test("control shortcuts section is reachable", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws");
  await page.goto("/");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  // 快捷键并进了通用页，侧栏不再有单独的 Shortcuts 页签。
  await expect(page.getByRole("button", { name: "Shortcuts", exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "General", exact: true }).click();
  await expect(page.getByRole("button", { name: "palette" })).toHaveText(/^(Ctrl|⌘)\s*K$/);
});

test("generation tab lists music stock and transcription templates", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws");
  await page.goto("/");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByRole("button", { name: "Creative services", exact: true }).click();
  const image = page.locator('[data-setting-section-highlight-target="generation-image"]');
  await image.scrollIntoViewIfNeeded();
  await expect(page.getByTestId("adapter-template-qwen-image")).toBeVisible();
  await expect(page.getByTestId("adapter-template-jimeng-image")).toBeVisible();
  const video = page.locator('[data-setting-section-highlight-target="generation-video"]');
  await video.scrollIntoViewIfNeeded();
  await expect(page.getByTestId("adapter-template-vidu")).toBeVisible();
  await expect(page.getByTestId("adapter-template-jimeng-video")).toBeVisible();
  const music = page.locator('[data-setting-section-highlight-target="generation-music"]');
  await music.scrollIntoViewIfNeeded();
  await expect(music).toBeVisible();
  await expect(page.getByTestId("adapter-template-minimax-music")).toBeVisible();
  await expect(page.getByTestId("adapter-template-mureka")).toBeVisible();
  await expect(page.getByTestId("adapter-template-elevenlabs-sound")).toBeVisible();
  await expect(music.getByTestId("adapter-custom")).toBeVisible();
  const stock = page.locator('[data-setting-section-highlight-target="generation-stock"]');
  await stock.scrollIntoViewIfNeeded();
  await expect(page.getByTestId("adapter-template-unsplash")).toBeVisible();
  await expect(page.getByTestId("adapter-template-pexels-photos")).toBeVisible();
  await expect(page.getByTestId("adapter-template-pexels-videos")).toBeVisible();
  const asr = page.locator('[data-setting-section-highlight-target="generation-asr"]');
  await asr.scrollIntoViewIfNeeded();
  await expect(page.getByTestId("generation-whisper")).toContainText("whisper.cpp");
  await expect(page.getByTestId("adapter-template-groq-whisper")).toBeVisible();
  await expect(page.getByTestId("adapter-template-deepgram")).toBeVisible();
});

test("thread context menu can delete a chat", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
  });
  await page.goto("/");
  await page.getByRole("button", { name: /Demo thread/ }).hover();
  await page.getByRole("button", { name: "Chat actions" }).click();
  await page.getByRole("menuitem", { name: "Delete" }).click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Delete", exact: true }).click();
  await expect(page.getByRole("button", { name: /Demo thread/ })).toHaveCount(0);
});

test("user bubble shows an attached markdown next to a skill chip", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      {
        type: "user",
        session_id: "s1",
        ts: "2026-01-01T00:00:00Z",
        payload: {
          text: "@skill:novel-to-game",
          attachments: [{ name: "novel.md", path: ".yoyo/uploads/novel.md" }],
        },
      },
    ],
  });
  await page.goto("/");
  // 侧栏默认停在「今天」页签，会话列表不在屏上；启动时会恢复上次的会话，直接看气泡。
  const bubble = page.getByTestId("conversation-column").locator(".user-bubble");
  await expect(bubble.getByTestId("user-mention-chip")).toContainText("novel-to-game");
  await expect(bubble.getByTestId("user-attach-chip")).toContainText("novel.md");
});

test("skills dialog closes back to the same chat", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "hello from demo" } },
    ],
  });
  await page.goto("/");
  const chat = page.getByTestId("conversation-column").getByText("hello from demo");
  await expect(chat).toBeVisible();
  const opener = page.getByTestId("composer-skills");
  const dialog = page.getByRole("dialog", { name: "Skills" });
  // Escape 关闭，留在原会话。
  await opener.click();
  await expect(dialog).toBeVisible();
  await expect(dialog.getByTestId("skills-workspace")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByTestId("skills-workspace")).toHaveCount(0);
  await expect(chat).toBeVisible();
  // 关闭按钮同样回到原会话。
  await opener.click();
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Back to chat" }).click();
  await expect(page.getByTestId("skills-workspace")).toHaveCount(0);
  await expect(chat).toBeVisible();
});

test("clicking a session leaves harness for that chat", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "hello from demo" } },
    ],
  });
  await page.goto("/");
  await page.getByRole("button", { name: /^Lab\b/ }).click();
  await expect(page.getByTestId("harness-workspace")).toBeVisible();
  await page.getByRole("button", { name: /Demo thread/ }).click();
  await expect(page.getByTestId("harness-workspace")).toHaveCount(0);
  await expect(page.getByTestId("conversation-column").getByText("hello from demo")).toBeVisible();
});

test("module docks toggle back to chat", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
  });
  await page.goto("/");
  // 技能不再是 Dock 模块，它是会话上的对话框，见下一条用例。
  await expect(page.getByRole("button", { name: "Skills", exact: true }).and(page.locator("[data-testid='composer-skills']"))).toHaveCount(1);
  await page.getByRole("button", { name: /^Lab\b/ }).click();
  await expect(page.getByTestId("harness-workspace")).toBeVisible();
  await page.getByRole("button", { name: /^Lab\b/ }).click();
  await expect(page.getByTestId("harness-workspace")).toHaveCount(0);
  await expect(page.getByTestId("conversation-column")).toBeVisible();
});

test("skills open as a modal dialog with side tabs over the chat", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    skills: [{ name: "arxiv-watcher", description: "watch papers", source: "market" }],
  });
  await page.goto("/");
  await page.getByTestId("composer-skills").click();
  const dialog = page.getByRole("dialog", { name: "Skills" });
  await expect(dialog).toBeVisible();
  const tabs = dialog.getByRole("tablist", { name: "Skills" });
  await expect(tabs).toHaveAttribute("aria-orientation", "vertical");
  await expect(tabs.getByRole("tab")).toHaveCount(2);
  // 页签切换：工具栏标题跟着走，市场页才有搜索。
  await tabs.getByRole("tab", { name: /Installed/ }).click();
  await expect(tabs.getByRole("tab", { name: /Installed/ })).toHaveAttribute("aria-selected", "true");
  await expect(dialog.getByText("arxiv-watcher")).toBeVisible();
  await expect(dialog.getByRole("textbox", { name: /Search/ })).toHaveCount(0);
  await tabs.getByRole("tab", { name: /Market/ }).click();
  await expect(dialog.getByRole("textbox", { name: /Search/ })).toBeVisible();
  // 模态：背后的侧栏按钮不在无障碍树里。
  await expect(page.getByRole("button", { name: "Sessions", exact: true })).toHaveCount(0);
  await dialog.getByRole("button", { name: "Back to chat" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Sessions", exact: true })).toBeVisible();
  await expect(page.getByTestId("conversation-column")).toBeVisible();
});

test("session hover card shows copyable session id", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "sess-demo-id", title: "Demo thread", workspace: "C:/tmp/ws", created_at: "2026-09-20T09:00:00Z" }],
  });
  await page.goto("/");
  await page.getByRole("button", { name: /Demo thread/ }).hover();
  const card = page.getByRole("complementary", { name: "Session" });
  await expect(card).toBeVisible();
  await expect(card.getByText("sess-demo-id")).toBeVisible();
  await expect(card.getByRole("button", { name: "Copy session ID" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "Copy session ID" })).toHaveCount(0);
});

test("provider preset fills a compatible base URL", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws");
  await page.goto("/");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByRole("button", { name: "Models", exact: true }).click();
  // 一家都没有时，挑了厂商就要进编辑器；模型是一枚枚标签，不再是一个输入框。
  await page.getByRole("button", { name: /DeepSeek/ }).click();
  await expect(page.getByRole("textbox", { name: "Base URL" })).toHaveValue("https://api.deepseek.com");
  await expect(page.getByRole("button", { name: "deepseek-chat", exact: true }).first()).toBeVisible();
});

test("two-turn transcript keeps both assistant rounds", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "first question" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "first answer", id: "s1:r1" } },
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { text: "second question" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { text: "second answer", id: "s1:r2" } },
    ],
  });
  await page.goto("/");
  await expect(page.getByText("first question")).toBeVisible();
  await expect(page.getByText("first answer")).toBeVisible();
  await expect(page.getByText("second question")).toBeVisible();
  await expect(page.getByText("second answer")).toBeVisible();
});

test("second-turn markdown keeps headings and lists", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "first question" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "first answer", id: "s1:r1" } },
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { text: "write a report" } },
      {
        type: "assistant",
        session_id: "s1",
        ts: "2026-01-01T00:00:03Z",
        payload: { text: "## Report\n\n- item one\n- item two\n\nDone.", id: "s1:r2" },
      },
    ],
  });
  await page.goto("/");
  const live = page.getByTestId("agent-turn").filter({ hasText: "Report" });
  await expect(live.getByRole("heading", { name: "Report" })).toBeVisible();
  await expect(live.getByText("item one")).toBeVisible();
  await expect(live.getByText("item two")).toBeVisible();
  await expect(live.getByText("Done.")).toBeVisible();
  await expect(page.getByText("first answer")).toBeVisible();
});

test("assistant letter uses a dense type ramp", async ({ page }) => {
  const body = [
    "# Findings",
    "",
    "Opening sentence that should read as the scan target.",
    "",
    "## Next step",
    "",
    "A supporting paragraph with `inline` code.",
    "",
    "- first item",
    "- second item",
    "",
    "```ts",
    "export const n = 1;",
    "```",
    "",
  ].join("\n");
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "summarize the workspace" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "I'll look around.", id: "s1:r1" } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "c1", name: "read_file", arguments: JSON.stringify({ path: "README.md" }), round: "s1:r1" } },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { id: "c1", name: "read_file", content: "ok", round: "s1:r1" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:04Z", payload: { text: body, id: "s1:r2" } },
    ],
  });
  await page.goto("/");
  const turn = page.getByTestId("agent-turn").filter({ hasText: "Findings" });
  await expect(turn.getByRole("heading", { name: "Findings" })).toBeVisible();
  /** sizeOf 调用 evaluate。locator 调用 evaluate。 */
  const sizeOf = (locator: ReturnType<typeof turn.locator>) =>
    locator.evaluate((el) => parseFloat(getComputedStyle(el).fontSize));
  const h1 = await sizeOf(turn.getByRole("heading", { name: "Findings" }));
  const h2 = await sizeOf(turn.getByRole("heading", { name: "Next step" }));
  const prose = await sizeOf(turn.locator(".md-body p").filter({ hasText: "Opening sentence" }));
  const process = await sizeOf(turn.getByTestId("process-summary"));
  const code = await sizeOf(turn.locator('[data-streamdown="code-block"] code').first());
  expect(h1).toBeGreaterThanOrEqual(15);
  expect(h1).toBeLessThan(18);
  expect(h2).toBeGreaterThanOrEqual(13.5);
  expect(h2).toBeLessThan(h1);
  expect(prose).toBeGreaterThanOrEqual(12.5);
  expect(prose).toBeLessThanOrEqual(14.5);
  expect(process).toBeGreaterThanOrEqual(11.5);
  expect(process).toBeLessThanOrEqual(13.5);
  expect(process).toBeLessThan(prose);
  expect(code).toBeGreaterThanOrEqual(11);
  expect(code).toBeLessThanOrEqual(13);
  const headingGap = await turn.getByRole("heading", { name: "Next step" }).evaluate((el) => parseFloat(getComputedStyle(el).marginTop));
  expect(headingGap).toBeLessThan(20);
});

test("copy sits under the message, not the column corner", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "first question" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "first answer", id: "s1:r1" } },
    ],
  });
  await page.goto("/");
  const answer = page.getByText("first answer");
  await expect(answer).toBeVisible();
  const turn = page.getByTestId("agent-turn").filter({ hasText: "first answer" });
  await turn.hover();
  const copyBtn = turn.getByRole("button", { name: "Copy" });
  await expect(copyBtn).toBeVisible();
  const a = await answer.boundingBox();
  const c = await copyBtn.boundingBox();
  expect(a && c).toBeTruthy();
  expect(c!.y).toBeGreaterThan(a!.y);
  expect(c!.x).toBeLessThan(a!.x + a!.width + 48);
});

const TWO_TURNS = [
  { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", seq: 4, payload: { text: "first question", id: "s1:user:1" } },
  { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "first answer", id: "s1:r1" } },
  { type: "user", session_id: "s1", ts: "2026-01-01T00:00:02Z", seq: 6, payload: { text: "second question", id: "s1:user:2" } },
  { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { text: "second answer", id: "s1:r2" } },
];

test("the main conversation offers copy on a user turn, not restore or fork", async ({ page }) => {
  // 主会话只派活、自己不改文件，也只有这一条：还原文件和分叉在这里没有东西可做。
  await mockApi(page, "C:/tmp/ws", { sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }], events: TWO_TURNS });
  await page.goto("/");
  const bubble = page.locator(".user-bubble").filter({ hasText: "second question" });
  await bubble.hover();
  const row = bubble.locator("xpath=..");
  await expect(row.getByRole("button", { name: "Copy" })).toBeVisible();
  await expect(row.getByTestId("user-restore-files")).toHaveCount(0);
  await expect(row.getByTestId("user-fork-from")).toHaveCount(0);
});

test("user turn restore and fork match the copy action", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", { sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }], events: TWO_TURNS });
  // 单独打开的会话窗口不是主会话，还原和分叉照旧。
  await page.goto("/?popout=s1");
  const bubble = page.locator(".user-bubble").filter({ hasText: "second question" });
  await bubble.hover();
  const row = bubble.locator("xpath=..");
  await expect(row.getByTestId("user-restore-files")).toBeVisible();
  await expect(row.getByTestId("user-fork-from")).toBeVisible();
  await expect(row.getByRole("button", { name: "Copy" })).toBeVisible();
  const restored = page.waitForRequest((r) => r.url().includes("/restore") && r.method() === "POST");
  await row.getByTestId("user-restore-files").click();
  const restoreReq = await restored;
  expect(JSON.parse(restoreReq.postData() || "{}").from).toMatch(/seq:6|s1:user:2/);
  await bubble.hover();
  const forked = page.waitForRequest((r) => r.url().includes("/fork") && r.method() === "POST");
  await row.getByTestId("user-fork-from").click();
  const forkReq = await forked;
  expect(JSON.parse(forkReq.postData() || "{}").from).toMatch(/seq:6|s1:user:2/);
});

test("one copy control per agent turn", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "look around" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "looking around", id: "s1:r1" } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "c1", name: "read_file", arguments: "{}", round: "s1:r1" } },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { id: "c1", name: "read_file", content: "ok", round: "s1:r1" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:04Z", payload: { text: "found it", id: "s1:r2" } },
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:05Z", payload: { text: "thanks" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:06Z", payload: { text: "anytime", id: "s1:r3" } },
    ],
  });
  await page.goto("/");
  await expect(page.getByText("looking around")).toBeVisible();
  await expect(page.getByText("found it")).toBeVisible();
  const turns = page.getByTestId("agent-turn");
  await expect(turns).toHaveCount(2);
  await expect(turns.nth(0).getByRole("button", { name: "Copy" })).toHaveCount(1);
  await expect(turns.nth(0).getByRole("button", { name: "Copy" })).toHaveAttribute("data-copy-text", "looking around\n\nfound it");
  await expect(turns.nth(1).getByRole("button", { name: "Copy" })).toHaveCount(1);
  await expect(turns.nth(1).getByRole("button", { name: "Copy" })).toHaveAttribute("data-copy-text", "anytime");
});

test("in-progress caret stays on the live assistant", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    running: true,
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "first question" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "first answer", id: "s1:r1" } },
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { text: "second question" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { text: "second answer", id: "s1:r2" } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:04Z", payload: { id: "c1", name: "read_file", arguments: "{}" } },
    ],
  });
  await page.goto("/");
  await expect(page.getByText("first answer")).toBeVisible();
  await expect(page.locator(".assistant-live")).toHaveCount(0);
  await expect(page.getByTestId("process-group")).toHaveAttribute("data-live", "true");
  await expect(page.getByTestId("process-summary")).toHaveCount(0);
  await expect(page.getByTestId("tool-row").filter({ hasText: "read_file" })).toBeVisible();
});

test("streaming caret sits on the open assistant", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    running: true,
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "first question" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "old answer", id: "s1:r1" } },
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { text: "second question" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { text: "", id: "s1:r2", delta: true } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:04Z", payload: { text: "live answer", id: "s1:r2", delta: true } },
    ],
  });
  await page.goto("/");
  await expect(page.getByText("live answer")).toBeVisible();
  const live = page.getByTestId("agent-turn").filter({ hasText: "live answer" });
  const old = page.getByTestId("agent-turn").filter({ hasText: "old answer" });
  await expect(live.locator(".assistant-live")).toHaveCount(1);
  await expect(old.locator(".assistant-live")).toHaveCount(0);
});

test("a finished round keeps one letter and thinks at the foot", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    running: true,
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "look around" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "looking around", id: "s1:r1" } },
    ],
  });
  await page.goto("/");
  const turn = page.getByTestId("agent-turn");
  await expect(turn.getByText("looking around")).toBeVisible();
  await expect(turn.locator(".assistant-live")).toHaveCount(0);
  await expect(turn.locator(".assistant-block")).toHaveCount(0);
  await expect(turn.getByTestId("working-line")).toHaveCount(0);
  await expect(page.getByTestId("working-line")).toHaveCount(1);
  await expect(page.getByTestId("turn-status")).toBeVisible();
});

test("a running tool loop does not mint a second letter", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    running: true,
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "inspect the pipeline" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "I'll start by loading the pipeline.", id: "s1:r1" } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "c1", name: "read_file", arguments: "{\"path\":\"src/main.go\"}" } },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { id: "c1", name: "read_file", content: "package main" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:04Z", payload: { text: "next I'll read the tests", id: "s1:r2", delta: true } },
    ],
  });
  await page.goto("/");
  const turn = page.getByTestId("agent-turn");
  await expect(turn).toHaveCount(1);
  await expect(turn.locator(".assistant-block")).toHaveCount(0);
  await expect(turn.locator(".assistant-stream")).toHaveCount(1);
  await expect(turn.getByText("next I'll read the tests")).toBeVisible();
  await expect(page.getByTestId("working-line")).toHaveCount(0);
  await expect(page.getByTestId("process-group")).toHaveAttribute("data-live", "false");
});

test("composer status names the in-flight tool", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    running: true,
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "read it" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "opening the file", id: "s1:r1" } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "c1", name: "read_file", arguments: "{\"path\":\"src/main.go\"}" } },
    ],
  });
  await page.goto("/");
  const bar = page.getByTestId("turn-status");
  await expect(bar).toBeVisible();
  await expect(bar).toContainText("Reading");
  await expect(bar).toContainText("src/main.go");
  await expect(page.getByTestId("working-line")).toHaveCount(1);
  await expect(page.getByTestId("process-group")).toHaveAttribute("data-live", "true");
});

test("continue this turn posts retry instead of a new user message", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "first question" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "first answer", id: "s1:r1" } },
      { type: "error", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { kind: "provider", title: "The model endpoint failed", retryable: true, error: "boom" } },
    ],
  });
  await page.goto("/");
  const retry = page.getByRole("button", { name: "Continue this turn" });
  await expect(retry).toBeVisible();
  const posted = page.waitForRequest((req) => req.method() === "POST" && /\/api\/sessions\/[^/]+\/retry$/.test(new URL(req.url()).pathname));
  const leaked = page.waitForRequest((req) => req.method() === "POST" && req.url().includes("/messages"), { timeout: 1500 }).then(() => true).catch(() => false);
  await retry.click();
  await posted;
  expect(await leaked).toBe(false);
});

test("review pane stays closed on launch even with html in the transcript", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "build the page" } },
      {
        type: "tool_call",
        session_id: "s1",
        ts: "2026-01-01T00:00:01Z",
        payload: {
          id: "w1",
          name: "write_file",
          arguments: JSON.stringify({
            path: "web/index.html",
            content: "<!doctype html><html><body><h1>Hi</h1></body></html>",
          }),
        },
      },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "w1", name: "write_file", content: "wrote web/index.html" } },
    ],
  });
  await page.goto("/");
  await expect(page.getByRole("button", { name: "Toggle review" })).toHaveAttribute("aria-pressed", "false");
  await expect(page.getByRole("tablist", { name: "Review" })).toHaveCount(0);
});

test("review pane has files browser and trace", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws");
  await page.goto("/");
  await page.getByRole("button", { name: "Toggle review" }).click();
  await expect(page.getByRole("tablist", { name: "Review" })).toBeVisible();
  await expect(page.getByRole("tab", { name: /^Files/ })).toBeVisible();
  await expect(page.getByRole("tab", { name: /^Browser/ })).toBeVisible();
  await expect(page.getByRole("tab", { name: /^Trace/ })).toBeVisible();
  await expect(page.getByRole("tab", { name: /^Usage/ })).toBeVisible();
  await expect(page.getByRole("tab", { name: /^Changes/ })).toHaveCount(0);
  await expect(page.getByRole("tab", { name: /^Diff/ })).toHaveCount(0);
  await expect(page.getByRole("tab", { name: /^Queue/ })).toHaveCount(0);
  await expect(page.getByRole("tab", { name: /^Memory/ })).toHaveCount(0);
  await expect(page.getByRole("tab", { name: /Ask/ })).toHaveCount(0);
  await expect(page.getByTestId("review-file-tree")).toBeVisible();
  await expect(page.getByTestId("file-tree-src/main.go")).toBeVisible();
  await page.getByRole("button", { name: "Notifications" }).click();
  await expect(page.getByTestId("inbox-menu")).toBeVisible();
  await expect(page.getByTestId("inbox-menu")).toContainText("Nothing is waiting on you.");
});

test("usage tab shows token spend, cache hit, and model latency", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    context: {
      tokens: 12000,
      budget: 30000,
      window: 32000,
      prefix_tokens: 4000,
      schema_tokens: 2000,
      dynamic_tokens: 1000,
      provider_prompt: 12100,
      cached_tokens: 9800,
      cache_reported: true,
      cache_stable: true,
      note: "",
      layers: [],
      elided: 0,
    },
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00.000Z", payload: { text: "hi" } },
      {
        type: "model_usage",
        session_id: "s1",
        ts: "2026-01-01T00:00:01.240Z",
        payload: {
          round: "s1:r1",
          prompt_tokens: 12100,
          completion_tokens: 860,
          cached_tokens: 9800,
          cache_reported: true,
          elapsed_ms: 1240,
          ttft_ms: 180,
        },
      },
      { type: "turn_end", session_id: "s1", ts: "2026-01-01T00:00:02.000Z", payload: { ok: true } },
    ],
  });
  await page.goto("/");
  await page.getByRole("button", { name: "Toggle review" }).click();
  await page.getByRole("tab", { name: /^Usage/ }).click();
  const pane = page.getByTestId("context-pane");
  await expect(pane).toBeVisible();
  await expect(pane.getByTestId("usage-tokens")).toContainText("Hit rate");
  await expect(pane.getByTestId("usage-tokens")).toContainText("81%");
  await expect(pane.getByTestId("usage-timing")).toContainText("1.2s");
  await expect(pane.getByTestId("usage-timing")).toContainText("180ms");
  await expect(pane.getByTestId("usage-calls")).toContainText("r1");
});

test("trace tab shows trajectory and artifacts", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "list files" } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { name: "shell", arguments: "{\"cmd\":\"ls\"}", id: "c1" } },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { name: "shell", content: "a.txt", id: "c1", spill_id: "c1", bytes: 5, elapsed_ms: 12 } },
    ],
    artifacts: [{ kind: "spill", id: "c1", label: "c1", bytes: 5 }],
    spill: { c1: { id: "c1", bytes: 5, text: "a.txt", truncated: false } },
  });
  await page.goto("/");
  await page.getByRole("button", { name: "Toggle review" }).click();
  await page.getByRole("tab", { name: /^Trace/ }).click();
  await expect(page.getByTestId("trace-panel")).toBeVisible();
  await expect(page.getByTestId("trace-event").filter({ hasText: "list files" })).toBeVisible();
  await expect(page.getByTestId("trace-event").filter({ hasText: "shell" }).first()).toBeVisible();
  await expect(page.getByTestId("trace-panel").getByText("c1").first()).toBeVisible();
});

test("composer exposes steer while a turn is running", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    running: true,
    events: [{ type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "go" } }],
  });
  await page.goto("/");
  // Empty draft: the orb is the stop control and steer is not offered yet.
  await expect(page.getByRole("button", { name: "Stop" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Steer" })).toHaveCount(0);
  // With a draft: Enter can queue or steer, and stop stays reachable.
  await page.getByTestId("composer-input").fill("hurry up");
  await expect(page.getByRole("button", { name: "Enter queues" })).toBeVisible();
  await expect(page.getByTestId("composer-send")).toHaveAttribute("aria-label", "Queue");
  await page.getByRole("button", { name: "Enter queues" }).click();
  await expect(page.getByRole("button", { name: "Enter steers" })).toBeVisible();
  await expect(page.getByTestId("composer-send")).toHaveAttribute("aria-label", "Steer");
  await expect(page.getByRole("button", { name: "Stop" })).toBeVisible();
});

test("model picker stays on the configured provider", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws", model: "deepseek-chat" }],
    config: { provider: "deepseek", model: "deepseek-chat", models: ["deepseek-chat", "deepseek-reasoner"] },
  });
  await page.goto("/");
  await page.getByRole("combobox", { name: "Model" }).click();
  await expect(page.getByRole("option", { name: "DeepSeek Chat" })).toBeVisible();
  await expect(page.getByRole("option", { name: "DeepSeek Reasoner" })).toBeVisible();
  await expect(page.getByRole("option", { name: /gpt-4/i })).toHaveCount(0);
  await expect(page.getByRole("option", { name: /claude/i })).toHaveCount(0);
});

test("the main composer keeps turn counts and the context meter out of the way", async ({ page }) => {
  // 主会话是一条不结束的对话，轮数、步数和上下文用量默认不放在输入框下面；权限选择在这里什么也管不了，也不放。
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: TWO_TURNS,
    context: { tokens: 6200, budget: 100000, window: 128000, prefix_tokens: 4200, schema_tokens: 1800, dynamic_tokens: 200 },
  });
  await page.goto("/");
  await expect(page.getByText("second answer")).toBeVisible();
  await expect(page.getByTestId("composer-input")).toBeVisible();
  await expect(page.locator("[data-composer-dock]")).toHaveCount(0);
  await expect(page.getByTestId("composer-context-meter")).toHaveCount(0);
  await expect(page.getByTestId("composer-auth")).toHaveCount(0);
});

test("the main composer shows them again when the transcript is set to detailed", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: TWO_TURNS,
    config: { transcript_view: "detailed" },
    context: { tokens: 6200, budget: 100000, window: 128000, prefix_tokens: 4200, schema_tokens: 1800, dynamic_tokens: 200 },
  });
  await page.goto("/");
  await expect(page.getByText("second answer")).toBeVisible();
  await expect(page.locator("[data-composer-dock]")).toBeVisible();
  await expect(page.getByTestId("composer-context-meter")).toBeVisible();
});

test("composer shows context breakdown", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    // 主会话默认不放上下文用量；对话详略选了详细才放出来。
    config: { transcript_view: "detailed" },
    context: {
      tokens: 6200,
      budget: 100000,
      window: 128000,
      prefix_tokens: 4200,
      schema_tokens: 1800,
      dynamic_tokens: 200,
      identity_tokens: 700,
      rules_tokens: 1100,
      catalog_tokens: 900,
      skill_body_tokens: 0,
      memory_tokens: 80,
      today_tokens: 0,
      notes_tokens: 200,
      chat_tokens: 0,
      layers: ["budget"],
      elided: 0,
    },
  });
  await page.goto("/");
  const meter = page.getByTestId("composer-context-meter");
  await expect(meter).toBeVisible();
  await meter.getByRole("button").click();
  const panel = page.getByRole("dialog", { name: "Context" });
  await expect(panel.getByText("System", { exact: true })).toBeVisible();
  await expect(panel.getByText("Rules", { exact: true })).toBeVisible();
  await expect(panel.getByText("Skills", { exact: true })).toBeVisible();
  await expect(panel.getByText("Tools", { exact: true })).toBeVisible();
  await expect(panel.getByText("Memory", { exact: true })).toBeVisible();
  await expect(panel.getByText("Notes", { exact: true })).toBeVisible();
  await expect(panel.getByText("Chat", { exact: true })).toBeVisible();
  await expect(panel.getByText("Free", { exact: true })).toBeVisible();
  await expect(panel.locator(".sc-meter-row", { hasText: "Chat" })).toContainText("~0");
  await expect(panel.getByText("Skill text", { exact: true })).toHaveCount(0);
});

test("approval is asked in the transcript", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "patch readme" } },
    ],
    approvals: [{ id: "a1", request: { action: "write_file", command: "write README.md", path: "README.md", level: "write" } }],
  });
  await page.goto("/");
  await expect(page.getByText("Needs approval")).toBeVisible();
  await expect(page.getByRole("button", { name: "Allow once", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Reject" })).toBeVisible();
  await expect(page.getByRole("tab", { name: /Ask/ })).toHaveCount(0);
});

test("yoyo worker AskDeck still sits above the main composer", async ({ page }) => {
  const command = JSON.stringify({
    title: "Pick a file",
    questions: [{ id: "q1", prompt: "Which file should I edit?", options: [{ id: "readme", label: "README.md" }, { id: "main", label: "main.go" }], recommended: "readme" }],
  });
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [{ type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "edit a file" } }],
    approvals: [{ id: "ask-1", request: { action: "ask_user", command, session_id: "s1" } }],
  });
  await page.goto("/");
  const deck = page.getByTestId("ask-deck");
  await expect(deck).toBeVisible();
  await expect(deck.getByRole("radio", { name: "README.md" })).toBeVisible();
  await expect(deck.getByRole("radio", { name: "main.go" })).toBeVisible();
  await expect(deck.getByRole("button", { name: "Continue" })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("conversation and composer share a fluid stage column", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "first question" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "first answer", id: "s1:r1" } },
    ],
  });
  await page.goto("/");
  const toggle = page.getByRole("button", { name: "Toggle review" });
  await expect(toggle).toBeVisible();
  if ((await toggle.getAttribute("aria-pressed")) === "true") {
    await toggle.click();
  }
  const thread = page.getByTestId("conversation-column");
  const composer = page.getByTestId("composer-column");
  const turn = page.getByTestId("agent-turn");
  const header = page.getByTestId("session-header");
  const outline = page.getByTestId("turn-outline");
  await expect(thread).toBeVisible();
  await expect(composer).toBeVisible();
  await expect(turn).toBeVisible();
  await expect(header).toBeVisible();
  await expect(outline).toBeVisible();
  await expect(page.getByTestId("turn-outline-item")).toHaveCount(1);

  await page.setViewportSize({ width: 1200, height: 900 });
  const narrowPane = await thread.boundingBox();
  const narrowHeader = await header.boundingBox();
  const narrowComposer = await composer.boundingBox();
  const narrowTurn = await turn.boundingBox();
  expect(narrowPane && narrowHeader && narrowComposer && narrowTurn).toBeTruthy();
  expect(narrowComposer!.width).toBeGreaterThan(narrowPane!.width * 0.8);
  expect(narrowComposer!.width).toBeLessThanOrEqual(narrowPane!.width + 1);
  expect(narrowTurn!.width).toBeGreaterThan(narrowComposer!.width * 0.9);
  expect(narrowTurn!.width).toBeGreaterThan(narrowHeader!.width * 0.82);

  await page.setViewportSize({ width: 1680, height: 900 });
  const wideHeader = await header.boundingBox();
  const wideComposer = await composer.boundingBox();
  const wideTurn = await turn.boundingBox();
  expect(wideHeader && wideComposer && wideTurn).toBeTruthy();
  expect(wideComposer!.width).toBeGreaterThan(narrowComposer!.width + 40);
  expect(wideTurn!.width).toBeGreaterThan(narrowTurn!.width + 40);
  expect(wideTurn!.width).toBeGreaterThan(wideHeader!.width * 0.82);
});

test("insert mention keeps the popup open and pins a file token", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [
      { id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" },
      { id: "s2", title: "Earlier chat", workspace: "C:/tmp/other" },
    ],
  });
  await page.goto("/");
  const box = page.getByTestId("composer-input");
  await expect(box).toBeEnabled({ timeout: 15_000 });
  await box.click();
  await box.pressSequentially("@");
  const list = page.getByRole("listbox", { name: "Mention suggestions" });
  await expect(list).toBeVisible();
  await expect(list.getByText("Files & folders")).toBeVisible();
  await expect(list.getByRole("option", { name: /main\.go/ })).toBeVisible();
  await expect(list.getByRole("option", { name: /^src\/$/ })).toBeVisible();
  await expect(list.getByText("Sessions")).toBeVisible();
  await expect(list.getByRole("option", { name: /Earlier chat/ })).toBeVisible();
  const core = page.locator("[data-composer-card]");
  const listBox = await list.boundingBox();
  const coreBox = await core.boundingBox();
  expect(listBox && coreBox).toBeTruthy();
  expect(listBox!.y + listBox!.height).toBeLessThanOrEqual(coreBox!.y + 8);
  await page.getByRole("option", { name: /main\.go/ }).click();
  await expect(page.getByTestId("mention-chip")).toHaveAttribute("aria-label", "@file:src/main.go");
  await expect(page.getByTestId("mention-chip")).toContainText("main.go");
  await expect(page.getByRole("button", { name: "More" })).toHaveCount(0);
});

test("installed skills appear in @skill and keyboard highlight stays in view", async ({ page }) => {
  const skills = [
    ...Array.from({ length: 14 }, (_, i) => ({
      name: `bundled-${String(i).padStart(2, "0")}`,
      description: "bundled pack",
      source: "bundled",
    })),
    { name: "arxiv-watcher", description: "watch papers", source: "market", display_name: "Arxiv Watcher" },
    ...Array.from({ length: 18 }, (_, i) => ({
      name: `pack-${String(i).padStart(2, "0")}`,
      description: `installed ${i}`,
      source: "market",
    })),
  ];
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    skills,
  });
  await page.goto("/");
  const box = page.getByTestId("composer-input");
  await expect(box).toBeEnabled({ timeout: 15_000 });
  await box.click();
  await box.pressSequentially("/");
  const slashList = page.getByRole("listbox", { name: "Mention suggestions" });
  await expect(slashList.getByText("Skills", { exact: true })).toBeVisible();
  await expect(slashList.getByRole("option", { name: /arxiv-watcher|Arxiv Watcher/ })).toBeVisible();
  await box.fill("");
  await box.pressSequentially("@skill:");
  await expect(page.getByRole("option", { name: /arxiv-watcher|Arxiv Watcher/ })).toBeVisible();
  await box.pressSequentially("pack-17");
  const list = page.getByRole("listbox", { name: "Mention suggestions" });
  await expect(list.getByRole("option", { name: /pack-17/ })).toBeVisible();
  await box.fill("");
  await box.pressSequentially("@skill:");
  for (let i = 0; i < 16; i++) await box.press("ArrowDown");
  const selected = list.getByRole("option", { selected: true });
  await expect(selected).toBeVisible();
  const listBox = await list.boundingBox();
  const selBox = await selected.boundingBox();
  expect(listBox && selBox).toBeTruthy();
  expect(selBox!.y).toBeGreaterThanOrEqual(listBox!.y - 2);
  expect(selBox!.y + selBox!.height).toBeLessThanOrEqual(listBox!.y + listBox!.height + 2);
});

test("installed skills do not need pinning to a chat", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    skills: [{ name: "arxiv-watcher", description: "watch papers", source: "market" }],
  });
  await page.goto("/");
  await page.getByTestId("composer-skills").click();
  await expect(page.getByTestId("skills-workspace")).toBeVisible();
  await page.getByRole("tab", { name: /Installed/ }).click();
  await expect(page.getByText("arxiv-watcher")).toBeVisible();
  await expect(page.getByRole("button", { name: "Pin to chat" })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "钉到对话" })).toHaveCount(0);
});

test("session permission is a select beside the send button", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws", auth_mode: "default" }],
  });
  await page.goto("/");
  await expect(page.getByRole("button", { name: "Mode" })).toHaveCount(0);
  await expect(page.getByTestId("profile-chip")).toHaveCount(0);
  const permission = page.getByRole("combobox", { name: "Authorization" });
  await expect(permission).toContainText("Default");
  const box = await permission.boundingBox();
  expect(box).toBeTruthy();
  expect(box!.width).toBeLessThanOrEqual(120);
  await permission.click();
  await page.getByRole("option", { name: "Full access" }).click();
  await expect(permission).toContainText("Full access");
});

test("plus menu keeps input sources and tucks session actions under More", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
  });
  await page.goto("/");
  await page.getByRole("button", { name: "Add" }).click();
  await expect(page.getByRole("menuitem", { name: "Attach files" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "In 1 hour" })).toHaveCount(0);
  await page.getByRole("menuitem", { name: "More" }).click();
  await expect(page.getByRole("menuitem", { name: "Save as page" })).toBeVisible();
  await expect(page.getByRole("menuitem", { name: "In 1 hour" })).toBeVisible();
});

test("composer has no agent or plan mode", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
  });
  await page.goto("/");
  await expect(page.getByRole("button", { name: "Mode" })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Agent", exact: true })).toHaveCount(0);
  await expect(page.getByTestId("profile-chip")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Where it runs" })).toHaveCount(0);
  await expect(page.getByRole("menuitem", { name: "Edit the origin folder" })).toHaveCount(0);
  await expect(page.getByRole("menuitem", { name: /Plan/ })).toHaveCount(0);
});

test("a visible desk note leaves the empty welcome", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      {
        type: "system",
        source: "runtime",
        session_id: "s1",
        ts: "2026-01-01T00:00:00Z",
        payload: { text: "hidden prompt", kind: "prompt", id: "prompt:1" },
      },
      {
        type: "assistant",
        source: "desk",
        session_id: "s1",
        ts: "2026-01-01T00:00:01Z",
        payload: { text: "Morning note", id: "brief:morning:2026-01-01", kind: "brief", chip: "Morning", slot: "morning", day: "2026-01-01" },
      },
    ],
  });
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "What are we doing today?" })).toHaveCount(0);
  await expect(page.getByTestId("presence-perch")).toHaveCount(0);
  await expect(page.getByText("Morning note")).toBeVisible();
  await expect(page.getByText("hidden prompt")).toHaveCount(0);
});

test("a hidden system event keeps the main loop welcome", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      {
        type: "system",
        source: "runtime",
        session_id: "s1",
        ts: "2026-01-01T00:00:00Z",
        payload: { text: "hidden prompt", kind: "prompt", id: "prompt:1" },
      },
    ],
  });
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "What are we doing today?" })).toBeVisible();
  await expect(page.getByTestId("presence-perch")).toBeVisible();
  await expect(page.getByText("hidden prompt")).toHaveCount(0);
});

test("main loop does not ask for a workspace", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [
      { id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" },
      { id: "s2", title: "Other", workspace: "C:/tmp/other" },
    ],
  });
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "What are we doing today?" })).toBeVisible();
  await expect(page.getByTestId("workspace-chip")).toHaveCount(0);
  await expect(page.getByTestId("composer-column").getByRole("button", { name: "Workspace" })).toHaveCount(0);
  await expect(page.locator("[data-hero='true']")).toHaveCount(0);
});

test("live session hides workspace switcher in the composer", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "hello" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "hi", id: "s1:r1" } },
    ],
  });
  await page.goto("/");
  await expect(page.getByTestId("agent-turn")).toBeVisible();
  await expect(page.getByTestId("workspace-chip")).toHaveCount(0);
  await expect(page.getByTestId("composer-column").getByRole("button", { name: "Workspace" })).toHaveCount(0);
});

test("earlier assistant updates fold into the process rail until expanded", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "adapt the novel" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "I will write play.html", id: "s1:r1" } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "c1", name: "read_file", arguments: "{\"path\":\"src/main.go\"}" } },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { id: "c1", name: "read_file", content: "package main", elapsed_ms: 12 } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:04Z", payload: { text: "Ready to play.", id: "s1:r2" } },
    ],
  });
  await page.goto("/");
  await expect(page.getByText("Ready to play.")).toBeVisible();
  await expect(page.getByTestId("progress-note")).toHaveCount(0);
  await expect(page.getByText("I will write play.html")).toHaveCount(0);
  const summary = page.getByTestId("process-summary");
  await expect(summary).toBeVisible();
  await summary.click();
  const note = page.getByTestId("progress-note");
  await expect(note).toBeVisible();
  await expect(note).toContainText("I will write play.html");
  await expect(note.getByRole("button").first()).toHaveAttribute("aria-expanded", "false");
  await note.getByRole("button").first().click();
  await expect(note.getByRole("button").first()).toHaveAttribute("aria-expanded", "true");
  await summary.click();
  await expect(page.getByTestId("progress-note")).toHaveCount(0);
});

test("settled tools collapse until the operator expands them", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "read the file" } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { id: "c1", name: "read_file", arguments: "{\"path\":\"src/main.go\"}" } },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "c1", name: "read_file", content: "package main", elapsed_ms: 12 } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { text: "it is a go file", id: "s1:r1" } },
    ],
  });
  await page.goto("/");
  await expect(page.getByText("it is a go file")).toBeVisible();
  const summary = page.getByTestId("process-summary");
  await expect(summary).toBeVisible();
  await expect(summary).toContainText("Worked for 1s");
  await expect(summary).toContainText("Read 1 file");
  await expect(page.getByText("src/main.go")).toHaveCount(0);
  await expect(page.getByText("{\"path\":\"src/main.go\"}")).toHaveCount(0);
  await summary.click();
  const row = page.getByTestId("tool-row").filter({ hasText: "read_file" });
  await expect(row).toBeVisible();
  await expect(row.getByText("src/main.go")).toBeVisible();
  await expect(row.getByText("12ms")).toBeVisible();
  await expect(page.getByText("{\"path\":\"src/main.go\"}")).toHaveCount(0);
});

test("failed tools stay inside the process group and do not auto-expand", async ({ page }) => {
  const err = "ERROR: failed to write JSON message: use of closed network connection";
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "screenshot the game" } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { id: "c1", name: "write_file", arguments: "{\"path\":\"game.html\"}" } },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "c1", name: "write_file", content: "wrote game.html", elapsed_ms: 8 } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { id: "c2", name: "browser_screenshot", arguments: "{\"path\":\"shot.png\"}" } },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:04Z", payload: { id: "c2", name: "browser_screenshot", content: err, elapsed_ms: 24 } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:05Z", payload: { text: "the page is up", id: "s1:r1" } },
    ],
  });
  await page.goto("/");
  await expect(page.getByText("the page is up")).toBeVisible();
  const summary = page.getByTestId("process-summary");
  await expect(summary).toBeVisible();
  await expect(summary).toHaveAttribute("aria-expanded", "false");
  await expect(summary).toContainText("1 failed");
  await expect(page.getByTestId("process-failed")).toHaveCount(0);
  await expect(page.getByTestId("tool-row")).toHaveCount(0);
  await expect(page.getByText(err)).toHaveCount(0);
  await summary.click();
  await expect(summary).toHaveAttribute("aria-expanded", "true");
  const failed = page.getByTestId("tool-row").filter({ hasText: "browser_screenshot" });
  await expect(failed).toBeVisible();
  await expect(failed).toContainText("Failed");
  const failedToggle = failed.getByRole("button").first();
  await expect(failedToggle).toHaveAttribute("aria-expanded", "false");
  await expect(page.getByText(err)).toHaveCount(0);
  await failedToggle.click();
  await expect(failedToggle).toHaveAttribute("aria-expanded", "true");
  await expect(page.getByText(err)).toBeVisible();
  await summary.click();
  await expect(summary).toHaveAttribute("aria-expanded", "false");
  await expect(page.getByTestId("tool-row")).toHaveCount(0);
  await expect(page.getByText(err)).toHaveCount(0);
});

test("a call without a result on a finished turn reads interrupted, never running", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    running: false,
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "read the file" } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { id: "c1", name: "read_file", arguments: "{\"path\":\"src/main.go\"}" } },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "c1", name: "read_file", content: "package main", elapsed_ms: 12 } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { id: "c2", name: "bash", arguments: "{\"cmd\":\"go test ./...\"}" } },
    ],
  });
  await page.goto("/");
  const group = page.getByTestId("process-group");
  await expect(group).toHaveAttribute("data-live", "false");
  await expect(page.getByTestId("working-line")).toHaveCount(0);
  const summary = page.getByTestId("process-summary");
  await expect(summary).toContainText("Interrupted");
  await expect(summary).not.toContainText("Running");
  await summary.click();
  const row = page.getByTestId("tool-row").filter({ hasText: "bash" });
  await expect(row).toBeVisible();
  await expect(row).toContainText("Interrupted");
  await expect(row.locator(".pulse-dot")).toHaveCount(0);
  await expect(page.getByTestId("tool-row").filter({ hasText: "read_file" })).not.toContainText("Interrupted");
});

test("office artifacts land as review cards", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "write the weekly" } },
      { type: "tool_call", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { id: "c1", name: "office_create", arguments: "{\"path\":\"reports/week.docx\",\"kind\":\"docx\"}" } },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "c1", name: "office_create", content: "wrote reports/week.docx", path: "reports/week.docx" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { text: "weekly is ready", id: "s1:r1" } },
    ],
  });
  await page.goto("/");
  const card = page.getByTestId("artifact-card");
  await expect(card).toBeVisible();
  await expect(card.getByText("week.docx", { exact: true })).toBeVisible();
  await expect(card.getByText("reports/week.docx")).toBeVisible();
  await expect(card.getByRole("button", { name: "Open in Review" })).toBeVisible();
  await expect(card.getByRole("button", { name: "Open", exact: true })).toHaveCount(0);
  await card.getByRole("button", { name: "Open in Review" }).click();
  await expect(page.getByRole("tab", { name: /^Files/ })).toHaveAttribute("aria-selected", "true");
});

test("review file preview fills the pane and highlights source", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "fix the name" } },
      {
        type: "tool_call",
        session_id: "s1",
        ts: "2026-01-01T00:00:01Z",
        payload: {
          id: "e1",
          name: "str_replace",
          arguments: JSON.stringify({ path: "src/main.go", old_str: "oldFn", new_str: "newFn" }),
        },
      },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "e1", name: "str_replace", content: "replaced 1 occurrence(s) in src/main.go" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:03Z", payload: { text: "renamed", id: "s1:r1" } },
    ],
  });
  await page.goto("/");
  const card = page.getByTestId("artifact-card").filter({ hasText: "main.go" });
  await expect(card).toBeVisible();
  await card.getByRole("button", { name: "Open in Review" }).click();
  const pane = page.getByTestId("review-files");
  const preview = page.getByTestId("review-file-preview");
  await expect(preview).toBeVisible();
  await expect(page.getByTestId("review-file-tree")).toBeVisible();
  const paneBox = await pane.boundingBox();
  const prevBox = await preview.boundingBox();
  expect(paneBox && prevBox).toBeTruthy();
  expect(prevBox!.height).toBeGreaterThan(paneBox!.height * 0.55);
  expect(prevBox!.width).toBeGreaterThan(240);
  const code = preview.getByTestId("artifact-code");
  await expect(code).toContainText("package main");
  await expect(code).toContainText("func Hello()");
  await expect(code.locator("span[style*='color']").first()).toBeVisible({ timeout: 15_000 });
});

test("pdf preview shows presence loading then the viewer, never source garbage", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    files: [
      { path: "notes.pdf", kind: "file" },
      { path: "src/main.go", kind: "file" },
      { path: "src", kind: "dir" },
    ],
  });
  await page.goto("/");
  await page.getByRole("button", { name: "Toggle review" }).click();
  await page.getByRole("tab", { name: /^Files/ }).click();
  await page.getByTestId("file-tree-notes.pdf").click();
  const preview = page.getByTestId("review-file-preview");
  await expect(preview).toBeVisible();
  await expect(preview.getByTestId("presence-module-loading")).toBeVisible();
  await expect(preview.getByTestId("artifact-code")).toHaveCount(0);
  await expect(preview.locator("iframe")).toBeVisible({ timeout: 15_000 });
  await expect(preview.getByTestId("presence-module-loading")).toHaveCount(0, { timeout: 15_000 });
  await expect(preview.getByTestId("artifact-code")).toHaveCount(0);
});

test("write_file html and str_replace render as previewable artifacts", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "build the page" } },
      {
        type: "tool_call",
        session_id: "s1",
        ts: "2026-01-01T00:00:01Z",
        payload: {
          id: "w1",
          name: "write_file",
          arguments: JSON.stringify({
            path: "web/index.html",
            content: "<!doctype html><html><body><h1>Hello RBAC</h1></body></html>",
          }),
        },
      },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "w1", name: "write_file", content: "wrote web/index.html" } },
      {
        type: "tool_call",
        session_id: "s1",
        ts: "2026-01-01T00:00:03Z",
        payload: {
          id: "e1",
          name: "str_replace",
          arguments: JSON.stringify({ path: "src/main.go", old_str: "oldFn", new_str: "newFn" }),
        },
      },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:04Z", payload: { id: "e1", name: "str_replace", content: "replaced 1 occurrence(s) in src/main.go" } },
    ],
  });
  await page.goto("/");
  await expect(page.getByTestId("artifact-card")).toHaveCount(2);
  await expect(page.getByTestId("html-preview")).toBeVisible();
  const diff = page.getByTestId("artifact-diff");
  await expect(diff).toBeVisible();
  await expect(diff).toContainText("oldFn");
  await expect(diff).toContainText("newFn");
  await expect(page.getByTestId("artifact-card").first()).toContainText("index.html");
});

test("html artifacts open in the review browser pane", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "build the page" } },
      {
        type: "tool_call",
        session_id: "s1",
        ts: "2026-01-01T00:00:01Z",
        payload: {
          id: "w1",
          name: "write_file",
          arguments: JSON.stringify({
            path: "web/index.html",
            content: "<!doctype html><html><body><h1>Hello RBAC</h1></body></html>",
          }),
        },
      },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "w1", name: "write_file", content: "wrote web/index.html" } },
    ],
  });
  await page.goto("/");
  await page.getByTestId("artifact-card").getByRole("button", { name: "Open in Review" }).click();
  await expect(page.getByRole("tab", { name: "Browser" })).toHaveAttribute("aria-selected", "true");
  await expect(page.getByTestId("review-browser")).toBeVisible();
  await expect(page.getByTestId("review-browser").getByTestId("html-preview")).toBeVisible();
  const opened = page.waitForRequest((r) => r.url().includes("/api/open") && r.method() === "POST");
  await page.getByTestId("browser-open-external").click();
  const req = await opened;
  const body = JSON.parse(req.postData() || "{}");
  expect(body.kind).toBe("path");
  expect(String(body.path || "").replace(/\\/g, "/")).toContain("web/index.html");
});

test("review browser follows a live isolated page", async ({ page }) => {
  const gif = "data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==";
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [{ type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "open it" } }],
    browser: {
      live: true,
      url: "https://example.com",
      title: "Example",
      lane: "isolated",
      headed: false,
      screenshot: gif,
      text: "Example Domain",
      log: [{ op: "open", detail: "https://example.com" }],
    },
  });
  await page.goto("/");
  await page.getByRole("button", { name: "Toggle review" }).click();
  await page.getByRole("tab", { name: "Browser" }).click();
  await expect(page.getByTestId("review-browser")).toBeVisible();
  await expect(page.getByTestId("browser-frame")).toBeVisible();
  await expect(page.getByTestId("browser-url")).toContainText("example.com");
  await expect(page.getByTestId("browser-takeover")).toBeVisible();
  await expect(page.getByText("open", { exact: true })).toBeVisible();
  const opened = page.waitForRequest((r) => r.url().includes("/api/open") && r.method() === "POST");
  await page.getByTestId("browser-open-external").click();
  const req = await opened;
  expect(JSON.parse(req.postData() || "{}")).toMatchObject({ kind: "url", path: "https://example.com" });
});

test("write_file of source stays in the process rail without a preview card", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "add main" } },
      {
        type: "tool_call",
        session_id: "s1",
        ts: "2026-01-01T00:00:01Z",
        payload: {
          id: "w1",
          name: "write_file",
          arguments: JSON.stringify({
            path: "src/main.go",
            content: "package main\n\nfunc main() {\n\tprintln(\"ok\")\n}\n",
          }),
        },
      },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:02Z", payload: { id: "w1", name: "write_file", content: "wrote src/main.go" } },
      {
        type: "tool_call",
        session_id: "s1",
        ts: "2026-01-01T00:00:03Z",
        payload: {
          id: "e1",
          name: "str_replace",
          arguments: JSON.stringify({ path: "src/main.go", old_str: "println", new_str: "fmt.Println" }),
        },
      },
      { type: "tool_result", session_id: "s1", ts: "2026-01-01T00:00:04Z", payload: { id: "e1", name: "str_replace", content: "replaced 1 occurrence(s) in src/main.go" } },
    ],
  });
  await page.goto("/");
  await expect(page.getByTestId("artifact-card")).toHaveCount(1);
  await expect(page.getByTestId("artifact-card")).toContainText("main.go");
  await expect(page.getByTestId("artifact-diff")).toBeVisible();
  await expect(page.getByTestId("artifact-diff")).toContainText("println");
  await expect(page.getByTestId("artifact-code")).toHaveCount(0);
  const summary = page.getByTestId("process-summary");
  await expect(summary).toBeVisible();
  await summary.click();
  await expect(page.getByTestId("tool-row").filter({ hasText: "write_file" })).toBeVisible();
});

test("assistant fenced code stays inside the letter", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "show the snippet" } },
      {
        type: "assistant",
        session_id: "s1",
        ts: "2026-01-01T00:00:01Z",
        payload: {
          id: "s1:r1",
          text: "Here:\n\n```go\npackage main\n\nfunc Hello() string {\n\treturn \"yoyo\"\n}\n```\n",
        },
      },
    ],
  });
  await page.goto("/");
  const letter = page.getByTestId("agent-turn");
  const block = letter.locator('[data-streamdown="code-block"]');
  await expect(block).toBeVisible();
  await expect(block).toContainText("func Hello()");
  const blockBox = await block.boundingBox();
  const letterBox = await letter.boundingBox();
  expect(blockBox && letterBox).toBeTruthy();
  expect(blockBox!.width).toBeLessThanOrEqual(letterBox!.width + 1);
  expect(blockBox!.height).toBeGreaterThan(40);
  expect(blockBox!.height).toBeLessThan(280);
});

test("task plan sits above the composer instead of the letter", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "do the work" } },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:01Z", payload: { text: "on it", id: "s1:r1" } },
      {
        type: "tool_call",
        session_id: "s1",
        ts: "2026-01-01T00:00:02Z",
        payload: {
          id: "p1",
          name: "update_plan",
          arguments: JSON.stringify({
            explanation: "Ship the composer chip",
            plan: [
              { step: "Read the shell", status: "complete" },
              { step: "Move the checklist", status: "in_progress" },
              { step: "Cover with a test", status: "pending" },
            ],
          }),
        },
      },
      {
        type: "tool_result",
        session_id: "s1",
        ts: "2026-01-01T00:00:03Z",
        payload: {
          id: "p1",
          name: "update_plan",
          content: "Ship the composer chip\n\n1. [complete] Read the shell\n2. [in_progress] Move the checklist\n3. [pending] Cover with a test\n",
        },
      },
      {
        type: "plan",
        session_id: "s1",
        ts: "2026-01-01T00:00:03Z",
        payload: {
          name: "update_plan",
          id: "p1",
          text: "Ship the composer chip\n\n1. [complete] Read the shell\n2. [in_progress] Move the checklist\n3. [pending] Cover with a test\n",
        },
      },
      { type: "assistant", session_id: "s1", ts: "2026-01-01T00:00:04Z", payload: { text: "working the list", id: "s1:r2" } },
    ],
  });
  await page.goto("/");
  const chip = page.getByTestId("task-plan");
  await expect(chip).toBeVisible();
  await expect(page.getByRole("button", { name: "Show plan" })).toBeVisible();
  await expect(chip).toContainText("Move the checklist");
  await expect(chip).toContainText("1/3");
  await expect(page.getByTestId("artifact-card")).toHaveCount(0);
  await expect(page.getByTestId("process-summary")).toContainText("Updated the plan");
  await expect(chip.getByText("Cover with a test")).toHaveCount(0);
  await expect(page.getByTestId("conversation-column").getByText("Ship the composer chip")).toHaveCount(0);
  await page.getByRole("button", { name: "Show plan" }).click();
  await expect(chip.getByText("Cover with a test")).toBeVisible();
  await page.getByRole("button", { name: "Hide plan" }).click();
  await expect(page.getByRole("button", { name: "Show plan" })).toBeVisible();
  await expect(chip.getByText("Cover with a test")).toHaveCount(0);
});

test("task plan leaves the composer when the next user turn starts", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    events: [
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:00Z", payload: { text: "first" } },
      {
        type: "tool_call",
        session_id: "s1",
        ts: "2026-01-01T00:00:01Z",
        payload: {
          id: "p1",
          name: "update_plan",
          arguments: JSON.stringify({ plan: [{ step: "Old work", status: "in_progress" }] }),
        },
      },
      {
        type: "plan",
        session_id: "s1",
        ts: "2026-01-01T00:00:02Z",
        payload: { name: "update_plan", id: "p1", text: "1. [in_progress] Old work\n" },
      },
      { type: "user", session_id: "s1", ts: "2026-01-01T00:00:10Z", payload: { text: "second" } },
    ],
  });
  await page.goto("/");
  await expect(page.getByTestId("task-plan")).toHaveCount(0);
  await expect(page.getByTestId("conversation-column").getByText("second")).toBeVisible();
});

test("appearance offers light and dark only", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws");
  await page.goto("/");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  await page.getByRole("button", { name: "Appearance" }).click();
  await expect(page.getByRole("button", { name: "Light", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Dark", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "System", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: /Paper|Mist|Slate|Daylight|Night/ })).toHaveCount(0);
  await page.getByRole("button", { name: "Light", exact: true }).click();
  await expect(page.locator("html")).toHaveClass(/light/);
  await expect(page.locator("html")).not.toHaveAttribute("data-palette", /.+/);
  await page.getByRole("button", { name: "Dark", exact: true }).click();
  await expect(page.locator("html")).toHaveClass(/dark/);
  await expect(page.locator("html")).not.toHaveClass(/light/);
});

test("titlebar hides update button until a package is downloaded", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    update: {
      phase: "downloading",
      newer: true,
      downloaded: false,
      percent: 40,
      auto_check: true,
      manifest: { version: "9.9.9" },
      current: { version: "0.4.0" },
    },
  });
  await page.goto("/");
  await expect(page.getByTestId("update-download")).toHaveCount(0);
});

test("titlebar shows install update when a package is ready", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    update: {
      phase: "ready",
      newer: true,
      downloaded: true,
      percent: 100,
      auto_check: true,
      feed: "https://www.modelscope.ai/datasets/yoyo-agent/yoyo/resolve/master/channels/latest.json",
      manifest: { version: "9.9.9" },
      current: { version: "0.4.0" },
    },
  });
  await page.goto("/");
  const btn = page.getByTestId("update-download");
  await expect(btn).toBeVisible();
  await expect(btn).toHaveAttribute("aria-label", /Install Yoyo 9.9.9/);
  await btn.click();
  await expect(page.getByRole("button", { name: "Install and restart" })).toBeVisible();
});

test("advanced diagnostics is not the journal", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws");
  await page.goto("/");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  // 诊断与实验室在开发者一组，默认收起，先点开。
  await page.getByRole("button", { name: "Show developer options", exact: true }).click();
  await page.getByRole("button", { name: "Diagnostics & labs", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Diagnostics", exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Audit log" })).toBeVisible();
  await expect(page.getByTestId("diagnostics-tail")).toContainText("boot");
  await expect(page.getByTestId("journal-tail")).toContainText("checkout");
  await expect(page.getByText("Journal tail. The agent cannot edit this file.")).toHaveCount(0);
});

test("companion surface does not render the workstation", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws");
  await page.goto("/?surface=companion");
  await expect(page.getByTestId("companion-stage")).toBeVisible();
  await expect(page.getByTestId("companion-bubble")).toBeAttached();
  await expect(page.locator(".companion-close")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "New chat", exact: true })).toHaveCount(0);
  await expect(page.getByRole("textbox", { name: "Message" })).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Settings", exact: true })).toHaveCount(0);
  await expect(page.locator("html.companion")).toHaveCount(1);
  await expect(page.locator("html[data-skin-wallpaper]")).toHaveCount(0);
  const pet = page.getByTestId("companion-pet-wrap");
  await expect(pet).toBeVisible();
  await expect(pet).toHaveAttribute("data-context-menu", "yoyo-companion");
  const menuVars = await pet.evaluate((el) => {
    const s = getComputedStyle(el);
    return {
      custom: s.getPropertyValue("--custom-contextmenu").trim(),
      def: s.getPropertyValue("--default-contextmenu").trim(),
    };
  });
  expect(menuVars.custom).toBe("yoyo-companion");
  expect(menuVars.def).toBe("hide");
});

test("subagent sessions stay nested in the parent transcript", async ({ page }) => {
  const parent = "7c6f7b065959a6fa";
  const child = `${parent}--task--abc123`;
  await mockApi(page, "C:/tmp/ws", {
    sessions: [
      { id: parent, title: "PDF extract", workspace: "C:/tmp/ws" },
      { id: child, parent_id: parent, title: "task · explore pdfs", workspace: "C:/tmp/ws" },
    ],
    events: [
      { type: "user", session_id: parent, ts: "2026-01-01T00:00:00Z", payload: { text: "extract the papers" } },
      { type: "subagent", session_id: parent, ts: "2026-01-01T00:00:01Z", payload: { child, prompt: "List PDF files in the workspace", phase: "start", profile: "explore" } },
      { type: "subagent", session_id: parent, ts: "2026-01-01T00:00:05Z", payload: { child, prompt: "List PDF files in the workspace", phase: "complete", profile: "explore", summary: "Found 3 PDFs" } },
      { type: "assistant", session_id: parent, ts: "2026-01-01T00:00:06Z", payload: { text: "I found three papers.", id: "r1" } },
    ],
    trajectories: {
      [child]: [
        { type: "user", session_id: child, ts: "2026-01-01T00:00:01Z", payload: { text: "List PDF files" } },
        { type: "tool_call", session_id: child, ts: "2026-01-01T00:00:02Z", payload: { id: "g1", name: "glob", arguments: "{\"pattern\":\"*.pdf\"}" } },
        { type: "tool_result", session_id: child, ts: "2026-01-01T00:00:03Z", payload: { id: "g1", name: "glob", content: "a.pdf" } },
        { type: "assistant", session_id: child, ts: "2026-01-01T00:00:04Z", payload: { text: "Found 3 PDFs", id: "c1" } },
      ],
    },
  });
  await page.goto("/");
  await expect(page.getByRole("button", { name: /PDF extract/ })).toBeVisible();
  await expect(page.getByRole("button", { name: /task · explore/ })).toHaveCount(0);
  const card = page.getByTestId("subagent-card");
  await expect(card).toBeVisible();
  await expect(card.getByText("List PDF files in the workspace")).toBeVisible();
  await card.click();
  await expect(page.getByTestId("process-group")).toBeVisible();
});

test("pages library opens without an API key", async ({ page }) => {
  await mockApi(page, "");
  await page.goto("/");
  await expect(page.getByRole("dialog", { name: /Set up this workstation/i })).toHaveCount(0);
  await page.getByRole("button", { name: "Pages", exact: true }).click();
  await expect(page.getByTestId("pages-surface")).toBeVisible();
  await expect(page.getByRole("button", { name: "New page" })).toBeVisible();
});

test("companion bubble shows loading while a turn is running", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "live", created_at: "2026-01-01T00:00:00Z" }],
    running: true,
  });
  await page.goto("/?surface=companion");
  await expect(page.getByTestId("companion-bubble")).toHaveAttribute("data-loading", "true");
  await expect(page.getByTestId("companion-bubble")).toHaveClass(/is-loading/);
  await expect(page.locator(".companion-dots")).toBeVisible();
});
