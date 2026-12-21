// 本文件拥有最小化、最大化和关闭三个标题按钮。不拥有 macOS 的系统红绿灯，那些由系统画。PageHeader 把它放在右侧。

import type { ButtonHTMLAttributes, ReactNode } from "react";
import { Minus, Square, X } from "lucide-react";
import { chrome, isMac, showCaptionButtons } from "../../lib/chrome";
import { cn } from "../../lib/utils";
import { useCopy } from "../../lib/i18n";

// WindowControls 在 macOS 或不该显示标题按钮时不渲染。按钮贴着窗口顶边和右边，高度跟顶栏一样。data-nc 交给 Windows 做系统命中测试，点击不经过页面。Linux 没有这套命中测试，仍调用 chrome.minimise、toggleMaximise 和 close。
export function WindowControls() {
  const copy = useCopy();
  if (isMac() || !showCaptionButtons()) return null;
  return (
    <div className="window-caps flex h-full items-stretch">
      <Cap data-nc="minimize" aria-label={copy.window.minimise} title={copy.window.minimise} onClick={() => chrome.minimise()}>
        <Minus className="size-3" strokeWidth={1.5} />
      </Cap>
      <Cap data-nc="maximize" aria-label={copy.window.maximise} title={copy.window.maximise} onClick={() => chrome.toggleMaximise()}>
        <Square className="size-2.5" strokeWidth={1.5} />
      </Cap>
      <Cap data-nc="close" aria-label={copy.window.close} title={copy.window.close} onClick={() => chrome.close()} danger>
        <X className="size-3" strokeWidth={1.5} />
      </Cap>
    </div>
  );
}

/** Cap danger 为真时悬停用关闭色。type 固定为 button。children 作为子节点渲染。props 展开到 button。 */
function Cap({
  children,
  danger,
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & { danger?: boolean; children?: ReactNode }) {
  return (
    <button
      type="button"
      className={cn(
        "window-cap grid h-full w-[46px] place-items-center text-muted transition-colors duration-[var(--duration-fast)] ease-[var(--ease-out)] hover:bg-lift hover:text-foreground",
        danger && "window-cap-close",
      )}
      {...props}
    >
      {children}
    </button>
  );
}
