/**
 * 拥有：左侧栏。会话表面放今天、任务和记忆。其他表面放各自的列表。底部码头保留。
 * 不拥有：会话列表怎么来。只投影传入的 threads，打开、置顶和删除都回调，不调用 api。
 */

import { PresenceBadge } from "./presence/PresenceBadge";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { createPortal } from "react-dom";
import {
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Clapperboard,
  Copy as CopyIcon,
  Film,
  Folder,
  History,
  Scissors,
  LayoutGrid,
  MessageSquarePlus,
  MoreHorizontal,
  Pin,
  Plus,
  Search,
} from "lucide-react";
import { VList } from "virtua";
import { Button } from "../components/ui/button";
import { Input } from "../components/ui/input";
import { EmptyState } from "../components/ui/empty-state";
import { IconSwap } from "../components/ui/icon-swap";
import { Tooltip } from "../components/ui/tooltip";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "../components/ui/dropdown-menu";
import { cn } from "../lib/utils";
import { readLocalMap, writeLocalMap } from "../lib/local-map";
import { useCopy } from "../lib/i18n";
import { useUI } from "../lib/store";
import { writeClipboard } from "../lib/clipboard";
import { desktopWindow, isMac } from "../lib/chrome";
import { displayTitle, displayWorkspace } from "../lib/display-title";
import { canaryDirty, parseHarnessRefs, shortHash, stagingDirty } from "../lib/harness-refs";
import type { Lab, Surface, Thread, VideoProject } from "../lib/protocol";
import { isSubagentThread, threadChannel } from "../lib/protocol";
import * as api from "../lib/client";
import { railBody } from "../lib/rail-body";
import { SurfaceLiveContext } from "../lib/live-data";
import { SidebarCard } from "./shell/AppFrame";
import { RailDock } from "./shell/RailDock";
import { YoyoMark } from "./shell/YoyoMark";
import { SettingsRailNav } from "./settings/SettingsSidebar";
import { VideoShellNav } from "./video/VideoShellNav";
import type { CutProject } from "./video/cut-desk";
import { useCutDesk } from "./video/cut-desk";
import type { FilmProject } from "./video/film-desk";
import { useFilmDesk } from "./video/film-desk";
import { LearnRailNav } from "./learn/LearnRailNav";
import { HarnessRailNav } from "./harness/HarnessRailNav";
import { shownSeriesTitle } from "./video/drama-lib";
import type { Copy } from "../lib/copy";

/** 一行是小节标题、空间头、会话或视频工程。 */
type RailEntry =
  | { kind: "label"; id: string; label: string }
  | { kind: "space"; id: string; label: string; path: string }
  | { kind: "thread"; thread: Thread }
  | { kind: "project"; project: VideoProject }
  | { kind: "film"; film: FilmProject }
  | { kind: "clip"; cut: CutProject };

/** 优先 originWorkspace，否则 workspace，并把反斜杠换成斜杠。t 读取 originWorkspace、workspace。 */
function workspaceKey(t: Thread): string {
  return (t.originWorkspace || t.workspace || "").replace(/\\/g, "/");
}

/** 父会话不在这份列表里的，当成根。先根后子，按原有顺序走。threads 做映射，用来遍历。 */
function expandThreadTree(threads: Thread[]): Thread[] {
  const have = new Set(threads.map((t) => t.id));
  const kids = new Map<string, Thread[]>();
  const roots: Thread[] = [];
  for (const t of threads) {
    if (t.parentId && have.has(t.parentId)) {
      const list = kids.get(t.parentId) || [];
      list.push(t);
      kids.set(t.parentId, list);
    } else {
      roots.push(t);
    }
  }
  const out: Thread[] = [];
  /** 先放自己，再按登记顺序放子会话。t 读取 id，放进 out。 */
  const walk = (t: Thread) => {
    out.push(t);
    for (const c of kids.get(t.id) || []) walk(c);
  };
  for (const t of roots) walk(t);
  return out;
}

/**
 * 置顶单独成组。groupSpaces 为假时其余按原序平铺。分组时空路径用 __none__。主工作区排在最前，其余按标签排序。组内按 createdAt 新的在前。
 * threads 用来遍历，传给 expandThreadTree。
 * copy 读取 rail。
 * opts 读取 groupSpaces、homeWorkspace。
 */
