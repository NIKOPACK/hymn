# Hymn — AI-Native Team Workbench

> 面向中小研发团队的**开源 AI 原生云端开发与协作平台**（v3.0 极简定稿版：聚焦“帮助团队进行协作开发，更好地利用 AI”，贯彻 **“一切从简 · 默认人人平权 · 按需分配点亮”**）。  
> 一条 `docker compose up -d` 启动完整闭环：35 项锁定能力中 **25 项默认无（按需 1 键开启）**，支持**零迁仓直连 GitHub / GitLab 或内置 Forgejo**、**BYOS 订阅防账单休克 / LiteLLM 受控网关双轨可选**。当前 **`v0.3.0`** 已全部交付 **35 / 35 项锁定能力**（10 项 v0.1 Day-0 核心能力 + 13 项 v0.2 按需安全治理、蓝图快照、QA 抓 Bug 与交付门禁能力 + 12 项 v0.3 高阶协同、Bot 成员、异构双盲证据卡、Doc 检查与上线回滚能力）。

---

## 为什么做这个项目？

AI 时代下，团队研发的瓶颈已经从“个人敲代码速度”转移到了**团队协作摩擦、密钥安全、多方案决策、语境保鲜与跨岗位接力**：

- 传统一站式 DevOps 平台（GitLab、Jira 等）菜单繁杂、表单密布，中小团队上手心智负担极高；
- 新兴 AI Vibe Coding 工具（Replit、v0 等）大多只服务“单兵写页面”，缺乏团队角色/树形权限隔离、服务器/数据库零明文护栏与跨角色协作闭环；
- 把服务器 SSH 私钥、数据库密码、第三方 API Key 直接塞进云端 AI 容器，一旦发生 Prompt 注入或误操作，后果不堪设想。

本项目的核心理念是：**用 80% 成熟轻量开源底座 + 20% 极简图形化控制面**，让 5–20 人的小团队在一台普通云主机上，为**开发、测试、文档编写等每位研发相关人员**配齐带 **Claude Code / Codex** 的个人云工位，安全、直观、低负担地完成“个人工位 AI 执行 → 实时防撞与快照交接 → 方案比选融合 → 测试抓 Bug → 证据卡验收与门禁上线”全流程。

---

## 核心能力（4 大协作 × AI 主线）

1. **全员个人工位（`My Desk`）：内置 `T3 Code` + `skillshare` + Claude Code / Codex，支持快照接力与语境保鲜**
   - 不限于编码人员——开发者、测试工程师、文档编写者与负责人都拥有独立的持久化个人云端工位：**容器内以开源 `T3 Code`（MIT）作为默认 AI 编排内核并保留其原生页面排布**（左侧线程/Worktree 栏 + 中央 Claude Code / Codex 对话流与中途引导 + 右侧单轮 Diff 与终端，叠加平台预览/文档/测试页签），并通过 **`runkids/skillshare`（MIT）** 统一从仓库 `.skillshare/` 同步团队 Skills、Hooks 与无密钥 MCP 配置，支持一键接驳本地 Cursor / VS Code 或内网私有大模型。
   - **工位快照一键交接**：成员遇阻时可冻结当前未提交改动、依赖缓存与脱敏排障上下文生成**现场快照**，队友点一下即可复制出完全一致的个人工位检查排障；快照严格**按接手人自身权限与虚拟 Key 重绑定**，绝不透传原主人凭证。
   - **AI 语境防腐**：自动追踪源码变更对 `CLAUDE.md`、`AGENTS.md` 与文档的影响，变黄/变红预警并支持 1 键让 AI 同步保鲜规则，防止团队 AI 按过时规范产生幻觉。
2. **自定义角色 + 类文件夹树形权限 × 零明文安全代理（Tree ACL & Zero-Secret Proxy）**
   - 采用**类文件夹 5 图标树形权限模型**管理团队空间、个人工位蓝图快照与**部署目标资源目录**（如生产部署目标、预发与测试目标、API 网关）：支持**自由定制与删除预置角色**（仅系统按团队兜底保留至少 1 名 `Team Owner`），支持**个人级额外授权或例外限制**，并可一键切换至图形化连线拓扑。
   - **AI 永不见明文**：服务器 SSH 私钥、数据库密码与 API Key 永久锁在服务端代理内，个人工位中的 Claude Code / Codex 仅通过受控代理/MCP 与 LiteLLM 虚拟 Key 工作；只读巡检/受控查询（强制 `LIMIT 200` + 字段脱敏）直接放行，高危写操作阻断或弹出负责人实时确认卡。
