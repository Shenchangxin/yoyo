/**
 * 拥有：工作栏怎么从工单里分出「现在」和「任务」，任务组在列表和任务组页上怎么排、怎么说，以及晨间简报怎么从资产里审计出来。
 * 不拥有：拉取快照和画页面。那一段在 WorkPane、GroupRow 和 GroupPage。简报不写进对话。
 */

import type { Decision, Group, Rule, Ticket, Trigger } from "./desk-model";

export type StageKey =
  | "queued"
  | "running"
  | "waiting"
  | "ended"
  | "blocked"
  | "failed"
  | "answer"
  | "reviewWait"
  | "delivery"
  | "idle";

/** stageKey 把工单阶段收成一句状态。认不出的进行中算 waiting。 */
export function stageKey(ticket: Pick<Ticket, "stage" | "action">): StageKey {
  if (ticket.stage === "ended") return "ended";
  switch (ticket.action) {
    case "delivery":
      return "delivery";
    case "answer":
      return "answer";
    case "review":
      return "reviewWait";
    case "blocked":
      return "blocked";
    case "failed":
      return "failed";
    case "queued":
      return "queued";
    default:
      break;
  }
  if (ticket.stage === "working") return "running";
  if (ticket.stage === "idle") return "idle";
  return "waiting";
}

/** needsPerson 在这张工单没有人就继续不了时为真。已结束的不算。 */
export function needsPerson(ticket: Pick<Ticket, "person" | "stage">): boolean {
  return !!ticket.person && ticket.stage !== "ended";
}

/** nowTickets 是正在做的，以及正在等人的。已结束的不在这里。 */
export function nowTickets(tickets: Ticket[]): Ticket[] {
  return tickets.filter((ticket) => ticket.stage !== "ended" && (ticket.person || ticket.stage === "working"));
}

/** todayBadge 只计还没看的来信和到期。工单留在任务上，等人或被打断都不算今天的新简报。 */
export function todayBadge(_tickets: Ticket[], incoming: Trigger[], due: Trigger[]): number {
  return incoming.length + due.length;
}

const spoken = new Set(["desk", "github", "feishu"]);

/** visibleIncoming 是还等着人接受的触发。没被点名的邮件和日历不出现在现在。 */
export function visibleIncoming(rows: Trigger[]): Trigger[] {
  return rows.filter((row) => {
    if (!row.queued) return false;
    const quiet = row.source === "mail" || row.source === "calendar";
    if (quiet) return !!row.addressed;
    return !!row.addressed || spoken.has(row.source);
  });
}

/** dueItems 是还在队列里、前后两周内到期、没有点名的日历。点过名的仍走待接受，不在这里重复。更远的不算今天的事。 */
export function dueItems(rows: Trigger[], now = new Date()): Trigger[] {
  return rows.filter((row) => {
    if (!row.queued || row.source !== "calendar" || !row.due || row.addressed) return false;
    const delta = dayDelta(row.due, now);
    return delta !== null && Math.abs(delta) <= 14;
  });
}

/** wouldAccept 是观察模式下本来会接、但没有开工的决定。新的在前，最多六条。 */
export function wouldAccept(rows: Decision[]): Decision[] {
  return rows.filter((row) => row.kind === "ignore" && row.reason === "observed" && !row.dismissed).slice(-6).reverse();
}

export type TaskListFilter = "all" | "open" | "ended" | "scheduled";

/** TicketNames 把编号换成搜索时也要对上的名字。agent 收 agent 编号，group 收任务组编号。 */
export type TicketNames = { agent?: (id: string) => string; group?: (id: string) => string };

/** filterTickets 按筛选和搜索留下工单。搜索也对 agent 名、分工和任务组标题。定时这一档不列工单。 */
export function filterTickets(tickets: Ticket[], filter: TaskListFilter, query = "", names: TicketNames = {}): Ticket[] {
  const q = query.trim().toLowerCase();
  return tickets.filter((ticket) => {
    if (filter === "scheduled") return false;
    if (filter === "open" && ticket.stage === "ended") return false;
    if (filter === "ended" && ticket.stage !== "ended") return false;
    if (!q) return true;
    const agent = ticket.agent ? `${ticket.agent} ${names.agent?.(ticket.agent) ?? ""}` : "";
    const group = ticket.group ? names.group?.(ticket.group) ?? "" : "";
    const blob = `${ticket.title} ${ticket.origin} ${ticket.sender ?? ""} ${ticket.attention ?? ""} ${ticket.role ?? ""} ${agent} ${group}`.toLowerCase();
    return blob.includes(q);
  });
}

/** TaskItem 是任务列表里的一项：一张工单，或者一个任务组连同它的成员。成员按拆分时的顺序。 */
export type TaskItem = { kind: "ticket"; ticket: Ticket } | { kind: "group"; group: Group; members: Ticket[] };

/** groupRows 把工单收成任务列表的项。任务组的成员收进任务组，不再单独成项；其余工单一张一项。成员一张都不在 tickets 里的任务组不列。 */
export function groupRows(tickets: Ticket[], groups: Group[] = []): TaskItem[] {
  const byId = new Map(tickets.map((ticket) => [ticket.id, ticket]));
  const taken = new Set<string>();
  const out: TaskItem[] = [];
  for (const group of groups) {
    const members = (group.tickets ?? []).map((id) => byId.get(id)).filter((ticket): ticket is Ticket => !!ticket);
    if (members.length === 0) continue;
    for (const member of members) taken.add(member.id);
    out.push({ kind: "group", group, members });
  }
  for (const ticket of tickets) {
    if (!taken.has(ticket.id)) out.push({ kind: "ticket", ticket });
  }
  return out;
}

const sectionRank: TaskSection[] = ["person", "working", "idle", "ended"];

/** groupSection 是任务组在列表里的分区：成员里最急的那个。有成员等人就在 person；成员全部结束才算 ended。 */
export function groupSection(members: Pick<Ticket, "stage" | "person">[]): TaskSection {
  let best = sectionRank.length - 1;
  for (const member of members) best = Math.min(best, sectionRank.indexOf(taskSection(member)));
  return sectionRank[best];
}

/** itemSections 把列表项分进四组，每组按最近变化排，新的在前。任务组按它和成员里最近的那次变化算。结束的只留八项。 */
export function itemSections(items: TaskItem[]): Record<TaskSection, TaskItem[]> {
  const out: Record<TaskSection, TaskItem[]> = { person: [], working: [], idle: [], ended: [] };
  const sorted = [...items].sort((a, b) => itemTime(b) - itemTime(a) || itemNumber(b) - itemNumber(a));
  for (const item of sorted) out[item.kind === "group" ? groupSection(item.members) : taskSection(item.ticket)].push(item);
  out.ended = out.ended.slice(0, 8);
  return out;
}

/** filterItems 按搜索留下列表项。任务组有一个成员对上，或标题对上，就整组留下。agentName 把 agent 编号换成名字。 */
export function filterItems(items: TaskItem[], query: string, agentName?: (id: string) => string): TaskItem[] {
  if (!query.trim()) return items;
  const titles = new Map<string, string>();
  for (const item of items) {
    if (item.kind === "group") titles.set(item.group.id, item.group.title);
  }
  const names: TicketNames = { agent: agentName, group: (id) => titles.get(id) ?? "" };
  return items.filter((item) => filterTickets(item.kind === "group" ? item.members : [item.ticket], "all", query, names).length > 0);
}

function itemTime(item: TaskItem): number {
  if (item.kind === "ticket") return Date.parse(item.ticket.updatedAt || "") || 0;
  let at = Date.parse(item.group.updatedAt || "") || 0;
  for (const member of item.members) at = Math.max(at, Date.parse(member.updatedAt || "") || 0);
  return at;
}

function itemNumber(item: TaskItem): number {
  if (item.kind === "ticket") return ticketNumber(item.ticket.id);
  return Math.max(0, ...item.members.map((member) => ticketNumber(member.id)));
}

/** memberDone 在成员已经结束并且做成时为真。merged 也算做成，和 Go 的 completedEnd 一致。 */
export function memberDone(ticket: Pick<Ticket, "stage" | "outcome">): boolean {
  return ticket.stage === "ended" && (ticket.outcome === "completed" || ticket.outcome === "merged");
}

/** groupProgress 是任务组做成了几份、一共几份。 */
export function groupProgress(members: Pick<Ticket, "stage" | "outcome">[]): { done: number; total: number } {
  return { done: members.filter(memberDone).length, total: members.length };
}

/** groupActive 在任务组还在做或在等人决定时为真。列表里这样的任务组默认展开。 */
export function groupActive(state: string): boolean {
  return state === "running" || state === "attention";
}

/** groupTone 是任务组状态点的颜色：要人决定 needs，在做 live，完成 done，有没成的 failed，停下 idle。 */
export function groupTone(state: string): "needs" | "live" | "done" | "failed" | "idle" {
  switch (state) {
    case "attention":
      return "needs";
    case "running":
      return "live";
    case "done":
      return "done";
    case "failed":
      return "failed";
    default:
      return "idle";
  }
}

