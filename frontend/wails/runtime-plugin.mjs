/**
 * 拥有：桌面运行时里两处会把界面线程拖住的补丁。
 * 非客户区扫描只量带 data-nc 的顶栏，不再对整棵文档做 getComputedStyle。
 * 拖拽状态在鼠标抬起丢失后，下一次移动、失焦或页面隐藏时放开，避免之后的点击被吃掉。
 * 不拥有：按钮和顶栏怎么标 data-nc，那在页面里。
 */
import { readFileSync } from "node:fs";

/** patchAppregion 换成只查询 [data-nc]，并去掉属性变化和滚动触发的整页测量。 */
export function patchAppregion(code) {
  const start = code.indexOf("function regionElements() {");
  const end = code.indexOf("function observeRegionElements");
  if (start < 0 || end < 0) {
    throw new Error("appregion.js: regionElements moved; update frontend/wails/runtime-plugin.mjs");
  }
  const regionElements = `function regionElements() {
    // Only the title-bar controls opt into native hit testing. Walking the
    // whole document and calling getComputedStyle on every node stalls the
    // renderer while a transcript is streaming.
    if (!document.body) return [];
    return document.body.querySelectorAll("[data-nc]");
}
`;
  let next = code.slice(0, start) + regionElements + code.slice(end);
  const observer = `    const mutationObserver = new MutationObserver(scheduleUpdate);
    mutationObserver.observe(document.documentElement, {
        attributes: true,
        childList: true,
        subtree: true,
    });
    window.addEventListener("resize", scheduleUpdate);
    window.addEventListener("scroll", scheduleUpdate, true);`;
  const observerNext = `    const mutationObserver = new MutationObserver(scheduleUpdate);
    // Child-list only. Attribute and scroll listeners retriggered a full
    // measurement on every hover, token, and transcript scroll.
    mutationObserver.observe(document.documentElement, {
        childList: true,
        subtree: true,
    });
    window.addEventListener("resize", scheduleUpdate);`;
  if (!next.includes(observer)) {
    throw new Error("appregion.js: region observer moved; update frontend/wails/runtime-plugin.mjs");
  }
  next = next.replace(observer, observerNext);
  next = next.replace(
    '    (_b = window.visualViewport) === null || _b === void 0 ? void 0 : _b.addEventListener("scroll", scheduleUpdate);\n',
    "",
  );
  return next;
}

/** patchDrag 在按钮已经松开但 mouseup 没送到时，清掉拖拽锁。 */
export function patchDrag(code) {
  const assign = "    buttons = eventButtons;\n";
  const assignNext = `    buttons = eventButtons;
    // A lost mouseup leaves dragging set, and the capture-phase click
    // suppressor then swallows the title-bar buttons. A move with no
    // buttons down means the gesture is already over.
    if (eventType === MouseMove && buttons === 0 && (dragging || resizing || canDrag)) {
        releaseStuckDrag();
        return;
    }
`;
  if (!code.includes(assign)) {
    throw new Error("drag.js: button tracking moved; update frontend/wails/runtime-plugin.mjs");
  }
  let next = code.replace(assign, assignNext);
  const armed = "    dragInitDone = true;\n";
  const armedNext = `    dragInitDone = true;
    window.addEventListener("blur", releaseStuckDrag);
    document.addEventListener("visibilitychange", () => {
        if (document.hidden) releaseStuckDrag();
    });
`;
  if (!next.includes(armed)) {
    throw new Error("drag.js: drag init moved; update frontend/wails/runtime-plugin.mjs");
  }
  next = next.replace(armed, armedNext);
  next += `
function releaseStuckDrag() {
    canDrag = false;
    dragging = false;
    canResize = false;
    resizing = false;
    buttons = 0;
    if (resizeEdge) setResize();
}
`;
  return next;
}

/** wailsRuntimePatch 在打包和开发服务器里替换运行时的两份脚本。依赖预构建会绕过这个钩子，所以调用方要把 @wailsio/runtime 排除出 optimizeDeps。 */
export function wailsRuntimePatch() {
  return {
    name: "yoyo-wails-runtime-patch",
    enforce: "pre",
    load(id) {
      const file = id.split("?")[0].replace(/\\/g, "/");
      if (file.endsWith("/@wailsio/runtime/dist/appregion.js")) {
        return patchAppregion(readFileSync(id.split("?")[0], "utf8"));
      }
      if (file.endsWith("/@wailsio/runtime/dist/drag.js")) {
        return patchDrag(readFileSync(id.split("?")[0], "utf8"));
      }
      return undefined;
    },
  };
}
