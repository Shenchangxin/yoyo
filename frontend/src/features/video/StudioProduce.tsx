/**
 * 本文件拥有短片从设定到交付的步骤界面。不拥有工作台的选题和发布列表。
 * 套用、口播、出图、合成、封面和打包会改服务端。后台有进展时服务端推 studio_state 就重读，还有事在跑时每 10 秒兜底重读，不是另一条模型循环。
 */
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Check, ChevronRight, ImagePlus, LoaderCircle, Video } from "lucide-react";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { cn } from "../../lib/utils";
import { useCopy } from "../../lib/i18n";
import * as api from "../../lib/client";
import { useLiveData } from "../../lib/live-data";
import {
  gateIndex,
  projectShots,
  shotReady,
  shotsForSave,
  STUDIO_GATES,
  visualsReady,
  type StudioCatalog,
  type StudioGate,
  type StudioProject,
  type StudioShot,
} from "./studio-model";
import { requestSendToCut } from "./open-cut";
import { playbackSrc } from "./playback-src";
import { subscribeStudioEvents } from "./studio-events";
import { filmInFlight } from "./studio-topic";
import { useUI } from "../../lib/store";
import { toast } from "../../lib/toast";

const ASPECTS = ["9:16", "16:9", "1:1"];
const LENGTHS = [15, 30, 45, 60];
const AUTO_PHASES = ["script", "voice", "visuals", "compose"] as const;

/** 自动阶段在排队、剧本、声音、画面或合成时算正在跑。 phase 交给 filmInFlight。 */
function autoRunning(phase?: string) {
  return filmInFlight(phase);
}

/** StudioProduceProps 是制作步从工作台接来的当前短片、目录和保存动作。 */
export type StudioProduceProps = {
  current: StudioProject;
  catalog: StudioCatalog;
  busy: string;
  mediaSrc: (hash?: string) => string;
  onChange: (next: StudioProject) => void;
  run: (label: string, fn: () => Promise<void>) => Promise<void>;
  saveProject: (patch: Record<string, unknown>) => Promise<void>;
  wrapTitle: string;
  setWrapTitle: (v: string) => void;
  remotionReady: boolean;
  onWrap: () => Promise<void>;
  onPublish?: () => void;
};

