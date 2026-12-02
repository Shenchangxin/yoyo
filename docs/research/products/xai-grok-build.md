# xAI Grok Build

| | |
| --- | --- |
| 来源 | 产品公告，不是论文 |
| 改名 | https://grok.com/news/cursor-is-now-grok-build （2026-11-30） |
| 开源 | https://x.ai/news/grok-build-open-source （2026-07-15）；代码 https://github.com/xai-org/grok-build |
| 核对日期 | 2026-12-02 |
| 状态 | **watch** |

## 主张

**品牌合并（2026-11-30）。** SpaceX 8 月完成对 Cursor 的收购。现在 Cursor 桌面应用变成 Grok Build 桌面应用，原来的 Grok Build 终端程序变成它的伴生终端产品，底下换成 Cursor 的 agent harness，并内置第三方模型。同一天的品牌表是：Grok 是通用聊天，Grok Build 是编程应用，Grok Bot 是通用知识工作的 AI 队友，另有 Grok API 和 Grok Origin（面向 agent 的代码仓库）。

**新版内容。**

- 重写了 Agents Window：不再建在 VS Code 内核上，为同时管几十上百个 agent 设计，官方称响应快 3 倍。网页版用同一底座。
- Projects 改成多人共用：团队成员和 agent 在一个共享空间里，带共享上下文。
- 另有 Apps（把成果部署成带网址的应用）、Agents SDK、本机和云端的电脑操作、SSH 上的 agent 在合上笔记本后继续跑。
- 终端版新增：第三方模型、把大任务拆给上百个 agent 并行并验证的 code mode 与 workflows、动态记忆、**子 agent 之间直接互发消息**（用户可在任一层介入）、手机遥控。支持导入 Claude Code 的设置并续接 Claude Code 或 Codex 的会话。
- 在 Slack、GitHub、Linear、Jira 里的 `@Cursor` 从 2026-12-07 起改用 `@Build`。命令行和 API 自动化照旧可用。
- Agents Window 目前是公开 beta，几周内更大范围推出。

**开源（2026-07-15）。** 官方公告只写了：智能体循环、工具、终端界面、扩展系统（skills、plugins、hooks、MCP、subagents）的源码已在 GitHub，并可用 `config.toml` 指向本地推理、完全本地优先运行。**改名之后这份源码与新终端产品是什么关系，公告没有写，本次没有核对仓库，请不要假设仍然一致。** 旧卡写的「Rust」「Apache-2.0」来自仓库，本次未重新核对。

## 对 Yoyo 的含义

两个产品线合并说明：编程 harness 是产品，模型可以换。这和 Yoyo「harness 与模型解耦」同方向，仅作对照，不移植。

- 他们的子 agent 直接互发消息，与 Yoyo「工人之间不直接对话、只由路由协调」相反。Yoyo 的理由是 token 隔离和写入范围可查，不因为他们这么做就改。
- 他们的多人 Projects 是团队共享空间。Yoyo 是单人桌面，不做。
- ACP 是编辑器嵌入协议。Yoyo 已有 App Server，不要为了对齐再做第三套 IPC。

## 可偷 / 应拒

- 偷：harness 与权重解耦；扩展的加载路径可读；导入别家 CLI 设置和会话的入口。
- 拒：把 TUI 做成第二套 loop；为了对齐重写 Go 内核；子 agent 之间不经路由直接通信。