/** memberTone 是成员的状态点：做成 done，没做成或前置没做成 failed，人停下或在等前置 idle，等人 needs，在做 live。 */
export function memberTone(ticket: Ticket): "needs" | "live" | "done" | "failed" | "idle" {
  const section = taskSection(ticket);
  if (section === "ended") {
    if (memberDone(ticket)) return "done";
    return ticket.outcome === "stopped" ? "idle" : "failed";
  }
  if (ticket.held) return ticket.held === "deps_failed" ? "failed" : "idle";
  if (section === "person") return "needs";
  return section === "working" ? "live" : "idle";
}

/** canPick 为真时对比列上给出「采用这个」：对比还没采用过、没被整组停掉，这一份也没有失败或被停下。还在做的也能采用，其余的会停下。 */
export function canPick(group: Pick<Group, "mode" | "winner" | "state">, ticket: Ticket): boolean {
  if (group.mode !== "compare" || group.winner || group.state === "stopped") return false;
  return ticket.stage !== "ended" || memberDone(ticket);
}

/** topoOrder 把成员按依赖排：前置在前，同一层按拆分时的顺序。depth 是前置链的长度，没有前置的为 0。指向组外的依赖不算，成环的按没有前置算。 */
export function topoOrder(members: Ticket[]): { ticket: Ticket; depth: number }[] {
  const inGroup = new Set(members.map((member) => member.id));
  const depth = new Map<string, number>();
  const out: { ticket: Ticket; depth: number }[] = [];
  const left = [...members];
  while (left.length > 0) {
    const at = left.findIndex((member) => (member.dependsOn ?? []).every((id) => !inGroup.has(id) || depth.has(id)));
    if (at < 0) {
      for (const member of left) out.push({ ticket: member, depth: 0 });
      break;
    }
    const [member] = left.splice(at, 1);
    const deps = (member.dependsOn ?? []).filter((id) => depth.has(id)).map((id) => depth.get(id) ?? 0);
    const level = deps.length ? Math.max(...deps) + 1 : 0;
    depth.set(member.id, level);
    out.push({ ticket: member, depth: level });
  }
  return out;
}

/** memberLabel 是成员给人看的短名：分工，没有时用标题，再没有用编号。 */
export function memberLabel(ticket: Pick<Ticket, "id" | "role" | "title">): string {
  return ticket.role?.trim() || ticket.title?.trim() || ticket.id;
}

/** waitingOn 是 ticket 还在等的同组前置，按 dependsOn 的顺序写成 memberLabel。已经做成的前置不算，组里找不到的写编号。 */
export function waitingOn(ticket: Pick<Ticket, "dependsOn">, members: Ticket[]): string[] {
  const byId = new Map(members.map((member) => [member.id, member]));
  const out: string[] = [];
  for (const id of ticket.dependsOn ?? []) {
    const dep = byId.get(id);
    if (dep && memberDone(dep)) continue;
    out.push(dep ? memberLabel(dep) : id);
  }
  return out;
}

/** retryableMembers 是「重试没成的」要重试的成员：还开着、最后报了 failed 或 blocked、不是挂着等前置的。挂着的成员在前置重做成后会自己放行。 */
export function retryableMembers(members: Ticket[]): Ticket[] {
  return members.filter((member) => member.stage !== "ended" && !member.held && (member.action === "failed" || member.action === "blocked"));
}

/** GroupEvent 是任务组动态里的一条：哪个成员在什么时候报了什么。ask 为真时这一条是它还在等人回答的问题。 */
export type GroupEvent = { ticket: Ticket; at: string; state: string; text: string; ask: boolean };

/** groupActivity 把成员的报告按时间合成一条，新的在前，最多 limit 条。没有时间的旧报告和 pending、running 这类占位不收。 */
export function groupActivity(members: Ticket[], limit = 20): GroupEvent[] {
  const out: GroupEvent[] = [];
  for (const ticket of members) {
    const waiting = ticket.stage !== "ended" && ticket.action === "answer";
    let lastAsk = -1;
    const rows: GroupEvent[] = [];
    for (const step of ticket.assignments ?? []) {
      for (const line of step.lines ?? []) {
        const question = line.question?.trim() || "";
        const text = question || line.summary?.trim() || "";
        if (!line.at || !text || text === "pending" || text === "running") continue;
        if (question) lastAsk = rows.length;
        rows.push({ ticket, at: line.at, state: line.state, text, ask: false });
      }
    }
    if (waiting && lastAsk >= 0) rows[lastAsk].ask = true;
    out.push(...rows);
  }
  out.sort((a, b) => (Date.parse(b.at) || 0) - (Date.parse(a.at) || 0));
  return out.slice(0, limit);
}

/**
 * memberMinutes 是成员做了几分钟，至少记一分钟。从开工算到结束，还没结束时算到 now。
 * 有前置的成员从最后一个前置结束时算起，不算等前置的时间；还挂着的、或时间认不出时为空。
 */
export function memberMinutes(ticket: Ticket, members: Ticket[], now = Date.now()): number | null {
  if (ticket.held) return null;
  let start = Date.parse(ticket.openedAt || "");
  if (!Number.isFinite(start)) return null;
  for (const id of ticket.dependsOn ?? []) {
    const dep = members.find((member) => member.id === id);
    const ended = dep?.stage === "ended" ? Date.parse(dep.updatedAt || "") : NaN;
    if (Number.isFinite(ended) && ended > start) start = ended;
  }
  const end = ticket.stage === "ended" ? Date.parse(ticket.updatedAt || "") : now;
  if (!Number.isFinite(end) || end < start) return null;
  return Math.max(1, Math.round((end - start) / 60000));
}

/** durationLabel 把分钟数写成一句。不到一小时用 minutes（带 {n}），否则用 hours（带 {h} 和 {m}）。 */
export function durationLabel(minutes: number, phrases: { minutes: string; hours: string }): string {
  if (minutes < 60) return fill(phrases.minutes, { n: String(minutes) });
  return fill(phrases.hours, { h: String(Math.floor(minutes / 60)), m: String(minutes % 60) });
}

/** MemberStatus 是主会话任务组卡片上成员那句状态要说的事。waiting 的 on 是还在等的前置，failed 的 reason 是最近一份报告。 */
export type MemberStatus =
  | { kind: "asks" | "needs" | "queued" | "done" | "stopped" | "depsFailed" }
  | { kind: "working"; minutes: number | null }
  | { kind: "waiting"; on: string[] }
  | { kind: "failed"; reason: string };

/**
 * memberStatus 说清成员现在怎样。结束的分做成、停下和没成；挂着的分等前置和前置没完成；
 * 等人的分在问你、没成（报了失败或卡住）和别的要你处理；其余是在做或排队。
 */
export function memberStatus(ticket: Ticket, members: Ticket[], now = Date.now()): MemberStatus {
  if (ticket.stage === "ended") {
    if (memberDone(ticket)) return { kind: "done" };
    if (ticket.outcome === "stopped") return { kind: "stopped" };
    return { kind: "failed", reason: ticketLine(ticket) };
  }
  if (ticket.held === "deps_failed") return { kind: "depsFailed" };
  if (ticket.held) return { kind: "waiting", on: waitingOn(ticket, members) };
  if (ticket.person) {
    if (ticket.action === "answer") return { kind: "asks" };
    if (ticket.action === "failed" || ticket.action === "blocked") return { kind: "failed", reason: ticketLine(ticket) };
    return { kind: "needs" };
  }
  if (ticket.stage === "working" && ticket.action !== "queued") return { kind: "working", minutes: memberMinutes(ticket, members, now) };
  return { kind: "queued" };
}

/** askingMember 是任务组里在等人回答的第一个成员，按依赖顺序找。没有时为空。 */
export function askingMember(members: Ticket[]): Ticket | undefined {
  return topoOrder(members).map((row) => row.ticket).find((ticket) => ticket.stage !== "ended" && !ticket.held && ticket.person && ticket.action === "answer");
}

