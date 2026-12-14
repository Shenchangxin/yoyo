/**
 * 拥有：一条回复上的朗读按钮，以及一轮说完后把新回复读出来。
 * 不拥有：模型的下载和启动。普通回复在本地朗读没启动时不出现。任务汇报始终给出按钮：先本地，再云端，都没有就在按钮下说明。
 */
import { useEffect, useRef, useState, useSyncExternalStore } from "react";
import { Volume2 } from "lucide-react";
import { toast } from "../../lib/toast";
import { useCopy } from "../../lib/i18n";
import { errMessage } from "../../lib/normalize";
import type { Item } from "../../lib/protocol";
import { speakable } from "./talk-text";
import { localTtsOn, missingVoice, primeAudio, readAloud, speakEither, stopReading, subscribeLocalTts } from "./talk";

function useLocalTts(): boolean {
  return useSyncExternalStore(subscribeLocalTts, localTtsOn, () => false);
}

/** ReadAloud 给这段文字一个朗读按钮。speak 换掉默认的本地朗读，例如偶像要先走读音表。route 为 any 时按钮一直在，先本地再云端。 */
export function ReadAloud({ text, speak, route = "local" }: { text: string; speak?: (text: string) => Promise<void>; route?: "local" | "any" }) {
  const ready = useLocalTts();
  const copy = useCopy();
  const textModels = copy.settings.localModels;
  const [busy, setBusy] = useState(false);
  const [hint, setHint] = useState("");
  const line = text.trim();
  if (!speakable(line) || (route !== "any" && !ready)) return null;
  const label = busy ? textModels.voiceReadStop : textModels.voiceSpeak;
  return (
    <div className="mt-1">
      <button
        type="button"
        className="inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-ui-caption font-medium text-muted transition-colors duration-[var(--duration-fast)] hover:bg-lift hover:text-foreground"
        aria-pressed={busy}
        aria-label={hint || label}
        title={hint || label}
        data-testid="read-aloud"
        onClick={(event) => {
          event.stopPropagation();
          if (busy) {
            stopReading();
            setBusy(false);
            return;
          }
          primeAudio();
          setHint("");
          setBusy(true);
          const run = speak ? speak(line) : route === "any" ? speakEither(line) : readAloud(line);
          void run.catch((err: unknown) => {
            if (route === "any" && missingVoice(err)) {
              setHint(textModels.voiceNone);
              return;
            }
            const msg = errMessage(err);
            toast.error((textModels.errors as Record<string, string>)[msg] || msg);
          }).finally(() => setBusy(false));
        }}
      >
        <Volume2 className="size-3.5" aria-hidden />
      </button>
      {hint ? <p className="mt-1 max-w-sm text-ui-caption leading-5 text-muted" role="status">{hint}</p> : null}
    </div>
  );
}

let autoKey = "";

function claimAuto(key: string): boolean {
  if (!key || autoKey === key) return false;
  autoKey = key;
  return true;
}

/** ReplySpeaker 在这一页打开之后新写完的助手回复上开口。历史消息不读。换了一段会话也不把旧回复再读一遍。 */
export function ReplySpeaker({ items, running, placeId }: { items: Item[]; running: boolean; placeId?: string }) {
  const seen = useRef<Set<string> | null>(null);
  const place = useRef(placeId || "");
  useEffect(() => {
    if (place.current !== (placeId || "")) {
      place.current = placeId || "";
      seen.current = null;
    }
    const keys = items.map((item) => item.key).filter(Boolean);
    if (seen.current) {
      let overlap = false;
      for (const key of keys) {
        if (seen.current.has(key)) {
          overlap = true;
          break;
        }
      }
      if (!overlap && keys.length > 0) {
        seen.current = new Set(keys);
        return;
      }
    }
    if (seen.current === null) {
      seen.current = new Set(keys);
      return;
    }
    if (running) return;
    const fresh = items.filter((item) => item.type === "assistant" && !item.delta && item.key && !seen.current?.has(item.key));
    for (const item of items) {
      if (item.key && !item.delta) seen.current.add(item.key);
    }
    const last = [...fresh].reverse().find((item) => {
      const kind = String(item.payload?.kind || "");
      return kind !== "status" && kind !== "brief" && speakable(item.text);
    });
    if (!last || !claimAuto(last.key)) return;
    primeAudio();
    void readAloud(last.text).catch(() => undefined);
  }, [items, running, placeId]);
  return null;
}
