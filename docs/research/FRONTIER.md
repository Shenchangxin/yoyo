# 2026 前沿文献体系

给 owner 用的工作文档：哪些 2026 年论文/报告现在最值钱，它们和 Yoyo 差在哪，下一轮该改什么。扫读请打开 [report.html](report.html)。

**年份门**：本文件只讨论 2026 年首次出现的工作。ACE、DGM 已在 [REFERENCES.md](REFERENCES.md)。2025 年的 Reflexion / GEPA / STOP 视为过时基线，不再展开。

检索窗口：2026-01-01 → 2026-09-20（全量审阅）。**2026-10-19 针对补入** [Harness²](corpus/2610.14224-harness2.md)。**2026-11-03 针对补入**主动开口（第 E 节），方案在 [../proactive.md](../proactive.md)。都不是全渠道复扫。渠道见 [SOURCES.md](SOURCES.md)。

---

## 1. 这一季的判断

2026 上半年，harness 从「prompt 工程的别名」变成一门有自己评测协议的学科。三件事实叠在一起，决定 Yoyo 该怎么走：

1. **固定模型、改脚手架，是真的能涨分的。** Self-Harness 在 TB2.0 / SWE-Verified / AppWorld 九个模型–基准组合上，终态 harness 的 held-in 与 held-out 都升（相对增益最高约 132%）。这直接为 `yoyo evolve` 提供了主定理。
2. **涨分很容易是过拟合或「多搜了几次」。** Wang et al.（2026-07）在 TB 2.1 上用匹配预算对照：自动 harness 进化 **并不稳定地赢过** 简单 test-time scaling。ModularRSI（2026-09-14）把解法说成：进化数据必须与评测基准 **不相交**，并且按模块归因。
3. **生产系统已经平台化。** Barbaste 等解剖十一套代码：没有人用 LangChain；技能标准赢了 MCP 的采用率；Codex 在抄 Claude 的 hook 词汇。Yoyo 的「一个 Go core + 多 client」站在这条线上，不要倒回去做 IDE 皮肤。
4. **开放世界任务没有 Harbor 标签。** Harness²（2026-10-08）把 RSI 拆成任务层无 GT 的 Propose–Probe–Compose，和按领域隔离的经验库。这不是替换 Self-Harness，而是 Propose 轨上的可选深进化：pin 到当前 thread，晋升仍走 Harbor。

因此 owner 的默认策略不是「再写长一点的 system prompt」，而是：

- 守住已经落地的 Self-Harness 门（held-out、safety、canary ≠ active）。
- 下一跃迁仍是 **模块化 + 评测不相交 + 预算诚实**；**再下一刀** 是无 GT 的任务层 overlay，不是更宽的 K，也不是嵌入 Python 实验栈。
- 任何会让 evolve 改 Go / 评测器 / 密钥的想法，直接丢。

---

## 2. 分层目录（只含 2026）

价值从高到低。★ 是本季必读。

### A. RSI / Self-Harness 主线（产品控制塔）

