/**
 * 拥有：今天栏日期位置上的简报语音条。
 * 不拥有：简报怎么写成。点下去先看本地朗读是否在跑，没有再试云端，都没有就在条下说明。不会自己启动模型。
 */
import { useEffect, useRef, useState, type CSSProperties } from "react";
import { Play, Square } from "lucide-react";
import { useCopy } from "../../lib/i18n";
import { localLanes, missingVoice, primeAudio, readAloud, speakCloud, stopReading } from "../voice/talk";
import "./day-pane.css";

const BARS = [
  { h: "5px", d: "0ms" },
  { h: "9px", d: "80ms" },
  { h: "13px", d: "160ms" },
  { h: "7px", d: "40ms" },
  { h: "11px", d: "120ms" },
  { h: "6px", d: "200ms" },
  { h: "10px", d: "60ms" },
];

type Phase = "idle" | "checking" | "making" | "playing" | "unavailable" | "failed";

/** BriefVoice 念简报生成时写下的短汇报。text 换掉时停下，避免上一封还在响。 */
export function BriefVoice(props: { text: string; date: string }) {
  const copy = useCopy();
  const work = copy.work;
  const [phase, setPhase] = useState<Phase>("idle");
  const gen = useRef(0);
  const text = props.text.trim();

  useEffect(() => {
    setPhase("idle");
    return () => {
      gen.current += 1;
      stopReading();
    };
  }, [text]);

  const busy = phase === "checking" || phase === "making" || phase === "playing";
  const caption = phase === "checking"
    ? work.briefVoiceChecking
    : phase === "making"
      ? work.briefVoiceMaking
      : phase === "playing"
        ? work.briefVoicePlaying
        : props.date;
  const note = phase === "unavailable" ? work.briefVoiceNone : phase === "failed" ? work.briefVoiceFailed : "";
  const label = phase === "playing" || phase === "making" ? work.briefVoicePlaying : note || work.briefListen;

  function stop() {
    gen.current += 1;
    stopReading();
    setPhase("idle");
  }

  async function start() {
    if (!text) return;
    const mine = ++gen.current;
    const live = () => mine === gen.current;
    setPhase("checking");
    primeAudio();
    try {
      const lanes = await localLanes(true);
      if (!live()) return;
      if (lanes.tts) {
        setPhase("making");
        try {
          await readAloud(text, undefined, () => {
            if (live()) setPhase("playing");
          });
          if (!live()) return;
          setPhase("idle");
          return;
        } catch (err) {
          if (!live()) return;
          if (!(err instanceof Error) || err.message !== "VOICE_NOT_RUNNING") throw err;
        }
      }
      setPhase("making");
      await speakCloud(text, () => {
        if (live()) setPhase("playing");
      });
      if (!live()) return;
      setPhase("idle");
    } catch (err) {
      if (!live()) return;
      setPhase(missingVoice(err) ? "unavailable" : "failed");
    }
  }

  return (
    <div className="brief-voice-wrap" data-testid="brief-voice">
      <button
        type="button"
        className="brief-voice"
        data-phase={phase}
        aria-pressed={busy}
        aria-label={`${label} ${props.date}`}
        onClick={() => {
          if (busy) stop();
          else void start();
        }}
      >
        <span className="brief-voice-mark" aria-hidden>
          {phase === "checking" || phase === "making" ? <span className="brief-voice-spin" /> : phase === "playing" ? <Square className="size-2.5" /> : <Play className="ml-0.5 size-3" />}
        </span>
        <span className="brief-voice-wave" data-live={phase === "making" || phase === "playing" ? "1" : "0"} aria-hidden>
          {BARS.map((bar) => (
            <i key={`${bar.h}-${bar.d}`} style={{ "--h": bar.h, "--d": bar.d } as CSSProperties} />
          ))}
        </span>
        <span className="brief-voice-caption text-ui-footnote text-muted">{caption}</span>
      </button>
      {note ? <p className="brief-voice-note text-ui-caption leading-5 text-muted" role="status">{note}</p> : null}
    </div>
  );
}