/** StudioProduce 按工序显示设定到交付。没有剧本且未通过时停在设定。 props 用 current 决定工序，把 onChange 留在 ref 里，busy、run、catalog 和 saveProject 传给各步，切工序时把 gate 交给 saveProject，交付继续时调用 onPublish，画面、合成和交付步把整份 props 展开传下去。 */
export function StudioProduce(props: StudioProduceProps) {
  const copy = useCopy();
  const s = copy.video.studio;
  const p = s.desk;
  const cur = props.current;
  const furthest = gateIndex(cur.furthest_gate);
  const [step, setStep] = useState<StudioGate>(() => {
    if (!String(cur.script || "").trim() && cur.script_status !== "approved") return "setup";
    return (cur.gate as StudioGate) || "script";
  });
  const shots = projectShots(cur);
  const onChangeRef = useRef(props.onChange);
  onChangeRef.current = props.onChange;
  const pendingKey = shots.filter(/** sh 留下有任务且还没就绪或已经过期的镜头。 */ (sh) => sh.job_id && (!shotReady(sh) || sh.stale)).map(/** sh 取出 job_id。 */ (sh) => sh.job_id).join(",");

  useEffect(() => {
    if (!String(cur.script || "").trim() && cur.script_status !== "approved") {
      setStep("setup");
      return;
    }
    const next = (cur.gate as StudioGate) || "script";
    if (gateIndex(next) <= furthest) setStep(next);
    // 只在短片换了的时候重置看得见的工序。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [cur.id]);

  useEffect(() => {
    // 服务端把闸门往前推了（顶栏「去做」、后台配完音、助手推进），看得见的工序跟上；只往前跟，旧的刷新不会把人拽回去。
    const g = (cur.gate as StudioGate) || "";
    if (g && gateIndex(g) > gateIndex(step) && gateIndex(g) <= furthest + 1) setStep(g);
    // step 是本地状态，只在服务端闸门变化时判断。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [cur.gate]);

  const live = !!pendingKey || autoRunning(cur.auto_phase) || !!cur.task?.kind;
  useEffect(() => {
    // 后台有进展时服务端会推 studio_state，收到就重读；还有事在跑时每 10 秒兜底重读一次，防止事件丢了界面停住。
    if (!cur.id) return;
    const id = cur.id;
    const refresh = () => void api.video.getStudio(id).then(/** row 当成短片交给 onChangeRef。 */ (row) => onChangeRef.current(row as StudioProject)).catch(() => {});
    const off = subscribeStudioEvents(/** pushed 是推过来的短片编号，是这一条才重读。 */ (pushed) => {
      if (pushed === id) refresh();
    });
    return off;
  }, [cur.id]);

  // 还有事在跑时每 10 秒兜底重读，防止事件丢了界面停住；窗口不可见时暂停，回来时立刻补拉。
  useLiveData(
    () => api.video.getStudio(cur.id).then((row) => onChangeRef.current(row as StudioProject)).catch(() => {}),
    { every: 10_000, enabled: live && !!cur.id, immediate: false, key: cur.id },
  );

  const prevAuto = useRef(cur.auto_phase || "");
  const prevTask = useRef(cur.task?.kind || "");
  useEffect(() => {
    // 一键成片跑完、后台配音或合成做完时自动往下走；没做成就把原因弹出来。
    const wasAuto = prevAuto.current;
    const wasTask = prevTask.current;
    prevAuto.current = cur.auto_phase || "";
    prevTask.current = cur.task?.kind || "";
    if (autoRunning(wasAuto) && cur.auto_phase === "done" && cur.result_hash) {
      setStep("delivery");
      return;
    }
    if (!wasTask || cur.task?.kind) return;
    const failed = (cur.issues || []).find(/** iss 是挂在工程上的问题，找这件事没做成的那条。 */ (iss) => String(iss.message || "").includes(wasTask === "speak" ? "配音没做成" : "合成没做成"));
    if (wasTask === "speak" && cur.narration_hash && !failed) {
      if (step === "audio") go("visuals");
      return;
    }
    if (wasTask === "assemble" && cur.result_hash && !failed) {
      if (step === "compose") go("delivery");
      return;
    }
    if (failed) toast.error(String(failed.message));
    // go 和 step 每次渲染都换，只在阶段或任务变化时判断。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [cur.auto_phase, cur.task?.kind]);

  // 一键成片在跑时，所有会花钱或改稿的按钮都锁住；服务端也会拒绝，这里先不让点。
  const autoBusy = autoRunning(cur.auto_phase);
  const stepBusy = props.busy || (autoBusy ? "auto" : "");

  /** 没越过已到达的下一步就切换工序，并记下当前工序。 g 没越过已到达的下一步才切换，并作为 gate 写回。 */
  const go = (g: StudioGate) => {
    if (gateIndex(g) > furthest + 1) return;
    setStep(g);
    void props.saveProject({ gate: g });
  };

  return (
    <div className="flex flex-col gap-3">
      <OneClickBar
        current={cur}
        busy={props.busy}
        run={props.run}
        onChange={props.onChange}
      />
      <nav className="flex flex-wrap items-center gap-0.5" aria-label={p.setup} data-testid="studio-step-nav">
        {STUDIO_GATES.map(/** g 当步骤 key、文案和提示，点击时交给 go。i 比最远工序大就锁住，比它小就算完成，第一步以外画出分隔，并显示成序号。 */ (g, i) => {
          const locked = i > furthest;
          const done = i < furthest;
          const active = step === g;
          return (
            <span key={g} className="flex items-center">
              {i > 0 ? <span className="mx-0.5 text-ui-caption text-muted/35" aria-hidden>/</span> : null}
              <button
                type="button"
                data-testid={`studio-step-${g}`}
                disabled={locked}
                title={locked ? p.locked : p[`${g}Hint` as "setupHint"]}
                aria-current={active ? "step" : undefined}
                className={cn(
                  "inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-ui-footnote",
                  active ? "bg-foreground text-background" : locked ? "text-muted/50" : done ? "text-foreground hover:bg-lift/70" : "text-muted hover:bg-lift/70 hover:text-foreground",
                )}
                onClick={() => go(g)}
              >
                <span className="tabular-nums text-ui-caption">{done ? <Check className="size-3" aria-hidden /> : i + 1}</span>
                {p[g]}
              </button>
            </span>
          );
        })}
      </nav>
      <p className="text-ui-footnote text-muted">{p[`${step}Hint` as "setupHint"]}</p>
      {cur.error ? <p className="text-ui-footnote text-danger">{cur.error}</p> : null}
      {autoBusy ? <p className="text-ui-footnote text-warning" data-testid="studio-auto-lock">{p.autoLock}</p> : null}
      {(cur.issues || []).length ? (
        <ul className="space-y-1" data-testid="studio-gate-issues">
          {(cur.issues || []).map(/** iss 用 id 当 key，level 是 warn 就用警告色，并显示 message。 */ (iss) => (
            <li key={iss.id} className={cn("text-ui-footnote", iss.level === "warn" ? "text-warning" : "text-danger")}>{iss.message}</li>
          ))}
        </ul>
      ) : null}
      {step === "setup" ? <SetupStep current={cur} catalog={props.catalog} busy={stepBusy} run={props.run} onChange={props.onChange} saveProject={props.saveProject} onContinue={() => go("script")} /> : null}
      {step === "script" ? <ScriptStep current={cur} catalog={props.catalog} busy={stepBusy} onChange={props.onChange} run={props.run} saveProject={props.saveProject} onContinue={() => go("audio")} /> : null}
      {step === "audio" ? <AudioStep current={cur} catalog={props.catalog} busy={stepBusy} onChange={props.onChange} run={props.run} saveProject={props.saveProject} onContinue={() => go("visuals")} /> : null}
      {step === "visuals" ? <VisualsStep {...props} busy={stepBusy} shots={shots} onContinue={() => go("compose")} /> : null}
      {step === "compose" ? <ComposeStep {...props} busy={stepBusy} shots={shots} onContinue={() => go("delivery")} /> : null}
      {step === "delivery" ? <DeliveryStep {...props} busy={stepBusy} onContinue={() => props.onPublish?.()} /> : null}
    </div>
  );
}

/** 一键跑完的进度。正在跑时不能再点。 props 用 current 的自动阶段、失败和成片哈希决定按钮和进度，busy 或正在跑时禁用，点击时用 run 包住 autoStudio，结果交给 onChange。 */
function OneClickBar(props: {
  current: StudioProject;
  busy: string;
  run: StudioProduceProps["run"];
  onChange: StudioProduceProps["onChange"];
}) {
  const p = useCopy().video.studio.desk;
  const cur = props.current;
  const running = autoRunning(cur.auto_phase);
  const phaseLabel: Record<string, string> = {
    script: p.phaseScript,
    voice: p.phaseVoice,
    visuals: p.phaseVisuals,
    compose: p.phaseCompose,
    done: p.phaseDone,
    failed: p.phaseFailed,
  };
  const label = running ? p.oneClickRunning : cur.auto_phase === "failed" ? p.oneClickRetry : cur.result_hash ? p.oneClickAgain : p.oneClick;
  return (
    <section className="rounded-xl border border-border/70 bg-card px-3 py-3" data-testid="studio-auto">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1">
          <p className="text-ui-body text-foreground">{p.oneClick}</p>
          <p className="mt-1 text-ui-footnote leading-[1.45] text-muted">{p.oneClickHint}</p>
        </div>
        <Button
          type="button"
          size="sm"
          disabled={!!props.busy || running || !!cur.task?.kind}
          onClick={() => void props.run("auto", async () => {
            props.onChange(await api.video.autoStudio(cur.id) as StudioProject);
          })}
        >
          {running ? <LoaderCircle className="mr-1 size-3.5 animate-spin" aria-hidden /> : null}
          {label}
        </Button>
      </div>
      <ol className="mt-3 flex flex-wrap gap-1.5" aria-label={p.oneClickRunning}>
        {AUTO_PHASES.map(/** id 和当前自动阶段比较，决定是否当前、是否已完成，并显示阶段名。 */ (id) => {
          const active = cur.auto_phase === id;
          const at = AUTO_PHASES.indexOf(cur.auto_phase as typeof id);
          const done = cur.auto_phase === "done" || (at >= 0 && AUTO_PHASES.indexOf(id) < at);
          return (
            <li
              key={id}
              className={cn(
                "rounded-full px-2 py-0.5 text-ui-caption",
                active ? "bg-foreground text-background" : done ? "bg-lift text-foreground" : "text-muted",
              )}
              aria-current={active ? "step" : undefined}
            >
              {phaseLabel[id]}
            </li>
          );
        })}
      </ol>
      {cur.auto_error ? <p className="mt-2 text-ui-footnote text-danger" data-testid="studio-auto-error">{cur.auto_error}</p> : null}
      <p className="mt-2 text-ui-caption text-muted">{p.oneClickManual}</p>
    </section>
  );
}

/** 设定步：预设、模板、角色和风格。 props 用 current 填设定，用 catalog 的预设、模板、角色和风格做选项，画幅和时长交给 saveProject 或 onChange，预设交给 run，继续交给 onContinue。 */
function SetupStep(props: {
  current: StudioProject;
  catalog: StudioCatalog;
  busy: string;
  run: StudioProduceProps["run"];
  onChange: StudioProduceProps["onChange"];
  saveProject: StudioProduceProps["saveProject"];
  onContinue: () => void;
}) {
  const copy = useCopy();
  const s = copy.video.studio;
  const p = s.desk;
  const cur = props.current;
  const cat = props.catalog;
  const look = (cat.templates || []).length + (cat.characters || []).length + (cat.styles || []).length > 0;
  return (
    <div className="flex flex-col gap-3">
      <section className="overflow-hidden rounded-xl border border-border/70 bg-card" data-testid="studio-brief">
        <FormRow label={s.aspect}>
          <ChipRow
            items={ASPECTS.map(/** id 同时当选项的 id 和标签。 */ (id) => ({ id, label: id }))}
            value={cur.aspect || "9:16"}
            onPick={/** id 作为 aspect 交给 saveProject。 */ (id) => void props.saveProject({ aspect: id })}
          />
        </FormRow>
        <FormRow label={p.duration} hint={s.durationHint}>
          <div className="flex flex-wrap items-center gap-1.5">
            <ChipRow
              items={LENGTHS.map(/** n 转成字符串后同时当 id 和标签。 */ (n) => ({ id: String(n), label: String(n) }))}
              value={cur.target_duration ? String(cur.target_duration) : ""}
              onPick={/** id 转成数字后作为 target_duration 交给 saveProject。 */ (id) => void props.saveProject({ target_duration: Number(id) })}
            />
            <label className="flex items-center gap-1">
              <Input
                className="h-7 w-14"
                type="number"
                min={5}
                max={180}
                value={cur.target_duration || ""}
                data-testid="studio-brief-duration"
                aria-label={p.duration}
                onChange={/** e 取出 target.value 转成秒数，转不成就当 0，写进 target_duration 交给 onChange。 */ (e) => props.onChange({ ...cur, target_duration: Number(e.target.value) || 0 })}
                onBlur={/** e 取出 target.value 转成秒数，转不成就当 0，交给 saveProject。 */ (e) => void props.saveProject({ target_duration: Number(e.target.value) || 0 })}
              />
              <span className="text-ui-caption text-muted">{copy.video.durationLabel}</span>
            </label>
          </div>
        </FormRow>
        <FormRow label={p.audience} hint={s.audienceHint}>
          <Input
            value={cur.audience || ""}
            placeholder={s.audiencePh}
            data-testid="studio-brief-audience"
            aria-label={p.audience}
            onChange={/** e 取出 target.value 写进 audience，交给 onChange。 */ (e) => props.onChange({ ...cur, audience: e.target.value })}
            onBlur={/** e 取出 target.value 作为 audience 交给 saveProject。 */ (e) => void props.saveProject({ audience: e.target.value })}
          />
        </FormRow>
        {(cat.presets || []).length ? (
          <FormRow label={p.preset}>
            <ChipRow
              items={cat.presets!.map(/** t 用 id 当选项 id，用 name 当标签。 */ (t) => ({ id: t.id, label: t.name }))}
              value={cur.preset_id || ""}
              onPick={/** id 交给 applyStudioPreset。 */ (id) => void props.run("preset", async () => {
                props.onChange(await api.video.applyStudioPreset(cur.id, id) as StudioProject);
              })}
            />
          </FormRow>
        ) : null}
      </section>
      {look ? (
        <div className="flex flex-col gap-3">
          {(cat.templates || []).length ? (
            <Field label={p.template}>
              <ChipRow
                items={cat.templates!.map(/** t 用 id 当选项 id，用 title 当标签。 */ (t) => ({ id: t.id, label: t.title }))}
                value={cur.template_id || ""}
                onPick={/** id 交给 applyStudioTemplate。 */ (id) => void props.run("template", async () => {
                  props.onChange(await api.video.applyStudioTemplate(cur.id, id) as StudioProject);
                })}
              />
            </Field>
          ) : null}
          {(cat.characters || []).length ? (
            <Field label={p.character}>
              <ChipRow
                items={cat.characters!.map(/** t 用 id 当选项 id，用 name 当标签。 */ (t) => ({ id: t.id, label: t.name }))}
                value={cur.identity?.character_id || ""}
                onPick={/** id 作为角色交给 setStudioIdentity。 */ (id) => void props.run("identity", async () => {
                  props.onChange(await api.video.setStudioIdentity(cur.id, id, cur.identity?.style_id || "") as StudioProject);
                })}
              />
            </Field>
          ) : null}
          {(cat.styles || []).length ? (
            <Field label={p.style}>
              <ChipRow
                items={cat.styles!.map(/** t 用 id 当选项 id，用 name 当标签。 */ (t) => ({ id: t.id, label: t.name }))}
                value={cur.identity?.style_id || cur.style || ""}
                onPick={/** id 作为风格交给 setStudioIdentity。 */ (id) => void props.run("style", async () => {
                  props.onChange(await api.video.setStudioIdentity(cur.id, cur.identity?.character_id || "", id) as StudioProject);
                })}
              />
            </Field>
          ) : null}
        </div>
      ) : null}
      {cur.identity?.preserve ? (
        <p className="text-ui-footnote leading-[1.5] text-muted">
          <span className="text-foreground/85">{p.identity}</span> · {cur.identity.preserve}
          {cur.identity.prohibit ? ` · ${cur.identity.prohibit}` : ""}
        </p>
      ) : null}
      <ContinueButton label={s.continueTo.replace("{step}", p.script)} onClick={props.onContinue} />
    </div>
  );
}

/** 剧本步：正文、平台、语气、钩子和行动号召。通过后进入声音。 props 用 current 填剧本和是否已通过，改动交给 onChange 和 saveProject，平台和语气取自 catalog，busy 时禁用，通过时交给 run，然后调用 onContinue。 */
function ScriptStep(props: {
  current: StudioProject;
  catalog: StudioCatalog;
  busy: string;
  onChange: StudioProduceProps["onChange"];
  run: StudioProduceProps["run"];
  saveProject: StudioProduceProps["saveProject"];
  onContinue: () => void;
}) {
  const copy = useCopy();
  const s = copy.video.studio;
  const p = s.desk;
  const cur = props.current;
  const approved = cur.script_status === "approved";
  return (
    <div className="flex flex-col gap-2">
      <label className="flex flex-col gap-1 text-ui-footnote font-medium">
        {s.script}
        <textarea
          className="no-drag min-h-28 w-full rounded-lg border border-border bg-background px-2.5 py-2 text-ui-body leading-[1.55] outline-none focus-visible:border-accent/45 focus-visible:ring-2 focus-visible:ring-accent/20"
          value={cur.script || ""}
          onChange={/** e 取出 target.value 写进 script，交给 onChange。 */ (e) => props.onChange({ ...cur, script: e.target.value })}
          onBlur={/** e 取出 target.value 作为 script 交给 saveProject。 */ (e) => void props.saveProject({ script: e.target.value })}
        />
      </label>
      <section className="overflow-hidden rounded-xl border border-border/70 bg-card" data-testid="studio-lines">
        <FormRow label={p.platform} hint={s.platformHint}>
          <ChipRow
            items={(props.catalog.platforms || ["douyin", "xhs", "bilibili"]).map(/** id 当选项 id，并交给 platLabel 取标签。 */ (id) => ({ id, label: platLabel(id, s) }))}
            value={cur.platform || "douyin"}
            onPick={/** id 作为 platform 交给 saveProject。 */ (id) => void props.saveProject({ platform: id })}
          />
        </FormRow>
        <FormRow label={p.tone} hint={s.toneHint}>
          <ChipRow
            items={(props.catalog.tones || ["natural", "professional", "energetic", "storytelling"]).map(/** id 当选项 id，并用来取文案，没有文案就用 id 自己。 */ (id) => ({
              id, label: (p as Record<string, string>)[id] || id,
            }))}
            value={cur.tone || "natural"}
            onPick={/** id 作为 tone 交给 saveProject。 */ (id) => void props.saveProject({ tone: id })}
          />
        </FormRow>
        <FormRow label={p.hook} hint={s.hookHint}>
          <Input
            value={cur.hook || ""}
            placeholder={s.hookPh}
            data-testid="studio-lines-hook"
            aria-label={p.hook}
            onChange={/** e 取出 target.value 写进 hook，交给 onChange。 */ (e) => props.onChange({ ...cur, hook: e.target.value })}
            onBlur={/** e 取出 target.value 作为 hook 交给 saveProject。 */ (e) => void props.saveProject({ hook: e.target.value })}
          />
        </FormRow>
        <FormRow label={p.cta} hint={s.ctaHint}>
          <Input
            value={cur.cta || ""}
            placeholder={s.ctaPh}
            data-testid="studio-lines-cta"
            aria-label={p.cta}
            onChange={/** e 取出 target.value 写进 cta，交给 onChange。 */ (e) => props.onChange({ ...cur, cta: e.target.value })}
            onBlur={/** e 取出 target.value 作为 cta 交给 saveProject。 */ (e) => void props.saveProject({ cta: e.target.value })}
          />
        </FormRow>
      </section>
      {(cur.segments || []).length ? (
        <ul className="divide-y divide-border/70 border-y border-border/70">
          {cur.segments!.map(/** seg 用 id 或 kind 当 key，显示 kind，有 narration 就显示。 */ (seg) => (
            <li key={seg.id || seg.kind} className="py-1.5 text-ui-footnote leading-[1.45]">
              <span className="text-muted">{seg.kind || "beat"}</span>
              {seg.narration ? <span className="ml-2 text-foreground/90">{seg.narration}</span> : null}
            </li>
          ))}
        </ul>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" variant="default" disabled={(!!props.busy && props.busy !== "save") || !String(cur.script || "").trim() || approved} onClick={() => void props.run("approve", async () => {
          const next = await api.video.approveStudio(cur.id, cur.script || "") as StudioProject;
          props.onChange(next);
          props.onContinue();
        })}>{p.approve}</Button>
        {approved ? (
          <>
            <span className="self-center text-ui-footnote text-success">{s.ready}</span>
            <ContinueButton label={s.continueTo.replace("{step}", p.audio)} onClick={props.onContinue} />
          </>
        ) : null}
      </div>
    </div>
  );
}

/** 声音步：音色、语速、口播或跳过。 props 用 current 判断口播是否就绪，音色取自 catalog 并交给 saveProject，busy 时禁用，口播交给 run，结果交给 onChange，有旁白哈希就调用 onContinue。 */
function AudioStep(props: {
  current: StudioProject;
  catalog: StudioCatalog;
  busy: string;
  onChange: StudioProduceProps["onChange"];
  run: StudioProduceProps["run"];
  saveProject: StudioProduceProps["saveProject"];
  onContinue: () => void;
}) {
  const copy = useCopy();
  const s = copy.video.studio;
  const p = s.desk;
  const cur = props.current;
  const ready = !!(cur.narration_hash || cur.skip_audio);
  const voices = props.catalog.voices || [];
  const vendor = props.catalog.speech?.vendor || "";
  const noSpeech = !!props.catalog.speech && !props.catalog.speech.route;
  const voice = voices.some(/** v 是目录里的声音，看工程记的是不是其中一个。 */ (v) => v.id === cur.voice) ? String(cur.voice) : voices[0]?.id || "";
  const speaking = cur.task?.kind === "speak";
  const otherTask = !!cur.task?.kind && !speaking;
  const [previewing, setPreviewing] = useState("");

  /** 用这个声音配一句试听并播放。同一个声音服务端会记住，不重复花钱。 id 是要试听的声音。 */
  async function preview(id: string) {
    setPreviewing(id);
    try {
      const row = await api.video.previewStudioVoice(id);
      const url = playbackSrc(String(row?.url || ""));
      if (url) await new Audio(url).play();
    } catch (e) {
      toast.error(api.errMessage(e));
    } finally {
      setPreviewing("");
    }
  }

  return (
    <div className="flex flex-col gap-2">
      <Preflight id={cur.id} gate="audio" />
      {noSpeech ? <p className="text-ui-footnote text-warning">{p.voiceNone}</p> : null}
      {voices.length ? (
        <Field label={p.voice}>
          <div className="flex flex-col gap-1.5">
            {vendor ? <p className="text-ui-caption text-muted">{p.voiceFrom.replace("{vendor}", vendor)}</p> : null}
            <div className="flex flex-wrap items-center gap-2">
              <ChipRow
                items={voices.map(/** v 用 id 当选项 id，用 name 当标签。 */ (v) => ({ id: v.id, label: v.name }))}
                value={voice}
                onPick={/** id 作为 voice 交给 saveProject。 */ (id) => void props.saveProject({ voice: id })}
              />
              {!noSpeech && voice ? (
                <Button size="sm" variant="ghost" disabled={!!previewing} onClick={() => void preview(voice)}>
                  {previewing ? <LoaderCircle className="size-3.5 animate-spin" aria-hidden /> : null}
                  {p.voicePreview}
                </Button>
              ) : null}
            </div>
          </div>
        </Field>
      ) : null}
      {cur.narration_url ? <audio className="w-full" src={playbackSrc(cur.narration_url)} controls /> : null}
      {cur.voice_engine === "edge" ? <p className="text-ui-footnote text-muted">{p.edgeVoice}</p> : null}
      <Field label={p.speed}>
        <ChipRow
          items={[{ id: "0.8", label: "0.8×" }, { id: "1", label: p.speedNormal }, { id: "1.2", label: "1.2×" }]}
          value={String(cur.voice_speed || 1)}
          onPick={/** id 转成数字后作为 voice_speed 交给 saveProject。 */ (id) => void props.saveProject({ voice_speed: Number(id) })}
        />
      </Field>
      {speaking ? (
        <p className="flex items-center gap-1.5 text-ui-footnote text-muted" data-testid="studio-speaking">
          <LoaderCircle className="size-3.5 animate-spin" aria-hidden />
          {p.speaking}
        </p>
      ) : null}
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="default" disabled={!!props.busy || speaking || otherTask || cur.script_status !== "approved" || !String(cur.script || "").trim()} onClick={() => void props.run("speak", async () => {
          const next = await api.video.speakStudio(cur.id, cur.script || "") as StudioProject;
          props.onChange(next);
        })}>{s.speak}</Button>
        <Button size="sm" variant="ghost" disabled={!!props.busy || speaking} onClick={() => void props.run("skip", async () => {
          const next = await api.video.skipStudioAudio(cur.id) as StudioProject;
          props.onChange(next);
          props.onContinue();
        })}>{p.skipAudio}</Button>
      </div>
      <details>
        <summary className="cursor-pointer text-ui-footnote text-muted">{s.moreVoice}</summary>
        <div className="mt-2 flex flex-wrap items-center gap-2">
          <Button size="sm" variant="ghost" disabled={!!props.busy || !cur.narration_hash} onClick={() => void props.run("timing", async () => {
            props.onChange(await api.video.studioTiming(cur.id) as StudioProject);
          })}>{p.applyTiming}</Button>
        </div>
      </details>
      {ready ? <ContinueButton label={s.continueTo.replace("{step}", p.visuals)} onClick={props.onContinue} /> : null}
    </div>
  );
}

/** 画面步：补齐镜头、上传、改词和按地址导入。 props 用 current 和 shots 画镜头，改镜头交给 onChange，需要写回时交给 saveProject，上传和生成交给 run，busy 时禁用，画面地址交给 mediaSrc，继续交给 onContinue。 */
function VisualsStep(props: {
  current: StudioProject;
  busy: string;
  mediaSrc: (hash?: string) => string;
  onChange: (next: StudioProject) => void;
  run: StudioProduceProps["run"];
  saveProject: StudioProduceProps["saveProject"];
  shots: StudioShot[];
  onContinue: () => void;
}) {
  const copy = useCopy();
  const s = copy.video.studio;
  const p = s.desk;
  const cur = props.current;
  const shots = props.shots;
  const [ingestUrl, setIngestUrl] = useState("");

  /** 整表换上镜头并写回，删镜头时用。 next 是换上的镜头。 */
  async function patchShots(next: StudioShot[]) {
    props.onChange({ ...cur, storyboard: { ...(cur.storyboard || {}), shots: next }, shots: next });
    await props.saveProject({ shots: shotsForSave(next) });
  }

  /** 改一条镜头。persist 为真时写回短片。 i 标出要改的那一条。extra 并进这一条镜头。 */
  async function patchShot(i: number, extra: Partial<StudioShot>, persist = false) {
    const next = shots.map(/** sh 在 j 等于 i 时并上 extra，否则原样留下。j 和 i 比较。 */ (sh, j) => (j === i ? { ...sh, ...extra } : sh));
    props.onChange({ ...cur, storyboard: { ...(cur.storyboard || {}), shots: next }, shots: next });
    // 只送镜头。整份分镜里的配音、字幕路径可能是旧的，送回去会盖掉刚配好的结果。
    if (persist) await props.saveProject({ shots: shotsForSave(next) });
  }

  /** 把文件登记成媒体。index 小于 0 时追加镜头，否则替换那一条。 kind 交给媒体登记，并决定写成视频还是图片镜头。file 读成 data URL，并用它的 type 登记。 */
  async function upload(kind: "image" | "video", file: File, index = -1) {
    const data = await readDataURL(file);
    const b64 = data.includes(",") ? data.slice(data.indexOf(",") + 1) : data;
    await props.run("upload", async () => {
      const ref = await api.video.putStudioMedia(b64, file.type, kind);
      const hash = String(ref?.cas_hash || "");
      if (!hash) return;
      const shot: StudioShot = kind === "video" ? { video_hash: hash, duration: 3, motion: "ken-burns" } : { image_hash: hash, duration: 3, motion: "ken-burns" };
      const next = index >= 0 ? shots.map(/** sh 在 j 等于 index 时并上 shot 并清掉 stale，否则原样留下。j 和 index 比较。 */ (sh, j) => (j === index ? { ...sh, ...shot, stale: false } : sh)) : [...shots, shot];
      const saved = await api.video.updateStudio({ id: cur.id, shots: shotsForSave(next, index) }) as StudioProject;
      props.onChange(saved);
    });
  }

  return (
    <div className="flex flex-col gap-2">
      <Preflight id={cur.id} gate="visuals" />
      <Field label={p.fit}>
        <ChipRow
          items={[{ id: "cover", label: p.fitCover }, { id: "contain", label: p.fitContain }]}
          value={cur.storyboard?.fit === "contain" ? "contain" : "cover"}
          onPick={/** id 作为分镜的 fit 单独交给 saveProject，不带旧镜头。 */ (id) => void props.saveProject({ storyboard: { fit: id } })}
        />
        <p className="text-ui-caption leading-[1.4] text-muted">{p.fitHint}</p>
      </Field>
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" variant="default" disabled={!!props.busy} onClick={() => void props.run("gen", async () => {
          await api.video.generateStudioMissing(cur.id);
          const next = await api.video.getStudio(cur.id) as StudioProject;
          props.onChange(next);
        })}>{p.generateMissing}</Button>
        <label className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md px-2 text-ui-footnote text-muted hover:bg-lift hover:text-foreground">
          <ImagePlus className="size-3.5" aria-hidden />
          {s.addStill}
          <input type="file" accept="image/*" className="hidden" onChange={/** e 取出第一个文件交给图片上传，并清空 input。 */ (e) => {
            const f = e.target.files?.[0];
            e.target.value = "";
            if (f) void upload("image", f);
          }} />
        </label>
        <label className="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md px-2 text-ui-footnote text-muted hover:bg-lift hover:text-foreground">
          <Video className="size-3.5" aria-hidden />
          {s.addClip}
          <input type="file" accept="video/*" className="hidden" onChange={/** e 取出第一个文件交给视频上传，并清空 input。 */ (e) => {
            const f = e.target.files?.[0];
            e.target.value = "";
            if (f) void upload("video", f);
          }} />
        </label>
      </div>
      {shots.length === 0 ? <p className="text-ui-footnote text-muted">{s.needShots}</p> : null}
      <ul className="flex flex-col">
        {shots.map(/** sh 用来取画面、是否在跑，以及 visual、prompt、caption、motion。i 没有 id 时当 key，空画面时显示成序号，并交给 patchShot。 */ (sh, i) => {
          const src = playbackSrc(sh.media_url) || props.mediaSrc(sh.image_hash || sh.video_hash);
          const running = !!sh.job_id && (!shotReady(sh) || sh.stale);
          return (
            <li key={sh.id || i} className="flex gap-3 border-t border-border/50 py-2.5" data-testid="studio-shot-row">
              <div className="relative h-16 w-16 shrink-0 overflow-hidden rounded-md bg-lift">
                {src ? (
                  sh.video_hash ? <video className="h-full w-full object-cover" src={src} muted /> : <img className="h-full w-full object-cover" src={src} alt="" />
                ) : (
                  <span className="grid h-full place-items-center text-muted">{running ? <LoaderCircle className="size-4 animate-spin" /> : i + 1}</span>
                )}
              </div>
              <div className="grid min-w-0 flex-1 gap-1.5">
                <textarea
                  className="no-drag min-h-12 w-full rounded-md border border-border bg-background px-2 py-1 text-ui-footnote outline-none"
                  placeholder={p.visual}
                  value={sh.visual || sh.prompt || ""}
                  onChange={/** e 取出 target.value，同时写进 visual 和 prompt。 */ (e) => void patchShot(i, { visual: e.target.value, prompt: e.target.value })}
                  onBlur={/** e 取出 target.value，同时写进 visual 和 prompt，并写回短片。 */ (e) => void patchShot(i, { visual: e.target.value, prompt: e.target.value }, true)}
                />
                <Input
                  className="h-7"
                  placeholder={s.caption}
                  value={sh.caption || ""}
                  onChange={/** e 取出 target.value 写进 caption。 */ (e) => void patchShot(i, { caption: e.target.value })}
                  onBlur={/** e 取出 target.value 写进 caption，并写回短片。 */ (e) => void patchShot(i, { caption: e.target.value }, true)}
                />
                <div className="flex flex-wrap items-center gap-1.5">
                  <select
                    className="h-7 rounded-md border border-border bg-background px-1.5 text-ui-caption"
                    value={sh.motion === "static" ? "static" : "ken-burns"}
                    onChange={/** e 取出 target.value 当运动方式；是 static 时 fit 写成 contain，否则清空 fit，并写回短片。 */ (e) => {
                      const motion = e.target.value;
                      void patchShot(i, motion === "static" ? { motion, fit: "contain" } : { motion, fit: "" }, true);
                    }}
                    aria-label={p.motion}
                  >
                    <option value="ken-burns">{p.motionPush}</option>
                    <option value="static">{p.motionStill}</option>
                  </select>
                  <Input className="h-7 w-16" type="number" min={1} value={sh.duration || 3} aria-label={copy.video.shotDuration} onChange={/** e 取出 target.value 转成秒数，转不成就用 3。 */ (e) => void patchShot(i, { duration: Number(e.target.value) || 3 })} onBlur={/** e 取出 target.value 转成秒数，转不成就用 3，并写回短片。 */ (e) => void patchShot(i, { duration: Number(e.target.value) || 3 }, true)} />
                  <Button size="sm" variant="ghost" className="h-7 text-ui-caption" disabled={!!props.busy || !sh.id || running} onClick={() => void props.run("regen", async () => {
                    // 先把刚改的画面说明存下，生图读的是服务端的分镜；没存就会拿旧说明出图。
                    await props.saveProject({ shots: shotsForSave(shots) });
                    await api.video.generateStudioShot(cur.id, sh.id || "");
                    props.onChange(await api.video.getStudio(cur.id) as StudioProject);
                  })}>{p.regen}</Button>
                  <Button size="sm" variant="ghost" className="h-7 text-ui-caption text-muted" disabled={!!props.busy || running} onClick={() => {
                    if (!window.confirm(p.removeShotConfirm)) return;
                    const next = shots.filter(/** _ 是镜头，j 和 i 不同才留下。 */ (_, j) => j !== i);
                    void patchShots(next);
                  }}>{s.removeShot}</Button>
                  {sh.stale ? <span className="text-ui-caption text-warning">{p.stale}</span> : null}
                  {running ? <span className="text-ui-caption text-accent">{p.generating}</span> : null}
                </div>
              </div>
            </li>
          );
        })}
      </ul>
      <details>
        <summary className="cursor-pointer text-ui-footnote text-muted">{p.ingest}</summary>
        <p className="mt-1 text-ui-caption leading-[1.45] text-muted">{p.ingestHint}</p>
        <div className="mt-2 flex flex-wrap items-center gap-2">
          <Input className="h-8 min-w-48 flex-1" placeholder={p.ingestUrl} value={ingestUrl} onChange={/** e 取出 target.value 交给 setIngestUrl。 */ (e) => setIngestUrl(e.target.value)} />
          <Button size="sm" variant="ghost" disabled={!!props.busy || !ingestUrl.trim()} onClick={() => void props.run("ingest", async () => {
            const next = await api.video.ingestStudio(cur.id, ingestUrl.trim()) as StudioProject;
            props.onChange(next);
            setIngestUrl("");
          })}>{p.ingest}</Button>
        </div>
      </details>
      {visualsReady(shots) ? <ContinueButton label={s.continueTo.replace("{step}", p.compose)} onClick={props.onContinue} /> : null}
    </div>
  );
}

/** 合成步：背景音乐、出片、改画幅、烧字幕和送到剪辑。 props 用 current 画成片和预检，busy、run、onChange 交给背景音乐和出片，shots 里有就绪镜头才能合成，出片后有成片哈希就调用 onContinue，wrapTitle 和 setWrapTitle 管烧字幕的标题，点击交给 onWrap，remotion 没就绪就显示提示。 */
function ComposeStep(props: {
  current: StudioProject;
  busy: string;
  shots: StudioShot[];
  run: StudioProduceProps["run"];
  onChange: StudioProduceProps["onChange"];
  saveProject: StudioProduceProps["saveProject"];
  wrapTitle: string;
  setWrapTitle: (v: string) => void;
  remotionReady: boolean;
  onWrap: () => Promise<void>;
  onContinue: () => void;
}) {
  const copy = useCopy();
  const s = copy.video.studio;
  const cur = props.current;
  return (
    <div className="flex flex-col gap-2">
      <Preflight id={cur.id} gate="compose" />
      <BgmRow current={cur} busy={props.busy} run={props.run} onChange={props.onChange} saveProject={props.saveProject} />
      {cur.media_url ? <video className="max-h-72 w-full rounded-xl bg-black" src={playbackSrc(cur.media_url)} poster={playbackSrc(cur.poster_url) || undefined} controls /> : null}
      {cur.task?.kind === "assemble" ? (
        <p className="flex items-center gap-1.5 text-ui-footnote text-muted" data-testid="studio-assembling">
          <LoaderCircle className="size-3.5 animate-spin" aria-hidden />
          {s.desk.assembling}
        </p>
      ) : null}
      <Button size="sm" variant="default" className="self-start" disabled={!!props.busy || !!cur.task?.kind || !visualsReady(props.shots)} onClick={() => void props.run("assemble", async () => {
        const next = await api.video.assembleStudio(cur.id) as StudioProject;
        props.onChange(next);
      })}>{s.assembleBtn}</Button>
      {cur.result_hash ? (
        <div className="flex flex-col gap-2" data-testid="studio-cut-ops">
          <p className="text-ui-footnote text-muted">{s.desk.cutHint}</p>
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" variant="ghost" disabled={!!props.busy} onClick={() => void props.run("reframe", async () => {
              const r = await api.video.studioReframe(cur.result_hash || "", cur.aspect || "9:16");
              if (r?.cas_hash) {
                props.onChange(await api.video.updateStudio({ id: cur.id, result_hash: r.cas_hash }) as StudioProject);
              }
            })}>{s.reframe}</Button>
            {cur.subtitle_hash ? (
              <Button size="sm" variant="ghost" disabled={!!props.busy} onClick={() => void props.run("burnin", async () => {
                const r = await api.video.studioBurnin(cur.result_hash || "", cur.subtitle_hash || "");
                if (r?.cas_hash) {
                  props.onChange(await api.video.updateStudio({ id: cur.id, result_hash: r.cas_hash }) as StudioProject);
                }
              })}>{s.burnin}</Button>
            ) : null}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Input className="h-8 min-w-40 flex-1" placeholder={s.wrap} value={props.wrapTitle} onChange={/** e 取出 target.value 交给 setWrapTitle。 */ (e) => props.setWrapTitle(e.target.value)} />
            <Button size="sm" variant="ghost" disabled={!!props.busy} onClick={() => void props.onWrap()}>{s.wrap}</Button>
          </div>
          {!props.remotionReady ? <p className="text-ui-caption text-muted">{s.wrapHint}</p> : null}
          <Button
            size="sm"
            variant="default"
            className="self-start"
            data-testid="studio-send-to-cut"
            disabled={!!props.busy || !cur.result_hash}
            onClick={() => requestSendToCut({ hash: cur.result_hash, title: cur.title || copy.video.conductor.cutTitle })}
          >{copy.video.conductor.sendToCut}</Button>
        </div>
      ) : null}
      {cur.result_hash ? <ContinueButton label={s.continueTo.replace("{step}", s.desk.delivery)} onClick={props.onContinue} /> : null}
    </div>
  );
}