function railEntries(threads: Thread[], copy: Copy, opts: { groupSpaces: boolean; homeWorkspace?: string }): RailEntry[] {
  threads = expandThreadTree(threads);
  const pinned: Thread[] = [];
  const rest: Thread[] = [];
  for (const t of threads) {
    if (t.pinned) pinned.push(t);
    else rest.push(t);
  }
  const out: RailEntry[] = [];
  if (pinned.length) {
    out.push({ kind: "label", id: "pinned", label: copy.rail.pinned });
    for (const thread of pinned) out.push({ kind: "thread", thread });
  }
  if (!opts.groupSpaces) {
    for (const thread of rest) out.push({ kind: "thread", thread });
    return out;
  }
  const projects = new Map<string, { path: string; label: string; items: Thread[] }>();
  /** 空路径收成 __none__。已经有的组不再建。path 做替换，传给 displayWorkspace，写入字段 path。 */
  const addPath = (path: string) => {
    const key = path.replace(/\\/g, "/") || "__none__";
    if (projects.has(key)) return;
    projects.set(key, {
      path,
      label: displayWorkspace(path, copy.rail.project),
      items: [],
    });
  };
  if (opts.homeWorkspace) addPath(opts.homeWorkspace);
  for (const t of rest) {
    const path = t.originWorkspace || t.workspace || opts.homeWorkspace || "";
    addPath(path);
    const key = path.replace(/\\/g, "/") || "__none__";
    projects.get(key)!.items.push(t);
  }
  const home = (opts.homeWorkspace || "").replace(/\\/g, "/");
  const names = [...projects.values()].sort((a, b) => {
    const ap = a.path.replace(/\\/g, "/");
    const bp = b.path.replace(/\\/g, "/");
    if (ap === home) return -1;
    if (bp === home) return 1;
    return a.label.localeCompare(b.label);
  });
  for (const p of names) {
    const items = p.items.slice().sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt));
    out.push({ kind: "space", id: "p-" + (p.path || p.label), label: p.label, path: p.path });
    for (const thread of items) out.push({ kind: "thread", thread });
  }
  return out;
}

/** 空间被收起时，藏起它下面的会话；路径是 chats 时也藏会话。工程只在 kind 等于这条路径时藏起。entries 用来遍历。collapsed 按下标读取。 */
function visibleEntries(entries: RailEntry[], collapsed: Record<string, boolean>): RailEntry[] {
  const out: RailEntry[] = [];
  let hidePath: string | null = null;
  for (const e of entries) {
    if (e.kind === "space") {
      hidePath = collapsed[e.path] ? e.path.replace(/\\/g, "/") : null;
      out.push(e);
      continue;
    }
    if (hidePath) {
      if (e.kind === "thread" && (workspaceKey(e.thread) === hidePath || hidePath === "chats")) continue;
      if (e.kind === "project" && e.project.kind === hidePath) continue;
      if (e.kind === "film" && hidePath === "film") continue;
      if (e.kind === "clip" && hidePath === "cut") continue;
    }
    out.push(e);
  }
  return out;
}

/** 查询同时对标题和 id。空组不画。顺序是短片、画布、短剧、片子、剪辑。projects、films、clips 做过滤。copy 读取 video。q 转成小写后，为假时走另一支，传给 includes。 */
function videoRailEntries(projects: VideoProject[], films: FilmProject[], clips: CutProject[], copy: Copy, q: string): RailEntry[] {
  const query = q.toLowerCase();
  /** 查询为空，或标题、id 里含有查询词。title 拼进字符串。 */
  const match = (title: string, id: string) => !query || `${title} ${id}`.toLowerCase().includes(query);
  const canvases = projects.filter((p) => p.kind === "canvas" && match(p.title || "", p.id));
  const dramas = projects.filter((p) => p.kind === "drama" && match(p.title || "", p.id));
  const studios = projects.filter((p) => p.kind === "studio" && match(p.title || "", p.id));
  const filmRows = films.filter((film) => film.id && match(film.title || "", film.id || ""));
  const clipRows = clips.filter((cut) => cut.id && match(cut.title || "", cut.id || ""));
  const out: RailEntry[] = [];
  /** 没有条目就不画这个空间头。path 加上 g-，写入字段 path。label 写入字段 label。items 读取 length，用来遍历。 */
  const push = (path: string, label: string, items: RailEntry[]) => {
    if (!items.length) return;
    out.push({ kind: "space", id: "g-" + path, label, path });
    for (const item of items) out.push(item);
  };
  push("studio", copy.video.shellStudio, studios.map((project) => ({ kind: "project", project })));
  push("canvas", copy.video.canvas, canvases.map((project) => ({ kind: "project", project })));
  push("drama", copy.video.drama, dramas.map((project) => ({ kind: "project", project })));
  push("film", copy.video.historyFilms, filmRows.map((film) => ({ kind: "film", film })));
  push("cut", copy.video.historyCuts, clipRows.map((cut) => ({ kind: "clip", cut })));
  return out;
}

/**
 * ThreadRail 去掉子代理。已归档的只在有搜索词或打开归档时留下。会话列表只在会话表面出现，并且只留 agent 通道。超过 24 条改用虚拟列表。收起状态存在 yoyo-rail-collapsed。有搜索词时不再按空间分组。视频、设置、学习、技能、Harness 和偶像各画自己的导航。macOS 左侧留 76px。窄于 799px 时点视频导航会收起栏。
 * props 读取 harness、fallbackActive、query、threads、showArchived、surface 等，调用 onNewIn，调用 onSelectProject，调用 onCollapse，调用 onQuery，调用 onShowArchived，展开到 ThreadRow。
 */
