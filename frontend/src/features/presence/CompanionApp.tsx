/** 拥有陪伴窗的宠物、气泡、拖动和进入通话。不拥有工作台的模型循环，也不在这里另开一份；通话画面交给 IdolCall。快照和脉搏是投影。拖动、字幕尺寸和唤起会话会改服务端记下的窗口状态。 */
import { useDeskPresence } from "./desk-presence";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { Phone } from "lucide-react";
import { useBusyMs } from "./busy";
import { presenceLine, presenceOf } from "./director";
import { PresenceSprite } from "./PresenceRuntime";
import {
  bubbleLine,
  bubbleParts,
  itemEndsWork,
  itemStartsWork,
  mergePulse,
  pulseFrom,
  showLoading,
  type CompanionPulse,
} from "./companion-pulse";
import { useMotionReduced } from "../../lib/motion";
import { subscribeItems, subscribeSessions } from "../../lib/stream";
import * as api from "../../lib/client";
import { useCopy } from "../../lib/i18n";
import type { Item } from "../../lib/protocol";
import { IdolCall } from "../idol/IdolCall";
import { warmStand } from "../idol/stand/StandView";
import { primeCallAudio } from "../idol/useIdolCall";
import { companionCallOn } from "./companion-call";
import { imageURL } from "../idol/model";
import { skillCallLabel } from "../../lib/tool-summary";
import { useUI } from "../../lib/store";
import { cn } from "../../lib/utils";

const KEEP = 80;
const AWAKE_MS = 12_000;
/** 她先开口的那句在气泡里留多久。 */
const REACH_MS = 30 * 60_000;

