/**
 * 拥有：Buddy 的端到端用例。Buddy 是会话今天栏里的一页，和今天、任务、记忆并排：分组和页签上的数字、安装进度、
 * 就地配置不回显密钥、登录、空状态推荐、装到系统前先看完整命令、自定义 agent、在这台电脑上发现的应用，
 * 以及第一次检测期间先出占位、对话照常能用。任务页上的工人选择题和失败短句也在这里。
 * 不拥有：Buddy 的后端。假后端在 buddy-mock.ts。每条 test 的标题就是它断言什么。
 */

import { expect, test, type Page } from "@playwright/test";
import { YOYO_BUDDY, buddyFixture } from "./buddy-mock";
import { mockApi } from "./mock";

const LOGIN = { methods: [{ id: "claude-login", name: "Log in with Claude", type: "agent" }] };
const CLAUDE = buddyFixture("claude", { name: "Claude Code", vendor: "Anthropic", order: 1, auth: LOGIN });
const CODEX = buddyFixture("codex", {
  name: "Codex",
  vendor: "OpenAI",
  order: 2,
  install: { kind: "system", path: "C:/Users/me/AppData/Roaming/npm/codex-acp.cmd" },
  version: "0.4.1",
  state: "online",
  checkedAt: "2026-11-09T08:00:00Z",
});
const GEMINI = buddyFixture("gemini", {
  name: "Gemini CLI",
  vendor: "Google",
  order: 3,
  install: { kind: "managed", source: "npm", path: "C:/Users/me/AppData/Local/yoyo/agents/gemini" },
  version: "0.9.0",
  state: "needs_config",
  config: { secrets: [{ name: "GEMINI_API_KEY", label: "Gemini API key", hasKey: false }] },
});
const QWEN = buddyFixture("qwen", { name: "Qwen Code", vendor: "Alibaba", order: 4, featured: false });

/** tab 是今天栏里的 Buddy 页签。有要处理的项时后面带数字。 */
function tab(page: Page) {
  return page.getByTestId("work-tab-buddy");
}

/** openBuddy 翻到今天栏里的 Buddy 页，等名单出来。 */
async function openBuddy(page: Page) {
  await page.goto("/");
  await tab(page).click();
  await expect(page.getByTestId("buddy-overview")).toBeVisible();
}

/** rpc 等下一个发往 /api/rpc、方法名是 method 的请求，返回它的参数。 */
async function rpc(page: Page, method: string, act: () => Promise<void>) {
  const sent = page.waitForRequest((r) => r.url().endsWith("/api/rpc") && r.postDataJSON()?.method === method);
  await act();
  return (await sent).postDataJSON().params;
}

test("buddy is a tab beside today, tasks and memory, and the dock is down to six icons", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, CLAUDE, CODEX, GEMINI, QWEN] });
  await page.goto("/");
  // 技能移进了会话的输入框，Dock 里不再有技能图标。
  await expect(page.locator(".rail-dock .glass-icon")).toHaveCount(6);
  await expect(page.locator(".rail-dock").getByRole("button", { name: /^Buddy\b/ })).toHaveCount(0);
  await expect(page.locator(".rail-dock").getByRole("button", { name: /^Skills\b/ })).toHaveCount(0);
  const tabs = page.getByTestId("work-pane").getByRole("tablist").getByRole("tab");
  await expect(tabs).toHaveCount(4);
  await expect(tab(page)).toHaveText(/Buddy\s*1/);
  await openBuddy(page);
  await expect(tab(page)).toHaveAttribute("aria-selected", "true");
  const overview = page.getByTestId("buddy-overview");
  const online = overview.getByRole("region", { name: "Online" });
  await expect(online).toContainText("yoyo");
  await expect(online).toContainText("Codex");
  await expect(overview.getByRole("region", { name: "Needs attention" })).toContainText("Gemini CLI");
  await expect(overview.getByRole("region", { name: "Available" })).toContainText("Claude Code");
  await expect(overview.getByText("Qwen Code")).toHaveCount(0);
  await overview.getByRole("button", { name: "See 1 more" }).click();
  await expect(overview.getByRole("region", { name: "More agents" })).toContainText("Qwen Code");
  // 对话不换页：Buddy 开着的时候中间还是主会话。
  await expect(page.getByTestId("conversation-column")).toBeVisible();
  await expect(page.getByTestId("composer-input")).toBeVisible();
  await page.getByTestId("work-tab-now").click();
  await expect(page.getByTestId("buddy-pane")).toHaveCount(0);
  await expect(page.getByTestId("conversation-column")).toBeVisible();
});