export function ThreadRail(props: {
  threads: Thread[];
  activeId: string;
  query: string;
  running: Record<string, boolean>;
  surface: Surface;
  lab: Lab;
  harness?: unknown;
  fallbackActive?: string;
  connected: boolean;
  isolated?: boolean;
  isolationKind?: string;
  onQuery: (q: string) => void;
  onSelect: (t: Thread) => void;
  onSelectProject?: (p: VideoProject) => void;
  onOpenCut?: (id: string) => void;
  onOpenFilm?: (film: FilmProject) => void;
  onOpenRemake?: (cut: CutProject) => void;
  videoProjects?: VideoProject[];
  canvasProjectId?: string;
  dramaId?: string;
  studioId?: string;
  onNew: () => void;
  onNewIn?: (path: string) => void;
  workspace?: string;
  onLab: (lab: Lab) => void;
  onChats: () => void;
  onHarness: () => void;
  onPages: () => void;
  onIdol: () => void;
  onVideo: () => void;
  onSettings: () => void;
  onCollapse: () => void;
  onPin?: (t: Thread, pinned: boolean) => void;
  onArchive?: (t: Thread, archived: boolean) => void;
  onDelete?: (t: Thread) => void;
  onRename?: (t: Thread, title: string) => void;
  onFork?: (t: Thread) => void;
  onPopOut?: (t: Thread) => void;
  onOpenEditor?: (t: Thread) => void;
  onOpenTerminal?: (t: Thread) => void;
  showArchived?: boolean;
  onShowArchived?: (on: boolean) => void;
  onIdolSlot?: (node: HTMLDivElement | null) => void;
  day?: ReactNode;
  /** needs 是等你决定的条数，挂在底部坞的会话图标上。 */
  needs?: number;
}) {
  const copy = useCopy();
  const videoPane = useUI(/** s 取出 videoPane。 */ (s) => s.videoPane);
  const openVideoPane = useUI(/** s 取出 openVideoPane。 */ (s) => s.openVideoPane);
  const mac = isMac();
  const refs = parseHarnessRefs(props.harness, props.fallbackActive);
  const dirty = stagingDirty(refs);
  const canary = canaryDirty(refs);
  const q = props.query.toLowerCase();
  const list = props.threads.filter((t) => {
    if (isSubagentThread(t)) return false;
    if (t.archived && !q && !props.showArchived) return false;
    if (threadChannel(t) !== (props.surface === "video" ? "video" : "agent")) return false;
    if (!q) return true;
    return (t.title + t.id + t.workspace + (t.preview || "")).toLowerCase().includes(q);
  });
  const body = railBody(props.surface);
  const videoOn = body === "video";
  const settingsOn = body === "settings";
  const virtual = list.length + (videoOn ? (props.videoProjects || []).length : 0) > 24;
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>(() => readLocalMap("yoyo-rail-collapsed"));
  const showSessions = body === "sessions";
  const [clips, setClips] = useState<CutProject[]>([]);
  const [films, setFilms] = useState<FilmProject[]>([]);
  const openFilmId = useFilmDesk(/** s 取出当前成片 id。 */ (s) => s.project?.id || "");
  const openCutId = useCutDesk(/** s 取出当前剪辑 id。 */ (s) => s.project?.id || "");
  useEffect(() => {
    writeLocalMap("yoyo-rail-collapsed", collapsed);
  }, [collapsed]);
  useEffect(() => {
    if (!videoOn) return;
    let alive = true;
    void api.video.cutList().then(/** list 收成剪辑数组，按更新时间新的在前。 */ (list) => {
      if (!alive) return;
      const rows = (Array.isArray(list) ? list : []) as CutProject[];
      rows.sort(/** b 的 updated_at 和 a 比较。空的当空字符串。 */ (a, b) => String(b.updated_at || "").localeCompare(String(a.updated_at || "")));
      setClips(rows.filter(/** row 要有 id。 */ (row) => !!row?.id));
    }).catch(() => { if (alive) setClips([]); });
    void api.video.filmList().then(/** list 是数组就当作成片。 */ (list) => {
      if (!alive) return;
      const rows = (Array.isArray(list) ? list : []) as FilmProject[];
      setFilms(rows.filter(/** row 要有 id。 */ (row) => !!row?.id));
    }).catch(() => { if (alive) setFilms([]); });
    return () => { alive = false; };
  }, [videoOn, props.videoProjects]);
  const entries = visibleEntries(
    videoOn
      ? videoRailEntries(props.videoProjects || [], films, clips, copy, q)
      : railEntries(list, copy, { groupSpaces: !q, homeWorkspace: props.workspace }),
    collapsed,
  );
  const empty = videoOn
    ? list.length === 0 && !(props.videoProjects || []).length
    : list.length === 0 && !props.workspace;
  /** 标签和空间头、工程、会话各走一行。有父会话，或没在搜索且未置顶且不在视频面时，会话行缩进。e 读取 kind、id、label、path、project、thread。 */
  function renderEntry(e: RailEntry) {
    if (e.kind === "label") return <RailLabel key={e.id} label={e.label} />;
    if (e.kind === "space") {
      return (
        <SpaceHeader
          key={e.id}
          label={e.label}
          path={e.path}
          collapsed={!!collapsed[e.path]}
          onToggle={() => setCollapsed((c) => ({ ...c, [e.path]: !c[e.path] }))}
          onNew={!videoOn && props.onNewIn ? () => props.onNewIn?.(e.path) : undefined}
        />
      );
    }
    if (e.kind === "film") {
      const film = e.film;
      return (
        <HistoryRow
          key={`film-${film.id}`}
          testId={`video-project-film-${film.id}`}
          title={displayTitle(film.title, copy.video.historyFilms)}
          active={!!film.id && film.id === openFilmId}
          icon={Film}
          onSelect={() => props.onOpenFilm?.(film)}
        />
      );
    }
    if (e.kind === "clip") {
      const cut = e.cut;
      const remake = cut.kind === "remake" && !cut.result_hash;
      return (
        <HistoryRow
          key={`cut-${cut.id}`}
          testId={`video-project-cut-${cut.id}`}
          title={displayTitle(cut.title, copy.video.historyCuts)}
          active={!!cut.id && cut.id === openCutId}
          icon={Scissors}
          onSelect={() => {
            if (!cut.id) return;
            if (remake) props.onOpenRemake?.(cut);
            else props.onOpenCut?.(cut.id);
          }}
        />
      );
    }
    if (e.kind === "project") {
      const p = e.project;
      const active = (p.sessionId && p.sessionId === props.activeId)
        || (p.kind === "canvas" && p.id === props.canvasProjectId)
        || (p.kind === "drama" && p.id === props.dramaId)
        || (p.kind === "studio" && p.id === props.studioId);
      return (
        <ProjectRow
          key={`${p.kind}-${p.id}`}
          project={p}
          active={!!active}
          onSelect={() => props.onSelectProject?.(p)}
        />
      );
    }
    return <ThreadRow key={e.thread.id} thread={e.thread} nested={!!e.thread.parentId || (!q && !e.thread.pinned && !videoOn)} {...props} />;
  }
  return (
    <div className="rail-shell relative flex h-full min-h-0 flex-col overflow-hidden">
    <SidebarCard className="rail-scroll-host h-full min-h-0 flex-1">
      <div className={cn("chrome drag flex h-11 min-h-11 max-h-11 shrink-0 items-center gap-2 overflow-hidden px-3", mac && "pl-[76px]")}>
        <YoyoMark live />
        {props.isolated ? <span className="rounded-full bg-lift px-1.5 py-0.5 text-ui-badge text-muted">{copy.rail.isolated}</span> : props.isolationKind && props.isolationKind !== "none" ? (
          <span className="rounded-full bg-lift px-1.5 py-0.5 text-ui-badge text-muted" title={copy.rail.isolator}>{props.isolationKind.replace(/_/g, " ")}</span>
        ) : null}
        <div className="h-full min-w-4 flex-1 self-stretch" data-nc="caption" aria-hidden />
        <Tooltip content={copy.rail.collapse} side="bottom">
          <button
            type="button"
            className="rail-close no-drag ml-auto grid size-7 cursor-pointer place-items-center rounded-lg text-muted transition-[background-color,color,transform] duration-200 ease-[var(--ease-out)] hover:bg-lift hover:text-foreground active:scale-[0.96]"
            aria-label={copy.rail.collapse}
            onClick={props.onCollapse}
          >
            <ChevronLeft className="size-4" />
          </button>
        </Tooltip>
      </div>
      {videoOn ? <VideoShellNav onNavigate={() => { if (window.matchMedia("(max-width: 799px)").matches) props.onCollapse(); }} /> : null}
      {props.day ? (
        <SurfaceLiveContext.Provider value={body === "home"}>
          <div
            className={cn("min-h-0 min-w-0 flex-1 overflow-hidden", body === "home" ? "" : "hidden")}
            aria-hidden={body !== "home"}
          >
            {props.day}
          </div>
        </SurfaceLiveContext.Provider>
      ) : null}
      {showSessions ? (
      <div className="px-2.5 pb-2">
        <Button className="h-9 w-full justify-start gap-2 rounded-xl text-ui-body" onClick={props.onNew}>
          <MessageSquarePlus className="size-4" aria-hidden />
          {copy.rail.newChat}
        </Button>
        <div className="relative mt-2.5">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted" aria-hidden />
          <Input
            className="h-8 rounded-xl border-transparent bg-lift/80 pl-8 text-ui-body"
            placeholder={copy.rail.search}
            aria-label={copy.rail.search}
            value={props.query}
            onChange={(e) => props.onQuery(e.target.value)}
            autoComplete="off"
            name="thread-search"
            spellCheck={false}
          />
        </div>
        {props.onShowArchived ? (
          <button
            type="button"
            className="mt-1.5 w-full rounded-lg px-2 py-1 text-left text-ui-caption text-muted hover:bg-lift/50 hover:text-foreground"
            onClick={() => props.onShowArchived?.(!props.showArchived)}
          >
            {props.showArchived ? copy.rail.hideArchived : copy.rail.showArchived}
          </button>
        ) : null}
      </div>
      ) : null}
      {showSessions ? (
      <nav aria-label={copy.rail.chats} className="rail-scroll-fade min-h-0 flex-1 overflow-hidden px-1.5">
        {empty ? (
          <EmptyState icon={<YoyoMark compact />} title={copy.rail.noChats} />
        ) : virtual ? (
          <VList className="h-full pb-16">
            {entries.map(renderEntry)}
          </VList>
        ) : (
          <div className="h-full overflow-auto pb-16">
            {entries.map(renderEntry)}
          </div>
        )}
      </nav>
      ) : null}
      {settingsOn ? (
        <div className="rail-scroll-fade min-h-0 flex-1 overflow-hidden">
          <SettingsRailNav />
        </div>
      ) : null}
      {body === "learn" ? (
        <div className="rail-scroll-fade min-h-0 flex-1 overflow-auto pb-16">
          <LearnRailNav />
        </div>
      ) : null}
      {body === "harness" ? (
        <div className="rail-scroll-fade min-h-0 flex-1 overflow-auto pb-16">
          <HarnessRailNav />
        </div>
      ) : null}
      {body === "idol" ? <div ref={props.onIdolSlot} className="rail-scroll-fade flex min-h-0 flex-1 flex-col overflow-hidden pb-16" /> : null}
      {videoOn ? (
        <nav aria-label={copy.video.shellTasks} data-testid="video-rail-history" className="rail-scroll-fade flex min-h-0 flex-1 flex-col overflow-hidden px-1.5">
          <SpaceHeader
            label={copy.video.shellTasks}
            path="creation-history"
            title={copy.video.shellTasks}
            collapsed={!!collapsed["creation-history"]}
            onToggle={() => setCollapsed((c) => ({ ...c, "creation-history": !c["creation-history"] }))}
            openLabel={copy.video.historyBoard}
            openCurrent={videoPane === "tasks"}
            onOpen={() => openVideoPane("tasks")}
          />
          {collapsed["creation-history"] ? null : (
            <div className="min-h-0 flex-1 overflow-auto pb-16">
              {entries.length === 0 ? (
                <p className="px-2.5 py-2 text-ui-footnote text-muted">{copy.video.historyEmptyCuts}</p>
              ) : entries.map(renderEntry)}
            </div>
          )}
        </nav>
      ) : null}
    </SidebarCard>
      <div className="rail-dock">
        <PresenceBadge />
        <RailDock
          copy={copy}
          surface={props.surface}
          mark={dirty || canary}
          needs={props.needs}
          onChats={props.onChats}
          onVideo={props.onVideo}
          onPages={props.onPages}
          onIdol={props.onIdol}
          onHarness={props.onHarness}
          onSettings={props.onSettings}
        />
      </div>
    </div>
  );
}

