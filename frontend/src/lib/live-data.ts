/**
 * 拥有：非会话模块共用的「保持新鲜」机制：按间隔拉取、窗口不可见时暂停、重新可见时立刻补拉，并可订阅 Wails 事件或 window 事件，事件一到就拉一次。
 * 不拥有：拉什么、怎么存。调用方传入 load，结果自己放进自己的状态里。
 * 用它替换各页面自己的 setInterval：间隔只是兜底，有事件时以事件为准。
 */
import { createContext, useContext, useEffect, useRef } from "react";

/** SurfaceLiveContext 为假时，这一层表面被藏起来但仍挂着。轮询停掉，重新显示时立刻补拉。默认可见。 */
export const SurfaceLiveContext = createContext(true);

/** LiveDataOptions 是 useLiveData 的选项。 */
export type LiveDataOptions = {
  /** 兜底轮询间隔，毫秒。为 0 或不给时不轮询，只靠事件和可见性补拉。 */
  every?: number;
  /** 要订阅的 Wails 事件名。任一事件到达都会触发一次拉取。 */
  events?: readonly string[];
  /** 要订阅的 window 事件名，例如应用内的 DESK_EVENT。 */
  windowEvents?: readonly string[];
  /** 为假时整体停掉，不轮询也不订阅。默认为真。 */
  enabled?: boolean;
  /** 挂上时是否立刻拉一次。默认为真。 */
  immediate?: boolean;
  /** 事件连发时的合并窗口，毫秒。默认 150。 */
  debounce?: number;
  /** 拉取对象变了就换一个值（例如会话编号）。变化时重建订阅并立刻拉一次。 */
  key?: string;
};

/** 页面当前是否可见。没有 document 时当作可见。 */
function pageVisible(): boolean {
  return typeof document === "undefined" || document.visibilityState !== "hidden";
}

/**
 * useLiveData 让 load 在这几个时机被调用：挂上时、每隔 every 毫秒（页面可见时）、页面从隐藏变回可见时、订阅的事件到达时。
 * 上一次 load 还没结束时不会再叠一次，结束后若期间又有触发，补拉一次。load 抛出的错误被吞掉，由调用方在 load 里自己处理。
 * load 每次渲染都可以是新函数，内部用 ref 取最新的，不会因此重建订阅。
 */
export function useLiveData(load: () => void | Promise<unknown>, options: LiveDataOptions = {}): void {
  const surfaceLive = useContext(SurfaceLiveContext);
  const { every = 0, enabled = true, immediate = true, debounce = 150, key = "" } = options;
  const active = enabled && surfaceLive;
  const loadRef = useRef(load);
  loadRef.current = load;
  // 数组每次渲染都是新引用，用拼接后的字符串当依赖。
  const eventsKey = (options.events || []).join("|");
  const windowKey = (options.windowEvents || []).join("|");

  useEffect(() => {
    if (!active) return;
    let alive = true;
    let running = false;
    let again = false;
    let timer = 0;
    let debounceTimer = 0;
    const offs: Array<() => void> = [];

    /** 拉一次。正在拉时只记一笔，结束后补拉。页面隐藏时不拉，等变回可见再补。 */
    const pull = async () => {
      if (!alive || !pageVisible()) return;
      if (running) {
        again = true;
        return;
      }
      running = true;
      try {
        await loadRef.current();
      } catch {
        /* 调用方自己处理错误 */
      } finally {
        running = false;
        if (alive && again) {
          again = false;
          void pull();
        }
      }
    };

    /** 事件连发时合并成一次。 */
    const poke = () => {
      window.clearTimeout(debounceTimer);
      debounceTimer = window.setTimeout(() => void pull(), debounce);
    };

    /** 排下一次兜底轮询。每次拉完才排下一次，慢请求不会堆叠。 */
    const schedule = () => {
      if (!alive || !every) return;
      window.clearTimeout(timer);
      timer = window.setTimeout(async () => {
        await pull();
        schedule();
      }, every);
    };

    const onVisibility = () => {
      if (pageVisible()) {
        void pull();
        schedule();
      } else {
        window.clearTimeout(timer);
      }
    };

    if (immediate) void pull();
    schedule();
    document.addEventListener("visibilitychange", onVisibility);

    const winEvents = windowKey ? windowKey.split("|") : [];
    for (const name of winEvents) window.addEventListener(name, poke);

    const wailsEvents = eventsKey ? eventsKey.split("|") : [];
    if (wailsEvents.length) {
      void (async () => {
        try {
          const mod: any = await import("@wailsio/runtime");
          const Events = mod.Events;
          if (!alive || !Events?.On) return;
          for (const name of wailsEvents) {
            const off = Events.On(name, poke);
            if (typeof off === "function") offs.push(off);
          }
        } catch {
          /* 浏览器里没有 Wails 运行时，退回到兜底轮询 */
        }
      })();
    }

    return () => {
      alive = false;
      window.clearTimeout(timer);
      window.clearTimeout(debounceTimer);
      document.removeEventListener("visibilitychange", onVisibility);
      for (const name of winEvents) window.removeEventListener(name, poke);
      for (const off of offs) off();
    };
  }, [every, active, immediate, debounce, eventsKey, windowKey, key]);
}