test("installing an agent shows each phase, then asks to sign in", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, CODEX, CLAUDE] });
  await openBuddy(page);
  const params = await rpc(page, "buddy.install", () => page.getByTestId("buddy-row-claude").getByRole("button", { name: "Install", exact: true }).click());
  expect(params).toEqual({ id: "claude", mode: "managed" });
  const status = page.getByTestId("buddy-status-claude");
  await expect(status).toContainText("Preparing Node runtime");
  await expect(status).toContainText("Installing dependencies");
  await expect(status).toContainText("Needs sign-in", { timeout: 10_000 });
  await expect(page.getByTestId("buddy-overview").getByRole("region", { name: "Needs attention" })).toContainText("Claude Code");
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("setup happens in place, sends the key once and never shows it again", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, CODEX, GEMINI] });
  await openBuddy(page);
  await page.getByTestId("buddy-row-gemini").getByRole("button", { name: "Set up", exact: true }).click();
  // 不弹对话框：翻到这一项的详情，要填的东西在最上面。
  await expect(page.getByRole("dialog")).toHaveCount(0);
  const detail = page.getByTestId("buddy-detail");
  const setup = detail.getByTestId("buddy-setup");
  await expect(setup.getByRole("heading", { name: "Set up Gemini CLI" })).toBeVisible();
  await setup.getByTestId("buddy-key-GEMINI_API_KEY").fill("sk-e2e-first-123");
  const first = await rpc(page, "buddy.configure", () => setup.getByRole("button", { name: "Save and check" }).click());
  expect(first.secrets).toEqual({ GEMINI_API_KEY: "sk-e2e-first-123" });
  await expect(page.getByTestId("buddy-detail-status")).toContainText("Online", { timeout: 10_000 });
  await expect(setup).toHaveCount(0);

  const key = detail.getByTestId("buddy-key-GEMINI_API_KEY");
  await expect(key).toHaveValue("");
  await expect(detail.getByTestId("buddy-config").getByText("Saved", { exact: true })).toBeVisible();
  await key.fill("sk-e2e-second-456");
  const second = await rpc(page, "buddy.configure", () => detail.getByTestId("buddy-config").getByRole("button", { name: "Save", exact: true }).click());
  expect(second.secrets).toEqual({ GEMINI_API_KEY: "sk-e2e-second-456" });
  await expect(key).toHaveValue("");
  await expect(detail.getByRole("status").filter({ hasText: "Saved" })).toBeVisible();
  expect(await page.content()).not.toContain("sk-e2e-");
  await page.getByTestId("buddy-back").click();
  await expect(page.getByTestId("buddy-status-gemini")).toContainText("Online");
});

