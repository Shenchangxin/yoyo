// 本文件拥有命令面板里的动作、视频入口、设置项和会话。不拥有这些动作的实现。App 在打开时传入 threads 和回调。

import * as Dialog from "@radix-ui/react-dialog";
import { Command } from "cmdk";
import { useEffect, useState } from "react";
import {
  Bell,
  Blocks,
  Cpu,
  Shield,
  SlidersHorizontal,
  Wrench,
  Bot,
  Clapperboard,
  FileText,
  GitCompare,
  History,
  Images,
  Info,
  MessageSquarePlus,
  Pause,
  Play,
  PanelsTopLeft,
  PenLine,
  Puzzle,
  Search,
  Settings,
  Square,
} from "lucide-react";
import type { Lab, Thread, VideoProject } from "../lib/protocol";
import { isSubagentThread, threadChannel } from "../lib/protocol";
import { useCopy } from "../lib/i18n";
import { displayTitle } from "../lib/display-title";
import { chrome } from "../lib/chrome";
import { DEFAULT_KEYMAP, displayShortcut } from "../lib/keymap";
import { GROUP_ICONS, SETTINGS_SECTIONS, SETTINGS_TABS } from "./settings/registry";
import { useUI } from "../lib/store";
import { Kbd } from "../components/ui/kbd";
import { shownSeriesTitle } from "./video/drama-lib";
import { useStudioSelection } from "./video/workshop-store";
import { preloadModule } from "../lib/lazy-modules";

/** 设置分组图标名对应的组件。名字取自 registry 里的 GROUP_ICONS，认不出的用齿轮。 */
const GROUP_ICON_COMPONENTS = {
  bell: Bell,
  blocks: Blocks,
  cpu: Cpu,
  sliders: SlidersHorizontal,
  shield: Shield,
  wrench: Wrench,
} as const;

/** 按设置页签所在分组取图标。 */
function groupIconFor(group: keyof typeof GROUP_ICONS) {
  const name = GROUP_ICONS[group] as keyof typeof GROUP_ICON_COMPONENTS;
  return GROUP_ICON_COMPONENTS[name] || Settings;
}

/**
 * CommandPalette 在打开变为假时调用 onClose。退出没有 onQuit 时调用 chrome.close。暂停和恢复按 paused 切换。视频工程去掉 kind 为 game 的，最多 12 条。会话去掉子代理，最多 20 条。打开短片桌时先把 studioId 清空。
 * props 读取 open、onQuit、paused、videoProjects、threads，调用 onClose，调用 onNew，调用 onDiff，调用 onAbout，调用 onQuit，调用 onOpenHarness，调用 onLab，调用 onRunSuite，调用 onRunCycle，调用 onRunOverlay，调用 onSelectProject，调用 onSelectThread。
 */
