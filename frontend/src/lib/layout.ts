/**
 * 拥有：壳层三栏宽度的读取、夹紧和写回。今天栏和各模块的导航栏各记各的宽度。
 * 不拥有：拖拽分割条的手势。
 */

/** ShellLayout 导航栏、今天栏、主栏和检查器的百分比。rail 是模块导航，day 是会话表面左边的今天栏。 */
export type ShellLayout = { rail: number; day: number; main: number; inspect: number };

const KEY = "yoyo-layout-v1";
/** 审阅要放下一块差异。1440 宽的窗口上 30% 大约是 430 像素的块。今天栏要放下简报卡，默认宽一些。 */
const FALLBACK: ShellLayout = { rail: 19, day: 34, main: 51, inspect: 30 };
/** 今天栏最窄时仍要放下四个页签，页签上有计数时也一样。宽度跟界面缩放走，大约 320 像素乘缩放。 */
const DAY_RAIL_MIN_PX = 320;

/** dayRailMinPct 今天栏下限百分比。窗口越窄、缩放越大，下限越高，夹在 24 到 42。scale 是界面缩放，width 是窗口宽度。 */
export function dayRailMinPct(scale: number, width: number) {
  const s = Number.isFinite(scale) && scale > 0 ? scale : 1;
  const w = Number.isFinite(width) && width > 0 ? width : 1080;
  const pct = (DAY_RAIL_MIN_PX * s / w) * 100;
  return Math.min(42, Math.max(24, Math.round(pct * 10) / 10));
}

/** readLayout 从本地读出各栏。缺字段或损坏时用缺省。导航栏夹在 14 到 34，今天栏 24 到 42，主栏 30 到 80，检查器 18 到 42。 */
export function readLayout(): ShellLayout {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) || "");
    if (v && typeof v.rail === "number" && typeof v.main === "number") {
      return {
        rail: clamp(v.rail, 14, 34),
        day: clamp(v.day ?? FALLBACK.day, 24, 42),
        main: clamp(v.main, 30, 80),
        inspect: clamp(v.inspect ?? FALLBACK.inspect, 18, 42),
      };
    }
  } catch {
    /* 读失败时忽略 */
  }
  return FALLBACK;
}

/** writeLayout 与当前值合并、夹紧后写回，并返回合并结果。写入失败时仍返回合并值。next 读取 rail、day、main、inspect。 */
export function writeLayout(next: Partial<ShellLayout>) {
  const cur = readLayout();
  const merged: ShellLayout = {
    rail: clamp(next.rail ?? cur.rail, 14, 34),
    day: clamp(next.day ?? cur.day, 24, 42),
    main: clamp(next.main ?? cur.main, 30, 80),
    inspect: clamp(next.inspect ?? cur.inspect, 18, 42),
  };
  try {
    localStorage.setItem(KEY, JSON.stringify(merged));
  } catch {
    /* 写入失败时忽略 */
  }
  return merged;
}

/** 把有限数字夹进闭区间。非有限时取下界。n 传给 Number.isFinite，传给 Math.max。min 传给 Math.max。max 传给 Math.min。 */
function clamp(n: number, min: number, max: number) {
  if (!Number.isFinite(n)) return min;
  return Math.min(max, Math.max(min, n));
}
