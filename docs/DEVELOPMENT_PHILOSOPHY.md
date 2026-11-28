# 开发理念与架构原则（Development Philosophy）

> **文档定位**：本项目的工程开发总宪法（同时约束人类维护者与在仓库内协同编码的 **Claude Code / Codex**）。  
> 一切技术选型、代码设计与功能迭代均须围绕核心目标——**“帮助团队进行协作开发，更好地利用 AI”**，并严格贯彻 **“按需分配、一切从简、默认人人平权”**。

---

## 1. 六大核心开发信条

### 信条一：一切从简，按需分配（Opt-In by Default, Zero Upfront Tax）
- **绝大多数功能默认是“无”**：在已锁定的 **35 项核心功能**中，新创建的团队空间（`Team Space`）在 Day-0 仅默认开启 **10 项极简核心**（注册建团直连 GitHub/GitLab 或内置 Forgejo、BYOS 订阅或基础模型接入、全员 `T3 Code` 工位与休眠、极简任务拉分支、Web/API 分支比选与采纳）；其余 **25 项增强能力**（占比超过 71%）全部**默认关闭**，收在 `⚙️ 能力积木` 中由团队按需点亮。
- **小步尖刀发布与社区节奏**：`v0.1` 严守“10 个 95 分核心能力”上限（不做 20 多个 60 分的半成品大拼盘），用于**团队自身自举（Dogfooding，用 Hymn 开发自己的 v0.2）与小范围种子团队内测**；待 **`v0.2` Tree ACL + 零明文 SSH/SQL 代理 + 快照交接**护城河合入后再做大规模开源社区 Public Launch。
- **不替小团队做多余的决定**：绝不为了“功能显得全”而把复杂的流程、检查门禁、表单与概念在第一天强塞给用户；只有当团队真正遇到对应痛点时，才点击打开对应积木。

### 信条二：默认人人平权，按需收权分权（Egalitarian First, Tree ACL On-Demand）
- **Day-0 人人平权主义**：新团队成立初期通常只有 2–5 名互信核心开发者，此时默认采用 **`egalitarian`（平权协作模式）**——除创建者保有防锁死兜底 `Team Owner`（仅用于解散或团队开关设置）外，**成员间平等创建工位、发起探索分支、预览比选与合并代码，零角色配置、零权限表心智负担**。
- **按需无缝开启 Tree ACL**：当团队开始引入外部评审/外包成员、拆分测试/文档岗位职责，或需要隔离生产部署目标时，在 `⚙️ 能力积木` 中一键开启 **`tree_acl`（精细角色与类文件夹树形权限模式）**，立即激活可删改预置角色、5 图标目录树授权与个人覆写——**无需迁移数据、无需重建团队**。

### 信条三：未启用 = 零开销（Zero-Cost When Disabled）
- 平台在架构上采用 **`team_capabilities` 能力开关驱动设计**，做到真正的物理级“无”：
  - **前端零噪音**：未开启的能力不渲染任何侧边栏图标、Tab 页签、空状态占位图或“敬请期待”按钮（Day-0 新团队左侧甚至只有 2 个主图标 + 1 个 `⚙️`）；
  - **后端零消耗**：未开启异步 AI 队列、预览录屏录制或受控数据库代理时，不拉起对应容器、不注入页面脚本、不消耗宿主机内存；
  - **流程零卡点**：未开启 DCO 检查、Doc 检查或上线确认卡点时，代码合并与协作不设任何多余拦截。

### 信条四：底层零明文始终生效（Zero-Secret Physical Baseline）
- **“操作平权”不等于“明文裸奔”**：即便在默认的 `egalitarian` 平权模式下，一旦团队纳管了服务器、数据库或第三方 API，真实私钥、库密码与上游大模型 Key 依然永久锁在服务端代理内部，**绝不写入个人工位容器**。
- 代理异常、审批超时与未知越界请求一律遵循 **Fail-Closed（默认拒绝）**，宁可中断一次 AI 指令，绝不默认放行危险操作。

### 信条五：组装优于重造，单机优先演进（Compose First, Single-Node First）
- **80% 成熟轻量开源组装 + 20% 极简自研控制面**：绝不重造 Git 内核（复用 Forgejo）、云端工作区调度（复用 Coder Docker）、个人工位 AI 编排界面（容器内复用 **`T3 Code` [MIT]** 并保留其原生线程/Worktree/Diff 排布以驱动 Claude Code / Codex）、跨工具 Skills/MCP/Hooks 同步管理（复用 **`runkids/skillshare` [Go/MIT，常驻 0 内存]**）、或模型路由网关（复用 LiteLLM）。
- **单机 `4C8G / 8C16G` 可跑是硬红线**：任何新组件必须先算清空闲内存账（底座空载 ≤ 1.5 GB）；通过薄 Adapter 接口（含 `AgentHarnessAdapter`）预留未来扩展至其他 ACP 编排器、Kubernetes 或 Vault，但不在当前版本预先做重度抽象。

