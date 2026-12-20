// 本文件拥有非会话模块共用的页面骨架：页头、下划线标签、分段、检查器抽屉，以及阅读型、列表详情型、工作台型三种布局。不拥有各模块里的内容和数据。各模块只从这里取外壳，不再各写各的标题字号、留白和标签样式。

import { useEffect, type ReactNode } from "react";
import { ArrowLeft, X } from "lucide-react";
import { cn } from "../../lib/utils";

/** ModuleHeader 的内容宽度档位。reading 为 720px 单列，wide 为 1152px，full 不限宽。 */
export type ModuleWidth = "reading" | "wide" | "full";

const WIDTH: Record<ModuleWidth, string> = {
  reading: "max-w-[720px]",
  wide: "max-w-6xl",
  full: "max-w-none",
};

/** moduleWidthClass 取出某一档宽度对应的类名，居中并带统一的左右留白。 */
export function moduleWidthClass(width: ModuleWidth = "wide") {
  return cn("mx-auto w-full px-6", WIDTH[width]);
}

/**
 * ModuleHeader 是所有非会话模块的页头：返回、标题、一句说明、至多一个主操作、可选标签条。
 * 标题固定用 display 档，说明固定用 body 档弱色。title 不换行，过长截断。
 * back 有值时在标题上方画返回。action 放主操作，其余操作放进 tabs 同一行的 aside。
 */
export function ModuleHeader(props: {
  title: string;
  subtitle?: string;
  action?: ReactNode;
  back?: { label: string; onClick: () => void };
  tabs?: ReactNode;
  width?: ModuleWidth;
  className?: string;
}) {
  return (
    <header className={cn("shrink-0 pt-6", props.className)} data-module-header>
      <div className={moduleWidthClass(props.width)}>
        {props.back ? (
          <button
            type="button"
            className="mb-3 inline-flex items-center gap-1.5 text-ui-footnote text-muted transition-colors hover:text-foreground"
            onClick={props.back.onClick}
          >
            <ArrowLeft className="size-3.5 shrink-0" aria-hidden />
            <span className="whitespace-nowrap">{props.back.label}</span>
          </button>
        ) : null}
        <div className="flex items-start justify-between gap-4">
          <div className="min-w-0">
            <h1 className="truncate text-ui-display font-semibold tracking-[-0.02em] text-foreground">{props.title}</h1>
            {props.subtitle ? (
              <p className="mt-1 max-w-[60ch] text-ui-body leading-[1.55] text-muted">{props.subtitle}</p>
            ) : null}
          </div>
          {props.action ? <div className="shrink-0">{props.action}</div> : null}
        </div>
        {props.tabs ? <div className="mt-4">{props.tabs}</div> : null}
      </div>
    </header>
  );
}

/** ModuleTabItem 是一个标签。count 为数字时在标签后画弱色计数，dot 为真时画一个强调点。 */
export type ModuleTabItem = { id: string; label: string; count?: number; dot?: boolean };

/** ModuleTabs 是全应用唯一的下划线标签。选项不换行，窄时横向滚动。aside 放在同一行右端。 */
export function ModuleTabs(props: {
  label: string;
  items: ModuleTabItem[];
  value: string;
  onChange: (id: string) => void;
  aside?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("flex items-end justify-between gap-3 border-b border-border/60", props.className)}>
      <div role="tablist" aria-label={props.label} className="flex min-w-0 gap-1 overflow-x-auto overflow-y-hidden [scrollbar-width:none]">
        {props.items.map((item) => {
          const on = props.value === item.id;
          return (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={on}
              className={cn(
                "relative -mb-px inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap border-b-2 px-3 pb-2 text-ui-body transition-colors",
                on ? "border-foreground font-medium text-foreground" : "border-transparent text-muted hover:text-foreground",
              )}
              onClick={() => props.onChange(item.id)}
            >
              {item.label}
              {typeof item.count === "number" ? <span className="text-ui-caption tabular-nums text-muted/80">{item.count}</span> : null}
              {item.dot ? <span className="size-1.5 rounded-full bg-accent" aria-hidden /> : null}
            </button>
          );
        })}
      </div>
      {props.aside ? <div className="mb-1.5 shrink-0">{props.aside}</div> : null}
    </div>
  );
}

/** ModuleSegment 是一组互斥的短选项，用于同一块内容里的筛选或模式。每个选项保持一行。 */
export function ModuleSegment(props: {
  label: string;
  value: string;
  options: { id: string; label: string }[];
  onChange: (id: string) => void;
  className?: string;
}) {
  return (
    <div role="group" aria-label={props.label} className={cn("inline-flex h-8 max-w-full items-center overflow-x-auto rounded-lg bg-lift p-0.5 [scrollbar-width:none]", props.className)}>
      {props.options.map((opt) => {
        const on = props.value === opt.id;
        return (
          <button
            key={opt.id}
            type="button"
            aria-pressed={on}
            className={cn(
              "h-7 shrink-0 whitespace-nowrap rounded-md px-2.5 text-ui-footnote transition-colors",
              on ? "bg-background text-foreground shadow-[var(--shadow-card)]" : "text-muted hover:text-foreground",
            )}
            onClick={() => props.onChange(opt.id)}
          >
            {opt.label}
          </button>
        );
      })}
    </div>
  );
}

