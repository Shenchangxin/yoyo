/**
 * 拥有：设置里「本地模型」这一页：推理引擎和下载位置，以及模型商店（下载、启动、停止、删除）。
 * 不拥有：模型菜单。启动并探活之后，模型作为聊天连接出现在作曲栏。
 */
import { useEffect, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import { toast } from "../../lib/toast";
import { useCopy } from "../../lib/i18n";
import { videoCall } from "../../lib/client";
import { errMessage } from "../../lib/normalize";
import { cn } from "../../lib/utils";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { SettingRow, SettingSection, SettingSegmented, SettingValueRow } from "./SettingChrome";
import { ProviderMark } from "./ProviderMark";
import { useUI } from "../../lib/store";
import { describeUnavailable, engineButton, fillVars, hostBlocker, isBlocked, kitPhase, modelFace, type HostBlocker, type KitPhase, type UnavailableReason } from "./local-models-rules";
import { VoiceDesk } from "./VoiceModels";
import type { SettingsHost } from "./host";

type LocalText = import("../../lib/copy").Copy["settings"]["localModels"];

type LocalModel = {
  id: string;
  name: string;
  display_name?: string;
  engine?: string;
  engine_label?: string;
  engine_display_name?: string;
  offload_mode?: string;
  quant?: string;
  download_bytes?: number;
  memory_bytes?: number;
  state: string;
  fits_now?: boolean;
  best_for_host?: boolean;
  suitability_rank?: number;
  estimated_tokens_per_second?: number;
  recommended?: boolean;
  context_tokens?: number;
  progress?: number;
  done_bytes?: number;
  total_bytes?: number;
  bytes_per_second?: number;
  phase?: string;
  step?: string;
  source?: string;
  error_code?: string;
  error_detail?: string;
  downloadable?: boolean;
  unavailable?: UnavailableReason;
};

type LocalHost = {
  ram_total_bytes?: number;
  disk_free_bytes?: number;
  gpus?: { name?: string; total_bytes?: number; free_bytes?: number }[];
};

type LocalKit = {
  state?: string;
  phase?: string;
  name?: string;
  engines?: string;
  source?: string;
  detail?: string;
  version?: string;
  pinned_version?: string;
  outdated?: boolean;
  path?: string;
  bytes_done?: number;
  bytes_total?: number;
  bytes_per_second?: number;
};

type LocalView = {
  /** rev 每出一份快照加一。更小的编号是更早的响应，不能盖掉已经显示的状态。 */
  rev?: number;
  available?: boolean;
  reason?: string;
  detail?: string;
  tool_version?: string;
  kit?: LocalKit;
  host?: LocalHost;
  models?: LocalModel[];
};

type StoreFilter = "all" | "mine";

/** POLL_MS 是下载和启动进行中读快照的间隔。 */
const POLL_MS = 300;

/** WATCH_MS 是点了启动之后继续向工具包核对状态的时间。目录慢一拍时，界面不能停在启动前。 */
const WATCH_MS = 120_000;

/** LocalModelsSettings 是「本地模型」页。host.refresh 在目录变化后刷新健康状态，host.onBrowse 选下载位置。 */
export function LocalModelsSettings({ host }: { host: SettingsHost }) {
  const copy = useCopy();
  const text = copy.settings.localModels;
  const [view, setView] = useState<LocalView | null>(null);
  const [busy, setBusy] = useState("");
  const [path, setPath] = useState("");
  const [pathTouched, setPathTouched] = useState(false);
  const [pending, setPending] = useState<Record<string, string>>({});
  const [filter, setFilter] = useState<StoreFilter>("all");
  const [holdDownload, setHoldDownload] = useState(false);
  const [refreshing, setRefreshing] = useState(false);
  const viewRef = useRef(view);
  const pendingRef = useRef(pending);
  const holdRef = useRef(false);
  const holdRev = useRef(0);
  const revRef = useRef(0);
  const watchRef = useRef<Record<string, number>>({});
  const diskAt = useRef(0);
  const alive = useRef(true);
  viewRef.current = view;
  pendingRef.current = pending;
  const savedPath = view?.kit?.path || "";

  function setHold(on: boolean) {
    holdRef.current = on;
    setHoldDownload(on);
  }

  function apply(next: LocalView | null | undefined) {
    if (!next) return;
    const rev = next.rev || 0;
    if (rev > 0 && rev < revRef.current) return;
    if (rev > 0) revRef.current = rev;
    setView((cur) => {
      const curRev = cur?.rev || 0;
      if (rev > 0 && curRev > rev) return cur;
      return next;
    });
    for (const model of next.models || []) {
      if (model.state === "loaded" || model.state === "failed") delete watchRef.current[model.id];
    }
    if ((next.models || []).some((model) => model.state === "loaded")) void host.refresh?.();
  }

  async function load(refresh: boolean) {
    apply((await videoCall("localmodels.status", { refresh })) as LocalView);
  }

  function watching() {
    const now = Date.now();
    const models = viewRef.current?.models || [];
    let hot = false;
    for (const [id, until] of Object.entries(watchRef.current)) {
      const model = models.find((item) => item.id === id);
      if ((model && (model.state === "loaded" || model.state === "failed")) || until < now) {
        delete watchRef.current[id];
        continue;
      }
      hot = true;
    }
    return hot;
  }

  useEffect(() => {
    alive.current = true;
    return () => {
      alive.current = false;
    };
  }, []);

  async function reloadCatalog() {
    setRefreshing(true);
    try {
      await load(true);
    } catch (e) {
      toast.error(errMessage(e));
    } finally {
      if (alive.current) setRefreshing(false);
    }
  }

  useEffect(() => {
    if (!pathTouched && savedPath) setPath(savedPath);
  }, [savedPath, pathTouched]);

  useEffect(() => {
    if (!holdDownload || !view?.kit) return;
    const rev = view.rev || 0;
    // 点击时那一帧还是旧的“可更新”。编号没有往前走，就继续显示正在更新。
    if (rev <= holdRev.current) return;
    const state = view.kit.state;
    if (state === "downloading") return;
    if (state === "failed" || state === "missing" || state === "ready") {
      const outdated = !!view.kit.outdated && !view.kit.detail;
      if (state === "ready" && outdated) return;
      setHold(false);
    }
  }, [holdDownload, view]);

  useEffect(() => {
    // 先用内存里的快照把页面撑起来，再向工具包要一次目录，已经在跑的模型才会显示成运行中。
    void load(false).catch(() => setView((cur) => cur ?? { models: [] }));
    void load(true).catch(() => undefined);
    const timer = window.setInterval(() => {
      const current = viewRef.current;
      const models = current?.models || [];
      const live =
        models.some((m) => m.state === "downloading" || m.state === "loading") ||
        current?.kit?.state === "downloading" ||
        holdRef.current ||
        Object.keys(pendingRef.current).length > 0;
      const armed = watching();
      if (!live && !armed) return;
      // 启动中读内存。目录还停在启动前时，隔一会儿再问工具包，避免把 Python 拉得太勤。
      const askDisk = !live && armed;
      if (askDisk && Date.now() - diskAt.current < 1500) return;
      if (askDisk) diskAt.current = Date.now();
      void load(askDisk).catch(() => undefined);
    }, POLL_MS);
    return () => {
      window.clearInterval(timer);
    };
    // 打开时问一次目录。进行中的下载和启动靠轮询。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function act(id: string, method: string, params: Record<string, unknown> = {}) {
    const verb = method.split(".").pop() || "";
    const key = verb === "prepare" ? "kit" : id;
    const optimistic = verb === "download" || verb === "prepare" ? "downloading" : verb === "load" ? "loading" : "";
    if (verb === "load" && id) watchRef.current[id] = Date.now() + WATCH_MS;
    if (verb === "cancel") setHold(false);
    if (verb === "prepare") {
      holdRev.current = viewRef.current?.rev || 0;
      setHold(true);
    }
    if (optimistic) setPending((cur) => ({ ...cur, [key]: optimistic }));
    setBusy(id + method);
    try {
      apply((await videoCall(method, { id, ...params })) as LocalView);
    } catch (e) {
      if (verb === "prepare") setHold(false);
      toast.error(explain(text.errors as Record<string, string>, e));
    } finally {
      if (optimistic) {
        setPending((cur) => {
          const next = { ...cur };
          delete next[key];
          return next;
        });
      }
      setBusy("");
    }
  }

  const kit = kitPhase(view?.kit?.state, view !== null, holdDownload || pending.kit === "downloading");
  const models = [...(view?.models || [])].sort(byStatus).map((model) => {
    const want = pending[model.id];
    if (!want || model.state === "downloading" || model.state === "loading" || model.state === "loaded") return model;
    return { ...model, state: want };
  });
  const shown = filter === "mine" ? models.filter((model) => modelFace(model).mine) : models;
  const version = view?.tool_version || view?.kit?.version;
  const pinned = view?.kit?.pinned_version || "";
  const pinOutdated = !!view?.kit?.outdated && pinned !== "";
  const outdated = kit === "ready" && pinOutdated;
  const action = engineButton(kit, kit === "failed" ? pinOutdated : outdated);
  // 更新进行中服务端仍是 downloading。已经装过的引擎不要因此把商店和语音收成“先准备引擎”。
  const hadKit = !!(view?.tool_version || view?.kit?.version);
  const catalogPending = (kit === "checking" || kit === "ready") && models.length === 0 && !view?.tool_version && !view?.detail;
  const hardware = hostLine(view?.host);
  const locked = kit === "downloading";
  // 引擎就绪后，如果每一颗模型都被同一类整机原因拦住，顶部只说一次，卡片上不再逐个重复。
  const blocker = kit === "ready" ? hostBlocker(models.map(toRuleModel)) : null;

  return (
    <>
      <SettingSection
        id="local-engine"
        title={copy.settings.sections.localEngine}
        description={text.desc}
        footnote={version ? `${text.tool} ${version}` : undefined}
        headerActions={
          <>
            <Button
              size="sm"
              variant="lift"
              disabled={busy !== "" || refreshing}
              aria-busy={refreshing || undefined}
              onClick={() => void reloadCatalog()}
            >
              <RefreshCw className={cn("size-3.5", refreshing && "animate-spin")} aria-hidden />
              {refreshing ? text.refreshing : text.refresh}
            </Button>
            {action ? (
              <Button size="sm" variant="lift" disabled={busy !== "" || refreshing} onClick={() => void act("", "localmodels.prepare")}>
                {action === "retry" ? text.retry : action === "update" ? fillVars(text.kitUpdate, { version: pinned }) : text.prepare}
              </Button>
            ) : null}
          </>
        }
      >
        {kit === "checking" ? (
          <SettingRow title={text.catalogLoading} />
        ) : (
          <EngineStatus
            kit={kit}
            view={view}
            text={text}
            outdated={pinOutdated}
            onCancel={() => void act("kit", "localmodels.cancel")}
          />
        )}
        <SettingRow stack title={text.location} description={text.locationHint}>
          <div className="flex w-full items-center gap-2">
            <Input
              aria-label={text.location}
              className="h-8 flex-1 font-mono text-ui-footnote"
              value={pathTouched ? path : savedPath || path}
              disabled={locked}
              onChange={(e) => {
                setPathTouched(true);
                setPath(e.target.value);
              }}
            />
            <Button
              variant="lift"
              disabled={locked}
              onClick={async () => {
                const picked = await host.onBrowse();
                if (!picked) return;
                setPathTouched(true);
                setPath(picked);
                await act("", "localmodels.setRoot", { path: picked });
                setPathTouched(false);
              }}
            >
              {copy.settings.browse}
            </Button>
            {pathTouched && path.trim() && path.trim() !== savedPath ? (
              <Button
                variant="lift"
                disabled={locked}
                onClick={async () => {
                  await act("", "localmodels.setRoot", { path: path.trim() });
                  setPathTouched(false);
                }}
              >
                {text.useLocation}
              </Button>
            ) : null}
          </div>
        </SettingRow>
        {hardware ? <SettingValueRow title={text.hardware} value={hardware} /> : null}
      </SettingSection>

      {kit === "checking" || kit === "ready" || models.length > 0 || (kit === "downloading" && hadKit) ? (
        <SettingSection
          id="local-store"
          bare
          title={copy.settings.sections.localStore}
          description={text.storeHint}
          headerActions={
            models.length > 0 ? (
              <SettingSegmented
                id="local-store-filter"
                ariaLabel={text.store}
                value={filter}
                options={[
                  { value: "all" as StoreFilter, label: text.filterAll },
                  { value: "mine" as StoreFilter, label: text.filterMine },
                ]}
                onChange={setFilter}
              />
            ) : undefined
          }
        >
          {blocker ? <HostBlockerCard blocker={blocker} text={text} checking={busy !== ""} onRecheck={() => void load(true).catch((e) => toast.error(errMessage(e)))} /> : null}
          {catalogPending ? <p className="px-1 text-ui-footnote leading-[1.5] text-muted">{text.catalogLoading}</p> : null}
          {view?.detail && kit === "ready" && models.length === 0 ? <p className="px-1 text-ui-footnote leading-[1.5] text-muted">{view.detail}</p> : null}
          {!catalogPending && shown.length > 0 ? (
            <div className="grid gap-3 sm:grid-cols-2">
              {shown.map((model) => (
                <ModelCard
                  key={model.id}
                  model={model}
                  text={text}
                  hostBlocked={blocker !== null}
                  busy={busy !== "" && busy !== model.id + "localmodels.cancel"}
                  onAct={(method) => void act(model.id, method)}
                />
              ))}
            </div>
          ) : !catalogPending ? (
            <p className="px-1 text-ui-footnote leading-[1.5] text-muted">{models.length === 0 ? text.empty : text.emptyMine}</p>
          ) : null}
        </SettingSection>
      ) : (
        <SettingSection id="local-store" title={copy.settings.sections.localStore} description={text.storeHint}>
          <SettingRow title={pinOutdated ? text.storeAfterUpdate : text.storeNeedsEngine} />
        </SettingSection>
      )}
      <VoiceDesk
        ready={kit === "ready" || (kit === "downloading" && hadKit)}
        mine={filter === "mine"}
        pendingUpdate={pinOutdated && kit !== "ready"}
      />
    </>
  );
}

/** EngineStatus 是引擎区块里的状态行：就绪、未准备、失败或正在准备，同一时刻只画一种。 */
function EngineStatus({ kit, view, text, outdated, onCancel }: { kit: KitPhase; view: LocalView | null; text: LocalText; outdated: boolean; onCancel: () => void }) {
  const info = view?.kit;
  if (kit === "downloading") {
    const source = info?.source ? `${text.fromSource} ${info.source}` : "";
    return (
      <SettingRow stack title={kitTitle(info, text)} description={source}>
        <div className="flex w-full flex-col gap-2">
          <DownloadMeter
            label={kitActivity(info, text)}
            done={info?.bytes_done || 0}
            total={info?.bytes_total || 0}
            rate={info?.bytes_per_second || 0}
            phase={info?.phase}
            source={info?.bytes_done ? info.source : ""}
            text={text}
          />
          <div>
            <Button size="sm" variant="ghost" onClick={onCancel}>
              {text.cancel}
            </Button>
          </div>
        </div>
      </SettingRow>
    );
  }
  if (kit === "ready") {
    const installed = view?.tool_version || info?.version || "";
    const problem = info?.detail ? reason(text.errors as Record<string, string>, view?.reason, info.detail) : "";
    const description = problem
      ? problem
      : outdated
        ? fillVars(text.kitOutdated, { installed: installed || text.tool, version: info?.pinned_version || "" })
        : info?.engines || text.engines;
    return (
      <SettingRow title={problem ? text.kitUpdateFailed : text.kitReady} description={description}>
        <StatusChip tone={problem ? "failed" : "loaded"} label={problem ? text.failed : text.downloaded} />
      </SettingRow>
    );
  }
  if (kit === "failed") {
    if (outdated) {
      const problem = info?.detail ? reason(text.errors as Record<string, string>, view?.reason, info.detail) : "";
      return (
        <SettingRow
          title={text.kitUpdateFailed}
          description={problem || fillVars(text.kitResume, { version: info?.pinned_version || "" })}
        >
          <StatusChip tone="failed" label={text.failed} />
        </SettingRow>
      );
    }
    return (
      <SettingRow
        title={text.kitFailed}
        description={reason(text.errors as Record<string, string>, view?.reason, view?.detail || info?.detail)}
      >
        <StatusChip tone="failed" label={text.failed} />
      </SettingRow>
    );
  }
  return (
    <SettingRow title={text.kitMissing} description={text.enginesHint}>
      <StatusChip tone="absent" label={text.missing} />
    </SettingRow>
  );
}

/** StatusChip 是一个状态点加一个字。tone 取自模型或引擎的状态，同一状态在整页里长得一样。 */
function StatusChip({ tone, label }: { tone: string; label: string }) {
  const dot =
    tone === "loaded"
      ? "bg-accent"
      : tone === "loading" || tone === "downloading"
        ? "bg-accent/50 motion-safe:animate-pulse"
        : tone === "failed"
          ? "bg-red-500"
          : tone === "idle"
            ? "bg-muted"
            : "border border-muted";
  return (
    <span className="inline-flex h-5 shrink-0 items-center gap-1.5 text-ui-caption text-muted">
      <span aria-hidden className={cn("size-1.5 rounded-full", dot)} />
      {label}
    </span>
  );
}

/** ModelCard 是商店里的一颗模型。每个状态只有一个主操作，进度只在进行中出现。 */
function ModelCard({
  model,
  text,
  busy,
  hostBlocked,
  onAct,
}: {
  model: LocalModel;
  text: LocalText;
  busy: boolean;
  /** hostBlocked 为真时整机原因已经在页面顶部说过，卡片不再重复同一句。 */
  hostBlocked: boolean;
  onAct: (method: string) => void;
}) {
  const face = modelFace(model);
  const blocked = isBlocked(toRuleModel(model));
  const name = model.display_name || model.name || model.id;
  const engine = model.engine_display_name || model.engine_label || model.engine || "";
  const working = face.cancel;
  const onDisk = model.state === "loaded" || model.state === "idle" || model.state === "loading" || model.state === "failed";
  const facts = [
    model.quant,
    model.context_tokens ? formatTokens(model.context_tokens) : "",
    model.download_bytes ? `${text.downloadSize} ${formatBytes(model.download_bytes)}` : "",
    model.memory_bytes ? `${text.memoryNeed} ${formatBytes(model.memory_bytes)}` : "",
    model.fits_now === true ? text.fits : model.fits_now === false && face.status !== "tight" ? text.tight : "",
  ].filter(Boolean);
  return (
    <article className="flex min-w-0 flex-col gap-3 rounded-xl border border-border bg-card p-3">
      <div className="flex min-w-0 items-start gap-3">
        <ProviderMark id={modelBrand(model)} className="size-10 shrink-0" />
        <div className="min-w-0 flex-1">
          <div className="flex min-w-0 items-center gap-2">
            <span className="min-w-0 flex-1 truncate text-ui-body font-medium text-foreground">{name}</span>
            <StatusChip tone={chipTone(face.status)} label={stateLabel(face.status, text)} />
          </div>
          <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
            {engine ? <span className="inline-flex h-5 items-center rounded-full bg-lift px-2 text-ui-caption text-foreground">{text.engine} · {engine}</span> : null}
            {model.estimated_tokens_per_second ? (
              <span className="inline-flex h-5 items-center rounded-full bg-lift px-2 text-ui-caption tabular-nums text-muted">{Math.round(model.estimated_tokens_per_second)} tok/s</span>
            ) : null}
            {onDisk && model.best_for_host ? (
              <span className="inline-flex h-5 items-center rounded-full bg-lift px-2 text-ui-caption text-foreground">{text.bestForHost}</span>
            ) : model.recommended ? (
              <span className="inline-flex h-5 items-center rounded-full bg-lift px-2 text-ui-caption text-muted">{text.recommended}</span>
            ) : null}
          </div>
        </div>
      </div>
      {facts.length > 0 ? <p className="text-ui-footnote leading-[1.5] text-muted">{facts.join(" · ")}</p> : null}
      {working ? (
        <DownloadMeter
          label={modelActivity(model, text)}
          done={model.done_bytes || 0}
          total={model.phase === "verify" ? model.total_bytes || model.done_bytes || 0 : model.total_bytes || 0}
          rate={model.bytes_per_second || 0}
          phase={model.phase}
          source={model.done_bytes ? model.source : ""}
          text={text}
        />
      ) : null}
      {blocked && !hostBlocked && model.unavailable ? (
        <p className="text-ui-caption leading-[1.45] text-muted">{unavailableText(model.unavailable, text)}</p>
      ) : null}
      {model.error_detail || model.error_code ? (
        <p className="text-ui-caption leading-[1.45] text-muted">{reason(text.errors as Record<string, string>, model.error_code, model.error_detail)}</p>
      ) : null}
      <div className="mt-auto flex flex-wrap gap-2">
        {face.primary === "download" ? (
          <Button size="sm" variant="lift" disabled={busy || blocked} onClick={() => onAct("localmodels.download")}>{blocked ? text.hostBlock.unavailable : text.download}</Button>
        ) : null}
        {face.primary === "load" ? (
          <Button size="sm" variant="lift" disabled={busy} onClick={() => onAct("localmodels.load")}>{text.start}</Button>
        ) : null}
        {face.stop ? (
          <Button size="sm" variant="lift" disabled={busy} onClick={() => onAct("localmodels.unload")}>{text.stop}</Button>
        ) : null}
        {face.retry ? (
          <Button size="sm" variant="lift" disabled={busy} onClick={() => onAct(face.retry === "load" ? "localmodels.load" : "localmodels.download")}>{text.retry}</Button>
        ) : null}
        {face.cancel ? <Button size="sm" variant="ghost" onClick={() => onAct("localmodels.cancel")}>{text.cancel}</Button> : null}
        {face.remove ? (
          <Button size="sm" variant="ghost" disabled={busy} onClick={() => onAct("localmodels.remove")}>{text.remove}</Button>
        ) : null}
      </div>
    </article>
  );
}

/** toRuleModel 取出判断「被拦住」要用的几个字段。 */
function toRuleModel(model: LocalModel) {
  return { state: model.state, downloadable: model.downloadable, unavailable: model.unavailable };
}

/** unavailableText 把工具包给的一条原因翻成当前语言的一句话。 */
function unavailableText(reason: UnavailableReason, text: LocalText): string {
  const described = describeUnavailable(reason, formatBytes);
  const table = text.unavailable as Record<string, string>;
  return fillVars(table[described.key] || table.generic, described.vars);
}

/** HostBlockerCard 在整台电脑都跑不了本地模型时，只在商店顶部说一次原因，并给出两条出路：改用云端模型，或处理好后重新检查。 */
function HostBlockerCard({ blocker, text, checking, onRecheck }: { blocker: HostBlocker; text: LocalText; checking: boolean; onRecheck: () => void }) {
  const openSettings = useUI((s) => s.openSettings);
  const block = text.hostBlock;
  const title = blocker.code === "DRIVER_UPDATE_REQUIRED" ? block.driverTitle : blocker.code === "RUNTIME_DEPENDENCY_MISSING" ? block.runtimeTitle : block.gpuTitle;
  const hint = blocker.code === "DRIVER_UPDATE_REQUIRED" ? block.driverHint : blocker.code === "RUNTIME_DEPENDENCY_MISSING" ? block.runtimeHint : block.gpuHint;
  return (
    <section role="region" aria-label={block.region} className="mb-3 flex min-w-0 flex-col gap-3 rounded-xl border border-border bg-card p-3">
      <div className="flex min-w-0 items-start gap-2">
        <span aria-hidden className="mt-1.5 size-1.5 shrink-0 rounded-full bg-red-500" />
        <div className="min-w-0 flex-1">
          <div className="text-ui-body font-medium text-foreground">{title}</div>
          <p className="mt-1 text-ui-footnote leading-[1.5] text-foreground">{unavailableText(blocker, text)}</p>
          <p className="mt-1 text-ui-footnote leading-[1.5] text-muted">{hint}</p>
        </div>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="lift" onClick={() => openSettings("provider")}>{block.useCloud}</Button>
        <Button size="sm" variant="ghost" disabled={checking} onClick={onRecheck}>{block.recheck}</Button>
      </div>
    </section>
  );
}

function modelBrand(model: LocalModel): string {
  const blob = `${model.id} ${model.name} ${model.display_name || ""}`.toLowerCase();
  if (blob.includes("qwen")) return "qwen";
  if (blob.includes("deepseek")) return "deepseek";
  if (blob.includes("gemma") || blob.includes("gemini")) return "gemini";
  if (blob.includes("kimi") || blob.includes("moonshot")) return "kimi";
  if (blob.includes("glm") || blob.includes("chatglm")) return "zai";
  if (blob.includes("grok")) return "grok";
  if (blob.includes("gpt") || blob.includes("openai")) return "openai";
  if (blob.includes("claude")) return "claude";
  return "custom";
}

function chipTone(status: string): string {
  if (status === "tight") return "idle";
  if (status === "unavailable") return "absent";
  return status;
}

function stateLabel(state: string, text: LocalText): string {
  switch (state) {
    case "loaded":
      return text.running;
    case "idle":
      return text.downloaded;
    case "tight":
      return text.tight;
    case "downloading":
      return text.downloading;
    case "loading":
      return text.starting;
    case "failed":
      return text.failed;
    case "unavailable":
      return text.hostBlock.unavailable;
    default:
      return text.missing;
  }
}

function reason(errors: Record<string, string>, code?: string, detail?: string): string {
  const known = code ? errors[code] : "";
  if (known && detail && !detail.includes(code || "")) return `${known} ${detail}`;
  return known || detail || "";
}

function explain(errors: Record<string, string>, err: unknown): string {
  const raw = errMessage(err);
  for (const code of Object.keys(errors)) {
    if (raw.includes(code)) return errors[code];
  }
  return raw;
}

function byStatus(a: LocalModel, b: LocalModel): number {
  return rank(a) - rank(b);
}

function rank(model: LocalModel): number {
  const state = ["loaded", "loading", "downloading", "idle", "failed", "absent"].indexOf(model.state);
  const base = state < 0 ? 9 : state;
  const suit = model.suitability_rank && model.suitability_rank > 0 ? model.suitability_rank : 999;
  return base * 100000 + (model.best_for_host ? 0 : 10000) + suit * 10 + (model.recommended ? 0 : 5) + (model.fits_now === false ? 1 : 0);
}

function hostLine(host?: LocalHost): string {
  if (!host) return "";
  const gpus = (host.gpus || [])
    .filter((gpu) => gpu.name)
    .map((gpu) => {
      const total = formatBytes(gpu.total_bytes || 0);
      const free = formatBytes(gpu.free_bytes || 0);
      return free && total ? `${gpu.name} ${free} free / ${total}` : `${gpu.name} ${total}`;
    });
  const ram = host.ram_total_bytes ? `RAM ${formatBytes(host.ram_total_bytes)}` : "";
  return [...gpus, ram].filter(Boolean).join(" · ");
}

function kitTitle(kit: LocalKit | undefined, text: LocalText): string {
  const engines = kit?.engines || text.engines;
  if (kit?.phase === "verify") return `${text.phaseVerify} · ${engines}`;
  if (kit?.phase === "extract") return `${text.phaseExtract} · ${engines}`;
  return `${text.phaseDownload} · ${engines}`;
}

function kitActivity(kit: LocalKit | undefined, text: LocalText): string {
  if (kit?.phase === "verify") return text.phaseVerify;
  if (kit?.phase === "extract") return text.phaseExtract;
  if (!kit?.bytes_done && kit?.source) return `${text.connecting} ${kit.source}`;
  return text.phaseDownload;
}

function modelActivity(model: LocalModel, text: LocalText): string {
  if (model.phase === "verify") return text.checkingFile;
  if (model.phase === "warm") return text.warmingUp;
  if (model.state === "loading" || model.phase === "load") return text.starting;
  if (model.step === "engine") return text.downloadingEngine;
  if (!model.done_bytes && model.source) return `${text.connecting} ${model.source}`;
  return text.downloadingWeights;
}

function DownloadMeter({
  label,
  done,
  total,
  rate,
  phase,
  source,
  text,
}: {
  label: string;
  done: number;
  total: number;
  rate: number;
  phase?: string;
  source?: string;
  text: LocalText;
}) {
  const checking = phase === "verify";
  const pct = checking ? 100 : total > 0 ? Math.min(100, (done / total) * 100) : 0;
  const indeterminate = !checking && total <= 0;
  const amount = total > 0 ? `${formatByteCount(done)} / ${formatByteCount(total)}` : done > 0 ? formatByteCount(done) : "";
  const speed = !checking && rate > 0 ? `${formatByteCount(rate)}/s` : "";
  const eta = !checking && rate > 0 && total > done ? remaining(Math.ceil((total - done) / rate), text.remaining) : "";
  const bits = [!indeterminate ? `${Math.floor(pct)}%` : "", amount, speed, eta, source || ""].filter(Boolean);
  return (
    <div className="flex w-full flex-col gap-1.5">
      <div className="flex items-baseline justify-between gap-3 text-ui-caption">
        <span className="min-w-0 truncate text-foreground">{label}</span>
        <span className="shrink-0 tabular-nums text-muted">{bits.join(" · ")}</span>
      </div>
      <span
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={indeterminate ? undefined : Math.round(pct)}
        className="block h-1.5 overflow-hidden rounded-full bg-border"
      >
        <span
          className={indeterminate ? "block h-full w-[38%] rounded-full bg-accent motion-safe:animate-[yoyo-progress-slide_1.35s_ease-out_infinite]" : "block h-full rounded-full bg-accent transition-[width] duration-200"}
          style={indeterminate ? undefined : { width: `${pct}%` }}
        />
      </span>
    </div>
  );
}

function remaining(seconds: number, word: string): string {
  if (seconds < 60) return `${word} ${seconds}s`;
  const minutes = Math.ceil(seconds / 60);
  if (minutes < 60) return `${word} ${minutes}m`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  return rest > 0 ? `${word} ${hours}h ${rest}m` : `${word} ${hours}h`;
}

function formatByteCount(n: number): string {
  if (!n) return "0 B";
  return formatBytes(n);
}

function formatBytes(n: number): string {
  if (!n) return "";
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(n % (1 << 30) === 0 ? 0 : 1)} GB`;
  if (n >= 1 << 20) return `${Math.round(n / (1 << 20))} MB`;
  return `${n} B`;
}

function formatTokens(n: number): string {
  if (n >= 1000) return `${Math.round(n / 1000)}k`;
  return String(n);
}