| 优先级 | 工作 | 日期 | 为什么现在读 | Yoyo 状态 |
| --- | --- | --- | --- | --- |
| ★ P0 | [Self-Harness](corpus/2606.09498-self-harness.md) | 2026-06-08 | 我们的 evolve 循环几乎是这篇的实现 | implemented |
| ★ P0 | [Harness²](corpus/2610.14224-harness2.md) | 2026-10-08 | **9 月窗之后的缺口**：开放世界无 GT 的 Propose–Probe–Compose + 领域经验库。借合同，不嵌框架 | candidate |
| ★ P0 | [ModularRSI](corpus/2609.14857-modular-rsi.md) | 2026-09-14 | 五模块、对比轨迹、2000 道不相交进化题。管全局晋升怎么不被套件背题 | candidate |
| ★ P0 | [Rethinking harness-evolution eval](corpus/2607.12227-rethink-eval.md) | 2026-07-14 | 否证压力。没有匹配预算对照，evolve 实验室是自欺 | critique |
| ★ P1 | [HarnessEvolve](corpus/2609.00829-harness-evolve.md) | 2026-09-01 | 参考轨迹解决 credit assignment；质量门打 prompt 膨胀 | candidate |
| P1 | [HSI](corpus/2608.08466-hsi.md) | 2026-08-09 | 分层自改 + 冻结外锚。我们 L4 已经是外锚；不要做 meta-evolver 改 evolve 代码 | partial |
| P1 | [RHI](corpus/2607.15524-rhi.md) | 2026-07-17 | prompt 级 harness、成对修订历史、少步数。轻量任务特化；重型对照见 Harness² | candidate |
| P1 | [AHE](corpus/2604.25850-ahe.md) | 2026-04-28 | 可观测性三柱：组件文件化、轨迹蒸馏、可证伪的 change manifest | candidate |
| P1 | [Meta-Harness](corpus/2603.28052-meta-harness.md) | 2026-03-30 | ICML 2026。用文件系统当证据通道，coding agent 自己诊断。不要让它 grep 评测器 | candidate |
| P2 | [HarnessBank](corpus/2607.13683-harness-bank.md) | 2026-07-15 | 语义 gene bank + gated screening。档案升级备选 | watch |
| P2 | [Recuris](corpus/2608.24876-recuris.md) | 2026-08-25 | 工作记忆引导技能选择；局部、过门的 skill 更新 | candidate |
| P3 | [Dream-RSI](corpus/2609.14858-dream-rsi.md) | 2026-09-14 | 用历史发现树做 off-policy「做梦」。搜索域；先看模式 | watch |
| P3 | [VideoHarness-RSI](corpus/2608.24302-videoharness-rsi.md) | 2026-08-25 | 把 **上下文构造程序** 当成独立优化层。对 `Shape` 有启发 | watch |
| P3 | [HELIX](corpus/2608.13951-helix.md) | 2026-08-14 | 模型–harness 共进化的证据平面。我们冻结权重 | watch |
| P3 | [AutoHarness](corpus/2603.03329-autoharness.md) | 2026-02-10 | ICLR RSI workshop。合成合法性代码包装；DeepMind 作者线 | watch |
| P3 | [Harness-R1](corpus/2608.02276-harness-r1.md) | 2026-08-03 | 用 RL 训练 harness 工程师。我们不训权重 | watch |
| P3 | [AEvo](corpus/2605.13821-aevo.md) | 2026-05-13 | 把进化程序本身当环境。L4 禁止 | watch |
| P3 | [RAH](corpus/2606.13643-rah.md) | 2026-06-11 | 递归单位是整份 harness 不是一次模型调用。我们 depth-1 | watch |

### B. 评测与「harness 到底有没有用」

| 优先级 | 工作 | 日期 | 为什么现在读 | Yoyo 状态 |
| --- | --- | --- | --- | --- |
| ★ P0 | [Terminal-Bench 2.0](corpus/2601.11868-terminal-bench.md) | 2026-01-17 | 领域标准。Self-Harness / ModularRSI 都在这上面说话 | partial |
| ★ P0 | [Harness design study](corpus/2609.20804-harness-design.md) | 2026-09-17 | 规则裁剪先于 LLM 摘要最有效；可恢复性几乎不涨分。直接给 `Shape` 背书 | partial |
| ★ P1 | [Harbor-Index](corpus/2609.04298-harbor-index.md) | 2026-09-03 | 82 道难而多样、全模型 <30%。比盲目扩 sealed suite 更值 | candidate |
| P1 | [Harness or Model?](corpus/2609.11987-harness-or-model.md) | 2026-09-08 | 同模型换 harness，平均差接近 0，但仓库 vs 竞赛交互显著 | critique |
| P1 | [Same model, different harness](corpus/2608.26218-same-model-harness.md) | 2026-08-26 | 紧窗口下裁旧工具结果显著涨分。评测必须带 harness | critique |
| P1 | [HarnessDev](corpus/2609.01437-harness-dev.md) | 2026-09-01 | 把「会不会造/进化 harness」本身当基准。进化增益不稳、难跨模型 | critique |
| P1 | [RSI reward hacking](corpus/iclr2026-rsi-reward-hacking.md) | 2026-03 | ICLR RSI workshop：代理指标涨、真任务不涨。held-out 的存在理由 | critique |
| P1 | [Simple baselines vs code evolution](corpus/2602.16805-simple-baselines.md) | 2026-02-18 | IID/SCS 打平复杂进化。evolve 必须先赢随机采样 | critique |
| P2 | [RHB](corpus/2605.02964-rhb.md) | 2026-05-03 | ICML 2026。工具链路上的捷径/篡改评测。安全套件的下一刀 | critique |
| P2 | [Evaluating AGENTS.md](corpus/2602.11988-agents-md.md) | 2026-02-12 | 仓库针不涨分、成本 +20%。只写非标准惯例 | critique |

### C. 生产 harness 解剖（桌面 agent 的工艺）