test("sign in sends buddy.login and the agent comes online", async ({ page }) => {
  const claude = { ...CLAUDE, install: { kind: "managed", source: "npm", path: "C:/agents/claude" }, state: "needs_auth" };
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, CODEX, claude] });
  await openBuddy(page);
  const params = await rpc(page, "buddy.login", () => page.getByTestId("buddy-row-claude").getByRole("button", { name: "Sign in", exact: true }).click());
  expect(params.id).toBe("claude");
  await expect(page.getByTestId("buddy-status-claude")).toContainText("Online", { timeout: 10_000 });
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("no external agent shows the welcome card with three picks", async ({ page }) => {
  const codex = buddyFixture("codex", { name: "Codex", order: 2 });
  const gemini = buddyFixture("gemini", { name: "Gemini CLI", order: 3 });
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, CLAUDE, codex, gemini, QWEN] });
  await openBuddy(page);
  const overview = page.getByTestId("buddy-overview");
  await expect(overview.getByText("No agent apps yet")).toBeVisible();
  for (const name of ["Claude Code", "Codex", "Gemini CLI"]) {
    await expect(overview.getByRole("button", { name: `Install ${name}` })).toBeVisible();
  }
  await expect(overview.getByTestId("buddy-row-claude")).toHaveCount(0);
  await expect(tab(page)).toHaveText("Buddy");
  const params = await rpc(page, "buddy.install", () => overview.getByRole("button", { name: "Install Codex" }).click());
  expect(params.id).toBe("codex");
  await expect(overview.getByTestId("buddy-row-codex")).toBeVisible();
});

test("installing to the system asks first and shows the full command", async ({ page }) => {
  const command = "npm install -g @agentclientprotocol/claude-agent-acp";
  const claude = { ...CLAUDE, canManage: false, systemInstall: { available: true, command } };
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, CODEX, claude] });
  let installs = 0;
  page.on("request", (r) => {
    if (r.url().endsWith("/api/rpc") && r.postDataJSON()?.method === "buddy.install") installs++;
  });
  await openBuddy(page);
  await page.getByTestId("buddy-row-claude").getByRole("button", { name: "Install to system", exact: true }).click();
  const confirm = page.getByRole("alertdialog", { name: "Install Claude Code to the system?" });
  await expect(confirm.getByTestId("buddy-command")).toHaveText(command);
  // 人还没点运行，什么都没装。取消之后也一样。
  expect(installs).toBe(0);
  await confirm.getByRole("button", { name: "Cancel" }).click();
  await expect(confirm).toHaveCount(0);
  expect(installs).toBe(0);
  await page.getByTestId("buddy-row-claude").getByRole("button", { name: "Install to system", exact: true }).click();
  const params = await rpc(page, "buddy.install", () => confirm.getByRole("button", { name: "Run it" }).click());
  expect(params).toEqual({ id: "claude", mode: "system" });
  await expect(confirm).toHaveCount(0);
});

test("Buddy detail shows plan remaining only when the agent reported a snapshot", async ({ page }) => {
  const claude = buddyFixture("claude", {
    name: "Claude Code", vendor: "Anthropic", order: 1, state: "online",
    install: { kind: "system", path: "C:/claude" },
    quota: { windows: [{ kind: "session", remaining: 18, resetsAt: "2026-12-21T00:00:00Z" }], tightest: 18 },
  });
  const cursor = buddyFixture("cursor", {
    name: "Cursor", vendor: "Cursor", order: 5, state: "online",
    install: { kind: "system", path: "C:/cursor" },
  });
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, claude, cursor] });
  await openBuddy(page);
  await page.getByTestId("buddy-row-claude").getByRole("button").first().click();
  await expect(page.getByTestId("buddy-quota")).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId("buddy-quota")).toContainText("18%");
  await page.getByTestId("buddy-quota").getByRole("button").click();
  await expect(page.getByTestId("buddy-quota")).toContainText("Resets");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.getByTestId("buddy-back").click();
  await page.getByTestId("buddy-row-cursor").getByRole("button").first().click();
  await expect(page.getByTestId("buddy-detail")).toBeVisible();
  await expect(page.getByTestId("buddy-quota")).toHaveCount(0);
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("a custom agent is added on its own page and opens its detail", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, CODEX] });
  await openBuddy(page);
  await page.getByTestId("buddy-overview").getByRole("button", { name: "Add a custom agent" }).click();
  const form = page.getByTestId("buddy-custom");
  await expect(form.getByRole("heading", { name: "Add a custom agent" })).toBeVisible();
  await form.getByLabel("Name", { exact: true }).fill("My Agent");
  await form.getByLabel("Command", { exact: true }).fill("my-agent");
  await form.getByLabel("Arguments", { exact: true }).fill("--acp");
  const params = await rpc(page, "buddy.add", () => form.getByRole("button", { name: "Add", exact: true }).click());
  expect(params).toEqual({ name: "My Agent", command: "my-agent", args: ["--acp"], env: {} });
  await expect(page.getByTestId("buddy-detail").getByRole("heading", { name: "My Agent" })).toBeVisible();
  await expect(page.getByTestId("buddy-detail-status")).toContainText("Online", { timeout: 10_000 });
});