/** 小节标题。第一条少留一点上边距。label 作为子节点渲染。 */
function RailLabel({ label }: { label: string }) {
  return (
    <div className="px-2.5 pb-1 pt-3 text-ui-caption font-medium text-muted first:pt-1.5">
      {label}
    </div>
  );
}

/** HistoryRow 画出创作历史里的一条片子或剪辑。props 读取 testId、title、active、icon、onSelect。 */
function HistoryRow(props: { testId: string; title: string; active: boolean; icon: typeof Film; onSelect: () => void }) {
  const Icon = props.icon;
  return (
    <button
      type="button"
      data-testid={props.testId}
      aria-current={props.active ? "page" : undefined}
      className={cn(
        "mb-px ml-2 flex min-h-8 w-[calc(100%-0.5rem)] items-center gap-2 rounded-lg px-2.5 py-[6px] text-left text-ui-body transition-[background-color,color] duration-200 ease-[var(--ease-out)]",
        props.active ? "bg-lift text-foreground" : "text-muted hover:bg-lift/50 hover:text-foreground",
      )}
      onClick={props.onSelect}
    >
      <Icon className="size-3.5 shrink-0 opacity-70" aria-hidden />
      <span className="truncate">{props.title}</span>
    </button>
  );
}

/** 短剧用系列标题，短片和画布用显示标题。图标按 kind 区分。props 读取 project、active、onSelect。 */
function ProjectRow(props: { project: VideoProject; active: boolean; onSelect: () => void }) {
  const copy = useCopy();
  const p = props.project;
  const Icon = p.kind === "drama" ? Film : p.kind === "studio" ? Clapperboard : LayoutGrid;
  const fallback = p.kind === "drama" ? copy.video.untitled : p.kind === "studio" ? copy.video.studio.newProject : copy.video.canvas;
  return (
    <button
      type="button"
      data-testid={`video-project-${p.kind}-${p.id}`}
      aria-current={props.active ? "page" : undefined}
      className={cn(
        "mb-px ml-2 flex min-h-8 w-[calc(100%-0.5rem)] items-center gap-2 rounded-lg px-2.5 py-[6px] text-left text-ui-body transition-[background-color,color] duration-200 ease-[var(--ease-out)]",
        props.active ? "bg-lift text-foreground" : "text-muted hover:bg-lift/50 hover:text-foreground",
      )}
      onClick={props.onSelect}
    >
      <Icon className="size-3.5 shrink-0 opacity-70" aria-hidden />
      <span className="truncate">{p.kind === "drama" ? shownSeriesTitle(p.title, fallback) : displayTitle(p.title, fallback)}</span>
    </button>
  );
}