/** CompanionApp 投影置顶偶像、工作和脉搏，拖动窗口，并把通话交给 IdolCall。 */
export function CompanionApp() {
  const copy = useCopy();
  const reduced = useMotionReduced();
  const voicePhase = useUI((s) => s.voicePhase);
  const [booted, setBooted] = useState(false);
  const [running, setRunning] = useState(false);
  const [items, setItems] = useState<Item[]>([]);
  const [approvals, setApprovals] = useState(0);
  const [pulse, setPulse] = useState<CompanionPulse | null>(null);
  const [spark, setSpark] = useState(0);
  const [inCall, setInCall] = useState(false);
  const [reach, setReach] = useState<{ line: string; idol: string; at: number } | null>(null);
  const [face, setFace] = useState("");
  const [pinnedID, setPinnedID] = useState("");
  const [idolKind, setIdolKind] = useState("");
  const [idolColor, setIdolColor] = useState("#c47b8a");
  const [idolName, setIdolName] = useState("");
  const [idolStand, setIdolStand] = useState("");
  const [paused, setPaused] = useState(false);
  const idleAt = useRef(Date.now());
  const [now, setNow] = useState(() => Date.now());
  const sessionRef = useRef("");
  const dragged = useRef(false);
  const lastPlace = useRef(0);
  const pulseChannel = useRef(false);
  const inCallRef = useRef(false);
  const reachBusy = useRef(false);

  /** 把空闲计时拨回现在。 */
  const bump = () => { idleAt.current = Date.now(); };
  inCallRef.current = inCall;

  /** 合并一条脉搏并让宠物动一下。next 读取 session，传给 mergePulse。 */
  const applyPulse = (next: CompanionPulse) => {
    bump();
    if (next.session) sessionRef.current = next.session;
    setPulse((cur) => mergePulse(cur, next));
    setSpark((n) => n + 1);
  };

  useEffect(() => {
    document.documentElement.classList.add("companion");
    document.documentElement.style.colorScheme = "normal";
    document.body.classList.remove("bg-background");
    void import("@wailsio/runtime").then((mod: any) => {
      mod.Window?.SetBackgroundColour?.(0, 0, 0, 0);
    });
    return () => document.documentElement.classList.remove("companion");
  }, []);

  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, []);

  useEffect(() => {
    if (import.meta.env.VITE_E2E) return;
    let off: (() => void) | undefined;
    let alive = true;
    void import("@wailsio/runtime").then((mod: any) => {
      const Events = mod.Events;
      if (!alive || !Events?.On) return;
      off = Events.On("yoyo:call", (raw: any) => {
        setInCall(companionCallOn(raw));
      });
    });
    return () => {
      alive = false;
      off?.();
    };
  }, []);

  useEffect(() => {
    const t = window.setInterval(() => {
      void api.health().then((h) => {
        setPaused(!!h.paused);
        if (h.paused) {
          if (inCallRef.current) void api.setCompanionCall(false);
          setInCall(false);
        }
      }).catch(() => {});
    }, 2000);
    return () => window.clearInterval(t);
  }, []);

  useEffect(() => {
    if (inCall) return;
    /** 问一句主动搭话，有字幕就留下，并记住是哪一位说的。 */
    const tick = () => {
      if (reachBusy.current) return;
      reachBusy.current = true;
      // 判断和生成都在后端的送达循环里；这里只取一句已经备好的，取的同时也是告诉后端宠物还在看。
      void api.idolCall("reach_take", {}).then((r) => {
        const line = String(r?.caption || r?.speak || "").trim();
        if (line) setReach({ line, idol: String(r?.idol_id || ""), at: Date.now() });
      }).catch(() => {}).finally(() => { reachBusy.current = false; });
    };
    tick();
    const id = window.setInterval(tick, 20000);
    return () => window.clearInterval(id);
  }, [inCall]);

  useEffect(() => {
    warmStand(idolStand);
  }, [idolStand]);

  useEffect(() => {
    /** 读取置顶偶像的快照。 */
    const load = () => {
      void api.idolCall("snapshot").then((s) => {
        const pinned = s?.pinned;
        setPinnedID(pinned?.id ? String(pinned.id) : "");
        setIdolKind(pinned?.kind ? String(pinned.kind) : "");
        setIdolColor(pinned?.color ? String(pinned.color) : "#c47b8a");
        setIdolName(pinned?.name ? String(pinned.name) : "");
        setIdolStand(pinned?.outfit_id || pinned?.OutfitID ? String(pinned.outfit_id || pinned.OutfitID) : "");
        setFace(pinned && s.portrait ? String(s.portrait) : "");
      }).catch(() => {});
    };
    load();
    if (import.meta.env.VITE_E2E) return;
    let off: (() => void) | undefined;
    let alive = true;
    void import("@wailsio/runtime").then((mod: any) => {
      const Events = mod.Events;
      if (!alive || !Events?.On) return;
      off = Events.On("yoyo:idol", () => load());
    });
    return () => {
      alive = false;
      off?.();
    };
  }, [inCall]);

  useEffect(() => {
    if (import.meta.env.VITE_E2E) return;
    let off: (() => void) | undefined;
    let alive = true;
    void import("@wailsio/runtime").then((mod: any) => {
      const Events = mod.Events;
      if (!alive || !Events?.On) return;
      pulseChannel.current = true;
      off = Events.On("yoyo:pulse", (raw: any) => {
        const next = pulseFrom(raw);
        if (!next) return;
        applyPulse(next);
      });
    });
    return () => {
      alive = false;
      off?.();
    };
  }, []);

  useEffect(() => {
    let alive = true;
    /** 读取正在跑的会话和待批准数量。 */
    const pull = async () => {
      try {
        const [ids, pending] = await Promise.all([
          api.runningIDs().catch(() => [] as string[]),
          api.approvals().catch(() => [] as { id: string }[]),
        ]);
        if (!alive) return;
        const busy = ids.length > 0;
        setRunning(busy);
        if (busy) bump();
        if (ids[0]) sessionRef.current = ids[0];
        setApprovals(pending.length);
        setBooted(true);
      } catch {
        if (alive) setBooted(true);
      }
    };
    void pull();
    const t = window.setInterval(pull, 2000);
    const offItems = subscribeItems((it) => {
      if (it.sessionId) sessionRef.current = it.sessionId;
      bump();
      setItems((prev) => {
        const next = [...prev, it];
        return next.length > KEEP ? next.slice(-KEEP) : next;
      });
      if (itemStartsWork(it)) setRunning(true);
      if (it.type === "turn_end") { setRunning(false); void pull(); }
      if (pulseChannel.current) {
        if (itemEndsWork(it)) {
          setPulse((cur) => (cur?.kind === "loading" ? { ...cur, until: Date.now() } : cur));
        }
        return;
      }
      if (itemStartsWork(it) && it.type !== "assistant" && it.type !== "reasoning") {
        applyPulse({
          title: String(skillCallLabel(it) || it.name || it.text || copy.presence.loading).trim().slice(0, 96) || copy.presence.loading,
          body: copy.presence.loading,
          session: it.sessionId || sessionRef.current,
          kind: "loading",
          until: Date.now() + 16_000,
        });
      }
      if (itemEndsWork(it)) {
        setPulse((cur) => (cur?.kind === "loading" ? { ...cur, until: Date.now() } : cur));
      }
    });
    const offSess = subscribeSessions(() => { void pull(); });
    return () => {
      alive = false;
      window.clearInterval(t);
      offItems();
      offSess();
    };
  }, [copy.presence.loading]);

  const idleMs = running ? 0 : now - idleAt.current;
  const activePulse = pulse && now < pulse.until ? pulse : null;
  const reachLive = reach && now - reach.at < REACH_MS ? reach : null;
  const reachPulse = !activePulse && reachLive ? { title: copy.idol.reach, body: reachLive.line, session: "", kind: "reach", until: now + 20000 } : null;
  const shownPulse = activePulse || reachPulse;
  const loading = showLoading(running, pulse, approvals, now);
  const busyMs = useBusyMs(running || loading, `${running}:${loading}`);
  const interrupted = !running && items.some((it) => it.type === "error" && /interrupt|cancel|stopped/i.test(`${it.text || ""} ${it.name || ""}`));
  const emotion = useMemo(() => presenceOf({
    booted,
    running,
    items,
    approvals,
    windowFocused: running || idleMs < AWAKE_MS,
    idleMs,
    voicePhase,
    now,
    moduleLoading: loading && !running,
    interrupted,
    busyMs,
  }), [booted, running, items, approvals, idleMs, now, voicePhase, loading, interrupted, busyMs]);

  // 伴侣窗和导航轨头像读同一个状态源：没有待批准、但有工单在等你或受阻时，气泡说的是那张工单。
  const presence = useDeskPresence();
  const ticketWaits = approvals === 0 && (presence?.state === "needs" || presence?.state === "blocked") && !!presence.line;
  const waiting = ticketWaits ? 1 : approvals;
  const waitLine = ticketWaits && presence ? presence.line : copy.presence.approval;
  const emotionLine = presenceLine(emotion, copy.presence);
  const bubble = bubbleParts({
    approvals: waiting,
    pulse: shownPulse,
    approvalLine: waitLine,
    emotionLine,
    now,
  });
  const line = bubbleLine({
    approvals: waiting,
    pulse: shownPulse,
    approvalLine: waitLine,
    emotionLine,
    now,
  });
  const showLine = !!shownPulse || emotion.live || loading || emotion.tips === "approval" || emotion.tips === "ask" || waiting > 0;
  const bubbleRef = useRef<HTMLButtonElement>(null);
  const capSent = useRef<{ on: boolean; w: number; h: number } | null>(null);
  const scrollRef = useRef<HTMLSpanElement>(null);

  useLayoutEffect(() => {
    const el = bubbleRef.current;
    if (!showLine || !el) {
      if (capSent.current?.on !== false) {
        capSent.current = { on: false, w: 0, h: 0 };
        void api.setCompanionCaption(false);
      }
      return;
    }
    /** 把气泡尺寸交给窗口，并滚到底。 */
    const publish = () => {
      const box = scrollRef.current;
      if (box) box.scrollTop = box.scrollHeight;
      const w = Math.round(el.offsetWidth);
      const h = Math.round(el.offsetHeight);
      const last = capSent.current;
      if (last && last.on && last.w === w && last.h === h) return;
      capSent.current = { on: true, w, h };
      void api.setCompanionCaptionSize(w, h);
      void api.setCompanionCaption(true);
    };
    publish();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(publish);
    ro.observe(el);
    return () => ro.disconnect();
  }, [showLine, line, loading]);
  useEffect(() => () => { capSent.current = null; void api.setCompanionCaption(false); }, []);

  const grab = useRef<{ dx: number; dy: number; sx: number; sy: number } | null>(null);
  /** 按下时记下拖动起点，点在按钮上则放过。e 读取 button、target、screenX、screenY、currentTarget、pointerId。 */
  const dragStart = (e: ReactPointerEvent<HTMLElement>) => {
    if (e.button !== 0) return;
    if ((e.target as HTMLElement).closest?.("button, input, textarea, a, [data-companion-call]")) return;
    dragged.current = false;
    grab.current = { dx: e.screenX - window.screenX, dy: e.screenY - window.screenY, sx: e.screenX, sy: e.screenY };
    e.currentTarget.setPointerCapture(e.pointerId);
  };
  /** 拖动时移动陪伴窗。e 读取 buttons、screenX、screenY。 */
  const dragMove = (e: ReactPointerEvent<HTMLElement>) => {
    const g = grab.current;
    if (!e.buttons || !g) return;
    if (Math.abs(e.screenX - g.sx) >= 4 || Math.abs(e.screenY - g.sy) >= 4) dragged.current = true;
    if (!/Windows/i.test(navigator.userAgent)) {
      const t = performance.now();
      if (t - lastPlace.current >= 16) {
        lastPlace.current = t;
        void api.placeCompanion(e.screenX - g.dx, e.screenY - g.dy);
      }
    }
  };
  /** 松开时结束拖动。 */
  const dragEnd = () => { grab.current = null; };

  /** 气泡里是她先开口的那句时，到主窗口的偶像页找她；否则有会话就唤起它，没有就唤起主窗。 */
  const open = () => {
    if (!activePulse && reachLive) {
      void api.idolCall("raise", { idol_id: reachLive.idol || pinnedID });
      // 人点开了她先开口的那句：记成「用上了」，主动程度按接受率收放时才有数据。
      void api.deskFeedback("idol-reach", "used").catch(() => false);
      setReach(null);
      return;
    }
    const sid = activePulse?.session || sessionRef.current;
    if (sid) void api.raiseSession(sid);
    else void api.raiseWindow();
  };

  if (inCall) {
    return (
      <div
        className="companion-stage companion-stage-call"
        data-testid="companion-stage"
        data-context-menu="yoyo-companion"
        onPointerDown={dragStart}
        onPointerMove={dragMove}
        onPointerUp={dragEnd}
        onPointerCancel={dragEnd}
      >
        <IdolCall
          paused={paused}
          approvals={approvals}
          name={idolName}
          color={idolColor}
          portrait={face}
          kind={idolKind}
          stand={idolStand}
          onHangup={() => { setInCall(false); void api.setCompanionCall(false); }}
        />
      </div>
    );
  }

  return (
    <div
      className="companion-stage"
      data-testid="companion-stage"
      data-context-menu="yoyo-companion"
    >
      <div
        className="companion-pet-wrap"
        data-testid="companion-pet-wrap"
        data-context-menu="yoyo-companion"
        data-emotion={emotion.emotionId}
        data-live={emotion.live ? "true" : undefined}
        data-loading={loading ? "true" : undefined}
        role="button"
        tabIndex={0}
        aria-label={line || "Yoyo"}
        onKeyDown={(e) => { if (e.target !== e.currentTarget) return; if (e.key === "Enter" || e.key === " ") { e.preventDefault(); open(); } }}
        onPointerEnter={() => bump()}
        onPointerDown={dragStart}
        onPointerMove={dragMove}
        onPointerUp={dragEnd}
        onPointerCancel={dragEnd}
        onClick={() => { if (!dragged.current) open(); }}
      >
        {face ? (
          <img alt="" className="companion-portrait" src={imageURL(face)} />
        ) : pinnedID && idolKind !== "pet" ? (
          <span className="companion-letter" style={{ background: idolColor }}>{Array.from(idolName || "偶")[0]}</span>
        ) : (
        <PresenceSprite
          emotionId={emotion.emotionId}
          size={168}
          reduced={reduced}
          followPointer
          screenFollow
          spark={spark}
          onActivity={bump}
        />
        )}
        {pinnedID && !paused ? (
          <button
            type="button"
            className="companion-call"
            data-testid="companion-call"
            data-companion-call=""
            aria-label={copy.idol.call}
            title={copy.idol.call}
            onPointerDown={(e) => e.stopPropagation()}
            onClick={(e) => {
              e.stopPropagation();
              primeCallAudio();
              setInCall(true);
            }}
          >
            <Phone className="size-4" strokeWidth={1.75} />
          </button>
        ) : null}
      </div>
      <button
        ref={bubbleRef}
        type="button"
        className={cn("companion-bubble", showLine ? "is-on" : "is-off", loading && "is-loading")}
        data-testid="companion-bubble"
        data-loading={loading ? "true" : undefined}
        data-kind={approvals > 0 ? "approval" : (activePulse?.kind || emotion.tips || undefined)}
        aria-busy={loading}
        aria-live="polite"
        onWheel={(e) => e.stopPropagation()}
        onClick={(e) => {
          e.stopPropagation();
          open();
        }}
      >
        <span
          className="companion-bubble-text"
          key={`${bubble.kicker}|${activePulse?.kind || emotion.tips || ""}|${loading ? "load" : "idle"}|${approvals}`}
        >
          {bubble.kicker ? <span className="companion-bubble-kicker">{bubble.kicker}</span> : null}
          <span ref={scrollRef} className="companion-bubble-scroll">
            <span className="companion-bubble-copy">{bubble.copy}</span>
          </span>
        </span>
        {loading ? <span className="companion-dots" aria-hidden><i /><i /><i /></span> : null}
      </button>
    </div>
  );
}
