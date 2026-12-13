/**
 * 拥有：会话和偶像文字对话里的语音按钮。听写模型启动后才出现。
 * 点一下开始录，再点一下把这句话转写出来。只有听写时，字写进输入框。听写和朗读都在跑时，说完就发出去并读回复。
 * 不拥有：通话界面。偶像通话自己听、自己念。这里也不下载、不启动模型。
 */
import { useEffect, useRef, useState } from "react";
import { Mic } from "lucide-react";
import { toast } from "../../lib/toast";
import { useCopy } from "../../lib/i18n";
import {
  assistantMarker, localLanes, playTalk, primeCapture, recordUtterance, replyAfter, speakLocal, stopTalkAudio, transcribeLocal, wavBase64,
  type CaptureMode, type TalkItem,
} from "./talk";

const TURN_MS = 5 * 60 * 1000;
const READY_MS = 3000;

let owner = 0;
const listeners = new Set<() => void>();

function claim(): number {
  owner += 1;
  stopTalkAudio();
  listeners.forEach((fn) => fn());
  return owner;
}

function release(id: number) {
  if (owner !== id) return;
  owner = 0;
  stopTalkAudio();
  listeners.forEach((fn) => fn());
}

/** VoiceTalk 在听写模型已经启动时画出麦克风。onDictate 把转写写进输入框。onSend 在朗读也启动时把这句话发出去。 */
export function VoiceTalk(props: {
  disabled?: boolean;
  running?: boolean;
  items?: TalkItem[];
  onDictate?: (text: string) => void;
  onSend?: (text: string) => void | Promise<string | null | false | void>;
}) {
  const copy = useCopy();
  const text = copy.settings.localModels;
  const [ready, setReady] = useState(false);
  const [phase, setPhase] = useState<"off" | "listening" | "thinking" | "speaking">("off");
  const phaseRef = useRef(phase);
  const loopId = useRef(0);
  const controlRef = useRef<{ mode: CaptureMode }>({ mode: "abort" });
  const runningRef = useRef(!!props.running);
  const itemsRef = useRef<TalkItem[]>(props.items || []);
  const sendRef = useRef(props.onSend);
  const dictateRef = useRef(props.onDictate);
  phaseRef.current = phase;
  runningRef.current = !!props.running;
  itemsRef.current = props.items || [];
  sendRef.current = props.onSend;
  dictateRef.current = props.onDictate;

  useEffect(() => {
    let stop = false;
    const look = (force: boolean) => {
      void localLanes(force).then((lanes) => {
        if (!stop) setReady(!!lanes.speech);
      }).catch(() => undefined);
    };
    look(true);
    const timer = window.setInterval(() => {
      if (phaseRef.current === "off") look(false);
    }, READY_MS);
    const pull = () => {
      if (!loopId.current || owner === loopId.current) return;
      controlRef.current.mode = "abort";
      if (phaseRef.current !== "off") setPhase("off");
    };
    listeners.add(pull);
    return () => {
      stop = true;
      window.clearInterval(timer);
      listeners.delete(pull);
      controlRef.current.mode = "abort";
      if (loopId.current && owner === loopId.current) release(loopId.current);
    };
  }, []);

  async function loop(id: number, primed: ReturnType<typeof primeCapture>, ctl: { mode: CaptureMode }) {
    const alive = () => owner === id && ctl.mode !== "abort";
    try {
      const lanesPromise = localLanes(false);
      const heardPromise = primed.then((cap) => recordUtterance(cap, () => ctl.mode));
      const lanes = await lanesPromise;
      if (!alive()) {
        ctl.mode = "abort";
        await heardPromise.catch(() => undefined);
        return;
      }
      if (!lanes.speech) {
        ctl.mode = "abort";
        await heardPromise.catch(() => undefined);
        setReady(false);
        return;
      }
      const heard = await heardPromise;
      if (!alive()) return;
      if (heard.cancelled) return;
      if (heard.quiet || !heard.blob) {
        toast.error(text.voiceTalkQuiet);
        return;
      }
      setPhase("thinking");
      const audio = await wavBase64(heard.blob);
      const said = await transcribeLocal(lanes.speech.id, audio);
      if (!alive()) return;
      if (!said) {
        toast.error(text.voiceTalkEmpty);
        return;
      }
      if (!lanes.tts || !sendRef.current) {
        dictateRef.current?.(said);
        if (!dictateRef.current) await sendRef.current?.(said);
        return;
      }
      const marker = assistantMarker(itemsRef.current);
      const direct = await sendRef.current(said);
      if (!alive() || direct === null) return;
      if (direct === false) return;
      const line = typeof direct === "string" ? direct : await waitReply(marker, alive, runningRef, itemsRef);
      if (!alive() || !line) return;
      setPhase("speaking");
      const url = await speakLocal(lanes.tts, line);
      if (url && alive()) await playTalk(url);
    } catch (err) {
      if (alive()) toast.error(voiceError(text.errors as Record<string, string>, text.voiceNoMic, err));
    } finally {
      if (owner === id) {
        setPhase("off");
        release(id);
      }
    }
  }

  function toggle() {
    if (phase === "listening") {
      controlRef.current.mode = "finish";
      setPhase("thinking");
      return;
    }
    if (phase !== "off") {
      controlRef.current.mode = "abort";
      release(loopId.current);
      setPhase("off");
      return;
    }
    if (props.disabled || props.running) return;
    const id = claim();
    loopId.current = id;
    const ctl = { mode: "run" as CaptureMode };
    controlRef.current = ctl;
    setPhase("listening");
    void loop(id, primeCapture(), ctl);
  }

  if (!ready && phase === "off") return null;
  const label = phase === "listening" ? text.voiceTalkHearing
    : phase === "thinking" ? text.voiceTalkWriting
      : phase === "speaking" ? text.voiceTalkSpeaking
        : text.voiceTalk;
  const hint = phase === "listening" ? text.voiceTalkStop : label;
  return (
    <button
      type="button"
      className="sc-add voice-talk"
      data-testid="composer-voice"
      data-phase={phase === "off" ? undefined : phase}
      aria-pressed={phase !== "off"}
      aria-label={label}
      title={hint}
      disabled={(!!props.disabled || !!props.running) && phase === "off"}
      onMouseDown={(event) => event.preventDefault()}
      onClick={toggle}
    >
      {phase === "listening" ? (
        <span className="voice-talk-eq" aria-hidden="true"><i /><i /><i /></span>
      ) : phase === "thinking" ? (
        <span className="voice-talk-spin" aria-hidden="true" />
      ) : (
        <Mic className="size-3.5" aria-hidden="true" />
      )}
    </button>
  );
}

async function waitReply(
  marker: string,
  alive: () => boolean,
  runningRef: { current: boolean },
  itemsRef: { current: TalkItem[] },
): Promise<string> {
  const start = Date.now();
  let saw = runningRef.current;
  while (alive() && Date.now() - start < TURN_MS) {
    if (runningRef.current) saw = true;
    const line = replyAfter(itemsRef.current, marker);
    if (saw && !runningRef.current && line) return line;
    if (!runningRef.current && line && Date.now() - start > 800) return line;
    if (saw && !runningRef.current && Date.now() - start > 2500 && !line) return "";
    await sleep(200);
  }
  return alive() ? replyAfter(itemsRef.current, marker) : "";
}

function sleep(ms: number) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function voiceError(errors: Record<string, string>, mic: string, err: unknown): string {
  const msg = err instanceof Error ? err.message : String(err || "");
  if (msg === "NO_MIC" || /notallowed|permission|denied/i.test(msg)) return mic;
  return errors[msg] || msg || mic;
}