/** 点标题切换收起。新建按钮阻止冒泡，平时藏起，悬停或聚焦才出现。打开项目板的按钮一直可见，也不冒泡。props 读取 onToggle、collapsed、path、label、onNew、onOpen，调用 onNew，调用 onOpen。 */
function SpaceHeader(props: {
  label: string;
  path: string;
  title?: string;
  collapsed: boolean;
  onToggle: () => void;
  onNew?: () => void;
  onOpen?: () => void;
  openLabel?: string;
  openCurrent?: boolean;
}) {
  const copy = useCopy();
  return (
    <div className="group/space flex items-center gap-0.5 px-1.5 pb-0.5 pt-3 first:pt-1.5">
      <button
        type="button"
        className="flex min-w-0 flex-1 items-center gap-1.5 rounded-lg px-1.5 py-1 text-left text-ui-footnote font-medium tracking-[-0.01em] text-foreground/80 transition-colors hover:bg-lift/55 hover:text-foreground"
        onClick={props.onToggle}
        data-testid={props.path === "creation-history" ? "video-rail-history-toggle" : undefined}
        aria-expanded={!props.collapsed}
        title={props.title || props.path}
      >
        {props.collapsed ? <ChevronRight className="size-3.5 shrink-0 text-muted" aria-hidden /> : <ChevronDown className="size-3.5 shrink-0 text-muted" aria-hidden />}
        <Folder className="size-3.5 shrink-0 text-muted" aria-hidden />
        <span className="truncate">{props.label}</span>
      </button>
      {props.onOpen && props.openLabel ? (
        <Tooltip content={props.openLabel}>
          <button
            type="button"
            className={cn(
              "grid size-8 shrink-0 place-items-center rounded-md transition-colors hover:bg-lift hover:text-foreground",
              props.openCurrent ? "bg-lift text-foreground" : "text-muted",
            )}
            data-testid="video-shell-tasks"
            aria-label={props.openLabel}
            aria-current={props.openCurrent ? "page" : undefined}
            onClick={(e) => {
              e.stopPropagation();
              props.onOpen?.();
            }}
          >
            <History className="size-3.5" aria-hidden />
          </button>
        </Tooltip>
      ) : null}
      {props.onNew ? (
        <Tooltip content={copy.rail.newInSpace}>
          <button
            type="button"
            className="touch-reveal grid size-8 place-items-center rounded-md text-muted opacity-0 transition-opacity hover:bg-lift hover:text-foreground group-hover/space:opacity-100 focus-visible:opacity-100"
            aria-label={copy.rail.newInSpace}
            onClick={(e) => {
              e.stopPropagation();
              props.onNew?.();
            }}
          >
            <Plus className="size-3.5" />
          </button>
        </Tooltip>
      ) : null}
    </div>
  );
}