/** 交付步：封面、文案、打包和版本恢复。可发布后才继续。 props 用 current 看能否发布、封面和文案，busy 时禁用，选封面和打包交给 run，结果交给 onChange，可发布时调用 onContinue。 */
function DeliveryStep(props: {
  current: StudioProject;
  busy: string;
  catalog: StudioCatalog;
  onChange: (next: StudioProject) => void;
  run: StudioProduceProps["run"];
  onContinue?: () => void;
}) {
  const copy = useCopy();
  const s = copy.video.studio;
  const p = s.desk;
  const cur = props.current;
  const ready = cur.delivery?.status === "publishable";
  const activeVer = String([...(cur.versions || [])].reverse().find(/** v 用 result_hash 和当前成片比对，同一份成片取最近那一版。 */ (v) => v.result_hash === cur.result_hash)?.n || "");
  const [coverWait, setCoverWait] = useState<number | null>(null);
  const onChangeRef = useRef(props.onChange);
  onChangeRef.current = props.onChange;
  const coverCount = (cur.cover_urls || []).length;
  useEffect(() => {
    if (coverWait !== null && coverCount > coverWait) setCoverWait(null);
  }, [coverCount, coverWait]);
  useEffect(() => {
    // 封面是排队生成的，点完只拿到任务。出图时服务端会推事件让上面重读；这里每 10 秒兜底重读一次，最多等 2 分钟。
    if (coverWait === null || !cur.id) return;
    const stop = window.setTimeout(() => {
      setCoverWait(null);
      toast.message(p.coverSlow);
    }, 120_000);
    return () => window.clearTimeout(stop);
  }, [coverWait, cur.id]);
  // 兜底重读：等封面期间每 10 秒一次，窗口不可见时暂停，回来时立刻补拉。
  useLiveData(
    () => api.video.getStudio(cur.id).then((row) => onChangeRef.current(row as StudioProject)).catch(() => {}),
    { every: 10_000, enabled: coverWait !== null && !!cur.id, immediate: false, key: cur.id },
  );
  return (
    <div className="flex flex-col gap-3" data-testid="studio-delivery">
      <Preflight id={cur.id} gate="delivery" />
      <p className={cn("text-ui-footnote", ready ? "text-success" : "text-warning")}>{ready ? p.publishable : (cur.delivery?.note || p.draftPack)}</p>
      {cur.media_url ? <video className="max-h-56 w-full rounded-xl bg-black" src={playbackSrc(cur.media_url)} poster={playbackSrc(cur.cover_url || cur.poster_url) || undefined} controls /> : null}
      {cur.result_hash ? (
        <Button
          size="sm"
          variant="default"
          className="self-start"
          data-testid="studio-delivery-send-to-cut"
          disabled={!!props.busy}
          onClick={() => requestSendToCut({ hash: cur.result_hash, title: cur.title || copy.video.conductor.cutTitle })}
        >{copy.video.conductor.sendToCut}</Button>
      ) : null}
      {cur.copy_text ? <pre className="whitespace-pre-wrap rounded-lg bg-lift/50 px-3 py-2 text-ui-footnote leading-[1.55]">{cur.copy_text}</pre> : null}
      {(cur.delivery?.files || []).length ? (
        <p className="text-ui-footnote text-muted">{cur.delivery!.files!.map(/** f 读取 kind。 */ (f) => f.kind).filter(Boolean).join(" · ")}</p>
      ) : null}
      <div className="flex flex-wrap gap-1.5">
        {(cur.cover_urls || []).map(/** c 用 hash 当 key 并和当前封面比较，点击时交给 pickStudioCover，有 url 就显示成图。 */ (c) => (
          <button key={c.hash} type="button" className={cn("overflow-hidden rounded-md border", cur.cover_hash === c.hash ? "border-foreground" : "border-border")} onClick={() => void props.run("cover", async () => {
            props.onChange(await api.video.pickStudioCover(cur.id, c.hash || "") as StudioProject);
          })} title={p.pickCover}>
            {c.url ? <img src={playbackSrc(c.url)} alt="" className="h-16 w-16 object-cover" /> : null}
          </button>
        ))}
      </div>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" variant="ghost" disabled={!!props.busy || coverWait !== null} onClick={() => void props.run("cover", async () => {
          const before = (cur.cover_urls || []).length;
          await api.video.generateStudioCover(cur.id);
          props.onChange(await api.video.getStudio(cur.id) as StudioProject);
          setCoverWait(before);
        })}>{coverWait !== null ? p.generating : p.covers}</Button>
        <Button size="sm" variant="ghost" disabled={!!props.busy} onClick={() => void props.run("copy", async () => {
          props.onChange(await api.video.writeStudioCopy(cur.id, cur.platform || "") as StudioProject);
        })}>{p.writeCopy}</Button>
        <Button size="sm" variant="default" disabled={!!props.busy || !cur.result_hash} onClick={() => void props.run("pack", async () => {
          const next = await api.video.packageStudio(cur.id) as StudioProject;
          props.onChange(next);
          if (next.delivery?.status === "publishable") props.onContinue?.();
        })}>{p.package}</Button>
      </div>
      {ready ? <ContinueButton label={s.continueTo.replace("{step}", s.publish)} onClick={() => props.onContinue?.()} /> : null}
      {(cur.versions || []).length > 0 ? (
        <Field label={p.versions}>
          <ChipRow
            items={(cur.versions || []).map(/** v 用 n 拼成版本 id，标签写上第几版、怎么来的和几点。 */ (v) => ({ id: String(v.n), label: versionLabel(v, p) }))}
            value={activeVer}
            onPick={/** id 是要换回的版本；不是当前版时先确认，再交给 restoreStudio。 */ (id) => {
              if (id === activeVer || !window.confirm(p.versionRestoreConfirm)) return;
              void props.run("restore", async () => {
                props.onChange(await api.video.restoreStudio(cur.id, Number(id)) as StudioProject);
              });
            }}
          />
        </Field>
      ) : null}
    </div>
  );
}

