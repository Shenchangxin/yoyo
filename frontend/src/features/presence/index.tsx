/** 拥有把工作台状态投影成在场层的 PresenceLayer，并转出陪伴窗、精灵和导演。不拥有情绪球实现，也不另开模型循环。不改服务端。 */
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useBusyMs } from "./busy";
import { PresenceRuntime } from "./PresenceRuntime";
import { presenceOf, type PresenceInput } from "./director";
import { useMotionReduced } from "../../lib/motion";
import { useUI } from "../../lib/store";

/** PresenceAnchor、PresenceSprite、PresenceStamp、PresencePerch、PresenceModuleLoading、COMPOSER_PRESENCE_SIZE 从运行时再导出，定义不在这里。 */
export { PresenceAnchor, PresenceSprite, PresenceStamp, PresencePerch, PresenceModuleLoading, COMPOSER_PRESENCE_SIZE } from "./PresenceRuntime";
/** CompanionApp 从陪伴窗再导出。 */
export { CompanionApp } from "./CompanionApp";
/** presenceOf 从导演再导出。 */
export { presenceOf } from "./director";
/** PresenceInput 从导演再导出。 */
export type { PresenceInput } from "./director";

/** 窗口时钟的心跳间隔。表情只随空闲时长慢慢变，2 秒足够。 */
const CLOCK_MS = 2000;

/** PresenceLayer 自己管的三项输入：窗口焦点、当前时间、空闲时长。 */
type WindowClock = Pick<PresenceInput, "windowFocused" | "idleMs" | "now">;

/**
 * useWindowClock 记录窗口焦点，并以 CLOCK_MS 的节奏刷新当前时间。
 * 状态留在 PresenceLayer 里：心跳只重渲染这一层，不会带着整个 App 一起重渲染。窗口不可见时不走心跳。
 */
function useWindowClock(): WindowClock {
  const [focused, setFocused] = useState(() => typeof document === "undefined" || document.hasFocus());
  const [now, setNow] = useState(() => Date.now());
  const idleAt = useRef(Date.now());
  useEffect(() => {
    /** 窗口得到焦点时记下，并重置空闲起点。 */
    const on = () => {
      idleAt.current = Date.now();
      setFocused(true);
      setNow(Date.now());
    };
    /** 窗口失去焦点。 */
    const off = () => setFocused(false);
    /** 只在窗口可见时刷新时间。 */
    const tick = () => {
      if (!document.hidden) setNow(Date.now());
    };
    window.addEventListener("focus", on);
    window.addEventListener("blur", off);
    const timer = window.setInterval(tick, CLOCK_MS);
    return () => {
      window.removeEventListener("focus", on);
      window.removeEventListener("blur", off);
      window.clearInterval(timer);
    };
  }, []);
  return { windowFocused: focused, idleMs: focused ? 0 : now - idleAt.current, now };
}

/** PresenceLayer 用当前语音、加载状态和窗口时钟算出一个表情，再交给运行时。props 读取 input、children。 */
export function PresenceLayer(props: {
  input: Omit<PresenceInput, "voicePhase" | keyof WindowClock>;
  children: ReactNode;
}) {
  const reduced = useMotionReduced();
  const voicePhase = useUI((s) => s.voicePhase);
  const moduleLoading = useUI((s) => s.moduleLoading);
  const clock = useWindowClock();
  const loading = !!(moduleLoading || props.input.moduleLoading);
  const busyMs = useBusyMs(!!(props.input.running || loading), `${props.input.running}:${loading}`);
  const out = useMemo(
    () => presenceOf({
      ...props.input,
      ...clock,
      voicePhase,
      moduleLoading: loading,
      busyMs: props.input.busyMs ?? busyMs,
    }),
    [props.input, clock.windowFocused, clock.idleMs, clock.now, voicePhase, loading, busyMs],
  );
  return (
    <PresenceRuntime emotionId={out.emotionId} reduced={reduced}>
      {props.children}
    </PresenceRuntime>
  );
}