/**
 * 悬停 280 毫秒后打开资料卡，离开 160 毫秒后关掉。菜单开着时不打开资料卡。Escape 放弃重命名。弹出只在桌面窗口出现。删除在按下时就关掉菜单并调用 onDelete。
 * props 读取 thread、running、surface、activeId、nested，调用 onRename，调用 onSelect，调用 onFork，调用 onPopOut，调用 onOpenEditor，调用 onOpenTerminal，调用 onPin，调用 onArchive，调用 onDelete。
 */
function ThreadRow(props: {
  thread: Thread;
  activeId: string;
  running: Record<string, boolean>;
  surface: Surface;
  nested?: boolean;
  onSelect: (t: Thread) => void;
  onLab: (lab: Lab) => void;
  onPin?: (t: Thread, pinned: boolean) => void;
  onArchive?: (t: Thread, archived: boolean) => void;
  onDelete?: (t: Thread) => void;
  onRename?: (t: Thread, title: string) => void;
  onFork?: (t: Thread) => void;
  onPopOut?: (t: Thread) => void;
  onOpenEditor?: (t: Thread) => void;
  onOpenTerminal?: (t: Thread) => void;
}) {
  const copy = useCopy();
  const t = props.thread;
  const run = !!props.running[t.id];
  const onChat = props.surface === "agent" || props.surface === "video" || props.surface === "pages";
  const active = onChat && t.id === props.activeId && threadChannel(t) === (props.surface === "video" ? "video" : "agent");
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(t.title || "");
  const [menuOpen, setMenuOpen] = useState(false);
  const [metaOpen, setMetaOpen] = useState(false);
  const skipBlur = useRef(false);
  const rowRef = useRef<HTMLDivElement>(null);
  const openMetaT = useRef(0);
  const closeMetaT = useRef(0);

  useEffect(() => {
    if (!editing) setDraft(t.title || "");
  }, [t.title, editing]);

  useEffect(() => () => {
    window.clearTimeout(openMetaT.current);
    window.clearTimeout(closeMetaT.current);
  }, []);

  useEffect(() => {
    if (!menuOpen) return;
    window.clearTimeout(openMetaT.current);
    window.clearTimeout(closeMetaT.current);
    setMetaOpen(false);
  }, [menuOpen]);

  /** 菜单开着就不再排队打开资料卡。 */
  function scheduleMetaOpen() {
    if (menuOpen) return;
    window.clearTimeout(closeMetaT.current);
    window.clearTimeout(openMetaT.current);
    openMetaT.current = window.setTimeout(() => setMetaOpen(true), 280);
  }

  /** 取消打开，160 毫秒后关掉。 */
  function scheduleMetaClose() {
    window.clearTimeout(openMetaT.current);
    closeMetaT.current = window.setTimeout(() => setMetaOpen(false), 160);
  }

  /** 清掉跳过标记，关掉菜单，进入编辑。 */
  function startRename() {
    skipBlur.current = false;
    setDraft(t.title || "");
    setEditing(true);
    setMenuOpen(false);
  }

  /** skipBlur 为真时只还原标题。空白或没改过不调用 onRename。 */
  function commit() {
    if (skipBlur.current) {
      skipBlur.current = false;
      setDraft(t.title || "");
      setEditing(false);
      return;
    }
    const title = draft.trim();
    setEditing(false);
    if (!title || title === (t.title || "")) {
      setDraft(t.title || "");
      return;
    }
    props.onRename?.(t, title);
  }

  if (editing) {
    return (
      <div className={cn("mb-px flex w-full items-center gap-2 rounded-lg bg-lift px-2.5 py-[6px]", props.nested && "ml-2 w-[calc(100%-0.5rem)]")}>
        {run ? <span className="pulse-dot is-accent shrink-0" aria-hidden /> : null}
        <input
          autoFocus
          aria-label={copy.rail.rename}
          autoComplete="off"
          spellCheck={false}
          className="w-full rounded-md bg-background px-1 text-ui-body font-medium text-foreground"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onBlur={commit}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              commit();
            }
            if (e.key === "Escape") {
              e.preventDefault();
              skipBlur.current = true;
              setDraft(t.title || "");
              setEditing(false);
            }
          }}
        />
      </div>
    );
  }

  return (
    <DropdownMenu modal={false} open={menuOpen} onOpenChange={setMenuOpen}>
      <div
        ref={rowRef}
        className={cn(
          "group relative mb-px flex min-h-8 w-full items-center rounded-lg transition-[background-color,color] duration-[var(--duration-fast)] ease-[var(--ease-out)]",
          props.nested && "ml-2 w-[calc(100%-0.5rem)]",
          active ? "bg-lift text-foreground" : "text-muted hover:bg-lift/50 hover:text-foreground",
        )}
        onMouseEnter={scheduleMetaOpen}
        onMouseLeave={scheduleMetaClose}
      >
        <button
          type="button"
          aria-current={active ? "page" : undefined}
          className="flex min-w-0 flex-1 items-center gap-2 px-2.5 py-[6px] text-left"
          onClick={() => {
            props.onSelect(t);
            setMenuOpen(false);
          }}
          onDoubleClick={(e) => {
            e.preventDefault();
            e.stopPropagation();
            startRename();
          }}
          onContextMenu={(e) => {
            e.preventDefault();
            e.stopPropagation();
            setMenuOpen(true);
          }}
        >
          {active ? <span className="absolute left-1 top-2 bottom-2 w-[2px] rounded-full bg-accent" aria-hidden /> : null}
          {run ? <span className="pulse-dot is-accent shrink-0" aria-hidden /> : null}
          <span className="min-w-0 flex-1">
            <span className="flex items-center gap-1">
              {t.pinned ? <Pin className="size-3 text-muted" aria-hidden /> : null}
              <span className={cn("block truncate text-ui-body", active ? "font-medium text-foreground" : "font-normal")}>{displayTitle(t.title, copy.rail.untitled)}</span>
            </span>
            {run || t.archived || t.isolate || t.interrupted || (t.queued || 0) > 0 || t.preview ? (
              <span className="block truncate text-ui-caption text-muted">
                {run ? copy.rail.running : t.interrupted ? copy.rail.interrupted : (t.queued || 0) > 0 ? copy.rail.queued : t.archived ? copy.rail.archived : t.preview || (t.isolate ? copy.rail.isolated : "")}
              </span>
            ) : null}
          </span>
        </button>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            className="touch-reveal mt-1 mr-1 grid size-8 shrink-0 place-items-center rounded-md text-muted opacity-0 hover:bg-lift hover:text-foreground group-hover:opacity-100 group-focus-within:opacity-100 data-[state=open]:bg-lift data-[state=open]:text-foreground data-[state=open]:opacity-100 max-sm:opacity-100"
            aria-label={copy.rail.more}
            onClick={(e) => e.stopPropagation()}
          >
            <MoreHorizontal className="size-4" />
          </button>
        </DropdownMenuTrigger>
      </div>
      <DropdownMenuContent align="end" className="w-44" onCloseAutoFocus={(e) => e.preventDefault()}>
        <DropdownMenuItem onSelect={startRename}>{copy.rail.rename}</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => props.onFork?.(t)}>{copy.rail.fork}</DropdownMenuItem>
        {desktopWindow() ? <DropdownMenuItem onSelect={() => props.onPopOut?.(t)}>{copy.rail.popOut}</DropdownMenuItem> : null}
        <DropdownMenuItem onSelect={() => props.onOpenEditor?.(t)}>{copy.rail.openEditor}</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => props.onOpenTerminal?.(t)}>{copy.rail.openTerminal}</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => props.onPin?.(t, !t.pinned)}>{t.pinned ? copy.rail.unpin : copy.rail.pin}</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => props.onArchive?.(t, !t.archived)}>{t.archived ? copy.rail.unarchive : copy.rail.archive}</DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          className="text-danger"
          onPointerDown={(e) => {
            e.preventDefault();
            e.stopPropagation();
            setMenuOpen(false);
            props.onDelete?.(t);
          }}
          onSelect={(e) => {
            e.preventDefault();
            props.onDelete?.(t);
          }}
        >
          {copy.rail.delete}
        </DropdownMenuItem>
      </DropdownMenuContent>
      {metaOpen && !menuOpen ? (
        <SessionMetaCard
          thread={t}
          running={run}
          anchorRef={rowRef}
          onMouseEnter={scheduleMetaOpen}
          onMouseLeave={scheduleMetaClose}
        />
      ) : null}
    </DropdownMenu>
  );
}