/** 读这一道工序的预检。缺适配器时给出去设置的入口，能用但有说明（比如用本机配音、要先下载 ffmpeg）时把说明写出来。 props 没有 id 就不请求，否则把 id 和 gate 交给 studioPreflight。 */
function Preflight(props: { id: string; gate: string }) {
  const copy = useCopy();
  const p = copy.video.studio.desk;
  const [pf, setPf] = useState<{ ok?: boolean; spends?: string[]; missing?: string[]; message?: string } | null>(null);
  const [pfErr, setPfErr] = useState("");
  useEffect(() => {
    if (!props.id) return;
    setPfErr("");
    void api.video.studioPreflight(props.id, props.gate).then(/** row 当成预检结果写入。 */ (row) => setPf(row as typeof pf)).catch(/** e 交给 errMessage 后写入预检错误，并清掉预检结果。 */ (e) => {
      setPf(null);
      setPfErr(api.errMessage(e));
    });
  }, [props.id, props.gate]);
  if (!props.id) return null;
  if (pfErr) {
    return <p className="text-ui-footnote text-warning" data-testid="studio-preflight">{pfErr}</p>;
  }
  if (!pf) return <p className="text-ui-footnote text-muted" data-testid="studio-preflight">{p.preflight}</p>;
  const spend = (pf.spends || []).join(" · ");
  const missing = pf.missing || [];
  const section = missing.includes("speech") ? "generation-speech" : "generation-image";
  const needAccount = missing.includes("speech") || missing.includes("image");
  return (
    <div className="flex flex-col gap-0.5">
      <p className={cn("text-ui-footnote", pf.ok ? "text-muted" : "text-warning")} data-testid="studio-preflight">
        {p.preflight}{spend ? ` · ${spend}` : ""}
      </p>
      {pf.message ? <p className={cn("text-ui-caption", pf.ok ? "text-muted" : "text-warning")}>{pf.message}</p> : null}
      {!pf.ok && needAccount ? (
        <button type="button" className="self-start text-ui-footnote underline" onClick={() => useUI.getState().openSettings("generation", section)}>
          {copy.video.openSettings}
        </button>
      ) : null}
    </div>
  );
}