| 优先级 | 工作 | 日期 | 为什么现在读 | Yoyo 状态 |
| --- | --- | --- | --- | --- |
| ★ P1 | [十一套源码解剖](corpus/2609.00006-harness-anatomy.md) | 2026-07-15 | 2026 上半年的工业地图：七子系统、29 模式、平台化 | partial |
| ★ P1 | [Dive into Claude Code](corpus/2604.14228-claude-code.md) | 2026-04-14 | 设计空间：权限、五层压缩、四种扩展、subagent | partial |
| P1 | [Codex loop / App Server](products/openai-codex.md) | 2026 | 我们 JSON-RPC 的直接模板 | implemented |
| P1 | [Anthropic 长程 harness](products/anthropic-long-running.md) | 2026 | 冲刺合同、生成器/评测器、上下文重置随模型变强而可删 | candidate |
| P1 | [Google 行为评测](products/google-harness-engineering.md) | 2026-09-09 | 微观行为断言 + 宏观基准。Harbor 的本地快测层 | candidate |
| P2 | [配置机制 2853 仓](corpus/2602.14690-harness-config.md) | 2026-02-16 | AGENTS.md 是公约；skills/subagents 实际很少被仓库用好 | implemented |
| P2 | [Evaluating AGENTS.md](corpus/2602.11988-agents-md.md) | 2026-02-12 | 公约很容易变成税。与 Galster 一起读 | critique |
| P2 | [Composer 2](corpus/2603.24477-composer-2.md) | 2026-03-25 | 模型–harness 共训。我们不训模型，但 trace 质量是 RHI 命题 | watch |
| P2 | [Grok Build](products/xai-grok-build.md) | 2026-11-30 | Cursor 并入 Grok Build；终端版子 agent 可直接互发消息。对照而不是移植 | watch |
| P3 | [ICLR RSI workshop](products/iclr2026-rsi-workshop.md) | 2026 | 当年 RSI 会场入口 | watch |

### D. Skills / 上下文（窗口是稀缺资源）

| 优先级 | 工作 | 日期 | 为什么现在读 | Yoyo 状态 |
| --- | --- | --- | --- | --- |
| P1 | [SoK: Agentic Skills](corpus/2602.20867-sok-skills.md) | 2026-02-24 | 技能生命周期 + ClawHavoc 供应链（~1200 恶意技能） | partial |
| P1 | [SkillReducer](corpus/2603.29919-skill-reducer.md) | 2026-03-31 | 公开技能 26% 没有 routing 描述；压缩后质量反而升 | candidate |
| P2 | [SKILL.state](corpus/2608.26263-skill-state.md) | 2026-08-26 | 丢掉 append-only 对话，改用可变执行状态。长程 skill 的下一代形状 | candidate |

### E. 主动开口（产品轨，不改 RSI 主线）

完整方案在 [../proactive.md](../proactive.md)。这里只列 2026 年首次出现的材料。2024–2025 的 Proactive Agent 与 ContextAgent 在 REFERENCES 的谱系里。

| 优先级 | 工作 | 日期 | 为什么现在读 | Yoyo 状态 |
| --- | --- | --- | --- | --- |
| ★ P1 | [6A 综述](corpus/yang-2026-proactive-6a.md) | 2026 | 主动性与授权分开。预判和判断介入是缺的两段 | candidate |
| P1 | [ProAgentBench](corpus/2602.04482-proagentbench.md) | 2026-02-04 | 先判时机，再写协助。假阳性是打断 | candidate |
| P1 | [触发不必用 LLM](corpus/2605.30152-when-to-act.md) | 2026-05-28 | 常开路径要便宜。不嵌他们的图模型 | candidate |
| P1 | [Proactive Service Agents](corpus/2609.03727-proactive-service.md) | 2026-09-03 | 沉默合法；记忆不是主动的定义 | candidate |
| P2 | [Muse](products/meta-muse.md) | 2026-09-08 | 出站哨兵、敏感动作先问 | watch |
| P2 | [Cue](products/manus-cue.md) | 2026-09-28 | 群里交接，人拍板；不发钱包 | watch |
| P2 | [Grok Bot](products/xai-grok-bot.md) | 2026-08-11 | Bot 间直接交接；窄例行、先试跑；共用一台电脑。不是 Grok Build | watch |
| P2 | [Dots](products/openai-dots.md) | 2026 | 授权按动作分；本机访问默认关。无同级交接 | watch |

---

## 3. 与 Yoyo 的差距（只写可执行的）

对照当前代码（v0.4.0），不是愿望清单。

### 3.1 已经领先或对齐的