test("apps already on this computer get their own group: connect a CLI, or see what a desktop app still needs", async ({ page }) => {
  const command = "curl https://cursor.com/install -fsS | bash";
  const claude = buddyFixture("claude", {
    name: "Claude Code", order: 1, cliOnly: true,
    host: { kind: "cli", path: "C:/Users/me/AppData/Roaming/Claude/claude-code/2.1.10/claude.exe", app: "Claude" },
  });
  const cursor = buddyFixture("cursor", {
    name: "Cursor", order: 11, canManage: false, systemInstall: { available: true, command },
    host: { kind: "app", path: "C:/Users/me/AppData/Local/Programs/cursor/Cursor.exe", app: "Cursor" },
  });
  const opencode = buddyFixture("opencode", {
    name: "OpenCode", order: 12, install: { kind: "system", source: "path", path: "C:/Users/me/.opencode/bin/opencode.exe" }, state: "online",
    host: { kind: "acp", path: "C:/Users/me/.opencode/bin/opencode.exe" },
  });
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, claude, cursor, opencode] });
  await openBuddy(page);
  const overview = page.getByTestId("buddy-overview");
  const found = overview.getByRole("region", { name: "Found on this computer" });
  await expect(found.getByTestId("buddy-status-claude")).toHaveText("The Claude desktop app ships its command line. Only the adapter yoyo talks to is missing.");
  await expect(found.getByTestId("buddy-status-cursor")).toContainText("The Cursor desktop app is installed. It does not take tasks itself");
  // 厂商安装器放在 PATH 之外、能直接连的命令已经算装好了，在「在线」里。
  await expect(overview.getByRole("region", { name: "Online" })).toContainText("OpenCode");
  await expect(found).not.toContainText("OpenCode");

  // 只装了桌面应用：要装的是它的命令行，装之前照样先看完整命令。
  await found.getByTestId("buddy-row-cursor").getByRole("button", { name: "Install to system", exact: true }).click();
  const confirm = page.getByRole("alertdialog", { name: "Install Cursor to the system?" });
  await expect(confirm.getByTestId("buddy-command")).toHaveText(command);
  await confirm.getByRole("button", { name: "Cancel" }).click();

  // 详情里写明是在哪找到的。
  await found.getByTestId("buddy-row-claude").getByRole("button").first().click();
  const host = page.getByTestId("buddy-host");
  await expect(host).toContainText("Found inside the Claude desktop app");
  await expect(host).toContainText("claude-code/2.1.10/claude.exe");
  // 已经有命令行的，这一步叫「连接」：装的是 yoyo 托管的适配器。
  const params = await rpc(page, "buddy.install", () => page.getByTestId("buddy-detail").getByRole("button", { name: "Connect", exact: true }).click());
  expect(params).toEqual({ id: "claude", mode: "managed" });
});

