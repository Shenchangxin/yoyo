/**
 * 拥有：设置里本地听写和本地朗读两栏。下载、启动、停止、删除，以及启动后的试听写和试朗读。
 * 不拥有：聊天模型商店，也不在打开页面时自行启动语音模型。
 */
import { useEffect, useRef, useState } from "react";
import { toast } from "../../lib/toast";
import { useCopy } from "../../lib/i18n";
import { videoCall } from "../../lib/client";
import { errMessage } from "../../lib/normalize";
import { cn } from "../../lib/utils";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { SettingSection } from "./SettingChrome";
import { modelFace } from "./local-models-rules";
import { primeAudio, readAloud, rememberVoice, wavBase64 } from "../voice/talk";

type LocalText = import("../../lib/copy").Copy["settings"]["localModels"];

type VoiceKind = "speech" | "tts";

type VoiceOption = { id: string; name: string; language?: string };

type VoiceModel = {
  id: string;
  name: string;
  engine?: string;
  languages?: string[];
  quality?: string;
  disk_bytes?: number;
  ram_bytes?: number;
  state: string;
  default_voice?: string;
  voices?: VoiceOption[];
  progress?: number;
  done_bytes?: number;
  total_bytes?: number;
  bytes_per_second?: number;
  phase?: string;
  source?: string;
  error_code?: string;
  error_detail?: string;
};

type VoiceView = {
  rev?: number;
  kind?: string;
  available?: boolean;
  reason?: string;
  detail?: string;
  models?: VoiceModel[];
};

const POLL_MS = 300;
const WATCH_MS = 120_000;
const LISTEN_MS = 30_000;

/** VoiceDesk 画出听写和朗读。引擎还没就绪时只留说明，不去问工具包。 */
export function VoiceDesk({ ready, mine, pendingUpdate }: { ready: boolean; mine?: boolean; pendingUpdate?: boolean }) {
  return (
    <>
      <VoiceLane kind="speech" ready={ready} mine={!!mine} pendingUpdate={!!pendingUpdate} />
      <VoiceLane kind="tts" ready={ready} mine={!!mine} pendingUpdate={!!pendingUpdate} />
    </>
  );
}