/** ModuleSection 是页内一个分区：小节标题、可选说明和右端操作，内容放进圆角卡片或直接铺开。 */
export function ModuleSection(props: {
  title?: string;
  hint?: string;
  action?: ReactNode;
  children: ReactNode;
  bare?: boolean;
  className?: string;
}) {
  return (
    <section className={cn("mb-7", props.className)}>
      {props.title || props.action ? (
        <div className="mb-2 flex items-baseline justify-between gap-3 px-0.5">
          <div className="min-w-0">
            {props.title ? <h2 className="text-ui-body-l font-medium text-foreground">{props.title}</h2> : null}
            {props.hint ? <p className="mt-0.5 text-ui-footnote text-muted">{props.hint}</p> : null}
          </div>
          {props.action ? <div className="shrink-0">{props.action}</div> : null}
        </div>
      ) : null}
      {props.bare ? props.children : (
        <div className="overflow-hidden rounded-xl border border-border bg-card shadow-[var(--shadow-card)]">{props.children}</div>
      )}
    </section>
  );
}

/** ModuleRow 是分区卡片里的一行：左图标或头像、标题加说明、右端状态或操作。同一卡片里的行自带分隔线。 */
export function ModuleRow(props: {
  lead?: ReactNode;
  title: ReactNode;
  meta?: ReactNode;
  trail?: ReactNode;
  onClick?: () => void;
  active?: boolean;
  className?: string;
  testId?: string;
}) {
  const body = (
    <>
      {props.lead ? <span className="mt-0.5 shrink-0">{props.lead}</span> : null}
      <span className="min-w-0 flex-1 text-left">
        <span className="block truncate text-ui-body font-medium text-foreground">{props.title}</span>
        {props.meta ? <span className="mt-0.5 line-clamp-2 block text-ui-footnote leading-[1.45] text-muted">{props.meta}</span> : null}
      </span>
      {props.trail ? <span className="shrink-0 self-center text-ui-footnote text-muted">{props.trail}</span> : null}
    </>
  );
  const cls = cn(
    "flex w-full items-start gap-3 px-3.5 py-3 transition-colors duration-[var(--duration-fast)] ease-[var(--ease-out)] [&:not(:first-child)]:border-t [&:not(:first-child)]:border-border/70",
    props.onClick && "cursor-pointer hover:bg-lift/50",
    props.active && "bg-lift",
    props.className,
  );
  return props.onClick ? (
    <button type="button" data-testid={props.testId} className={cls} onClick={props.onClick}>{body}</button>
  ) : (
    <div data-testid={props.testId} className={cls}>{body}</div>
  );
}

/** ReadingLayout 是阅读型页面：页头固定，内容在 720px 单列里滚动。设置、关于用它。 */
export function ReadingLayout(props: { header: ReactNode; children: ReactNode; width?: ModuleWidth }) {
  return (
    <div className="flex h-full min-h-0 min-w-0 flex-col">
      {props.header}
      <div className="min-h-0 flex-1 overflow-y-auto overflow-x-hidden overscroll-contain">
        <div className={cn(moduleWidthClass(props.width ?? "reading"), "pb-16 pt-6")}>{props.children}</div>
      </div>
    </div>
  );
}

/**
 * SplitLayout 是列表加详情型页面：顶部页头，下面左列表右详情。列表宽 280px，窄屏时详情盖住列表，list 与 detail 各自滚动。
 * detail 为空时右侧画 empty。
 */
export function SplitLayout(props: {
  header?: ReactNode;
  toolbar?: ReactNode;
  list: ReactNode;
  detail: ReactNode | null;
  empty?: ReactNode;
  listWidth?: number;
  className?: string;
}) {
  const w = props.listWidth ?? 280;
  return (
    <div className={cn("flex h-full min-h-0 min-w-0 flex-col", props.className)}>
      {props.header}
      <div className="flex min-h-0 flex-1">
        <aside className="flex min-h-0 shrink-0 flex-col border-r border-border/60" style={{ width: w }}>
          {props.toolbar ? <div className="shrink-0 px-3 pb-2 pt-3">{props.toolbar}</div> : null}
          <div className="min-h-0 flex-1 overflow-y-auto px-2 pb-4">{props.list}</div>
        </aside>
        <div className="min-h-0 min-w-0 flex-1 overflow-y-auto">{props.detail ?? props.empty ?? null}</div>
      </div>
    </div>
  );
}