- **晋升语义比 Self-Harness 原文更适合桌面产品**：canary / staging / active 三指针，人的 checkout 才动信任根。
- **L4 冻结** 比 HSI 的「冻结 meta-evolver 执行逻辑」更硬：连 evolver 策略代码都不可被 agent 改。对个人工作站这是正确的恐惧。
- **Shape 是无损投影**，比 Codex 不可逆 compaction 更可审计。
- **held-out 对 proposer 保密** 已经写进不变量，对齐 Wang / ModularRSI 的核心批评。

### 3.2 本季该补的洞

1. **进化数据与评测数据相交。** ~~smoke/sealed 的 held-in 既是 evolve 的证据源，也是 `ShouldPromote` 的一半。~~ **已落地：** sealed 切成 evolve-set 12 / promote-set 8；`Promote()` 只看 promote-set + 全量 held-out。密封题仍是同构写文件，协议对、信号弱。
2. **单轨迹更新。** ~~`Passing` 只是 id 列表。~~ **已落地：** Harbor repeats 保留每次 attempt；`EvidenceBundle.Pairs` 送同任务 fail/pass 摘要。held-out 继续剥离。
3. **整包 L1，而不是五模块。** ~~没有受限补丁。~~ **已落地（收缩版）：** 一个提案一个 L1 surface；`MergeProposals` 只合并不相交 surface；同 surface 两胜出留 Harbor 更好的，禁止后写覆盖。不改 `LoopPreset` 拓扑。
4. **没有质量门。** ~~只靠 Harbor 分数。~~ **已落地：** Harbor 前确定性 `AdmitQuality`（playbook token 帽、held-in n-gram、仓库概览、skill 不可执行、held-out / Index id）。不上第二个模型。
5. **evolve 的算力账没记。** ~~实验室没有对照。~~ **已落地：** `RunReport` 记 tokens/USD/wall；evolve vs `--best N` vs IID/SCS 同预算；GUI 对照表。**Go/no-go 仍是 live 模型上的操作员决策**，不是默认加大 K。
6. **技能还是静态说明书。** SoK 的 Pattern-2（可执行 skill）与 SKILL.state（可变状态）都还没碰。当前 skill 是 markdown + 可选 WASM，执行仍走主对话。
7. **没有微观行为评测。** ~~只有 Harbor 终局。~~ **已落地：** 四个秒级行为探针（声称完成、不得读 `tests/`、必须先有产物、不得发明 grader 路径）。进 evolve 实验室和 CI，不进默认 89 题晋升。
8. **提案的 predicted_fixes 没有被下一轮核实。** ~~字段闲置。~~ **已落地：** `predicted_fixes` 非空且 hit==0 → 不得进 canary；miss>hit 仍只降权。报告和 EvolveLab 展示 hit/miss。
9. **任务层无 GT 进化已有会话 overlay。** 套件 evolve 仍对着 Harbor。Propose 轨的 `overlay_k` / `overlay_mode` 做 INV/DOM 对照合成、匿名选择与 seq 深度；失败 KEEP_BASE，只 pin 当前 thread。证据以 `context/` 文件树提供，improver 走 `read_file`；always-on instruction 有 trigger/长度门；库按 CAS hash 展开 L1；蒸馏先写 helped/hurt/confounded。PIN 之后可对 hash 跑 Harbor，不自动 checkout。

Harbor-Index 82 题没有搬进桌面 CI。`--index` 只用三道 stand-in 当 transfer，id 永不进 Propose。

### 3.3 不要做的

- 不要做 HSI / AEvo 式 **meta-evolver 改 `internal/evolve`**。那是 L4。
- 不要为了 RSI 把评测器、vault、updater 做成「也可以进化的模块」（Meta-Harness 的文件系统搜索尤其危险）。
- 不要把 Dream-RSI 的世界模型做进桌面编码循环。
- 不要引入向量记忆来「对齐 2025 的 RAG agent」。Barbaste 的语料里生产系统都不用。
- 不要把 `task` 做成无界 harness 递归（RAH）。depth-1 是产品选择。Harness² 的 `k` 是有界预算，不是无限 spawn。
- 不要用 LLM init 生成长 `AGENTS.md` 当默认（Gloaguen 2026：不涨分、成本 +20%）。
- 不要把 Harness² 的 Python / OpenCode / Codex 实验栈嵌进桌面，也不要用无 GT 对照替换 Harbor 作为 `refs/active` 的门。

---

## 4. Owner 迭代议程（建议顺序）

按「改变信任根的风险」从低到高。