function VoiceLane({ kind, ready, mine, pendingUpdate }: { kind: VoiceKind; ready: boolean; mine: boolean; pendingUpdate: boolean }) {
  const copy = useCopy();
  const text = copy.settings.localModels;
  const title = kind === "speech" ? copy.settings.sections.localSpeech : copy.settings.sections.localTts;
  const hint = kind === "speech" ? text.voiceSpeechHint : text.voiceTtsHint;
  const [view, setView] = useState<VoiceView | null>(null);
  const [busy, setBusy] = useState("");
  const [pending, setPending] = useState<Record<string, string>>({});
  const viewRef = useRef(view);
  const pendingRef = useRef(pending);
  const revRef = useRef(0);
  const watchRef = useRef<Record<string, number>>({});
  const diskAt = useRef(0);
  viewRef.current = view;
  pendingRef.current = pending;

  function apply(next: VoiceView | null | undefined) {
    if (!next) return;
    const rev = next.rev || 0;
    if (rev > 0 && rev < revRef.current) return;
    if (rev > 0) revRef.current = rev;
    setView(next);
  }

  async function load(refresh: boolean) {
    apply((await videoCall("localvoice.status", { kind, refresh })) as VoiceView);
  }

  function watching() {
    const now = Date.now();
    const models = viewRef.current?.models || [];
    let hot = false;
    for (const [id, until] of Object.entries(watchRef.current)) {
      const model = models.find((item) => item.id === id);
      if ((model && (model.state === "loaded" || model.state === "failed" || model.state === "idle")) || until < now) {
        delete watchRef.current[id];
        continue;
      }
      hot = true;
    }
    return hot;
  }

  useEffect(() => {
    if (!ready) return;
    void load(true).catch(() => undefined);
    const timer = window.setInterval(() => {
      const models = viewRef.current?.models || [];
      const live = models.some((model) => model.state === "downloading" || model.state === "loading") || Object.keys(pendingRef.current).length > 0;
      const armed = watching();
      if (!live && !armed) return;
      const askDisk = !live && armed;
      if (askDisk && Date.now() - diskAt.current < 1500) return;
      if (askDisk) diskAt.current = Date.now();
      void load(askDisk).catch(() => undefined);
    }, POLL_MS);
    return () => window.clearInterval(timer);
    // 打开这一栏时问一次目录。进行中的下载和启动靠轮询。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [kind, ready]);

  async function act(id: string, verb: string) {
    const optimistic = verb === "download" ? "downloading" : verb === "load" ? "loading" : "";
    if ((verb === "load" || verb === "download") && id) watchRef.current[id] = Date.now() + WATCH_MS;
    if (optimistic) setPending((cur) => ({ ...cur, [id]: optimistic }));
    setBusy(id + verb);
    try {
      apply((await videoCall("localvoice." + verb, { kind, id })) as VoiceView);
    } catch (e) {
      toast.error(voiceError(text.errors as Record<string, string>, e));
    } finally {
      if (optimistic) {
        setPending((cur) => {
          const next = { ...cur };
          delete next[id];
          return next;
        });
      }
      setBusy("");
    }
  }

  const models = (view?.models || []).map((model) => ({ ...model, state: pending[model.id] || model.state }));
  const listed = mine ? models.filter((model) => modelFace(model).mine) : models;
  const problem = view && view.available === false ? laneMessage(view, text.errors as Record<string, string>) : "";

  return (
    <SettingSection id={kind === "speech" ? "local-speech" : "local-tts"} bare title={title} description={hint}>
      {!ready ? <p className="px-1 text-ui-footnote leading-[1.5] text-muted">{pendingUpdate ? text.storeAfterUpdate : text.storeNeedsEngine}</p> : null}
      {ready && problem ? <p className="px-1 text-ui-footnote leading-[1.5] text-muted">{problem}</p> : null}
      {ready && listed.length > 0 ? (
        <div className="grid gap-3 sm:grid-cols-2">
          {listed.map((model) => (
            <VoiceCard key={model.id} kind={kind} model={model} text={text} busy={busy !== "" && busy !== model.id + "cancel"} onAct={(verb) => void act(model.id, verb)} />
          ))}
        </div>
      ) : null}
      {ready && view && !problem && listed.length === 0 ? (
        <p className="px-1 text-ui-footnote leading-[1.5] text-muted">{mine && models.length > 0 ? text.emptyMine : text.voiceEmpty}</p>
      ) : null}
    </SettingSection>
  );
}

function laneMessage(view: VoiceView, errors: Record<string, string>): string {
  return errors[view.reason || ""] || view.detail || view.reason || "";
}

function VoiceCard({
  kind,
  model,
  text,
  busy,
  onAct,
}: {
  kind: VoiceKind;
  model: VoiceModel;
  text: LocalText;
  busy: boolean;
  onAct: (verb: string) => void;
}) {
  const face = modelFace(model);
  const working = face.cancel;
  const facts = [
    model.languages?.length ? `${text.voiceLanguages} ${model.languages.join(" / ")}` : "",
    model.disk_bytes ? `${text.downloadSize} ${formatBytes(model.disk_bytes)}` : "",
    model.ram_bytes ? `${text.memoryNeed} ${formatBytes(model.ram_bytes)}` : "",
  ].filter(Boolean);
  return (
    <article className="flex min-w-0 flex-col gap-3 rounded-xl border border-border bg-card p-3">
      <div className="min-w-0">
        <div className="flex min-w-0 items-center gap-2">
          <span className="min-w-0 flex-1 truncate text-ui-body font-medium text-foreground">{model.name || model.id}</span>
          <span className="inline-flex h-5 shrink-0 items-center gap-1.5 text-ui-caption text-muted">
            <span aria-hidden className={cn("size-1.5 rounded-full", dotClass(face.status === "tight" ? "idle" : face.status === "unavailable" ? "absent" : face.status))} />
            {stateLabel(face.status, text)}
          </span>
        </div>
        {model.engine ? <p className="mt-1 text-ui-caption text-muted">{text.engine} · {model.engine}</p> : null}
      </div>
      {facts.length > 0 ? <p className="text-ui-footnote leading-[1.5] text-muted">{facts.join(" · ")}</p> : null}
      {working && (model.total_bytes || 0) > 0 ? (
        <div className="h-1 overflow-hidden rounded-full bg-lift">
          <div className="h-full bg-foreground" style={{ width: `${Math.round((model.progress || 0) * 100)}%` }} />
        </div>
      ) : null}
      {model.error_detail || model.error_code ? (
        <p className="text-ui-caption leading-[1.45] text-muted">{voiceError(text.errors as Record<string, string>, model.error_code || model.error_detail)}</p>
      ) : null}
      <div className="mt-auto flex flex-wrap gap-2">
        {face.primary === "download" ? <Button size="sm" variant="lift" disabled={busy} onClick={() => onAct("download")}>{text.download}</Button> : null}
        {face.primary === "load" ? <Button size="sm" variant="lift" disabled={busy} onClick={() => onAct("load")}>{text.start}</Button> : null}
        {face.stop ? <Button size="sm" variant="lift" disabled={busy} onClick={() => onAct("unload")}>{text.stop}</Button> : null}
        {face.retry ? <Button size="sm" variant="lift" disabled={busy} onClick={() => onAct(face.retry === "load" ? "load" : "download")}>{text.retry}</Button> : null}
        {face.cancel ? <Button size="sm" variant="ghost" onClick={() => onAct("cancel")}>{text.cancel}</Button> : null}
        {face.remove ? <Button size="sm" variant="ghost" disabled={busy} onClick={() => onAct("remove")}>{text.remove}</Button> : null}
      </div>
      {model.state === "loaded" && kind === "speech" ? <ListenBox model={model} text={text} /> : null}
      {model.state === "loaded" && kind === "tts" ? <SpeakBox model={model} text={text} /> : null}
    </article>
  );
}

function ListenBox({ model, text }: { model: VoiceModel; text: LocalText }) {
  const [recording, setRecording] = useState(false);
  const [working, setWorking] = useState(false);
  const [heard, setHeard] = useState("");
  const recRef = useRef<MediaRecorder | null>(null);
  const stopTimer = useRef(0);
  const alive = useRef(true);

  useEffect(() => () => {
    alive.current = false;
    const rec = recRef.current;
    if (rec && rec.state !== "inactive") rec.stop();
    window.clearTimeout(stopTimer.current);
  }, []);

  async function listen() {
    if (recording) {
      recRef.current?.stop();
      return;
    }
    if (!navigator.mediaDevices?.getUserMedia) {
      toast.error(text.voiceNoMic);
      return;
    }
    let stream: MediaStream;
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: true });
    } catch {
      toast.error(text.voiceNoMic);
      return;
    }
    const rec = new MediaRecorder(stream);
    const chunks: Blob[] = [];
    rec.ondataavailable = (event) => {
      if (event.data.size) chunks.push(event.data);
    };
    rec.onstop = () => {
      stream.getTracks().forEach((track) => track.stop());
      window.clearTimeout(stopTimer.current);
      recRef.current = null;
      if (!alive.current) return;
      setRecording(false);
      const blob = new Blob(chunks, { type: rec.mimeType || "audio/webm" });
      void transcribe(blob);
    };
    recRef.current = rec;
    rec.start();
    setRecording(true);
    setHeard("");
    stopTimer.current = window.setTimeout(() => rec.stop(), LISTEN_MS);
  }

  async function transcribe(blob: Blob) {
    setWorking(true);
    try {
      const audio = await wavBase64(blob);
      const heard = (await videoCall("localvoice.transcribe", { id: model.id, audio })) as { text?: string };
      setHeard(heard.text || "");
    } catch (e) {
      toast.error(voiceError(text.errors as Record<string, string>, e));
    } finally {
      setWorking(false);
    }
  }

  return (
    <div className="flex flex-col gap-2">
      <div>
        <Button size="sm" variant={recording ? "ghost" : "lift"} disabled={working} onClick={() => void listen()}>
          {working ? text.voiceWorking : recording ? text.voiceStopListen : text.voiceListen}
        </Button>
      </div>
      {heard ? <p className="text-ui-footnote leading-[1.5] text-foreground">{text.voiceHeard}: {heard}</p> : null}
    </div>
  );
}