3. **可视化 AI 团队协同闭环（实时防撞 + 混合分支比选 + 测试直连修复 + 团队 Bot 成员自主接单）**
   - **实时文件车道防撞**：多成员的 AI 同时触及同一文件时未等 `git merge` 撞车即弹出 `⚡` 防撞预警与避让提醒。
   - **混合形态分支竞技场（Branch Arena）**：统一支持 **Web/H5、移动端设备框对比、桌面端录屏与后端 API 契约/压测对比**；支持勾选不同方案图钉让 AI **融合亮点生成第 3 版**，也支持生成限时免登录外部评审链接，拍板**“采纳”**即自动合并并回收淘汰容器。
   - **测试抓 Bug 直通修复 & 团队 Bot 成员自主排程**：预览页按需开启无插件**“抓 Bug 浮球”**（截图标注 + 60 秒 `rrweb` 回放与日志快照），1 键喂给个人工位 AI；团队也可按需添加 **`🤖 Bot 成员`**，全员可向 Bot 派发共享任务/Bug，Bot 自主排程优先级并在隔离容器完成后提交 PR（空闲 0 内存，且原生受团队权限树与预算环约束）。
4. **证据优先验收与极简图形门禁（Proof-First Review & Pipelines）**
   - 审核 PR 时由**异构模型（Claude Code ↔ Codex）在干净只读上下文交叉复核**，主屏优先呈现浓缩**信任证据卡（`Trust Proof Card`）**，告别千行文本 Diff 疲劳；搭配横向积木流水线、GitHub 风格 **DCO (`Signed-off-by`) 提交签名检查**、**Doc 检查**与上线人工确认/一键回滚。

---

## “4 + 1” 轻量级开源组装架构

遵循**“尽量少写重复代码、单机可跑、低空闲内存”**原则，整个平台由 4 个成熟轻量开源组件与 1 个极简自研控制面构成（底座空闲内存约 **1.05–1.3 GB**，硬上限 **≤ 1.5 GB**，可运行于 **4C8G / 8C16G** 单机）：

| 组件定位 | 选型方案 | 承担职责 | 协议参考 |
| :--- | :--- | :--- | :--- |
| **统一边缘网关** | **Traefik** | 主站路由、工作区反向代理、泛域名分支预览（`*.preview`）、自动向 Web 预览页注入抓 Bug 浮球脚本 | MIT |
| **云端工位引擎** | **Coder (Docker) + `T3 Code` + `skillshare`** | 全员个人工位生命周期、**工位蓝图与现场交接快照**、休眠与 IDE 接驳；**容器内预装 `T3 Code`（MIT）编排内核、`skillshare`（MIT）统一同步 Skills/MCP/Hooks、以及 Claude Code / Codex CLI** | AGPL-3.0 / MIT |
| **Git 托管与 CI/CD** | **GitHub/GitLab 直连 或 Forgejo** | v0.1 原生支持**零迁仓直连团队已有 GitHub/GitLab 仓库**，也支持纯内网团队按需启用轻量 **Forgejo + Runner**（~110 MB）与极简任务底座 | GPLv3+ / API |
| **AI 模型与工具网关** | **BYOS 订阅 / LiteLLM 双轨** | 支持小团队工位内 **BYOS 固定月费订阅**（零 API 差价防账单休克），或按需开启 **LiteLLM Proxy**（MIT）提供虚拟 Key、预算熔断环与内网本地模型 | MIT |
| **自研控制面与安全代理** | **Go 模块化单体 + React/Vite 静态前端** | 极简渐进壳前端（静态产物 0 额外内存）、Tree ACL 与能力开关引擎、SSH/SQL AST/HTTP 零明文代理、证据卡/文件车道/DCO/Doc/语境防腐引擎（单仓 Monorepo） | **Apache-2.0** |

> 注：底层第三方引擎均以独立容器编排与薄 Adapter 接口协同，后期可平滑升级至 Kubernetes、Vault 或远程多节点调度。

---

## 快速启动（v0.3.0 Compose + Coder 工位）

> 详细能力交付清单见 [`FEATURE_MAP.md`](./FEATURE_MAP.md)：
> - **v0.1（10 项默认开启）**：团队空间与认证、双轨模型鉴权、任务板与一键拉分支开桌、`My Desk` 云工位与休眠限额、分支竞技场对比/图钉/投票与一键采纳清理。
> - **v0.2（13 项按需点亮，Slice 4–8 + 安全加固）**：Tree ACL 与资源连线拓扑图、零密钥 SSH/SQL AST/容器/HTTP 代理与预算环、内网本地 LLM、工位蓝图/零密钥快照交接/工位级隔离 IDE 隧道、混合移动/桌面 CI 产物（含可扫二维码）、QA 视图与抓 Bug 浮球（端口 `3774` 自动注入）、积木流水线轨道与 DCO 签名门禁。
> - **v0.3.0（12 项全部已交付，Slice 9–14）**：`skillshare` 同步、AI 语境保鲜、高危实时审批、实时文件车道防撞、混合方案融合、免登录评审链接、`rrweb` 回放、Bug 喂给 AI 修复、团队 Bot 成员、异构双盲信任证据卡、Doc 检查与上线回滚门禁。