### 信条六：AI 原生自举工程（AI-Native Dogfooding — 倒金字塔 + 代码花园法则）
- **物理目录即上下文边界**：在 `/apps/server`（Go）与 `/apps/web`（TS/React）内按领域模块物理隔离，建仓第 1 天即启用 **`golangci-lint`（`depguard`）** 与 **`eslint-plugin-boundaries`** 硬性阻断跨层非法导入。
- **锁死类型逃逸与借口注释**：前端开启最严 TypeScript 检查（禁止 `any`、禁止随意加 `eslint-disable`），后端全量走 `/contracts` OpenAPI 3.1 代码生成与 `sqlc` 强类型 SQL，不给 AI 留手写弱类型胶水代码的空间。
- **确定性 Lint 带修复指令 + 提示词极简红线**：凡能写成脚本或 Lint 报错检查的规范，绝不写进 `CLAUDE.md` / `AGENTS.md` 凑字数；**自定义 Lint 错误信息直接附带修复指令**，将团队 `CLAUDE.md` / `AGENTS.md` 严格控制在 **`< 100 行` 极简上限**。
- **单命令运行时自验证（`make verify` + `FEATURE_MAP.md`）**：代码库内维护用户视角 `FEATURE_MAP.md` 与单命令 `make verify`，配合端到端核心红线（Tree ACL 冲突矩阵、SQL AST 脱敏、快照权限重绑定），让人类与 Claude Code / Codex 改完即自验。

---

## 2. 工程落地约定：`acl_mode` 与 `team_capabilities`

每个 `Team Space` 在创建时生成如下极简默认能力清单，所有界面入口裁剪与后端代理拦截均以此为唯一真相源：

```json
{
  "teamId": "team_core_app",
  "gitProvider": "github | gitlab | forgejo",
  "modelAuthMode": "byos | litellm_gateway",
  "byosAccountSharing": "strict_personal | team_shared",
  "aclMode": "egalitarian",
  "enabledCapabilities": [
    "team_space_core",
    "my_desk_cli",
    "workspace_sleep_limit",
    "model_auth_core",
    "simple_task_board",
    "task_branch_launch",
    "branch_arena_core",
    "preview_artifacts",
    "arena_compare_pins",
    "arena_adopt_cleanup"
  ]
}
```

> 完整 35 项 key 以 `apps/server/internal/capability` 注册表与 [FEATURE_MAP.md](../FEATURE_MAP.md) 为准。

- **开关平滑升级**：当成员在 `⚙️ 能力积木` 中打开某一项开关（例如将 `aclMode` 切换为 `"tree_acl"`，或加入 `"bug_floating_ball"` / `"dco_gate"` / `"doc_check"` / `"context_freshness"` / `"team_bots"`）时，控制面即时下发配置并动态显现对应 UI 入口，3 秒内生效。
- **统一授权接口桩（v0.1 必埋，零重构演进 v0.2）**：v0.1 尽管处于平权默认态，Go 后端所有业务 Handler 仍**必须统一经由 `aclEngine.Check(ctx, teamID, memberID, node, action)` 判定**（v0.1 内部仅运行极简跨团队隔离 + `egalitarian` 平权 + `Team Owner` 逻辑），保证 v0.2 接入完整 `tree_acl` 时**无需重构任何 Handler**。
- **`team_shared` 共享 BYOS 防 OAuth 轮换互踢铁律**：Claude Code / Codex 通常使用一次性轮换的 OAuth Refresh Token（Rotating Refresh Token）；**严禁在跨工位或生成 `WorkspaceSnapshot` 时静态拷贝 `~/.claude` / `~/.codex` 凭证文件**。开启 `team_shared` 时，同一团队的活跃工位必须通过**团队级共享单卷挂载 + 文件锁**共享同一份动态更新的凭证目录，彻底杜绝静态拷贝导致一方刷新后另一方掉线。
- **人机同构成员模型（Bots as Members，按需添加）**：开启共享 Bot 后，AI Bot 直接作为 `member_type = "bot"` 的团队成员存在（而非另起一套独立任务平台），复用同一套任务卡、Tree ACL 权限树、LiteLLM 预算环与现场快照交接机制，并严守 **Bot 交互三准则（明确人类最终责任人 / ≤ 1 秒零沉默透明反馈 / 人类一键叫停释放车道锁）**；Day-0 默认 0 个 Bot，队列空闲时自动回收至 0 内存。
- **生产级 Agent 可靠性四条工程铁律**：
  1. **规则只读锁 + `💡` 提案流**：常规任务期间团队 `CLAUDE.md` / `.skillshare/` / Lint 规则对后台 Agent 只读（仅人类点 `[ 🌿 同步保鲜 ]` 时解锁写权）；AI 发现的避坑经验仅允许向 `🔔` 收件箱投递单行 `💡 规范提案`；
  2. **Bookmark 游标与 Ledger 台账**：仓库同步（`(last_synced_event_cursor, last_commit_sha)`）与语境防腐（`verified_at_commit_sha`）一律用精确书签与事件台账替代脆弱的时间窗口或变更计数；
  3. **显式故障透明（禁假绿灯）**：代理响应严格区分 `ACL_DENIED` 与 `SOURCE_UNAVAILABLE`；证据卡必须显式标出 `🟠 未核查盲区`；
  4. **Pre-PR 二次重验 + 回执落账 + 默认网络白名单**：Bot 提 PR 前重查取消与冲突，拿到远端 PR 回执方才落账解锁；无头后台 Bot / Verifier 容器默认施加零 UI 成本 Docker 出站白名单防源码外传。