/** 列出背景音乐，可以随机、关掉或点名使用。 props 用 current 的 id 和 bgm_hash 决定列表和能否关掉，busy 时禁用，随机、关掉或点名都包在 run 里，结果交给 onChange。 */
function BgmRow(props: {
  current: StudioProject;
  busy: string;
  run: StudioProduceProps["run"];
  onChange: StudioProduceProps["onChange"];
  saveProject: StudioProduceProps["saveProject"];
}) {
  const p = useCopy().video.studio.desk;
  const cur = props.current;
  const [list, setList] = useState<{ dir?: string; items?: { name: string }[] } | null>(null);
  useEffect(() => {
    void api.video.listStudioBGM().then(/** row 当成背景音乐目录写入。 */ (row) => setList(row as { dir?: string; items?: { name: string }[] })).catch(() => {});
  }, [cur.id, cur.bgm_hash]);
  const items = list?.items || [];
  const making = cur.task?.kind === "bgm";
  const locked = !!props.busy || !!cur.task?.kind;
  const volume = cur.storyboard?.bgm_volume || 0.22;
  const level = volume < 0.17 ? "0.12" : volume > 0.28 ? "0.35" : "0.22";
  return (
    <section className="flex flex-col gap-1.5" data-testid="studio-bgm">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-ui-footnote text-muted">{p.bgm}</span>
        {cur.bgm_hash ? <span className="text-ui-footnote text-foreground">{p.bgmNow.replace("{name}", cur.bgm_name || "✓")}</span> : null}
      </div>
      <p className="text-ui-caption text-muted">{p.bgmHint}</p>
      <div className="flex flex-wrap gap-1.5">
        <Button size="sm" variant="ghost" className="h-7 text-ui-caption" disabled={locked || items.length === 0} onClick={() => void props.run("bgm", async () => {
          props.onChange(await api.video.useStudioBGM(cur.id, "random") as StudioProject);
        })}>{p.bgmRandom}</Button>
        <Button size="sm" variant="ghost" className="h-7 text-ui-caption" disabled={locked} onClick={() => void props.run("bgm", async () => {
          props.onChange(await api.video.generateStudioBGM(cur.id) as StudioProject);
        })}>{making ? <LoaderCircle className="size-3.5 animate-spin" aria-hidden /> : null}{p.bgmAI}</Button>
        <Button size="sm" variant="ghost" className="h-7 text-ui-caption" disabled={locked || !cur.bgm_hash} onClick={() => void props.run("bgm", async () => {
          props.onChange(await api.video.clearStudioBGM(cur.id) as StudioProject);
        })}>{p.bgmOff}</Button>
        {items.map(/** it 用 name 当 key 和按钮文案，点击时交给 useStudioBGM。 */ (it) => (
          <Button key={it.name} size="sm" variant="ghost" className={cn("h-7 text-ui-caption", cur.bgm_name === it.name && "bg-lift")} disabled={locked} onClick={() => void props.run("bgm", async () => {
            props.onChange(await api.video.useStudioBGM(cur.id, it.name) as StudioProject);
          })}>{it.name}</Button>
        ))}
        {list?.dir ? (
          <Button size="sm" variant="ghost" className="h-7 text-ui-caption" onClick={() => void api.openPath(list.dir || "").catch(/** e 是打不开文件夹的原因。 */ (e) => toast.error(api.errMessage(e)))}>{p.bgmFolder}</Button>
        ) : null}
      </div>
      {making ? <p className="text-ui-caption text-muted">{p.bgmMaking}</p> : null}
      {list && items.length === 0 && !cur.bgm_hash ? <p className="text-ui-caption text-muted">{p.bgmEmpty}</p> : null}
      {cur.bgm_hash ? (
        <Field label={p.bgmVolume}>
          <ChipRow
            items={[{ id: "0.12", label: p.bgmQuiet }, { id: "0.22", label: p.bgmMid }, { id: "0.35", label: p.bgmLoud }]}
            value={level}
            onPick={/** id 转成数字后写成分镜的配乐音量。 */ (id) => void props.saveProject({ storyboard: { bgm_volume: Number(id) } })}
          />
        </Field>
      ) : null}
    </section>
  );
}