/**
 * StationLayout 是工作台型页面：页头加主区，右侧可挂一个检查器。inspector 有值时主区让出宽度，不再用覆盖层盖住内容。
 */
export function StationLayout(props: {
  header: ReactNode;
  children: ReactNode;
  inspector?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("flex h-full min-h-0 min-w-0 flex-col", props.className)}>
      {props.header}
      <div className="flex min-h-0 flex-1">
        <div className="min-h-0 min-w-0 flex-1 overflow-auto">{props.children}</div>
        {props.inspector}
      </div>
    </div>
  );
}

/**
 * ModuleInspector 是工作台右侧的检查器：标题、可选分段、可滚动内容和关闭。取代各模块自己的覆盖抽屉。
 * 宽屏并排占 360px，窄屏（容器宽度小于 720px）改为盖在主区右侧。
 */
export function ModuleInspector(props: {
  title: string;
  onClose: () => void;
  closeLabel: string;
  segments?: ReactNode;
  children: ReactNode;
  width?: number;
  /** 为真时始终盖在父容器右侧，不并排。父容器不是横向 flex 时用。 */
  overlay?: boolean;
}) {
  return (
    <aside
      className={cn(
        "absolute inset-y-0 right-0 z-20 flex min-h-0 flex-col border-l border-border bg-background shadow-[var(--shadow-popover)]",
        !props.overlay && "@[720px]:static @[720px]:shadow-none",
      )}
      style={{ width: `min(${props.width ?? 360}px, 100%)` }}
      data-module-inspector
    >
      <header className="flex shrink-0 items-center gap-2 border-b border-border/70 px-4 py-3">
        <h2 className="min-w-0 flex-1 truncate text-ui-body-l font-medium text-foreground">{props.title}</h2>
        <button
          type="button"
          className="grid size-8 place-items-center rounded-lg text-muted transition-colors hover:bg-lift hover:text-foreground"
          aria-label={props.closeLabel}
          onClick={props.onClose}
        >
          <X className="size-4" aria-hidden />
        </button>
      </header>
      {props.segments ? <div className="shrink-0 px-4 pt-3">{props.segments}</div> : null}
      <div className="min-h-0 flex-1 overflow-y-auto p-4">{props.children}</div>
    </aside>
  );
}

/**
 * ModuleSkeleton 是模块代码还在下载时的占位：一条标题、一行说明和几块内容。
 * 它有固定的高度结构，页面真正出来时不会跳；延迟 120 毫秒才显示，已经缓存的页面一闪而过时不会闪一下骨架。
 */
export function ModuleSkeleton(props: { rows?: number; className?: string }) {
  const rows = props.rows ?? 4;
  useEffect(() => {
    const root = document.documentElement;
    const settled = root.dataset.chrome === "settled";
    if (settled) delete root.dataset.chrome;
    return () => {
      if (settled) root.dataset.chrome = "settled";
    };
  }, []);
  return (
    <div
      className={cn("module-skeleton-in flex h-full min-h-0 flex-col", props.className)}
      style={{ animation: "yoyo-fade-in 160ms 120ms var(--ease-out) both" }}
      aria-busy="true"
      data-testid="module-skeleton"
    >
      <div className={cn(moduleWidthClass("wide"), "pt-6")}>
        <div className="skeleton-sweep h-6 w-40 rounded-lg" />
        <div className="skeleton-sweep is-soft mt-2 h-4 w-72 max-w-full rounded-md" />
        <div className="mt-6 space-y-2.5">
          {Array.from({ length: rows }).map((_, i) => (
            <div key={i} className="skeleton-sweep h-14 rounded-xl" style={{ opacity: 1 - i * 0.15 }} />
          ))}
        </div>
      </div>
    </div>
  );
}

/** ModuleEmpty 统一空态：一句话说明、一个主按钮、一个次级链接。图标可省。 */
export function ModuleEmpty(props: {
  icon?: ReactNode;
  title: string;
  body?: string;
  primary?: ReactNode;
  secondary?: ReactNode;
  className?: string;
}) {
  return (
    <div className={cn("flex flex-col items-center justify-center px-6 py-16 text-center", props.className)}>
      {props.icon ? <div className="mb-4 text-muted/80">{props.icon}</div> : null}
      <p className="text-ui-title-s font-semibold tracking-[-0.02em] text-pretty text-foreground">{props.title}</p>
      {props.body ? <p className="mt-2 max-w-[40ch] text-ui-body leading-[1.6] text-muted">{props.body}</p> : null}
      {props.primary ? <div className="mt-4">{props.primary}</div> : null}
      {props.secondary ? <div className="mt-2 text-ui-footnote text-muted">{props.secondary}</div> : null}
    </div>
  );
}