export function CommandPalette(props: {
  open: boolean;
  threads: Thread[];
  videoProjects?: VideoProject[];
  onClose: () => void;
  onNew: () => void;
  /** 主循环不另起一条对话。其他表面仍可用这个入口回到那一条。 */
  showNewChat?: boolean;
  onLab: (lab: Lab) => void;
  onOpenHarness: () => void;
  onSelectThread: (t: Thread) => void;
  onSelectProject?: (p: VideoProject) => void;
  onDiff: () => void;
  onAbout?: () => void;
  onQuit?: () => void;
  paused?: boolean;
  onRunSuite?: () => void;
  onRunCycle?: () => void;
  onRunOverlay?: () => void;
}) {
  const copy = useCopy();
  const [query, setQuery] = useState("");
  // 每次打开都从空查询开始，不带着上一次的前缀。
  useEffect(() => {
    if (props.open) setQuery("");
  }, [props.open]);
  const typed = query.trim().length > 0;
  /** 设置项很多，默认不列出，只在输入关键词或以 / 开头时出现。以 / 开头时只匹配设置项，后面的字作为关键词。 */
  const filter = (value: string, search: string) => {
    let s = search.trim().toLowerCase();
    const v = value.toLowerCase();
    if (s.startsWith("/")) {
      if (!v.startsWith("settings")) return 0;
      s = s.slice(1).trim();
    }
    return !s || v.includes(s) ? 1 : 0;
  };
  return (
    <Dialog.Root open={props.open} onOpenChange={(v) => { if (!v) props.onClose(); }}>
      <Dialog.Portal>
        <Dialog.Overlay className="overlay-scrim fixed inset-0 z-50" />
        <Dialog.Content className="fixed left-1/2 top-[11vh] z-50 w-[min(640px,calc(100%-2rem))] -translate-x-1/2 overflow-hidden overscroll-contain rounded-xl border border-border bg-popover/95 backdrop-blur-xl shadow-[var(--shadow-popover)] focus:outline-none">
          <Dialog.Title className="sr-only">{copy.palette.title}</Dialog.Title>
          <Dialog.Description className="sr-only">{copy.palette.desc}</Dialog.Description>
          <Command label={copy.palette.title} filter={filter}>
            <div className="relative flex h-12 items-center gap-2.5 border-b border-border/80 px-4">
              <Search className="size-4 shrink-0 text-muted" aria-hidden />
              <Command.Input value={query} onValueChange={setQuery} placeholder={copy.palette.placeholder} autoComplete="off" />
              <Kbd>Esc</Kbd>
            </div>
            <Command.List className="overscroll-contain">
              <Command.Empty>{copy.palette.empty}</Command.Empty>
              <Command.Group heading={copy.palette.actions}>
                {props.showNewChat === false ? null : (
                <Command.Item value={`${copy.palette.newChat} new chat`} onSelect={() => { props.onNew(); props.onClose(); }}>
                  <MessageSquarePlus className="size-4 text-muted" />
                  {copy.palette.newChat}
                  <Kbd className="ml-auto">{displayShortcut(DEFAULT_KEYMAP.newChat)}</Kbd>
                </Command.Item>
                )}
                <Command.Item value={`${copy.palette.agent} agent`} onSelect={() => { useUI.getState().showConversation(); props.onClose(); }}>
                  <Square className="size-4 text-muted" />
                  {copy.palette.agent}
                </Command.Item>
                <Command.Item value={`${copy.palette.refreshDiff} refresh diff`} onSelect={() => { props.onDiff(); props.onClose(); }}>
                  <GitCompare className="size-4 text-muted" />
                  {copy.palette.refreshDiff}
                </Command.Item>
                <Command.Item value={`${copy.palette.about} about yoyo`} onSelect={() => { props.onAbout?.(); props.onClose(); }}>
                  <Info className="size-4 text-muted" />
                  {copy.palette.about}
                </Command.Item>
                <Command.Item value={`${copy.palette.quit} quit`} onSelect={() => { props.onQuit ? props.onQuit() : chrome.close(); props.onClose(); }}>
                  {copy.palette.quit}
                </Command.Item>
              </Command.Group>
              <Command.Group heading={copy.palette.rsi}>
                <Command.Item value={`${copy.palette.openHarness} harness overview rsi`} onMouseEnter={() => preloadModule("harness")} onFocus={() => preloadModule("harness")} onSelect={() => { props.onOpenHarness(); props.onClose(); }}>
                  {copy.palette.openHarness}
                </Command.Item>
                <Command.Item value={`${copy.palette.openSkills} skills market catalog`} onMouseEnter={() => preloadModule("skills")} onFocus={() => preloadModule("skills")} onSelect={() => { useUI.getState().openSkills(); props.onClose(); }}>
                  {copy.palette.openSkills}
                </Command.Item>
                <Command.Item value={`${copy.palette.openBuddy} buddy agent codex claude gemini 智能体`} onSelect={() => { useUI.getState().openBuddy(); props.onClose(); }}>
                  <Bot className="size-4 text-muted" />
                  {copy.palette.openBuddy}
                </Command.Item>
                <Command.Item value={`${copy.palette.openPages} pages library notes`} onMouseEnter={() => preloadModule("learn")} onFocus={() => preloadModule("learn")} onSelect={() => { useUI.getState().openPages(); props.onClose(); }}>
                  <FileText className="size-4 text-muted" />
                  {copy.palette.openPages}
                </Command.Item>
                <Command.Item value={`${copy.palette.pause} ${copy.palette.resume} workstation`} onSelect={() => { void import("../lib/client").then((api) => api.setPaused(!props.paused)); props.onClose(); }}>
                  {props.paused ? <Play className="size-4 text-muted" /> : <Pause className="size-4 text-muted" />}
                  {props.paused ? copy.palette.resume : copy.palette.pause}
                </Command.Item>
                <Command.Item value={`${copy.palette.openPacks} superpowers novel-to-game skill packs methodology domain`} onSelect={() => { useUI.getState().openPacks(); props.onClose(); }}>
                  {copy.palette.openPacks}
                </Command.Item>
                <Command.Item value={`${copy.palette.openVideo} video short drama`} onMouseEnter={() => preloadModule("video")} onFocus={() => preloadModule("video")} onSelect={() => { useUI.getState().openVideo(); props.onClose(); }}>
                  {copy.palette.openVideo}
                </Command.Item>
                <Command.Item value={`${copy.rsi.overview} overview`} onMouseEnter={() => preloadModule("harness")} onFocus={() => preloadModule("harness")} onSelect={() => { useUI.getState().openHarness("overview"); props.onClose(); }}>
                  {copy.rsi.overview}
                </Command.Item>
                <Command.Item value={`${copy.rsi.propose} evolve propose ace`} onSelect={() => { props.onLab("evolve"); props.onClose(); }}>
                  {copy.rsi.propose}
                </Command.Item>
                <Command.Item value={`${copy.rsi.prove} harbor prove eval`} onSelect={() => { props.onLab("harbor"); props.onClose(); }}>
                  {copy.rsi.prove}
                </Command.Item>
                <Command.Item value={`${copy.rsi.promote} harness refs checkout`} onSelect={() => { props.onLab("harness"); props.onClose(); }}>
                  {copy.rsi.promote}
                </Command.Item>
                <Command.Item value={`${copy.palette.runSuite} run eval suite`} onSelect={() => { props.onRunSuite?.(); props.onClose(); }}>
                  {copy.palette.runSuite}
                </Command.Item>
                <Command.Item value={`${copy.palette.runCycle} run evolve cycle`} onSelect={() => { props.onRunCycle?.(); props.onClose(); }}>
                  {copy.palette.runCycle}
                </Command.Item>
                <Command.Item value={`${copy.palette.runOverlay} evolve this thread overlay ppc`} onSelect={() => { props.onRunOverlay?.(); props.onClose(); }}>
                  {copy.palette.runOverlay}
                </Command.Item>
              </Command.Group>
              <Command.Group heading={copy.palette.videoGroup}>
                <Command.Item data-testid="palette-video-create" value={`${copy.palette.videoCreate} create generation`} onSelect={() => { useUI.getState().openVideoPane("create"); props.onClose(); }}>
                  <Images className="size-4 text-muted" aria-hidden />
                  {copy.palette.videoCreate}
                </Command.Item>
                <Command.Item data-testid="palette-video-studio" value={`${copy.palette.videoStudio} studio shorts 短片 trends topics hotlist 热榜`} onSelect={() => { useStudioSelection.getState().setStudioId(""); useUI.getState().openStudioDesk(); props.onClose(); }}>
                  <PenLine className="size-4 text-muted" aria-hidden />
                  {copy.palette.videoStudio}
                </Command.Item>
                <Command.Item data-testid="palette-video-drama" value={`${copy.palette.videoDrama} drama studio episode`} onSelect={() => { useUI.getState().openVideoPane("drama"); props.onClose(); }}>
                  <Clapperboard className="size-4 text-muted" aria-hidden />
                  {copy.palette.videoDrama}
                </Command.Item>
                <Command.Item data-testid="palette-video-canvas" value={`${copy.palette.videoCanvas} infinite canvas board`} onSelect={() => { useUI.getState().openVideoPane("canvas"); props.onClose(); }}>
                  <PanelsTopLeft className="size-4 text-muted" aria-hidden />
                  {copy.palette.videoCanvas}
                </Command.Item>
                <Command.Item data-testid="palette-video-assets" value={`${copy.palette.videoAssets} library stills`} onSelect={() => { useUI.getState().openVideoPane("assets"); props.onClose(); }}>
                  <Images className="size-4 text-muted" aria-hidden />
                  {copy.palette.videoAssets}
                </Command.Item>
                <Command.Item data-testid="palette-video-plugins" value={`${copy.palette.videoPlugins} wasm fibers`} onSelect={() => { useUI.getState().openVideoPane("plugins"); props.onClose(); }}>
                  <Puzzle className="size-4 text-muted" aria-hidden />
                  {copy.palette.videoPlugins}
                </Command.Item>
                <Command.Item data-testid="palette-video-tasks" value={`${copy.palette.videoTasks} history jobs`} onSelect={() => { useUI.getState().openVideoPane("tasks"); props.onClose(); }}>
                  <History className="size-4 text-muted" aria-hidden />
                  {copy.palette.videoTasks}
                </Command.Item>
                {(props.videoProjects || []).filter((p) => p.kind !== "game").slice(0, 12).map((p) => {
                  const title = p.kind === "drama" ? shownSeriesTitle(p.title, copy.video.untitled) : (p.title || p.id);
                  return (
                  <Command.Item
                    key={`${p.kind}-${p.id}`}
                    value={`${title} ${p.kind} video project`}
                    onSelect={() => {
                      props.onSelectProject?.(p);
                      props.onClose();
                    }}
                  >
                    {p.kind === "drama" ? <Clapperboard className="size-4 text-muted" aria-hidden /> : <PanelsTopLeft className="size-4 text-muted" aria-hidden />}
                    {title}
                    <span className="ml-auto text-ui-caption text-muted">{p.kind === "drama" ? copy.video.drama : copy.video.canvas}</span>
                  </Command.Item>
                  );
                })}
              </Command.Group>
              {typed ? (
              <Command.Group heading={copy.palette.settings}>
                {SETTINGS_TABS.map((t) => {
                  const GroupIcon = groupIconFor(t.group);
                  return (
                  <Command.Item
                    key={t.key}
                    value={`settings ${t.key} ${copy.settings.tabs[t.key]} ${copy.settings.groups[t.group]}`}
                    onMouseEnter={() => preloadModule("settings")}
                    onFocus={() => preloadModule("settings")}
                    onSelect={() => {
                      useUI.getState().openSettings(t.key);
                      props.onClose();
                    }}
                  >
                    <GroupIcon className="size-4 text-muted" />
                    {copy.settings.tabs[t.key]}
                    <span className="ml-auto text-ui-caption text-muted">{copy.settings.groups[t.group]}</span>
                  </Command.Item>
                  );
                })}
                {SETTINGS_SECTIONS.map((s) => (
                  <Command.Item
                    key={s.id}
                    value={`settings section ${s.id} ${s.keywords || ""} ${copy.settings.sections[s.titleKey]} ${copy.settings.tabs[s.tab]}`}
                    onMouseEnter={() => preloadModule("settings")}
                    onFocus={() => preloadModule("settings")}
                    onSelect={() => {
                      useUI.getState().openSettings(s.tab, s.id);
                      props.onClose();
                    }}
                  >
                    {copy.settings.sections[s.titleKey]}
                    <span className="ml-auto text-ui-caption text-muted">{copy.settings.tabs[s.tab]}</span>
                  </Command.Item>
                ))}
              </Command.Group>
              ) : null}
              {props.threads.some((t) => !isSubagentThread(t) && threadChannel(t) !== "learn") ? (
                <Command.Group heading={copy.palette.chats}>
                  {props.threads.filter((t) => !isSubagentThread(t) && threadChannel(t) !== "learn").slice(0, 20).map((t) => (
                    <Command.Item
                      key={t.id}
                      value={displayTitle(t.title, copy.rail.untitled) + " " + t.id}
                      onSelect={() => {
                        props.onSelectThread(t);
                        props.onClose();
                      }}
                    >
                      {displayTitle(t.title, copy.rail.untitled)}
                      {threadChannel(t) === "video" ? (
                        <span className="ml-auto text-ui-caption text-muted">{copy.rail.video}</span>
                      ) : null}
                    </Command.Item>
                  ))}
                </Command.Group>
              ) : null}
              {props.threads.some((t) => !isSubagentThread(t) && threadChannel(t) === "learn") ? (
                <Command.Group heading={copy.rail.pages}>
                  {props.threads.filter((t) => !isSubagentThread(t) && threadChannel(t) === "learn").slice(0, 12).map((t) => (
                    <Command.Item
                      key={t.id}
                      value={`${copy.rail.pages} ${displayTitle(t.title, copy.rail.untitled)} ${t.id}`}
                      onSelect={() => {
                        props.onSelectThread(t);
                        props.onClose();
                      }}
                    >
                      {displayTitle(t.title, copy.rail.untitled)}
                      <span className="ml-auto text-ui-caption text-muted">{copy.rail.pages}</span>
                    </Command.Item>
                  ))}
                </Command.Group>
              ) : null}
            </Command.List>
          </Command>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