/** versionLabel 把一版成片写成「V2 · 合成 · 14:05」：第几版、怎么来的、什么时候。 v 是版本。p 取合成、打包、修改的叫法。 */
function versionLabel(v: { n: number; note?: string; created_at?: string }, p: { versionAssemble: string; versionDelivery: string; versionEdit: string }) {
  const how = v.note === "assemble" ? p.versionAssemble : v.note === "delivery" ? p.versionDelivery : v.note === "edit" ? p.versionEdit : "";
  const at = v.created_at ? new Date(v.created_at) : null;
  const when = at && !Number.isNaN(at.getTime()) ? at.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" }) : "";
  return [`V${v.n}`, how, when].filter(Boolean).join(" · ");
}

/** 带右箭头的继续按钮。 props 用 disabled 禁用按钮，点击交给 onClick，并显示 label。 */
function ContinueButton(props: { label: string; disabled?: boolean; onClick: () => void }) {
  return (
    <Button type="button" variant="default" className="mt-1 self-start gap-1" disabled={props.disabled} onClick={props.onClick}>
      {props.label}
      <ChevronRight className="size-3.5" aria-hidden />
    </Button>
  );
}

/** 一行带说明的表单。 props 显示 label，有 hint 就显示，并渲染 children。 */
function FormRow(props: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1.5 border-t border-border/50 px-3 py-2.5 first:border-t-0">
      <div>
        <span className="text-ui-body text-foreground/85">{props.label}</span>
        {props.hint ? <p className="mt-0.5 text-ui-caption leading-[1.4] text-muted">{props.hint}</p> : null}
      </div>
      {props.children}
    </div>
  );
}