function SpeakBox({ model, text }: { model: VoiceModel; text: LocalText }) {
  const voices = model.voices || [];
  const [voice, setVoice] = useState(model.default_voice || voices[0]?.id || "");
  const [line, setLine] = useState("");
  const [working, setWorking] = useState(false);
  useEffect(() => {
    if (voice) return;
    const next = model.default_voice || voices[0]?.id || "";
    if (next) setVoice(next);
  }, [model.default_voice, voices, voice]);

  async function speak() {
    const input = line.trim();
    if (!input) return;
    primeAudio();
    setWorking(true);
    try {
      await readAloud(input, voice);
    } catch (e) {
      toast.error(voiceError(text.errors as Record<string, string>, e));
    } finally {
      setWorking(false);
    }
  }

  return (
    <div className="flex flex-col gap-2">
      {voices.length > 0 ? (
        <select className="h-8 w-full rounded-md border border-border bg-background px-2 text-ui-body" value={voice} onChange={(event) => {
          const next = event.target.value;
          const prev = voice;
          setVoice(next);
          void rememberVoice(model.id, next).catch((e) => {
            setVoice(prev);
            toast.error(voiceError(text.errors as Record<string, string>, e));
          });
        }} aria-label={text.voiceTone}>
          {voices.map((item) => (
            <option key={item.id} value={item.id}>{item.name}</option>
          ))}
        </select>
      ) : null}
      <Input value={line} maxLength={2000} placeholder={text.voicePlaceholder} onChange={(event) => setLine(event.target.value)} onKeyDown={(event) => {
        if (event.key === "Enter" && !event.nativeEvent.isComposing) void speak();
      }} />
      <div>
        <Button size="sm" variant="lift" disabled={working || !line.trim()} onClick={() => void speak()}>{working ? text.voiceWorking : text.voiceSpeak}</Button>
      </div>
    </div>
  );
}

function dotClass(state: string): string {
  if (state === "loaded") return "bg-accent";
  if (state === "loading" || state === "downloading") return "bg-accent/50 motion-safe:animate-pulse";
  if (state === "failed") return "bg-red-500";
  if (state === "idle") return "bg-muted";
  return "border border-muted";
}

function stateLabel(state: string, text: LocalText): string {
  switch (state) {
    case "loaded": return text.running;
    case "idle": return text.downloaded;
    case "tight": return text.tight;
    case "downloading": return text.downloading;
    case "loading": return text.starting;
    case "failed": return text.failed;
    case "unavailable": return text.hostBlock.unavailable;
    default: return text.missing;
  }
}

function voiceError(errors: Record<string, string>, e: unknown): string {
  const msg = typeof e === "string" ? e : errMessage(e);
  return errors[msg] || msg;
}

function formatBytes(n: number): string {
  if (!n || n < 0) return "";
  const units = ["B", "KB", "MB", "GB"];
  let value = n;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${value >= 10 || unit === 0 ? Math.round(value) : value.toFixed(1)} ${units[unit]}`;
}