test("an adapter can be told not to use the CLI already installed here", async ({ page }) => {
  const claude = buddyFixture("claude", {
    name: "Claude Code", order: 1, install: { kind: "managed", source: "npm", path: "C:/agents/claude" }, state: "online",
    config: { hostCli: { path: "C:/Users/me/.local/bin/claude.exe", on: true } },
  });
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, claude] });
  await openBuddy(page);
  await page.getByTestId("buddy-row-claude").getByRole("button").first().click();
  const config = page.getByTestId("buddy-config");
  const toggle = config.getByTestId("buddy-host-cli");
  await expect(toggle).toHaveAttribute("aria-checked", "true");
  await expect(config).toContainText("C:/Users/me/.local/bin/claude.exe");
  await toggle.click();
  const params = await rpc(page, "buddy.configure", () => config.getByRole("button", { name: "Save", exact: true }).click());
  expect(params).toEqual({ id: "claude", hostCli: false });
});

test("effort appears only when the agent reports levels and stays after save", async ({ page }) => {
  const plain = buddyFixture("plain", {
    name: "Plain", order: 5, install: { kind: "system", path: "C:/plain.cmd" }, state: "online",
  });
  const thinker = buddyFixture("thinker", {
    name: "Thinker", order: 6, install: { kind: "system", path: "C:/thinker.cmd" }, state: "online",
    config: { models: [{ id: "m1", name: "One" }], efforts: [{ id: "low", name: "Low" }, { id: "high", name: "High" }], effort: "low" },
  });
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, plain, thinker] });
  await openBuddy(page);
  await page.getByTestId("buddy-row-plain").getByRole("button").first().click();
  await expect(page.getByTestId("buddy-config").locator("#buddy-effort")).toHaveCount(0);
  await page.getByTestId("buddy-back").click();
  await page.getByTestId("buddy-row-thinker").getByRole("button").first().click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  const effort = page.getByTestId("buddy-config").locator("#buddy-effort");
  await expect(effort).toBeVisible();
  await effort.click();
  await page.getByRole("option", { name: "High" }).click();
  const params = await rpc(page, "buddy.configure", () => page.getByTestId("buddy-config").getByRole("button", { name: "Save", exact: true }).click());
  expect(params).toMatchObject({ id: "thinker", effort: "high" });
  await page.getByTestId("buddy-back").click();
  await page.getByTestId("buddy-row-thinker").getByRole("button").first().click();
  await expect(page.getByTestId("buddy-config").locator("#buddy-effort")).toContainText("High");
});

test("a new featured ACP agent appears in Available and opens the existing detail card", async ({ page }) => {
  const trae = buddyFixture("trae", { name: "Trae", vendor: "ByteDance", order: 19 });
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, CODEX, trae] });
  await openBuddy(page);
  const overview = page.getByTestId("buddy-overview");
  await expect(overview.getByRole("region", { name: "Available" })).toContainText("Trae");
  await overview.getByTestId("buddy-row-trae").getByRole("button").first().click();
  await expect(page.getByTestId("buddy-detail").getByRole("heading", { name: "Trae" })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

/** mockDesk 给任务页假的编排台快照和转录。要挂在 mockApi 之后。 */
async function mockDesk(page: Page, tickets: Record<string, unknown>[], lines: Record<string, unknown>[] = []) {
  await page.route((url) => url.pathname.startsWith("/api/orchestrator"), async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/api/orchestrator") {
      return route.fulfill({
        json: {
          mode: "auto", paused: false, admission: { listedUnaddressed: "explicit", unlistedAddressed: "explicit", unlistedUnaddressed: "ignore" },
          sources: [], tickets, threads: [], queued: [], evals: [], decisions: [], problems: [], rules: [], health: "ok",
          at: new Date().toISOString(), groups: [],
        },
      });
    }
    if (url.pathname === "/api/orchestrator/transcript") return route.fulfill({ json: lines });
    if (url.pathname === "/api/orchestrator/act") return route.fulfill({ json: { ok: true } });
    return route.fulfill({ json: {} });
  });
}