/** 解析失败返回空字符串。否则用中等日期和短时间。iso 传给 Date.parse。 */
function formatCreated(iso: string): string {
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return "";
  return new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" }).format(t);
}

/** 没有 document 时不渲染。卡片挂到 document.body，宽 272。锚点滚出视口上下 8 像素就先不改位置。复制成功后勾保持 1200 毫秒。props 读取 thread、running、anchorRef、onMouseEnter、onMouseLeave。 */
function SessionMetaCard(props: {
  thread: Thread;
  running: boolean;
  anchorRef: RefObject<HTMLDivElement | null>;
  onMouseEnter: () => void;
  onMouseLeave: () => void;
}) {
  const copy = useCopy();
  const t = props.thread;
  const cardRef = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ left: 0, top: 0, ready: false });
  const [copied, setCopied] = useState(false);
  const title = displayTitle(t.title, copy.rail.untitled);
  const created = formatCreated(t.createdAt);
  const harness = shortHash(t.harness);
  const workspace = t.originWorkspace || t.workspace;
  const chips = [
    props.running ? copy.rail.running : "",
    t.pinned ? copy.rail.pinned : "",
    t.archived ? copy.rail.archived : "",
    t.isolate ? copy.rail.isolated : "",
  ].filter(Boolean);

  /** 优先放在锚点右侧 8 像素。放不下就放到左侧。底部超出时往上抬，至少留 8。 */
  const place = useCallback(() => {
    const anchor = props.anchorRef.current;
    const card = cardRef.current;
    if (!anchor) return;
    const r = anchor.getBoundingClientRect();
    if (r.bottom < 8 || r.top > window.innerHeight - 8) return;
    const w = card?.offsetWidth || 272;
    const h = card?.offsetHeight || 200;
    let left = r.right + 8;
    if (left + w > window.innerWidth - 8) left = Math.max(8, r.left - 8 - w);
    let top = r.top;
    if (top + h > window.innerHeight - 8) top = Math.max(8, window.innerHeight - 8 - h);
    setPos({ left, top, ready: true });
  }, [props.anchorRef]);

  useLayoutEffect(() => {
    place();
  }, [place, copied, chips.length]);

  useEffect(() => {
    window.addEventListener("scroll", place, true);
    window.addEventListener("resize", place);
    return () => {
      window.removeEventListener("scroll", place, true);
      window.removeEventListener("resize", place);
    };
  }, [place]);

  if (typeof document === "undefined") return null;

  return createPortal(
    <div
      ref={cardRef}
      role="complementary"
      aria-label={copy.rail.meta}
      data-testid="session-meta-card"
      className="fixed z-[60] w-[272px] overflow-hidden rounded-xl border border-border bg-card shadow-[var(--shadow-popover)]"
      style={{ left: pos.left, top: pos.top, visibility: pos.ready ? "visible" : "hidden" }}
      onMouseEnter={props.onMouseEnter}
      onMouseLeave={props.onMouseLeave}
    >
      <div className="px-3 py-2.5">
        <div className="text-ui-caption font-medium text-muted">{copy.rail.meta}</div>
        <div className="mt-1 truncate text-ui-body font-medium text-foreground">{title}</div>
        {chips.length ? (
          <div className="mt-1.5 flex flex-wrap gap-1">
            {chips.map((c) => (
              <span key={c} className="rounded-md bg-lift px-1.5 py-0.5 text-ui-badge text-muted">{c}</span>
            ))}
          </div>
        ) : null}
      </div>
      <div className="border-t border-border/50 px-3 py-2">
        <div className="text-ui-caption font-medium text-muted">{copy.rail.sessionId}</div>
        <div className="mt-1 flex items-center gap-1">
          <span className="min-w-0 flex-1 truncate font-mono text-ui-footnote text-foreground" title={t.id}>{t.id}</span>
          <button
            type="button"
            className="inline-flex h-6 shrink-0 items-center gap-1 rounded-md px-2 text-ui-caption font-medium text-muted hover:bg-lift hover:text-foreground"
            aria-label={copy.rail.copyId}
            onClick={async () => {
              if (!(await writeClipboard(t.id))) return;
              setCopied(true);
              window.setTimeout(() => setCopied(false), 1200);
            }}
          >
            <IconSwap
              on={copied}
              className="size-3"
              off={<CopyIcon className="size-3" aria-hidden />}
              live={<Check className="size-3" aria-hidden />}
            />
            {copied ? copy.rail.copied : copy.rail.copy}
          </button>
        </div>
      </div>
      {workspace ? (
        <MetaLine label={copy.rail.workspace} value={workspace} title={workspace} />
      ) : null}
      {created ? <MetaLine label={copy.rail.created} value={created} /> : null}
      {t.preview ? <MetaLine label={copy.rail.preview} value={t.preview} title={t.preview} /> : null}
      {t.model ? <MetaLine label={copy.rail.model} value={t.model} /> : null}
      {harness ? <MetaLine label={copy.rail.harness} value={harness} mono title={t.harness} /> : null}
    </div>,
    document.body,
  );
}

/** 标签在上，值在下。没传 title 就用值本身。mono 为真时用等宽字。props 读取 label、mono、title、value。 */
function MetaLine(props: { label: string; value: string; title?: string; mono?: boolean }) {
  return (
    <div className="border-t border-border/50 px-3 py-2">
      <div className="text-ui-caption font-medium text-muted">{props.label}</div>
      <div
        className={cn("mt-1 truncate text-ui-footnote text-foreground", props.mono && "font-mono text-ui-footnote")}
        title={props.title || props.value}
      >
        {props.value}
      </div>
    </div>
  );
}
