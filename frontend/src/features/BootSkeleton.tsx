// 本文件拥有启动时的侧栏和输入框占位。不拥有真正的会话列表。App 在还没 boot 完时盖上它，底下的真界面先不画。

import { YoyoMark } from "./shell/YoyoMark";
import { PresenceAnchor } from "./presence";
import { readLayout } from "../lib/layout";

// BootSkeleton 跟现在的壳同一套比例：侧栏、11 高的顶栏、中间一个锚点、底下输入框。
// 侧栏不用背景模糊。锚点和扫光都在动，模糊层会每一帧重画，启动请求因此超过 20 秒。
export function BootSkeleton() {
  const rail = readLayout().rail;
  return (
    <div className="flex h-full min-h-0 overflow-hidden bg-background" aria-busy="true" aria-label="Loading" data-testid="boot-skeleton">
      <div
        className="flex shrink-0 flex-col bg-sidebar p-3"
        style={{ width: `${rail}%`, minWidth: "14rem", maxWidth: "34%" }}
      >
        <div className="mb-4 flex h-11 items-center px-0.5">
          <YoyoMark compact />
        </div>
        <div className="skeleton-sweep is-accent h-9 rounded-xl" />
        <div className="skeleton-sweep is-soft mt-2.5 h-8 rounded-xl" />
        <div className="mt-5 space-y-2">
          <div className="skeleton-sweep h-10 rounded-xl opacity-90" />
          <div className="skeleton-sweep h-10 rounded-xl opacity-70" />
          <div className="skeleton-sweep h-10 rounded-xl opacity-50" />
        </div>
      </div>
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <div className="h-11 shrink-0 border-b border-border/40" />
        <div className="flex flex-1 items-center justify-center">
          <PresenceAnchor id="boot" size={148} />
        </div>
        <div className="px-4 pb-5">
          <div className="composer-bezel mx-auto w-full max-w-[min(100%,var(--thread-measure))]">
            <div className="skeleton-sweep h-[84px] rounded-[var(--radius-composer)]" />
          </div>
        </div>
      </div>
    </div>
  );
}
