/**
 * 拥有：各个按需加载的页面的加载函数，以及启动后在空闲时间把它们提前拉下来的预加载。
 * 不拥有：页面本身。App 用同一份加载函数建 lazy，所以预加载和真正打开走的是同一个模块，浏览器只下载一次。
 */

/** 各页面的加载函数。键是页面名，值返回动态导入的模块。 */
export const loaders = {
  harbor: () => import("../features/labs/HarborLab"),
  evolve: () => import("../features/labs/EvolveLab"),
  harnessLab: () => import("../features/labs/HarnessLab"),
  harness: () => import("../features/harness/HarnessWorkspace"),
  settings: () => import("../features/settings/SettingsPage"),
  skills: () => import("../features/skills/SkillsWorkspace"),
  learn: () => import("../features/learn/LearnWorkspace"),
  video: () => import("../features/video/VideoWorkshop"),
} as const;

/** 启动后空闲时预加载设置、技能和学习。video、harness 和各实验室的包体积在数 MB 以上，解析会占住主线程，改为入口悬停或点开时再加载。 */
const ORDER: (keyof typeof loaders)[] = ["settings", "skills", "learn"];

/** 启动完成后先等这么久再开始预加载，让首屏渲染和首批请求先落定。 */
const START_DELAY_MS = 6000;

let started = false;

/** 在浏览器空闲时跑一件事。没有 requestIdleCallback 就退回到定时器。 */
function whenIdle(fn: () => void, timeout = 2000) {
  const ric = (window as unknown as { requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number }).requestIdleCallback;
  if (ric) ric(fn, { timeout });
  else window.setTimeout(fn, 300);
}

/**
 * preloadModules 一次只拉一个页面，每拉完一个再等下一个空闲，不和启动时的请求抢带宽。
 * 启动后先等 START_DELAY_MS 再开始。失败的忽略：用户真正打开时还会再试一次。整个应用生命周期里只跑一遍。
 */
export function preloadModules() {
  if (started || typeof window === "undefined") return;
  started = true;
  let i = 0;
  const next = () => {
    if (i >= ORDER.length) return;
    const name = ORDER[i++];
    void loaders[name]().catch(() => {}).finally(() => whenIdle(next));
  };
  window.setTimeout(() => whenIdle(next), START_DELAY_MS);
}

/** preloadModule 立刻拉某一个页面。用在用户的手已经移到入口上、但还没点的时候。 */
export function preloadModule(name: keyof typeof loaders) {
  if (typeof window === "undefined") return;
  void loaders[name]().catch(() => {});
}