```bash
git clone <repository-url>
cd TEAM
cp .env.example .env
# 可选：生成主密钥（保存加密仓库 Access Token 或零密钥托管资源前必填）
# openssl rand -base64 32
make up
```

启动后访问单一入口 `http://localhost`（Traefik 自动反代主站及 `*.preview.localhost` 分支预览）：
- `*.preview.<HYMN_DOMAIN>` 运行中预览容器由 Traefik Docker 标签接管（返回预览并附加 `X-Hymn-Preview: true`，Coder 工位预览经 `:3774` 代理自动注入抓 Bug 浮球 SDK），未启动或已回收分支由 Hymn 控制面 Fail-Closed 返回 `503`（`X-Hymn-Preview-Fallback: true`）。
- 如需 HTTPS 与泛域名 DNS-01 通配证书，可叠加生产覆盖文件：
  `docker compose -f deploy/docker-compose.yml -f deploy/docker-compose.tls.yml --env-file .env up -d`
- 如需启用 Coder 云端工位 (`hymn-my-desk:v0.2`)：
  `docker compose -f deploy/docker-compose.yml --profile workspaces --env-file .env up -d && make coder-template-push`
- 运行完整 Docker Compose + Traefik + PostgreSQL 17 端到端冒烟测试（覆盖 v0.1 + v0.2 核心 API 与全量真库迁移）：
  `make smoke-compose`

启动后通过浏览器访问单一入口地址即可完成**注册登录 → 10 秒创建自己的 Team（团队空间 `Team Space`）或受邀加入团队**，即刻开始任务协作、`My Desk` 开发、分支比选采纳与成员切换（支持多团队严格隔离）。

### 本地开发常用命令

```bash
make install             # 安装前端依赖
make verify              # 运行全部门禁（生成校验、lint、类型检查、单测、构建）
make dev-server          # 启动 Go 控制面（:8080）
make dev-web             # 启动 Vite 开发服务器（:5173）
make coder-template-push # 构建并推送 deploy/coder/hymn-my-desk 模板
make smoke-compose       # 本地拉起完整 Compose + PostgreSQL 17 执行真库与预览路由冒烟
```

---

## 核心设计文档（v3.0 极简定稿版）

- 🧭 **[开发理念与架构原则（DEVELOPMENT_PHILOSOPHY.md）](./docs/DEVELOPMENT_PHILOSOPHY.md)**：确立“**一切从简 · 默认人人平权 · 按需分配点亮（35 项中 25 项默认无） · 未启用即零开销 · 底层零明文始终生效**”六大工程信条，并正式锁定 **Go 模块化单体 + React/Vite Monorepo 技术栈**与 **`Apache-2.0`** 开源协议。
- 📄 **[产品需求文档（PRD v3.0 极简定稿版）](./docs/PRD.md)**：聚焦“团队协作开发 × 更好地利用 AI”，完整定义 **4 大核心板块 / 35 项锁定功能**、默认平权与按需 Tree ACL 裁决引擎、SSH/SQL/HTTP/LiteLLM 零明文代理、`PreviewArtifact` 状态机、异构信任证据卡、实时文件车道与语境防腐机制。
- ✂️ **[功能范围定稿与减法留档（Feature Catalog v3.0）](./docs/FEATURE_CATALOG.md)**：明确列出**最终保留的 35 项核心功能**（清晰标注 **10 项 Day-0 默认开启 [v0.1 尖刀 MVP]** vs. **25 项默认无/按需开启 [v0.2 +13 项 / v0.3 +12 项]**）及**已剔除的 26 项非目标功能归档**。
- 🎨 **[前端信息架构与极简图形化设计（UI Architecture v3.0）](./docs/UI_ARCHITECTURE.md)**：定义平台渐进显现极简壳（Day-0 仅 2 图标，按需显现至最多 4 图标）、`⚙️ 能力积木开关`、四大高频主视图线框原型、单色几何 SVG 与生成式图像/视频动效规范、反“AI 味”工艺红线与铁腕减法审视规则。
