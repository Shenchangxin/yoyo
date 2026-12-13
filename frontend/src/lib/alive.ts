/**
 * 拥有：渲染进程的存活心跳。窗口可见时每 ALIVE_MS 向 Go 发一次 yoyo:alive。
 * 不拥有：判断卡死和写诊断日志，那是 Go 侧 desktop.WatchUI 的事。
 * 渲染进程的 JS 线程被卡住时定时器不会触发，Go 侧就收不到心跳，据此判断卡死。
 */

/** ALIVE_EVENT 是心跳事件名，要和 Go 侧 aliveEvent 一致。 */
export const ALIVE_EVENT = "yoyo:alive";

/** ALIVE_MS 是心跳间隔。Go 侧先要见过一次心跳，之后大约 30 秒收不到才判卡死。后台定时器被节流到 1 秒也够用。 */
const ALIVE_MS = 2000;

/** started 防止重复安装。 */
let started = false;

/**
 * installAliveBeat 安装存活心跳。E2E 和浏览器里没有 Wails 事件，直接不发。
 * 页面不可见时不发：Go 侧此时也不判卡死。
 */
export function installAliveBeat(): void {
  if (started || import.meta.env.VITE_E2E) return;
  started = true;
  let emit: ((name: string) => unknown) | null = null;
  void import("@wailsio/runtime")
    .then((mod: any) => {
      if (typeof mod.Events?.Emit === "function") emit = (name) => mod.Events.Emit(name);
    })
    .catch(() => {
      /* 浏览器里没有 Wails 事件 */
    });
  window.setInterval(() => {
    if (document.hidden || !emit) return;
    try {
      void Promise.resolve(emit(ALIVE_EVENT)).catch(() => {});
    } catch {
      /* 心跳发不出去不影响界面 */
    }
  }, ALIVE_MS);
}