- **可逆可关闭**：已开启的辅助能力若团队觉得产生干扰，随时可一键关回“无”，恢复极净界面（已产生的历史代码与 Git 记录保留不受影响）。

---

## 3. 新功能准入“三问红线”（PR & Feature Gate）

任何向本仓库提交的新功能提案（Proposal / PR），必须同时通过以下三问，**任意一问不成立则直接拒绝合并**：
1. **默认态是“无”吗？** —— 未经团队主动开启时，该功能是否对现有用户保持 0 界面干扰、0 配置表单与 0 额外内存消耗？
2. **是否服务于“团队协作 × 更好地用 AI”？** —— 还是属于已被我们归档剔除的个人玩具、重型运维监控或企业 ERP 职能？
3. **能否优先通过已有底座或开关组合解决？** —— 是否必须新增自研服务或新增一级导航图标（左侧 L1 导航严禁突破 4 个主图标上限）？

---

## 4. 已正式锁定的技术栈、Monorepo 骨架与开源协议

为保障单机极低内存（控制面 + 安全代理常驻 ~40–80 MB）、零明文线协议代理稳定性与对 AI 协同编码的极致友好度，本仓库工程实现正式锁定如下：

1. **开源协议（正式锁定）**：自研控制面与安全代理仓库统一采用 **`Apache-2.0`**（企业与开源社区采用最友好、附带明确专利授权条款）；容器内 `T3 Code` 与 `runkids/skillshare` 均为 MIT 协议完全兼容，Coder（AGPL-3.0）与 Forgejo（GPLv3+）以未修改官方容器镜像隔离编排，并在仓库 `THIRD_PARTY_NOTICES` 中完整声明。
2. **控制面后端与零明文代理（Go 模块化单体）**：
   - 采用 **Go 1.23+** 单二进制模块化单体，集成本平台账号认证、多团队 `Team Space` 隔离、Tree ACL 裁决与 `team_capabilities` 开关引擎、5 个薄 Adapter 接口，以及内置三大零明文安全代理：
     - **SSH 堡垒代理**：`golang.org/x/crypto/ssh` + 命令白名单/审批挂起；
     - **SQL AST 代理**：`pg_query_go` / `vitess/sqlparser` 解析语法树（强注入 `LIMIT 200` 与字段掩码脱敏）；
     - **HTTP 凭证注入反代**：`net/http/httputil.ReverseProxy` + `AES-256-GCM` 静态密钥托管。
   - **数据库层**：PostgreSQL 共享实例分 Schema，Go 侧使用 `pgx/v5` + `sqlc` 生成强类型查询代码，配合标准 SQL Migration 文件管理演进。
3. **前端与极简壳（React + Vite SPA，0 额外运行时内存）**：
   - 采用 **React + Vite + TypeScript + Tailwind CSS + React Flow**，编译为纯静态资源由 Go 后端 `embed.FS` / Traefik 直接托管（不引入独立 Node SSR 常驻进程）。
   - 采用 **TanStack Query 乐观更新（`< 50 ms` 响应）+ Go WebSocket Delta 增量推送**，用极轻复杂度实现 Linear 级顺滑交互与全键盘流（不自研 IndexedDB 全库本地同步引擎）；`My Desk` 内层保留 **`T3 Code` 原生三段式排布**，外层包裹极简 4 视图渐进壳（Day-0 仅 2 图标）。
4. **前后端契约与单仓 Monorepo 骨架**：
   - 以 `/contracts` 下的 **OpenAPI 3.1** 契约文件作为前后端唯一接口真相源，自动生成 Go 服务端路由桩与 TypeScript 前端请求类型，杜绝人工联调偏差；
   - 推荐目录组织如下：
     ```text
     TEAM/
     ├── apps/server/       # Go 模块化单体（Control Plane + Tree ACL + SSH/SQL/HTTP Secret Proxy）
     ├── apps/web/          # React + Vite + Tailwind + React Flow 极简前端壳
     ├── contracts/         # OpenAPI 3.1 契约定义（前后端共用）
     ├── deploy/            # 单机 docker-compose.yml、Coder 蓝图（含 T3 Code）、Traefik & LiteLLM 配置
     └── docs/              # 产品需求、开发理念、功能范围与 UI 架构文档
     ```
5. **核心 CI 测试与架构门禁红线**：Tree ACL 冲突矩阵（`TC-ACL-01`–`06`）、SQL AST 改写与敏感列脱敏、工位快照跨人权限重绑定三项核心安全单测，叠加 **`golangci-lint (depguard)` + `eslint-plugin-boundaries` + 最严 TS 检查 + `make verify` 单命令验证**，作为仓库强制合并门禁。