test("a worker choice card stays on the task page until a person picks or skips", async ({ page }) => {
  test.setTimeout(45_000);
  const now = new Date().toISOString();
  const ticket = {
    id: "tkt-9", title: "Pick a path", stage: "working", action: "running", person: false, origin: "desk",
    agent: "codex", live: true, openedAt: now, updatedAt: now, directory: "C:/tmp/ws/.yoyo/tickets/tkt-9",
  };
  const command = JSON.stringify({
    title: "AskUserQuestion",
    hold: true,
    questions: [{ id: "choice", prompt: "Which file should I edit?", options: [{ id: "opt-a", label: "README.md" }, { id: "opt-b", label: "main.go" }] }],
  });
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    buddies: [YOYO_BUDDY, CODEX],
    approvals: [{ id: "ask-9", action: "ask_user", command, path: "", level: "", sessionId: "ticket-tkt-9" }],
  });
  await mockDesk(page, [ticket]);
  await page.goto("/");
  await page.getByTestId("work-tab-tasks").click();
  await page.getByTestId("task-row").filter({ hasText: "Pick a path" }).click();
  const deck = page.getByTestId("ask-deck");
  await expect(deck).toBeVisible({ timeout: 10_000 });
  await expect(deck.getByRole("radio", { name: "README.md" })).toBeVisible();
  await expect(deck.getByRole("radio", { name: "main.go" })).toBeVisible();
  await expect(deck.getByTestId("ask-skip")).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.waitForTimeout(11_000);
  await expect(deck).toBeVisible();
  await expect(deck.getByRole("radio", { name: "README.md" })).toBeVisible();
});