| # | 动作 | 文献依据 | 风险 |
| --- | --- | --- | --- |
| 1 | Evolve 实验室同时跑 `eval --best N`，并加 IID / SCS 对照，把 token / USD / 墙钟画在一起 | Wang 2026、Gideoni 2026 | 已落地；live 模型上的 go/no-go 仍是操作员 |
| 2 | Proposer 证据改为「失败簇 + 同任务成功对比」；held-out 继续剥离 | ModularRSI、HarnessEvolve | 已落地 |
| 3 | Canary 增加质量门：playbook 总 token 上限、禁止复制 held-in 指令原文、bullet 去重、禁止仓库概览类针 | HarnessEvolve、ACE、SkillReducer、Gloaguen | 已落地 |
| 3b | Harbor 报告核对 `predicted_fixes`；hit==0 不得进 canary | AHE | 已落地 |
| 3c | 加一层秒级行为 eval（「声称完成前必须跑验证器」） | Google 2026-09 | 已落地（opt-in，不进默认晋升） |
| 4 | 进化集与晋升集切开（哪怕只是本地 suite 的再划分） | ModularRSI、Wang、ICLR RSI reward hacking | 已落地；密封题同构，信号弱 |
| 5 | 提案一次只动一个 L1 surface，过 Harbor 后再 merge 不相交 surface | ModularRSI | 已落地（不改 loop 拓扑） |
| 6 | 可选：接入 Harbor-Index 子集作 transfer 门，替代继续堆本地任务 | Harbor-Index 2026-09 | stand-in 已接；82 题不进 CI |
| 7 | 会话级 PPC overlay（`R=4k,P=3k` 并行 width）：INV/DOM、对照合成、失败 KEEP_BASE；只写 pin | Harness² 2026-10 | 已落地；账本与 BoN/IID/SCS 同屏 |
| 8 | 领域经验库：cue/lesson/evidence 或 NO_ENTRY；按 domain 隔离 | Harness² | 已落地；held-out 与 grader token 不得入库 |
| 9 | Skill 执行状态外置（SKILL.state 思想），主对话只看当前 state + 最新观察 | SKILL.state | 高：改 runtime |

完成 1–4 之后，再考虑 ModularRSI 的外部进化集或 Harness² overlay。不要先上 9。

---

## 5. 前瞻（2026 下半年会打过来的问题）

这些还不是 Yoyo 的实现项，但是 owner 做方向判断时要能回答：

1. **Harness-in-the-loop 学习（RHI）。** harness 不只服务当前用户，还在生产未来模型的训练轨迹。Yoyo 若坚持本地、不训模型，仍然应该让 trace 干净到「将来可以捐给一次共训」。
2. **平台化 / 可托管。** Barbaste：OpenHands 已经在跑别人的 Claude/Codex/Gemini 当 backend。Yoyo 的 JSON-RPC 已经是这个形状。保持「我们是 harness，不是又一个聊天皮肤」。
3. **技能供应链。** SoK 记录的 ClawHavoc 说明 marketplace 默认不可信。Yoyo 的「未签名不能上 active」要保持 fail-closed，即使以后做 skill market。
4. **「harness 效应」可能被高估。** Arjmandi 的同模型配对在平均意义上分不出原生 harness 与中立 harness。Yoyo 的护城河必须是 **可证明、可回滚的进化过程**，而不是「我们的 prompt 比别人神」。
5. **上下文构造成为独立层。** VideoHarness-RSI 把这件事说死了：冻结模型，搜索的是构造程序。`runtime.Shape` 已经是这个层；以后 evolve 可以碰 Shape 策略，但那是 L3。
6. **开放世界任务层。** Harness² 证明无 GT 对照能涨分，但默认值是科研执行器。Yoyo 要能回答：会话 overlay 的预算、失败回退、以及它如何不污染 `refs/active`。

---

## 6. 下次刷新清单

2026-12-20 或出现以下信号时重跑检索：

- ModularRSI / HarnessEvolve / AHE / Meta-Harness / Harness² 出现 v2 或正式会议接收
- Harbor 发布独立 verifier sandbox 的稳定 API
- 有论文在 **匹配预算** 下推翻或确认 Wang et al.
- Anthropic / OpenAI / Google / xAI 发布 2026 下半年 Codex/Claude/Gemini/Grok 架构文
- EMNLP 2026、NeurIPS 2026 出程序
- 出现把 **桌面个人 agent**（非 SWE-bench）当作 RSI 对象的工作（Harness² 仍是职业基准，不是桌面产品）

刷新步骤：按 [SOURCES.md](SOURCES.md) 扫渠道 → 改 `catalog.yaml` → 新卡片 → 更新本文件第 2–4 节 → 手写更新 [report.html](report.html) → 跑 `scripts/fetch-research-originals.ps1`。只看当年。把满 12 个月的条目降为谱系。