/** 一块带标签的字段。 props 显示 label，并渲染 children。 */
function Field(props: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-1.5">
      <span className="text-ui-footnote text-muted">{props.label}</span>
      {props.children}
    </div>
  );
}

/** 一排可切换的圆角选项。 props 用 items 列出选项，value 标出选中，点击把 id 交给 onPick。 */
function ChipRow(props: { items: { id: string; label: string }[]; value: string; onPick: (id: string) => void }) {
  return (
    <div className="flex flex-wrap gap-1">
      {props.items.map(/** it 用 id 当 key 并和 value 比较是否选中，点击把 id 交给 onPick，并显示 label。 */ (it) => (
        <button
          key={it.id}
          type="button"
          aria-pressed={props.value === it.id}
          className={cn("rounded-full px-2 py-0.5 text-ui-caption", props.value === it.id ? "bg-lift text-foreground" : "text-muted hover:bg-lift/70")}
          onClick={() => props.onPick(it.id)}
        >
          {it.label}
        </button>
      ))}
    </div>
  );
}

/** 把平台 id 换成界面名字，没有就用原 id。 s 用 desk 和热榜平台文案把平台 id 换成界面名字。 */
function platLabel(id: string, s: ReturnType<typeof useCopy>["video"]["studio"]) {
  const p = s.desk;
  const map: Record<string, string> = {
    douyin: s.trendDouyin,
    bilibili: s.trendBilibili,
    zhihu: s.trendZhihu,
    xhs: p.xhs,
    channels: p.channels,
    kuaishou: p.kuaishou,
  };
  return map[id] || id;
}

/** 把文件读成 data URL。 file 交给 readAsDataURL。 */
function readDataURL(file: File): Promise<string> {
  return new Promise(/** resolve 在读完时交回结果字符串。reject 在读失败时交回错误。 */ (resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result || ""));
    r.onerror = () => reject(r.error);
    r.readAsDataURL(file);
  });
}