test("ordinary shell approval on a task still offers allow once, this task, and deny", async ({ page }) => {
  const now = new Date().toISOString();
  const ticket = {
    id: "tkt-7", title: "Patch readme", stage: "working", action: "running", person: false, origin: "desk",
    agent: "codex", live: true, openedAt: now, updatedAt: now, directory: "C:/tmp/ws/.yoyo/tickets/tkt-7",
  };
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    buddies: [YOYO_BUDDY, CODEX],
    approvals: [{ id: "sh-7", action: "shell", command: "npm test", path: "", level: "exec", sessionId: "ticket-tkt-7" }],
  });
  await mockDesk(page, [ticket]);
  await page.goto("/");
  await page.getByTestId("work-tab-tasks").click();
  await page.getByTestId("task-row").filter({ hasText: "Patch readme" }).click();
  const card = page.getByTestId("task-approval");
  await expect(card).toBeVisible({ timeout: 10_000 });
  await expect(card.getByRole("button", { name: "Allow once" })).toBeVisible();
  await expect(card.getByRole("button", { name: "Allow for this task" })).toBeVisible();
  await expect(card.getByRole("button", { name: "Deny" })).toBeVisible();
  await expect(page.getByTestId("ask-deck")).toHaveCount(0);
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("task transcript hides worker thinking until Show thinking is on", async ({ page }) => {
  const now = new Date().toISOString();
  const ticket = {
    id: "tkt-6", title: "Read first", stage: "working", action: "running", person: false, origin: "desk",
    agent: "codex", live: false, openedAt: now, updatedAt: now, directory: "C:/tmp/ws/.yoyo/tickets/tkt-6",
  };
  const lines = [
    { id: "u1", role: "user", text: "Read the readme" },
    { id: "r1", role: "reasoning", text: "I should open README.md before editing." },
    { id: "a1", role: "assistant", text: "Opened the readme." },
  ];
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    buddies: [YOYO_BUDDY, CODEX],
    config: { showThinking: false },
  });
  await mockDesk(page, [ticket], lines);
  await page.goto("/");
  await page.getByTestId("work-tab-tasks").click();
  await page.getByTestId("task-row").filter({ hasText: "Read first" }).click();
  await expect(page.getByText("Opened the readme.")).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId("process-group")).toHaveCount(0);
  await expect(page.getByText("I should open README.md before editing.")).toHaveCount(0);

  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    buddies: [YOYO_BUDDY, CODEX],
    config: { showThinking: true },
  });
  await mockDesk(page, [ticket], lines);
  await page.goto("/");
  await page.getByTestId("work-tab-tasks").click();
  await page.getByTestId("task-row").filter({ hasText: "Read first" }).click();
  const process = page.getByTestId("process-group");
  await expect(process).toBeVisible({ timeout: 10_000 });
  await expect(page.getByText("I should open README.md before editing.")).toHaveCount(0);
  await process.getByRole("button").first().click();
  await expect(page.getByText("I should open README.md before editing.")).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("a steer-capable task page offers mid-turn steer and an OpenCode task stays queued", async ({ page }) => {
  const now = new Date().toISOString();
  const steerTicket = {
    id: "tkt-steer", title: "Steer this", stage: "working", action: "running", person: false, origin: "desk",
    agent: "codex", live: true, steer: true, openedAt: now, updatedAt: now, directory: "C:/tmp/ws/.yoyo/tickets/tkt-steer",
  };
  const queueTicket = {
    id: "tkt-queue", title: "Queue this", stage: "working", action: "running", person: false, origin: "desk",
    agent: "opencode", live: true, openedAt: now, updatedAt: now, directory: "C:/tmp/ws/.yoyo/tickets/tkt-queue",
  };
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    buddies: [YOYO_BUDDY, CODEX],
  });
  await mockDesk(page, [steerTicket, queueTicket]);
  await page.goto("/");
  await page.getByTestId("work-tab-tasks").click();
  await page.getByTestId("task-row").filter({ hasText: "Steer this" }).click();
  const enterMode = page.getByRole("button", { name: /Enter (queues|steers)/ });
  await expect(enterMode).toBeVisible({ timeout: 10_000 });
  await enterMode.click();
  await expect(page.getByRole("button", { name: "Enter steers" })).toBeVisible();
  await expect(page.getByPlaceholder("Delivered after its current step")).toHaveCount(0);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.getByRole("button", { name: "Back" }).click();
  await page.getByTestId("task-row").filter({ hasText: "Queue this" }).click();
  await expect(page.getByRole("heading", { name: "Queue this" })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByRole("button", { name: /Enter (queues|steers)/ })).toHaveCount(0);
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("Cursor missing MCP login shows the command in place", async ({ page }) => {
  const cursor = buddyFixture("cursor", {
    name: "Cursor", vendor: "Cursor", order: 5, state: "online",
    install: { kind: "system", path: "C:/cursor-agent" },
    cursorMcp: { servers: ["files"], command: "powershell -NoProfile -Command \"cursor-agent mcp login files\"", dir: "C:/yoyo/buddies/cursor-mcp/cursor/login" },
  });
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, cursor] });
  await openBuddy(page);
  await page.getByTestId("buddy-row-cursor").getByRole("button").first().click();
  await expect(page.getByTestId("buddy-cursor-mcp")).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId("buddy-cursor-mcp")).toContainText("cursor-agent mcp login files");
  await expect(page.getByRole("dialog")).toHaveCount(0);

  const now = new Date().toISOString();
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    buddies: [YOYO_BUDDY, cursor],
  });
  await mockDesk(page, [{
    id: "tkt-cursor", title: "Cursor login", stage: "working", action: "running", person: false, origin: "desk",
    agent: "cursor", live: true, openedAt: now, updatedAt: now, directory: "C:/tmp/ws/.yoyo/tickets/tkt-cursor",
  }]);
  await page.goto("/");
  await page.getByTestId("work-tab-tasks").click();
  await page.getByTestId("task-row").filter({ hasText: "Cursor login" }).click();
  await expect(page.getByTestId("task-cursor-mcp")).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId("task-cursor-mcp")).toContainText("cursor-agent mcp login files");
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("task page shows local ports only when the worker started one", async ({ page }) => {
  const now = new Date().toISOString();
  const withPort = {
    id: "tkt-local", title: "Serve docs", stage: "working", action: "running", person: false, origin: "desk",
    agent: "codex", live: true, openedAt: now, updatedAt: now, directory: "C:/tmp/ws/.yoyo/tickets/tkt-local",
    local: [{ pid: 4242, port: 4173, url: "http://localhost:4173" }],
  };
  const bare = {
    id: "tkt-bare", title: "No server", stage: "working", action: "running", person: false, origin: "desk",
    agent: "codex", live: true, openedAt: now, updatedAt: now, directory: "C:/tmp/ws/.yoyo/tickets/tkt-bare",
  };
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    buddies: [YOYO_BUDDY, CODEX],
  });
  await mockDesk(page, [withPort, bare]);
  await page.goto("/");
  await page.getByTestId("work-tab-tasks").click();
  await page.getByTestId("task-row").filter({ hasText: "Serve docs" }).click();
  await expect(page.getByTestId("task-local")).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId("task-local")).toContainText("http://localhost:4173");
  await expect(page.getByRole("button", { name: "Stop this port" })).toBeVisible();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await page.getByRole("button", { name: "Back" }).click();
  await page.getByTestId("task-row").filter({ hasText: "No server" }).click();
  await expect(page.getByRole("heading", { name: "No server" })).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId("task-local")).toHaveCount(0);
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("a failed external ticket shows the short next step instead of the raw ACP error", async ({ page }) => {
  const now = new Date().toISOString();
  const ticket = {
    id: "tkt-8", title: "Keep going", stage: "person", action: "failed", person: true, origin: "desk",
    agent: "codex", openedAt: now, updatedAt: now,
    assignments: [{ id: "asg-8", state: "failed", agent: "codex", lines: [{ state: "failed", summary: "上下文满了。下一句会新开会话。" }] }],
  };
  await mockApi(page, "C:/tmp/ws", {
    sessions: [{ id: "s1", title: "Demo thread", workspace: "C:/tmp/ws" }],
    buddies: [YOYO_BUDDY, CODEX],
  });
  await mockDesk(page, [ticket]);
  await page.goto("/");
  await page.getByTestId("work-tab-tasks").click();
  await page.getByTestId("task-row").filter({ hasText: "Keep going" }).click();
  const ask = page.getByTestId("task-ask");
  await expect(ask).toBeVisible({ timeout: 10_000 });
  await expect(ask).toContainText("上下文满了。下一句会新开会话。");
  await expect(ask).not.toContainText("Internal error");
  await expect(ask).not.toContainText("-32603");
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("opening Buddy during the first scan shows placeholders and the conversation stays usable", async ({ page }) => {
  await mockApi(page, "C:/tmp/ws", { buddies: [YOYO_BUDDY, CODEX] });
  let scanning = true;
  await page.route("**/api/rpc", async (route) => {
    const body = route.request().postDataJSON();
    if (body?.method !== "buddy.list" || !scanning) return route.fallback();
    await new Promise((done) => setTimeout(done, 800));
    return route.fulfill({ json: { jsonrpc: "2.0", id: body.id ?? 1, result: { buddies: [YOYO_BUDDY], detecting: true } } });
  });
  await page.goto("/");
  await tab(page).click();
  await expect(page.getByTestId("buddy-skeleton")).toBeVisible();
  await expect(page.getByTestId("conversation-column")).toBeVisible();
  await page.getByTestId("work-tab-now").click();
  await expect(page.getByTestId("buddy-skeleton")).toHaveCount(0);
  await tab(page).click();
  await expect(page.getByTestId("buddy-skeleton")).toBeVisible();
  scanning = false;
  await expect(page.getByTestId("buddy-overview").getByRole("region", { name: "Online" })).toContainText("Codex", { timeout: 10_000 });
  await expect(page.getByTestId("buddy-skeleton")).toHaveCount(0);
});
