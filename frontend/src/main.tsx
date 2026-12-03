// 本文件拥有根节点挂载和主题。不拥有 App 里的界面。index.html 加载它。应用内不再有右下角提示条，操作反馈见 lib/toast.ts。

import React from "react";
import ReactDOM from "react-dom/client";
import App from "./App";
import { AppErrorBoundary } from "./features/AppErrorBoundary";
import { installFrontendLogBridge } from "./lib/diag-bridge";
import { ThemeProvider } from "./lib/theme";
import { TooltipProvider } from "./components/ui/tooltip";
import { isCompanionSurface } from "./lib/popout";
import { applyOsClass } from "./lib/chrome";
import { installInputGuards } from "./lib/input-guard";
import { installAliveBeat } from "./lib/alive";
import "./styles.css";

installFrontendLogBridge();
applyOsClass();
installInputGuards();

const companion = isCompanionSurface();
// 桌面宠物窗口是另一个渲染进程，它的心跳会盖住主窗口的卡死，所以只在主窗口发。
if (!companion) installAliveBeat();

ReactDOM.createRoot(document.getElementById("root") as HTMLElement).render(
  <React.StrictMode>
    <ThemeProvider>
      {companion ? (
        <AppErrorBoundary>
          <App />
        </AppErrorBoundary>
      ) : (
        <TooltipProvider>
          <AppErrorBoundary>
            <App />
          </AppErrorBoundary>
        </TooltipProvider>
      )}
    </ThemeProvider>
  </React.StrictMode>,
);