/** manuscriptNames 从正文里认出可打开的文件名。不读文件。 */
export function manuscriptNames(text: string): string[] {
  const found = text.match(/[^\s"'<>|]+?\.(?:csv|xlsx|xls|docx|doc|pdf|md|txt|pptx|png|jpe?g)/gi) ?? [];
  const names: string[] = [];
  const seen = new Set<string>();
  for (const raw of found) {
    const name = raw.split(/[/\\]/).pop() || raw;
    const key = name.toLowerCase();
    if (!name || name.length > 80 || seen.has(key)) continue;
    seen.add(key);
    names.push(name);
    if (names.length >= 4) break;
  }
  return names;
}

/** runningCount 是正在做的工单。等人、空闲和已结束不进任务标题上的数字。 */
export function runningCount(tickets: Ticket[]): number {
  return tickets.filter((ticket) => ticket.stage === "working").length;
}

/** taskGroups 把还开着的和最近结束的分开。两组都按最近变化排，新的在前。结束的只留八张。 */
export function taskGroups(tickets: Ticket[]): { open: Ticket[]; ended: Ticket[] } {
  const sorted = [...tickets].sort(byRecent);
  return {
    open: sorted.filter((ticket) => ticket.stage !== "ended"),
    ended: sorted.filter((ticket) => ticket.stage === "ended").slice(0, 8),
  };
}

export type TaskSection = "person" | "working" | "idle" | "ended";

/** taskSection 说清一张工单在等谁。等人在前，然后是正在做、停着、已经结束。四组互不重叠。 */
export function taskSection(ticket: Pick<Ticket, "stage" | "person">): TaskSection {
  if (ticket.stage === "ended") return "ended";
  if (ticket.person) return "person";
  if (ticket.stage === "working") return "working";
  return "idle";
}

/** taskSections 把工单分进四组，每组按最近变化排，新的在前。结束的只留八张。 */
export function taskSections(tickets: Ticket[]): Record<TaskSection, Ticket[]> {
  const out: Record<TaskSection, Ticket[]> = { person: [], working: [], idle: [], ended: [] };
  for (const ticket of [...tickets].sort(byRecent)) out[taskSection(ticket)].push(ticket);
  out.ended = out.ended.slice(0, 8);
  return out;
}

/** tasksBadge 是任务标签上的数字。有工单等你时报等你的张数，person 为真；否则报正在做的张数。 */
export function tasksBadge(tickets: Ticket[]): { count: number; person: boolean } {
  const person = tickets.filter(needsPerson).length;
  if (person > 0) return { count: person, person: true };
  return { count: runningCount(tickets), person: false };
}

/** ticketLine 是工单名下面那一句。在等回答时是那个问题，其余是最近一份给人看的报告。报告还没写上时，用工人日志里最近一句。 */
export function ticketLine(ticket: Ticket): string {
  if (ticket.stage !== "ended" && ticket.action === "answer" && ticket.attention?.trim()) return firstLine(ticket.attention);
  if (ticket.deliveryError?.trim() && ticket.stage !== "ended") return firstLine(ticket.deliveryError);
  const steps = ticket.assignments ?? [];
  for (let i = steps.length - 1; i >= 0; i--) {
    const lines = steps[i].lines ?? [];
    for (let j = lines.length - 1; j >= 0; j--) {
      const text = lines[j].question?.trim() || lines[j].summary?.trim() || "";
      if (text && text !== "pending" && text !== "running") return firstLine(text);
    }
    const summary = steps[i].summary?.trim() || "";
    if (summary) return firstLine(summary);
  }
  return firstLine(ticket.progress || "");
}

/** ticketNumber 取出 tkt- 后面的序号。认不出时为 0。 */
export function ticketNumber(id: string): number {
  const matched = /^tkt-(\d+)$/.exec(id.trim());
  return matched ? Number(matched[1]) : 0;
}

function byRecent(a: Ticket, b: Ticket): number {
  const at = Date.parse(a.updatedAt || "") || 0;
  const bt = Date.parse(b.updatedAt || "") || 0;
  if (at !== bt) return bt - at;
  return ticketNumber(b.id) - ticketNumber(a.id);
}

function firstLine(text: string): string {
  const line = text.trim().split(/\r?\n/).find((part) => part.trim())?.trim() || "";
  return line.length > 96 ? `${line.slice(0, 95)}…` : line;
}

const briefTitle = /简报|brief/i;

/** latestBrief 是最近一张标题像简报的工单。没有时为空。 */
export function latestBrief(tickets: Ticket[]): Ticket | undefined {
  for (let i = tickets.length - 1; i >= 0; i--) {
    if (briefTitle.test(tickets[i].title || "")) return tickets[i];
  }
  return undefined;
}

/** suggestedRuleIds 是可以写成规则的定时简报。已经有的编号不再推荐。 */
export const suggestedRuleIds = [
  "daily-brief",
  "waiting-reply",
  "meeting-prep",
  "weekly-status",
  "deadline-watch",
  "mentioned-mail",
] as const;

/** unseenSuggestions 去掉 ids 里已经写过的推荐。 */
export function unseenSuggestions(ids: string[]): string[] {
  const have = new Set(ids);
  return suggestedRuleIds.filter((id) => !have.has(id));
}

export type BriefItem = {
  title: string;
  detail: string;
  tone?: string;
};

/** ParsedNote 是从一段文字里认出的条目。晨间简报本身不走这条。 */
export type ParsedNote = {
  title: string;
  lede: string;
  items: BriefItem[];
  insightTitle: string;
  insight: string;
};

export type BriefChoice = { id: string; title: string; detail: string };

export type BriefStat = { label: string; value: string };

/** BriefLayout 决定一张卡怎么排。letter 是手上有的和还没有的，rows 是几条线，stats 是数得出来的数量。 */
export type BriefLayout = "checks" | "compare" | "evidence" | "chips" | "plain" | "letter" | "rows" | "stats";

/** BriefRef 是一张卡依据的一条材料。kind 取 ticket、date、line、memory。target 是打开它用的编号。 */
export type BriefRef = { id: string; kind: string; label: string; target?: string };

/** BriefCard 是简报里的一张决定。task 和 alt 是点按钮后放进输入框的任务，不直接发出。refs 是这张卡依据的材料。 */
export type BriefCard = {
  id: string;
  kicker: string;
  title: string;
  lede: string;
  items: BriefItem[];
  choices: BriefChoice[];
  primary: string;
  secondary: string;
  task?: string;
  alt?: string;
  layout?: BriefLayout;
  mark?: string;
  leftLabel?: string;
  rightLabel?: string;
  note?: string;
  stats?: BriefStat[];
  refs?: BriefRef[];
  /** tidy 非空时这是一张记忆整理建议卡，值是建议编号：「对」「不对」直接交给 memoryTidy，不放进输入框。 */
  tidy?: string;
};

/** quietBrief 是确实没有值得写的事时的那封信。没核对的来源写出来，不用空列表假装今天没有事。 */
export function quietBrief(labels: { kicker: string; title: string; lede: string; unchecked: string }, unchecked: string[]): MorningBrief {
  const names = unchecked.filter(Boolean);
  const sep = /[\u4e00-\u9fff]/.test(labels.title) ? "、" : ", ";
  return {
    cards: [{
      id: "quiet",
      layout: "plain",
      kicker: labels.kicker,
      title: labels.title,
      lede: labels.lede,
      items: [],
      choices: [],
      primary: "",
      secondary: "",
      note: names.length ? fill(labels.unchecked, { names: names.join(sep) }) : undefined,
    }],
    picked: {},
    woven: true,
    summary: spokenJoin([labels.title, labels.lede].map((part) => part.trim()).filter(Boolean), labels.title),
  };
}

/** refStatus 是依据里那张工单现在的样子。工单已经结束时返回 ended，还开着返回空串。认不出时为空。 */
export function refStatus(ref: BriefRef, tickets: Pick<Ticket, "id" | "stage">[]): "ended" | "" {
  if (ref.kind !== "ticket" || !ref.target) return "";
  return tickets.find((ticket) => ticket.id === ref.target)?.stage === "ended" ? "ended" : "";
}

/** MorningBrief 是一叠卡。picked 只记住点过哪一个按钮。summary 是给耳朵听的短汇报。 */
export type MorningBrief = {
  cards: BriefCard[];
  picked: Record<string, string>;
  welcome?: boolean;
  woven?: boolean;
  summary?: string;
};

/** BRIEF_VERSION 只标记现在的写法。同一天已经写下的简报不因版本变化重写。 */
export const BRIEF_VERSION = 4;

/** BriefPrefs 是晨间和晚间简报的开关和时间。范围不在这里选。 */
export type BriefPrefs = {
  morningOn: boolean;
  morningAt: string;
  eveningOn: boolean;
  eveningAt: string;
};

export type BriefSlot = "morning" | "evening";

export const BRIEF_PREFS_KEY = "yoyo.brief-prefs";
export const EVENING_BRIEF_KEY = "yoyo.evening-brief";

/** defaultBriefPrefs 早上 8:30、晚上 21:30 都开着。 */
export function defaultBriefPrefs(): BriefPrefs {
  return { morningOn: true, morningAt: "08:30", eveningOn: true, eveningAt: "21:30" };
}

/** parseBriefPrefs 读偏好。缺字段时用默认。旧的盯办范围直接丢掉。 */
export function parseBriefPrefs(raw: string | null): BriefPrefs {
  const base = defaultBriefPrefs();
  if (!raw) return base;
  try {
    const body = JSON.parse(raw) as Partial<BriefPrefs>;
    return {
      morningOn: typeof body.morningOn === "boolean" ? body.morningOn : base.morningOn,
      morningAt: typeof body.morningAt === "string" && /^\d{2}:\d{2}$/.test(body.morningAt) ? body.morningAt : base.morningAt,
      eveningOn: typeof body.eveningOn === "boolean" ? body.eveningOn : base.eveningOn,
      eveningAt: typeof body.eveningAt === "string" && /^\d{2}:\d{2}$/.test(body.eveningAt) ? body.eveningAt : base.eveningAt,
    };
  } catch {
    return base;
  }
}

/** briefDue 在早晨开着、而且本地时间已经到点时为真。到点不等于打开应用时就要生成。 */
export function briefDue(prefs: BriefPrefs, now = new Date()): boolean {
  return slotDue(prefs, "morning", now);
}

/** visibleSlot 是此刻该读的那一档。没到晚上就读早晨那封，不等时钟到点才有信。 */
export function visibleSlot(prefs: BriefPrefs, now = new Date()): BriefSlot {
  return slotDue(prefs, "evening", now) ? "evening" : "morning";
}

/** slotDue 看这一档开着没有，以及本地时间过了没有。 */
export function slotDue(prefs: BriefPrefs, slot: BriefSlot, now = new Date()): boolean {
  const at = slotMinute(prefs, slot);
  if (at == null) return false;
  return clockMinute(now) >= at;
}

/** clockMinute 是本地时钟的分钟数，从午夜算起。 */
export function clockMinute(now = new Date()): number {
  return now.getHours() * 60 + now.getMinutes();
}

/** slotsCrossed 只在已经看着钟、并且这一小段里跨过设定分钟时返回那一档。
 *  第一次观察和隔了太久的补跑都不算，避免一打开就把错过的简报补上。 */
export function slotsCrossed(prefs: BriefPrefs, prevMinute: number, nowMinute: number): BriefSlot[] {
  if (prevMinute < 0) return [];
  let gap = nowMinute - prevMinute;
  if (gap < 0) gap += 24 * 60;
  if (gap <= 0 || gap > 3) return [];
  const out: BriefSlot[] = [];
  for (const slot of ["morning", "evening"] as BriefSlot[]) {
    const at = slotMinute(prefs, slot);
    if (at == null) continue;
    const hit = prevMinute < nowMinute ? at > prevMinute && at <= nowMinute : at > prevMinute || at <= nowMinute;
    if (hit) out.push(slot);
  }
  return out;
}

/** offerSlot 是当前时段可以点开的那一档。上午给晨间，晚间给晚间，其余时间不提供。 */
export function offerSlot(prefs: BriefPrefs, now = new Date()): BriefSlot | null {
  const hour = now.getHours();
  if (hour >= 5 && hour < 12) return slotMinute(prefs, "morning") == null ? null : "morning";
  const at = slotMinute(prefs, "evening");
  if (at == null) return null;
  if (hour >= 18 || (hour >= 12 && clockMinute(now) >= at)) return "evening";
  return null;
}

/** compareEditions 同一天晚间在晨间上面，更晚的日期在上面。不按写成时间排。 */
export function compareEditions(a: { day: string; slot: BriefSlot; at: string }, b: { day: string; slot: BriefSlot; at: string }): number {
  if (a.day !== b.day) return a.day < b.day ? 1 : -1;
  const rank = (slot: BriefSlot) => (slot === "evening" ? 0 : 1);
  if (rank(a.slot) !== rank(b.slot)) return rank(a.slot) - rank(b.slot);
  return (Date.parse(b.at) || 0) - (Date.parse(a.at) || 0);
}

function slotMinute(prefs: BriefPrefs, slot: BriefSlot): number | null {
  const on = slot === "evening" ? prefs.eveningOn : prefs.morningOn;
  if (!on) return null;
  const at = slot === "evening" ? prefs.eveningAt : prefs.morningAt;
  const [hour, minute] = at.split(":").map((part) => Number(part));
  if (!Number.isFinite(hour) || !Number.isFinite(minute)) return null;
  return hour * 60 + minute;
}

/** briefStorageKey 早晨和晚上各存一份。 */
export function briefStorageKey(slot: BriefSlot): string {
  return slot === "evening" ? EVENING_BRIEF_KEY : MORNING_BRIEF_KEY;
}

const itemLine = /^[\s>*\-·]*[\d.、]*\s*([^：:\n]{2,18})[：:]\s*(\S.{1,120})$/;

/** composeBrief 从正文里收出一张简报。优先认 json 代码块，否则认「标题：说明」的行。不够两项时为空。 */
export function composeBrief(text: string): ParsedNote | null {
  const parsed = briefFromJson(text);
  if (parsed) return parsed;
  const items: BriefItem[] = [];
  const rest: string[] = [];
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    if (!line) continue;
    const matched = line.match(itemLine);
    const title = matched?.[1]?.replace(/^[\d.、]+\s*/, "").trim() || "";
    const detail = matched?.[2]?.trim() || "";
    if (matched && items.length < 6 && title && detail && !title.includes("http")) {
      items.push({ title, detail });
      continue;
    }
    if (line.length >= 6) rest.push(line);
  }
  if (items.length < 2) return null;
  const lede = rest[0]?.slice(0, 96) || "";
  const insight = rest.length > 1 ? rest[rest.length - 1].slice(0, 140) : "";
  return { title: "", lede, items, insightTitle: "", insight };
}

function briefFromJson(text: string): ParsedNote | null {
  const fenced = text.match(/```json\s*([\s\S]*?)```/i);
  let raw = fenced?.[1]?.trim() || "";
  if (!raw) {
    const start = text.indexOf("{");
    const end = text.lastIndexOf("}");
    if (start < 0 || end <= start || !text.slice(start, end + 1).includes("\"items\"")) return null;
    raw = text.slice(start, end + 1);
  }
  try {
    const body = JSON.parse(raw) as {
      title?: unknown; lede?: unknown; insightTitle?: unknown; insight?: unknown;
      items?: { title?: unknown; detail?: unknown }[];
    };
    const items = (body.items || [])
      .map((item) => ({ title: String(item.title || "").trim(), detail: String(item.detail || "").trim() }))
      .filter((item) => item.title && item.detail)
      .slice(0, 6);
    if (items.length < 2) return null;
    return {
      title: String(body.title || "").trim(),
      lede: String(body.lede || "").trim(),
      items,
      insightTitle: String(body.insightTitle || "").trim(),
      insight: String(body.insight || "").trim(),
    };
  } catch {
    return null;
  }
}

export type BriefMemory = { kind: string; text: string; staging?: boolean; source?: string };
export type BriefSource = { name: string; state: string };
export type BriefPoint = { name: string; kind: string };

/** BriefPhrases 是简报审计用的句子。界面按当前语言填进来。 */
export type BriefPhrases = {
  dueTitle: string;
  personTitle: string;
  stuckTitle: string;
  quietTitle: string;
  lede: string;
  quietLede: string;
  insightTitle: string;
  insight: string;
  rules: string;
  overdue: string;
  dueToday: string;
  dueSoon: string;
  waiting: string;
  blocked: string;
  failed: string;
  observed: string;
  source: string;
  profile: string;
  project: string;
  episodic: string;
  semantic: string;
  poiTitle: string;
  poiLede: string;
  aroundTitle: string;
  aroundLede: string;
  aroundEmpty: string;
  aroundEmptyDetail: string;
  appSeen: string;
  traceSeen: string;
  statApps: string;
  statTraces: string;
  statOpen: string;
  statDated: string;
  open: string;
  nothing: string;
  nothingDetail: string;
  keep: string;
  hold: string;
  directionTitle: string;
  directionLede: string;
  useChoice: string;
  keepAll: string;
  keptTitle: string;
  keptLede: string;
  useMemory: string;
  skipMemory: string;
  afterTitle: string;
  afterLede: string;
  lookFirst: string;
  leaveAll: string;
  watchTitle: string;
  watchLede: string;
  watchDue: string;
  watchWait: string;
  watchOpen: string;
  watchMemory: string;
  saveWatch: string;
  leaveWatch: string;
  situationKicker: string;
  emptyKicker: string;
  gateKicker: string;
  gateTitle: string;
  gateLede: string;
  gatePrimary: string;
  gateSecondary: string;
  gateTask: string;
  gateOne: string;
  splitKicker: string;
  splitTitle: string;
  splitLede: string;
  splitPrimary: string;
  splitTask: string;
  memoryKicker: string;
  memoryTitle: string;
  memoryLede: string;
  memoryPrimary: string;
  memorySecondary: string;
  memoryTask: string;
  memoryOne: string;
  aroundKicker: string;
  aroundPrimary: string;
  aroundSecondary: string;
  aroundTask: string;
  aroundOne: string;
  nextTitle: string;
  nextPrimary: string;
  nextTask: string;
  quietPrimary: string;
  quietTask: string;
  countLabel: string;
  letterKicker: string;
  letterKickerToday: string;
  letterHello: string;
  letterHelloBare: string;
  letterLede: string;
  letterLedeToday: string;
  letterKnown: string;
  letterMissing: string;
  letterLines: string;
  letterIdentity: string;
  letterHost: string;
  letterOs: string;
  letterGit: string;
  letterApps: string;
  letterHours: string;
  letterNoMail: string;
  letterNoMailDetail: string;
  letterNoPlan: string;
  letterNoPlanDetail: string;
  linesKicker: string;
  linesTitle: string;
  linesLede: string;
  lineMoving: string;
  lineStalled: string;
  lineQuiet: string;
  linesPrimary: string;
  linesTask: string;
  doneKicker: string;
  doneTitle: string;
  doneLede: string;
  doneMark: string;
  doneFinished: string;
  doneEmpty: string;
  donePrimary: string;
  doneAlt: string;
  doneTask: string;
  placeKicker: string;
  placeTitle: string;
  placeLede: string;
  placeLeft: string;
  placeRight: string;
  placeNone: string;
  placePrimary: string;
  placeTask: string;
  toolKicker: string;
  toolTitle: string;
  toolLede: string;
  toolProjects: string;
  toolApps: string;
  toolDownloads: string;
  toolTraces: string;
  toolPrimary: string;
  toolTask: string;
  pauseKicker: string;
  pauseTitle: string;
  pauseLede: string;
  pauseGo: string;
  pauseGoDetail: string;
  pauseStop: string;
  pauseStopDetail: string;
  pauseNote: string;
};

/** DeskCensus 是本机清点。只有名字、状态和数量，没有文件正文。 */
export type DeskCensus = {
  user?: string;
  host?: string;
  os?: string;
  git?: string;
  hours?: string;
  weekday?: boolean;
  appNames?: string[];
  lines?: { id?: string; name: string; state?: string; evidence?: string; when?: string }[];
  finished?: { name: string; line?: string; kind?: string }[];
  empty?: { name: string; line?: string; kind?: string }[];
  place?: { name: string; line?: string; kind?: string }[];
  archive?: { name: string; line?: string; kind?: string }[];
  projects?: number;
  downloads?: number;
  apps?: number;
  traces?: number;
};

export const MORNING_BRIEF_KEY = "yoyo.morning-brief";

/** briefDay 是本地日期。过了零点才算新的一天。 */
export function briefDay(now = new Date()): string {
  const month = String(now.getMonth() + 1).padStart(2, "0");
  const day = String(now.getDate()).padStart(2, "0");
  return `${now.getFullYear()}-${month}-${day}`;
}

/** parseStoredBrief 只认同一天存下的简报。过期或没有卡片时为空。版本不一致也留着，避免到点之后又重写一封。 */
export function parseStoredBrief(raw: string | null, day: string): MorningBrief | null {
  if (!raw) return null;
  try {
    const body = JSON.parse(raw) as { v?: unknown; day?: unknown; brief?: MorningBrief };
    if (body.day !== day || !body.brief || !Array.isArray(body.brief.cards) || body.brief.cards.length < 1) return null;
    const picked = body.brief.picked && typeof body.brief.picked === "object" ? body.brief.picked : {};
    const summary = typeof body.brief.summary === "string" ? body.brief.summary.trim() : "";
    return { cards: body.brief.cards, picked, welcome: body.brief.welcome === true, woven: body.brief.woven === true, ...(summary ? { summary } : {}) };
  } catch {
    return null;
  }
}

/** serializeStoredBrief 把当天的简报收成一行。 */
export function serializeStoredBrief(day: string, brief: MorningBrief): string {
  return JSON.stringify({ v: BRIEF_VERSION, day, brief });
}

/** spokenBrief 是语音条要念的那一句。新简报用生成时写下的短汇报，旧简报用前几张卡的判断。 */
export function spokenBrief(brief: MorningBrief | null | undefined): string {
  if (!brief) return "";
  const saved = brief.summary?.replace(/\s+/g, " ").trim() || "";
  if (saved) return clipSpoken(saved);
  const parts = brief.cards.slice(0, 3).map((card) => {
    const title = card.title?.trim() || "";
    const lede = card.lede?.trim() || "";
    if (title && lede) return spokenJoin([title, lede], title);
    return title || lede;
  }).filter(Boolean);
  return clipSpoken(spokenJoin(parts, parts[0] || ""));
}

function spokenJoin(parts: string[], sample: string): string {
  const sep = /[\u4e00-\u9fff]/.test(sample) ? "。" : ". ";
  return parts.filter(Boolean).join(sep);
}

function clipSpoken(text: string): string {
  const chars = Array.from(text);
  return chars.length > 200 ? chars.slice(0, 200).join("") : text;
}

/** briefPrompt 是点某个按钮后放进输入框的文字。旧卡没有写好的任务时，用标题和条目拼一条。 */
export function briefPrompt(card: BriefCard, which: "primary" | "secondary"): string {
  const stored = which === "primary" ? card.task : card.alt;
  if (stored?.trim()) return stored.trim();
  const label = which === "primary" ? card.primary : card.secondary;
  const body = card.items.map((item) => item.detail ? `${item.title}：${item.detail}` : item.title).join("\n");
  return [card.title, card.lede, body, label].filter(Boolean).join("\n");
}

type Finding = { rank: number; order: number; title: string; detail: string; bucket: "due" | "wait" | "stuck" | "other" };

/** auditBrief 按时效审计资产。过期先于今天，今天先于等人，等人先于卡住。不读对话。 */
export function auditBrief(input: {
  tickets?: Ticket[];
  queued?: Trigger[];
  decisions?: Decision[];
  rules?: Rule[];
  memory?: BriefMemory[];
  sources?: BriefSource[];
  points?: BriefPoint[];
  census?: DeskCensus;
  welcome?: boolean;
  now?: Date;
}, phrases: BriefPhrases): MorningBrief {
  const now = input.now ?? new Date();
  const findings: Finding[] = [];
  let order = 0;
  const push = (rank: number, bucket: Finding["bucket"], title: string, detail: string) => {
    const name = clip(title, 18);
    const body = clip(detail, 120);
    if (!name || !body) return;
    findings.push({ rank, order: order++, title: name, detail: body, bucket });
  };
  for (const row of input.queued ?? []) {
    if (!row.queued || row.source !== "calendar" || !row.due) continue;
    const delta = dayDelta(row.due, now);
    if (delta === null || delta > 14) continue;
    const when = delta < 0 ? phrases.overdue : delta === 0 ? phrases.dueToday : phrases.dueSoon;
    const rank = delta < 0 ? 0 : delta === 0 ? 1 : 2;
    push(rank, "due", row.text || row.id, when);
  }
  for (const ticket of input.tickets ?? []) {
    if (ticket.stage === "ended") continue;
    const summary = ticket.assignments?.slice(-1)[0]?.summary || "";
    const aside = summary && summary !== (ticket.title || ticket.id) ? clip(summary, 80) : "";
    if (needsPerson(ticket)) {
      push(3, "wait", ticket.title || ticket.id, aside || phrases.waiting);
      continue;
    }
    if (ticket.action === "blocked") push(4, "stuck", ticket.title || ticket.id, aside || phrases.blocked);
    else if (ticket.action === "failed") push(4, "stuck", ticket.title || ticket.id, aside || phrases.failed);
  }
  const byTrigger = new Map((input.queued ?? []).map((row) => [row.id, row]));
  for (const decision of wouldAccept(input.decisions ?? [])) {
    const text = byTrigger.get(decision.triggerId)?.text || decision.thread || "";
    if (!text) continue;
    push(5, "other", text, phrases.observed);
  }
  for (const source of input.sources ?? []) {
    if (source.state !== "error" || !source.name) continue;
    push(4, "stuck", source.name, phrases.source);
  }
  findings.sort((a, b) => a.rank - b.rank || a.order - b.order);
  const seen = new Set<string>();
  const shown = findings.filter((item) => {
    if (seen.has(item.title)) return false;
    seen.add(item.title);
    return true;
  }).slice(0, 6);
  const items = shown.map((item) => ({ title: item.title, detail: item.detail }));
  const cards: BriefCard[] = [];
  const desk = deskCards(input.census, !!input.welcome, shown.some((item) => item.bucket === "due"), items.length > 0, phrases, input.memory);
  const letter = desk.find((card) => card.id === "letter");
  if (letter) cards.push(letter);
  if (items.length > 0) {
    const listed = itemLines(items);
    cards.push({
      id: "situation",
      layout: "checks",
      kicker: `${phrases.gateKicker} · ${briefDay(now)}`,
      title: fill(phrases.gateTitle, { n: String(items.length) }),
      lede: phrases.gateLede,
      items,
      choices: [],
      primary: fill(phrases.gatePrimary, { n: String(items.length) }),
      secondary: phrases.gateSecondary,
      task: fill(phrases.gateTask, { items: listed }),
      alt: fill(phrases.gateOne, { title: items[0].title, detail: items[0].detail }),
      mark: fill(phrases.countLabel, { n: String(items.length) }),
    });
  }
  for (const card of desk) {
    if (card.id !== "letter" && card.id !== "pause") cards.push(card);
  }
  const openTickets = (input.tickets ?? []).filter((ticket) => ticket.stage !== "ended" && !needsPerson(ticket) && ticket.action !== "blocked" && ticket.action !== "failed");
  const named = new Set(items.map((item) => item.title));
  const fresh = openTickets.filter((ticket) => !named.has(clip(ticket.title || ticket.id, 18)));
  const pair = (fresh.length >= 2 ? fresh : openTickets).slice(0, 2);
  if (pair.length >= 2 && fresh.length >= 2) {
    const left = workChoice(pair[0], phrases);
    const right = workChoice(pair[1], phrases);
    cards.push({
      id: "direction",
      layout: "compare",
      kicker: phrases.splitKicker,
      title: phrases.splitTitle,
      lede: phrases.splitLede,
      items: [],
      choices: [left, right],
      primary: fill(phrases.splitPrimary, { title: left.title }),
      secondary: fill(phrases.splitPrimary, { title: right.title }),
      task: fill(phrases.splitTask, { title: left.title, detail: left.detail }),
      alt: fill(phrases.splitTask, { title: right.title, detail: right.detail }),
    });
  } else if (fresh.length === 1) {
    const only = workChoice(fresh[0], phrases);
    cards.push({
      id: "next",
      layout: "evidence",
      kicker: phrases.splitKicker,
      title: phrases.nextTitle,
      lede: phrases.splitLede,
      items: [{ title: only.title, detail: only.detail }],
      choices: [],
      primary: fill(phrases.nextPrimary, { title: only.title }),
      secondary: "",
      task: fill(phrases.nextTask, { title: only.title, detail: only.detail }),
    });
  }
  const memories = (input.memory ?? []).filter((row) => !row.staging && row.text.trim()).slice(0, 3);
  if (memories.length > 0) {
    const memoryItems = memories.map((row) => ({
      title: memoryLabel(phrases, row.kind),
      detail: clip(row.text, 80),
    }));
    cards.push({
      id: "kept",
      layout: "evidence",
      kicker: phrases.memoryKicker,
      title: phrases.memoryTitle,
      lede: phrases.memoryLede,
      items: memoryItems,
      choices: [],
      primary: phrases.memoryPrimary,
      secondary: phrases.memorySecondary,
      task: fill(phrases.memoryTask, { items: itemLines(memoryItems) }),
      alt: fill(phrases.memoryOne, { title: memoryItems[0].title, detail: memoryItems[0].detail }),
    });
  }
  const around = input.census?.lines?.length ? null : aroundCard(input.points ?? [], phrases);
  if (around) cards.push(around);
  const pause = desk.find((card) => card.id === "pause");
  if (pause && items.length === 0) cards.push(pause);
  if (cards.length === 0) {
    cards.push({
      id: "quiet",
      layout: "plain",
      kicker: phrases.emptyKicker,
      title: phrases.quietTitle,
      lede: phrases.quietLede,
      items: [],
      choices: [],
      primary: phrases.quietPrimary,
      secondary: "",
      task: phrases.quietTask,
    });
  }
  return { cards, picked: {}, welcome: !!input.welcome && !!letter };
}

/** deskCards 把本机清点收成信、工程线、成品、归位和工具链。没有清点、也不是第一封时什么都不加。不编健康读数，不读正文。 */
function deskCards(census: DeskCensus | undefined, welcome: boolean, hasPlan: boolean, hasFindings: boolean, phrases: BriefPhrases, memory?: BriefMemory[]): BriefCard[] {
  if (!welcome && !censusUseful(census)) return [];
  const cards: BriefCard[] = [];
  const name = greetName(memory, census?.user || "", census?.git || "");
  const known: BriefItem[] = [];
  const lines = census?.lines ?? [];
  if (census?.user) known.push({ title: phrases.letterIdentity, detail: census.user });
  if (census?.host) known.push({ title: phrases.letterHost, detail: census.host });
  if (census?.os) known.push({ title: phrases.letterOs, detail: census.os });
  if (census?.git) known.push({ title: phrases.letterGit, detail: census.git });
  if (census?.hours) known.push({ title: phrases.letterHours, detail: census.hours });
  if (lines.length) known.push({ title: fill(phrases.letterLines, { n: String(lines.length) }), detail: lines.map((line) => line.name).join(" · ") });
  const apps = (census?.appNames ?? []).map((item) => item.trim()).filter(Boolean).slice(0, 6);
  if (apps.length) known.push({ title: phrases.letterApps, detail: apps.join(" · ") });
  const missing: BriefChoice[] = hasPlan ? [] : [
    { id: "mail", title: phrases.letterNoMail, detail: phrases.letterNoMailDetail },
    { id: "plan", title: phrases.letterNoPlan, detail: phrases.letterNoPlanDetail },
  ];
  cards.push({
    id: "letter",
    layout: "letter",
    kicker: welcome ? phrases.letterKicker : phrases.letterKickerToday,
    title: name ? fill(phrases.letterHello, { name }) : phrases.letterHelloBare,
    lede: welcome ? phrases.letterLede : phrases.letterLedeToday,
    items: known,
    choices: missing,
    primary: "",
    secondary: "",
    leftLabel: phrases.letterKnown,
    rightLabel: phrases.letterMissing,
  });
  if (lines.length) {
    const rows = lines.map((line) => ({
      title: line.name,
      detail: lineDetail(line, phrases),
      tone: line.state || "quiet",
    }));
    const first = lines[0];
    cards.push({
      id: "lines",
      layout: "rows",
      kicker: phrases.linesKicker,
      title: phrases.linesTitle,
      lede: phrases.linesLede,
      items: rows,
      choices: [],
      primary: fill(phrases.linesPrimary, { name: first.name }),
      secondary: "",
      task: fill(phrases.linesTask, { name: first.name, items: itemLines(rows) }),
    });
  }
  const finished = census?.finished ?? [];
  const empty = census?.empty ?? [];
  if (finished.length || empty.length) {
    const doneItems = [
      ...finished.map((item) => ({ title: item.name, detail: item.line ? `${phrases.doneFinished} · ${item.line}` : phrases.doneFinished, tone: "moving" })),
      ...empty.map((item) => ({ title: item.name, detail: item.line ? `${phrases.doneEmpty} · ${item.line}` : phrases.doneEmpty, tone: "stalled" })),
    ];
    cards.push({
      id: "done",
      layout: "rows",
      kicker: phrases.doneKicker,
      title: phrases.doneTitle,
      lede: phrases.doneLede,
      items: doneItems,
      choices: [],
      primary: empty.length ? phrases.donePrimary : phrases.doneAlt,
      secondary: "",
      task: fill(phrases.doneTask, { items: itemLines(doneItems) }),
      mark: fill(phrases.doneMark, { done: String(finished.length), left: String(empty.length) }),
    });
  }
  const place = census?.place ?? [];
  const archive = census?.archive ?? [];
  if (place.length || archive.length) {
    const placeText = namedLines(place) || phrases.placeNone;
    const archiveText = namedLines(archive) || phrases.placeNone;
    cards.push({
      id: "place",
      layout: "compare",
      kicker: phrases.placeKicker,
      title: phrases.placeTitle,
      lede: phrases.placeLede,
      items: [],
      choices: [
        { id: "place", title: phrases.placeLeft, detail: placeText },
        { id: "archive", title: phrases.placeRight, detail: archiveText },
      ],
      primary: phrases.placePrimary,
      secondary: "",
      leftLabel: phrases.placeLeft,
      rightLabel: phrases.placeRight,
      task: fill(phrases.placeTask, { place: placeText, archive: archiveText }),
    });
  }
  const stats = [
    census?.projects ? { label: phrases.toolProjects, value: String(census.projects) } : null,
    census?.apps ? { label: phrases.toolApps, value: String(census.apps) } : null,
    census?.downloads ? { label: phrases.toolDownloads, value: String(census.downloads) } : null,
    census?.traces ? { label: phrases.toolTraces, value: String(census.traces) } : null,
  ].filter((stat): stat is BriefStat => !!stat);
  if (stats.length > 0) {
    const listed = [
      ...lines.map((line) => line.name),
      ...place.map((item) => item.name),
      ...archive.map((item) => item.name),
    ].join("\n");
    cards.push({
      id: "tools",
      layout: "stats",
      kicker: phrases.toolKicker,
      title: phrases.toolTitle,
      lede: phrases.toolLede,
      items: [],
      choices: [],
      stats,
      primary: phrases.toolPrimary,
      secondary: "",
      task: fill(phrases.toolTask, { items: listed }),
    });
  }
  if (census?.weekday && !hasFindings) {
    cards.push({
      id: "pause",
      layout: "compare",
      kicker: phrases.pauseKicker,
      title: phrases.pauseTitle,
      lede: phrases.pauseLede,
      items: [],
      choices: [
        { id: "go", title: phrases.pauseGo, detail: phrases.pauseGoDetail },
        { id: "stop", title: phrases.pauseStop, detail: phrases.pauseStopDetail },
      ],
      primary: "",
      secondary: "",
      note: phrases.pauseNote,
    });
  }
  return cards;
}

function censusUseful(census?: DeskCensus): boolean {
  if (!census) return false;
  return Boolean(census.lines?.length || census.finished?.length || census.empty?.length || census.place?.length || census.archive?.length || census.hours || census.projects || census.downloads || census.user || census.host || census.os || census.git || census.appNames?.length);
}

function greetName(memory: BriefMemory[] | undefined, fallback: string, git?: string): string {
  const said = (memory ?? []).find((row) => !row.staging && row.kind === "profile" && operatorMemory(row.source) && memoryName(row.text.trim()));
  if (said) return said.text.trim();
  const named = (git || "").trim();
  if (memoryName(named)) return named;
  const login = fallback.trim();
  if (memoryName(login)) return login;
  return "";
}

function lineDetail(line: { state?: string; evidence?: string; when?: string }, phrases: BriefPhrases): string {
  const state = line.state === "stalled" ? phrases.lineStalled : line.state === "quiet" ? phrases.lineQuiet : phrases.lineMoving;
  return [state, line.evidence, line.when].filter(Boolean).join(" · ");
}

function namedLines(items: { name: string; line?: string }[]): string {
  return items.map((item) => item.line ? `${item.name} → ${item.line}` : item.name).join("\n");
}

function workChoice(ticket: Ticket, phrases: BriefPhrases): BriefChoice {
  const summary = ticket.assignments?.slice(-1)[0]?.summary || "";
  return {
    id: ticket.id,
    title: clip(ticket.title || ticket.id, 18),
    detail: summary && summary !== (ticket.title || "") ? clip(summary, 80) : phrases.open,
  };
}

function itemLines(items: BriefItem[]): string {
  return items.map((item, index) => `${index + 1}. ${item.title}：${item.detail}`).join("\n");
}

function aroundCard(points: BriefPoint[], phrases: BriefPhrases): BriefCard | null {
  const apps = points.filter((point) => point.kind === "app" && point.name.trim());
  const traces = points.filter((point) => (point.kind === "trace" || point.kind === "desk") && point.name.trim());
  const items = [
    ...apps.slice(0, 4).map((point) => ({ title: clip(point.name, 18), detail: phrases.appSeen })),
    ...traces.slice(0, 4).map((point) => ({ title: clip(point.name, 18), detail: phrases.traceSeen })),
  ].slice(0, 6);
  if (items.length === 0) return null;
  return {
    id: "around",
    layout: "chips",
    kicker: phrases.aroundKicker,
    title: phrases.aroundTitle,
    lede: phrases.aroundLede,
    items,
    choices: [],
    primary: phrases.aroundPrimary,
    secondary: phrases.aroundSecondary,
    task: fill(phrases.aroundTask, { items: itemLines(items) }),
    alt: fill(phrases.aroundOne, { title: items[0].title, detail: items[0].detail }),
  };
}

function memoryLabel(phrases: BriefPhrases, kind: string): string {
  if (kind === "project") return phrases.project;
  if (kind === "episodic") return phrases.episodic;
  if (kind === "semantic") return phrases.semantic;
  if (kind === "desk") return phrases.poiTitle;
  return phrases.profile;
}

function fill(text: string, values: Record<string, string>): string {
  return text.replace(/\{(\w+)\}/g, (_, key: string) => values[key] ?? "");
}

function clip(text: string, max: number): string {
  const clean = text.replace(/\s+/g, " ").trim();
  if (clean.length <= max) return clean;
  return `${clean.slice(0, max - 1)}…`;
}

export type MemoryRow = {
  id: string;
  kind: string;
  text: string;
  staging?: boolean;
  project?: string;
  source?: string;
  state?: string;
  evidence?: string;
  when?: string;
  created_at?: string;
  updated_at?: string;
  valid_until?: string;
  seen?: number;
  origin?: string;
  history?: { text: string; at?: string; source?: string }[];
  muted?: boolean;
  /** back 为真时这一条在后排：很久没用到，还搜得到，但不进画像、不召回。再用到就回到前排。 */
  back?: boolean;
};

/** memoryTouched 是这一条最近一次记下、改过或又说了一遍的时刻。 */
export function memoryTouched(row: Pick<MemoryRow, "created_at" | "updated_at">): string {
  return row.updated_at || row.created_at || "";
}

/** memoryPast 在这一条说的是一段已经过去的安排时为真：它的最后一天早于今天。 */
export function memoryPast(row: Pick<MemoryRow, "valid_until">, now = new Date()): boolean {
  return !!row.valid_until && row.valid_until < briefDay(now);
}

export type MemoryPortrait = {
  name: string;
  updated: string;
  device: string;
  host: string;
  os: string;
  zone: string;
  git: string;
  hours: string;
  lines: { name: string; state: string; evidence: string; when: string }[];
  said: string[];
  noted: string[];
  preferences: string[];
};

/** memoryPortrait 把已经留下的条目分成设备、工作时间、工程线，以及当事人说过的话。本机事实不算当事人讲过。
 * 偏好只收当事人自己说的；模型记下的档案和偏好都在 noted，和模型读到的画像一样分。过去的安排不收。 */
export function memoryPortrait(rows: MemoryRow[]): MemoryPortrait {
  const out: MemoryPortrait = { name: "", updated: "", device: "", host: "", os: "", zone: "", git: "", hours: "", lines: [], said: [], noted: [], preferences: [] };
  for (const row of rows) {
    const text = row.text.trim();
    if (!text || memoryPast(row)) continue;
    if (row.id === "machine:device") out.device = text;
    else if (row.id === "machine:host") out.host = text;
    else if (row.id === "machine:os") out.os = text;
    else if (row.id === "machine:zone") out.zone = text;
    else if (row.id === "machine:git") out.git = text;
    else if (row.id === "machine:hours" || (row.source === "machine" && row.project === "work")) out.hours = text;
    else if (row.kind === "project") out.lines.push({ name: text, state: row.state || "", evidence: row.evidence || "", when: row.when || "" });
    else if (row.kind === "profile" && operatorMemory(row.source)) out.said.push(text);
    else if (row.kind === "semantic" && operatorMemory(row.source)) out.preferences.push(text);
    else if (row.kind === "profile" || row.kind === "semantic") out.noted.push(text);
    else continue;
    const touched = memoryTouched(row);
    if (touched && touched > out.updated) out.updated = touched;
  }
  out.name = out.said.find((text) => memoryName(text)) || "";
  return out;
}

export type MemoryFolder = "device" | "work" | "project" | "preference" | "about" | "notes";

/** memoryFolderRows 按夹取出条目。关于夹收档案，不收本机账号和工作时间。 */
export function memoryFolderRows(rows: MemoryRow[], folder: MemoryFolder): MemoryRow[] {
  return rows.filter((row) => row.text.trim() && inMemoryFolder(row, folder));
}

function inMemoryFolder(row: MemoryRow, folder: MemoryFolder): boolean {
  if (folder === "device") return row.source === "machine" && row.project === "device";
  if (folder === "work") return row.source === "machine" && (row.id === "machine:hours" || row.project === "work");
  if (folder === "project") return row.kind === "project";
  if (folder === "preference") return row.kind === "semantic";
  if (folder === "about") return row.kind === "profile" && row.source !== "machine";
  return row.kind === "episodic" && row.source !== "machine" && !row.id.startsWith("machine:");
}

function operatorMemory(source?: string): boolean {
  const value = (source || "").trim();
  return value === "" || value === "user" || value === "User confirmed in chat";
}

function memoryName(text: string): boolean {
  return [...text].length <= 16 && !/[\s\n。！？!?]/.test(text);
}

export type MemoryOrigin = "said" | "machine" | "task" | "noted" | "chat";

/** memoryOrigin 说清一条记忆从哪来：本人说的、本机清点、工单结果、对话里模型记下的，或对话收拢的经历。 */
export function memoryOrigin(row: Pick<MemoryRow, "id" | "kind" | "source">): MemoryOrigin {
  const source = (row.source || "").trim();
  if (source === "machine" || row.id.startsWith("machine:")) return "machine";
  if (source === "worker" || row.id.startsWith("task:")) return "task";
  if (source === "model") return "noted";
  if (operatorMemory(source)) return row.kind === "episodic" ? "chat" : "said";
  return "noted";
}

/** memoryForgettable 在这一条能从这里忘掉时为真。本机清点每一轮都会重写，忘掉没有用。 */
export function memoryForgettable(row: Pick<MemoryRow, "id" | "kind" | "source">): boolean {
  return memoryOrigin(row) !== "machine";
}

/** dueDelta 是到期日离今天几天。过去为负，认不出时为空。 */
export function dueDelta(value: string, now = new Date()): number | null {
  return dayDelta(value, now);
}

export type SpeakPhrases = {
  due: string;
  overdue: string;
  changed: string;
  repo: string;
  repoBare: string;
  repoBranch: string;
  repoDirty: string;
  repoClean: string;
  source: string;
  sourceBare: string;
  power: string;
  net: string;
  lineMoving: string;
  lineStalled: string;
  lineQuiet: string;
};

/** speakPhrases 从界面文案里取出开口短讯的句式。 */
export function speakPhrases(work: {
  speakDue: string; speakOverdue: string; speakChanged: string; speakRepo: string; speakRepoBare: string;
  speakBranch: string; speakDirty: string; speakClean: string; speakSource: string; speakSourceBare: string;
  speakPower: string; speakNet: string; lineMoving: string; lineStalled: string; lineQuiet: string;
}): SpeakPhrases {
  return {
    due: work.speakDue,
    overdue: work.speakOverdue,
    changed: work.speakChanged,
    repo: work.speakRepo,
    repoBare: work.speakRepoBare,
    repoBranch: work.speakBranch,
    repoDirty: work.speakDirty,
    repoClean: work.speakClean,
    source: work.speakSource,
    sourceBare: work.speakSourceBare,
    power: work.speakPower,
    net: work.speakNet,
    lineMoving: work.lineMoving,
    lineStalled: work.lineStalled,
    lineQuiet: work.lineQuiet,
  };
}

/** speakClass 是一条开口短讯的类别。旧短讯没写类别时，从槽位推回：检索的槽位是链接编号，其余是类别本身。 */
export function speakClass(payload: Record<string, unknown> | undefined): string {
  const named = String(payload?.class || "").trim();
  if (named) return named;
  const slot = String(payload?.slot || "").trim();
  return slot.startsWith("reach:") ? "reach" : slot;
}

/** speakSentence 按界面语言重写一条开口短讯，只用短讯里记下的名字、状态和细节。认不出这一类时用写下的原句。 */
export function speakSentence(payload: Record<string, unknown> | undefined, text: string, p: SpeakPhrases): string {
  const cls = String(payload?.class || "").trim();
  const name = String(payload?.name || "").trim();
  const detail = String(payload?.detail || "").trim();
  const state = String(payload?.state || "").trim();
  if (!cls || !name) return text;
  const sep = /[\u4e00-\u9fff]/.test(p.due) ? "，" : ", ";
  switch (cls) {
    case "calendar":
      return fill(state === "overdue" ? p.overdue : p.due, { name });
    case "source":
      return detail ? fill(p.source, { name, detail }) : fill(p.sourceBare, { name });
    case "line": {
      const word = state === "stalled" ? p.lineStalled : state === "quiet" ? p.lineQuiet : p.lineMoving;
      return fill(p.changed, { name, state: [word, detail].filter(Boolean).join(sep) });
    }
    case "git": {
      const parts = [
        detail ? fill(p.repoBranch, { name: detail }) : "",
        state === "dirty" ? p.repoDirty : state === "clean" ? p.repoClean : "",
      ].filter(Boolean);
      return parts.length ? fill(p.repo, { name, state: parts.join(sep) }) : fill(p.repoBare, { name });
    }
    case "power":
      return fill(p.power, { name });
    case "net":
      return p.net;
    default:
      return text;
  }
}

function dayDelta(value: string, now: Date): number | null {
  const parsed = Date.parse(value);
  if (Number.isNaN(parsed)) return null;
  const day = new Date(parsed);
  const due = Date.UTC(day.getFullYear(), day.getMonth(), day.getDate());
  const today = Date.UTC(now.getFullYear(), now.getMonth(), now.getDate());
  return Math.round((due - today) / 86400000);
}

export type SenseSignal = {
  id: string;
  code: string;
  class: string;
  name: string;
  detail: string;
  state: string;
  why: string;
  speak: boolean;
  held: boolean;
  memoryId?: string;
};

export type Initiative = {
  day?: string;
  speak?: boolean;
  signals?: SenseSignal[];
  open?: { id: string; class: string; title: string; why?: string }[];
};

export type SenseLabels = {
  unchecked: string;
  linked: string;
  senseTitle: string;
  senseLede: string;
  listening: string;
  battery: string;
  charging: string;
  online: string;
  offline: string;
  idle: string;
  focus: string;
  power: string;
  net: string;
  git: string;
  mail: string;
  calendar: string;
  poi: string;
  speakKicker: string;
  speakTitle: string;
  speakLede: string;
  speakPrimary: string;
  speakTask: string;
  why: Record<string, string>;
};

/** shouldPush 在没有判断结果时保持原来的到点推进。有判断时，只有第一封信或这一轮值得开口才推进。 */
export function shouldPush(initiative: Initiative | undefined, welcome: boolean): boolean {
  if (!initiative) return true;
  return welcome || !!initiative.speak;
}

/** applySenses 把未核对的邮箱日历写进信。电量、前台和桌面文件名不进简报，只有低电量、断网和来源错误才另起一行。 */
export function applySenses(brief: MorningBrief, signals: SenseSignal[], labels: SenseLabels): MorningBrief {
  const cards = brief.cards.map((card) => card.id === "letter" ? letterWithSenses(card, signals, labels) : card);
  const sensed = signals.filter(senseRow);
  if (sensed.length) {
    cards.push({
      id: "sense",
      layout: "rows",
      kicker: labels.senseTitle,
      title: labels.senseTitle,
      lede: labels.senseLede,
      items: sensed.slice(0, 8).map((signal) => senseItem(signal, labels)),
      choices: [],
      primary: "",
      secondary: "",
    });
  }
  const speaks = signals.filter((signal) => signal.speak && signal.code !== "welcome");
  if (speaks.length) {
    const items = speaks.map((signal) => ({
      title: signal.name,
      detail: [labels.why[signal.why] || signal.why, signal.detail].filter(Boolean).join(" · "),
    }));
    const at = cards.findIndex((card) => card.id === "letter");
    cards.splice(at + 1, 0, {
      id: "speak",
      layout: "rows",
      kicker: labels.speakKicker,
      title: labels.speakTitle,
      lede: labels.speakLede,
      items,
      choices: [],
      primary: labels.speakPrimary,
      secondary: "",
      task: fill(labels.speakTask, { items: itemLines(items) }),
    });
  }
  return { ...brief, cards };
}

/** mergeSenseCards 用新的信、感知和开口原因换掉旧的那几张，保留已经点过的选择。 */
export function mergeSenseCards(stored: MorningBrief, fresh: MorningBrief): MorningBrief {
  const lead = new Set(["letter", "sense", "speak"]);
  return {
    ...stored,
    cards: [...fresh.cards.filter((card) => lead.has(card.id)), ...stored.cards.filter((card) => !lead.has(card.id))],
  };
}

function letterWithSenses(card: BriefCard, signals: SenseSignal[], labels: SenseLabels): BriefCard {
  const mail = signals.find((signal) => signal.code === "mail" && (signal.state === "unchecked" || signal.state === "linked"));
  const calendar = signals.find((signal) => signal.code === "calendar" && (signal.state === "unchecked" || signal.state === "linked"));
  if (!mail && !calendar) return card;
  const choices = card.choices.filter((choice) => choice.id !== "mail");
  const lines = [mail, calendar].filter((signal): signal is SenseSignal => !!signal).map((signal) => {
    const title = signal.code === "mail" ? labels.mail : labels.calendar;
    const detail = signal.state === "linked" ? labels.linked : labels.unchecked;
    return `${title} · ${detail}`;
  });
  choices.unshift({ id: "mail", title: labels.mail, detail: lines.join("\n") });
  return { ...card, choices };
}

function senseRow(signal: SenseSignal): boolean {
  if (signal.speak) return false;
  if (signal.code === "power") return signal.state === "low";
  if (signal.code === "net") return signal.state === "offline";
  if (signal.code === "channel") return signal.state === "error";
  return false;
}

function senseItem(signal: SenseSignal, labels: SenseLabels): BriefItem {
  if (signal.code === "power") {
    return { title: labels.power, detail: `${signal.name}% · ${signal.detail === "charging" ? labels.charging : labels.battery}` };
  }
  if (signal.code === "net") return { title: labels.net, detail: signal.state === "offline" ? labels.offline : labels.online };
  if (signal.code === "idle") return { title: labels.idle, detail: signal.detail };
  if (signal.code === "focus") return { title: labels.focus, detail: signal.name };
  if (signal.code === "git") return { title: signal.name, detail: [signal.detail, signal.state].filter(Boolean).join(" · ") };
  if (signal.code === "channel") return { title: signal.name, detail: signal.state === "error" ? (signal.detail || labels.why.error || signal.state) : labels.listening };
  if (signal.code === "poi") return { title: labels.poi, detail: signal.name };
  return { title: signal.name, detail: signal.detail };
}
