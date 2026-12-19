<div align="center">
  <h1>Argus</h1>
  <p>面向 DevSecOps 与安全审查人员的漏洞分流工作台</p>
  <p><a href="https://argus-vulnerability-triage.vercel.app">在线体验</a> · <a href="#快速开始">本地运行</a> · <a href="#外部服务配置">配置服务</a></p>
  <p>
    <a href="https://github.com/BlackishGreen33/Argus/actions/workflows/ci.yml"><img src="https://github.com/BlackishGreen33/Argus/actions/workflows/ci.yml/badge.svg" alt="CI status" /></a>
    <img src="https://img.shields.io/badge/Node.js-24.x-339933?logo=node.js&logoColor=white" alt="Node.js 24" />
    <img src="https://img.shields.io/badge/pnpm-12.6.0-F69220?logo=pnpm&logoColor=white" alt="pnpm 12.6.0" />
    <img src="https://img.shields.io/badge/Next.js-16-black?logo=next.js&logoColor=white" alt="Next.js 16" />
    <img src="https://img.shields.io/badge/TypeScript-5.9-3178C6?logo=typescript&logoColor=white" alt="TypeScript" />
  </p>
</div>

![Argus Triage 实际运行截图](./public/argus-screenshot.png)

## 目录

- [产品定位](#产品定位)
- [设计亮点](#设计亮点)
- [功能范围](#功能范围)
- [技术基线](#技术基线)
- [快速开始](#快速开始)
- [环境变量](#环境变量)
- [外部服务配置](#外部服务配置)
- [数据与架构](#数据与架构)
- [API 快速摘要](#api-快速摘要)
- [开发与验证](#开发与验证)
- [部署到 Vercel](#部署到-vercel)
- [项目结构](#项目结构)
- [文档路由](#文档路由)

## 产品定位

Argus 将漏洞公告与组件清单匹配。管理员在 Triage 的 Impact 中逐项确认组件是否受影响，单独设置 CVE 的处理状态，并在 History 中查阅审查记录。

## 设计亮点

### 逐个组件审查漏洞影响

Argus 的[匹配器](./src/server/source/source.go)比较漏洞公告列出的受影响产品标识（CPE）与组件的 CPE。两个标识中有一个是另一个的前缀时，Argus 就把这组漏洞和组件列入待审查清单。[内置数据测试](./src/server/source/source_test.go)核对了 1,000 条漏洞公告、398 个组件和 3,576 组配对。其中 295 条漏洞各自匹配了多个组件。

管理员在 Impact 逐个判断漏洞是否影响某个组件。Argus 按漏洞编号（CVE ID）和组件包标识（PURL）保存每组配对的审查结论。管理员在 Triage 修改漏洞的整体处理状态时，Argus 只更新漏洞记录的 `triageStatus`，保留各组件的审查结论。[初版设计决策](https://github.com/BlackishGreen33/Argus/blob/93600f44601214657bd4e52f932fc535e6bf8c70/docs/decisions.md)说明了保留人工复核的原因。产品标识的前缀相同，只能说明该组件值得核查。

### 管理员预览哪一批，Argus 就合并哪一批

[初版导入方案](https://github.com/BlackishGreen33/Argus/blob/93600f44601214657bd4e52f932fc535e6bf8c70/docs/plan.md)把来源数据和本地判断分开保存。[导入处理器](./src/server/store/imports.go)按以下规则管理来源版本。

1. **标识来源。** Argus 为两份内置 SQL 文件计算一个 SHA-256 校验值，把校验值、漏洞与组件的数量和预览样本一起记在导入任务里。校验值标识文件内容，任务编号区分每次导入。
2. **固定合并范围。** Argus 用任务编号关联整批暂存记录。管理员点击「合并更新」后，Argus 只读取这个任务的暂存记录。PostgreSQL 的[事务级咨询锁](https://www.postgresql.org/docs/current/explicit-locking.html#ADVISORY-LOCKS)让不同任务的合并操作依次执行。
3. **按字段更新。** Argus 使用 [PostgreSQL UPSERT](https://www.postgresql.org/docs/current/sql-insert.html#SQL-ON-CONFLICT) 按 CVE 编号和 PURL 分别新增或更新漏洞与组件。导入程序更新公告、版本等来源字段，保留管理员设置的漏洞处理状态和组件审查结论。新来源缺少某条记录时，Argus 将它标为 `sourceMissing`，保留原记录和历史。

这个机制让管理员能够核对导入批次。工作台不提供按任意时间点恢复整库的操作。

### 一次批量分流，两种查询范围

管理员批量修改漏洞状态时，[Go API](./src/server/store/writes.go) 先按固定顺序锁定选中的漏洞，再更新处理状态。Argus 为每条匹配到的漏洞写入一条 `STATUS_CHANGED`，最后为整批操作写入一条 `BATCH_STATUS_CHANGED`。这些写入共用[一笔 PostgreSQL 事务](https://www.postgresql.org/docs/current/tutorial-transactions.html)。任何一步失败，数据库都会撤销本次状态修改和对应的审计记录。

Argus 将业务操作写入 `AuditEvent`，这种做法符合 Martin Fowler 描述的 [Audit Log 模式](https://martinfowler.com/eaaDev/AuditLog.html)。[查询程序](./src/server/store/reads.go)分别从同一张表读取两种范围的记录。

| 用户打开的位置 | 正式站查询的记录 |
| --- | --- |
| 通知面板 | `GET /api/audit-events` 按时间倒序返回全站最近 100 条操作，包含批量分流记录。 |
| Triage → 漏洞详情 → History | `GET /api/cves/:cveId` 先按漏洞筛选，再按时间倒序返回该漏洞最近 30 条操作。用户可以查到谁在何时把状态改成了什么。 |

一条操作离开全站最近 100 条记录后，只要它仍在该漏洞最近 30 条操作之内，用户就能在 History 查到它。History 显示操作记录，不提供历史版本还原。

用户可以在 Overview 标题旁打开[项目说明](https://argus-vulnerability-triage.vercel.app/project-guide)，分别查看来源导入和人工分流的数据流向。

## 功能范围

| 模块       | 能力                                                                                                    |
| ---------- | ------------------------------------------------------------------------------------------------------- |
| Triage     | 按 CVE ID、标题、描述、Component、PURL 搜索；按严重度、生态系统、状态筛选                               |
| 全局搜索   | 搜索 CVE、Component、PURL；桌面 `Cmd/Ctrl + K`，手机顶栏按钮打开同一命令入口                             |
| 详情抽屉   | 展示 Overview、Impact、History；Admin 可快速修改 triage 状态                                            |
| CVE        | 编辑来源映射字段；Admin 确认后硬删除并写入 AuditEvent；不提供人工新增                                   |
| Components | PURL、类型、名称、版本、供应商、CPE、许可证、仓库链接的完整 CRUD                                        |
| Overview   | 展示真实 severity／生态系统分布、未处理 Critical／High、Risk Index 和导入状态                           |
| 导入       | 解析 `comp.sql`／`vul.sql`，保留 checksum、stage rows、preview、transaction merge、sourceMissing 和重试 |
| 权限       | Guest 只读；Admin 才能编辑、删除、批量改状态、审查候选关系和执行导入                                    |
| 可访问性   | 简体中文 UI、响应式布局、键盘关闭、焦点提示、reduced motion、loading／empty／error／success 状态        |

## 技术基线

| 层       | 选择                                              | 详细取舍                                                  |
| -------- | ------------------------------------------------- | --------------------------------------------------------- |
| Runtime  | Node.js 24.x、pnpm 12.6.0、Go 1.25+ | Next.js 原生 Go 路由与 React 页面 |
| Web | Next.js 16.5 App Router、Turbopack、Tailwind CSS v4 | 具体版本见 `package.json` |
| Client   | Axios、TanStack Query、Jotai、Motion              | 请求、远端数据生命周期、跨页 UI 状态和动效各自负责        |
| UI       | 本地 UI 组件、Animate UI、Radix、React Aria       | 动画 primitive 直接复用官方套件；registry 组件来源与授权见文末 |
| API | Go `net/http`、OpenAPI JSON | Go 处理公网路由、权限和业务读写 |
| Database | Supabase Postgres、Prisma 7.10、pgx | Prisma 管理 schema 和迁移，Go 使用 pgx 执行 seed 和业务读写 |
| Auth     | Supabase Auth、`DEMO_MODE`                        | Email／Password；Google 和 GitHub 按 Provider 配置显示    |
| Async    | Upstash QStash、Upstash Redis（可选）             | 没有 QStash 时同步执行导入；没有 Redis 时回退数据库／内存 |
| Deploy   | Vercel Hobby                                      | 面向公开展示，不承诺生产 SLA                              |
| Quality | ESLint、Prettier、Vitest、Playwright、Go 检查与 GitHub Actions | 命令见[开发与验证](#开发与验证) |

后端技术取舍记录在 [后端契约](./src/server/BUSINESS.md)，本表只帮助读者选择运行路径。

## 快速开始

### 环境要求

- Node.js `24.x`，本地版本管理器和 CI 共用 `.node-version`
- pnpm `12.6.0`
- Go `1.25+`
- Docker 只在运行本地 Supabase 堆栈时需要

首次安装 pnpm：

```bash
npm install --global pnpm@12.6.0
```

### 启动 Demo mode

```bash
git clone https://github.com/BlackishGreen33/Argus.git
cd Argus
pnpm install --frozen-lockfile
cp .env.example .env.local
pnpm db:generate
pnpm dev
```

打开 <http://localhost:3000>。`pnpm dev` 会启动 Next.js 和它管理的原生 Go 路由。检查 `/api/health` 的 `backend: "go"` 可以确认后端。模板默认使用 `DEMO_MODE=true`，无需数据库即可浏览 6 个 Component 和 12 条示范 CVE。示范数据只用于体验交互，不代表真实安全公告；`src/server/source/` 另有内置 SQL 来源数据。

Demo mode 的修改保存在内存中，服务重启后恢复。需要持久化和真实 Admin 权限时，按下节配置 Supabase，并设 `DEMO_MODE=false`。

### 使用真实 Postgres

先填写 `.env.local`，设置 `DEMO_MODE=false`，再执行：

```bash
pnpm db:generate
pnpm db:migrate
pnpm db:seed
pnpm dev
```

`DATABASE_URL` 用于应用和 seed，`DIRECT_URL` 用于 Prisma migration。SQL 来源文件必须经过 parser 写入 Prisma 数据模型，不要直接在 Supabase SQL Editor 执行来源 SQL。

如果使用本地 Supabase，安装 [Supabase CLI](https://supabase.com/docs/guides/local-development/cli/getting-started)，启动 Docker 后执行 `supabase start`，再将命令输出的数据库地址、API URL 和 publishable key 填入模板。

## 环境变量

`.env.local` 只用于本机或部署平台，不要提交；`.env.example` 只保留变量名和安全占位值。

| 变量                                                                                  | 必需场景          | 用途                                                                            |
| ------------------------------------------------------------------------------------- | ----------------- | ------------------------------------------------------------------------------- |
| `DEMO_MODE`                                                                           | 所有环境          | `true` 使用内存数据和 Demo 登录；`false` 使用 Postgres 与 Supabase Auth         |
| `ADMIN_EMAIL`                                                                         | Admin 登录        | 邮箱等于该值的 Supabase 用户取得 Admin 权限                                     |
| `DATABASE_URL`                                                                        | `DEMO_MODE=false` | 应用运行时连接 Postgres；Vercel 建议使用 Supabase Transaction Pooler            |
| `DIRECT_URL`                                                                          | migration         | Prisma migration 使用的直连或 Session Pooler 地址                               |
| `NEXT_PUBLIC_SUPABASE_URL`                                                            | `DEMO_MODE=false` | Supabase 项目 URL                                                               |
| `NEXT_PUBLIC_SUPABASE_PUBLISHABLE_KEY`                                                | `DEMO_MODE=false` | Publishable key（`sb_publishable_...`）；不能填 service role 或 `sb_secret_...` |
| `AUTH_GOOGLE_ENABLED`                                                                 | 使用 Google       | Supabase Provider 完成配置后设为 `true`                                         |
| `AUTH_GITHUB_ENABLED`                                                                 | 使用 GitHub       | Supabase Provider 完成配置后设为 `true`                                         |
| `UPSTASH_REDIS_REST_URL`、`UPSTASH_REDIS_REST_TOKEN`                                  | 可选              | 为列表、搜索、Overview、Audit API 提供短 TTL 读缓存                             |
| `QSTASH_URL`、`QSTASH_TOKEN`、`QSTASH_CURRENT_SIGNING_KEY`、`QSTASH_NEXT_SIGNING_KEY` | 云端异步导入      | Upstash 控制台提供的 API 地址、发布 token 和两把签名密钥                         |
| `IMPORT_WORKER_URL`                                                                  | 云端异步导入      | Argus 的公网回调地址，路径为 `/api/import-worker`                               |

最小 Demo 配置：

```dotenv
DEMO_MODE=true
ADMIN_EMAIL=admin@argus.local
```

真实环境示例只能使用占位符，不能把密钥、数据库密码或 token 提交到仓库：

```dotenv
DEMO_MODE=false
ADMIN_EMAIL=you@example.com
DATABASE_URL="postgresql://...pooler.supabase.com:6543/postgres?pgbouncer=true"
DIRECT_URL="postgresql://...pooler.supabase.com:5432/postgres"
NEXT_PUBLIC_SUPABASE_URL="https://your-project.supabase.co"
NEXT_PUBLIC_SUPABASE_PUBLISHABLE_KEY="your-publishable-key"
AUTH_GOOGLE_ENABLED=false
AUTH_GITHUB_ENABLED=false
UPSTASH_REDIS_REST_URL=""
UPSTASH_REDIS_REST_TOKEN=""
QSTASH_TOKEN=""
QSTASH_CURRENT_SIGNING_KEY=""
QSTASH_NEXT_SIGNING_KEY=""
QSTASH_URL="https://qstash.upstash.io"
IMPORT_WORKER_URL="https://your-domain.example/api/import-worker"
```

## 外部服务配置

### Supabase

1. 创建项目，在 **Connect** 获取 Transaction Pooler 和 Session Pooler 连接字符串，分别填写 `DATABASE_URL` 和 `DIRECT_URL`。密码含特殊字符时先 URL 编码。
2. 从 **Connect** 复制项目 URL，从 **Settings → API Keys** 复制 Publishable key，填写两个 `NEXT_PUBLIC_*` 变量。
3. 浏览器通过原有 `/api/*` 访问 Go 后端。Go 通过 pgx 读写 Supabase Postgres。
4. 在 **Authentication → Providers / Sign In** 启用 Email，在 **Users** 创建邮箱等于 `ADMIN_EMAIL` 的管理员，并关闭公开注册。
5. 在 **URL Configuration** 填入部署域名，并添加本地 `http://localhost:3000/` 和生产回调地址。
6. 设 `DEMO_MODE=false`，执行 migration 和 seed，再用 Admin 账号登录。

数据库密码只能出现在连接字符串的 server 环境变量中。不要把数据库密码、`service_role`、`sb_secret_...` 放入任何 `NEXT_PUBLIC_*` 变量。

### Google／GitHub 登录

先完成 Email 登录，再在 Supabase Provider 中配置 OAuth 客户端和回调地址。Argus 只用 `AUTH_GOOGLE_ENABLED` 或 `AUTH_GITHUB_ENABLED` 控制按钮显示，Client Secret 留在 Supabase 控制台；社交账号的已验证邮箱也必须等于 `ADMIN_EMAIL`。

- [Supabase Google 登录步骤](https://supabase.com/docs/guides/auth/social-login/auth-google)
- [Supabase Auth 配置](https://supabase.com/docs/guides/auth)

### Upstash QStash 与 Redis

从 Upstash 控制台复制 `QSTASH_URL` 和凭证，把 `IMPORT_WORKER_URL` 指向可从公网访问的 Argus `/api/import-worker`。五项配置齐备时启用异步导入。配置缺失或向 QStash 发布失败时，Argus 会在当前请求中生成预览。

Redis 只提供读缓存。CVE、Component、候选、通知和导入等写操作会清除相关缓存；连接或写入失败时回退数据库／内存，不阻塞页面读取。

- [QStash 开始使用](https://upstash.com/docs/qstash/overall/getstarted)
- [Upstash Redis](https://upstash.com/docs/redis)

### Vercel

1. 导入 Git 仓库，Framework Preset 选择 Next.js，Node.js 选择 `24.x`。
2. 在 **Settings → Environment Variables** 填入生产环境变量；`DIRECT_URL` 通常只用于本机或 migration 环境。
3. 设置 `DEMO_MODE=false` 后重新部署。环境变量变更不会自动改变已经部署的构建。
4. 在 Supabase Redirect URLs 和 `IMPORT_WORKER_URL` 中使用最终域名。推送到 `main` 后，Vercel 自动部署。部署后检查 `/api/health`、列表、登录和管理员操作。

Next.js 16.5 通过 `experimental.goRoutes` 编译 [API adapter](./src/app/api/%5B%5B...route%5D%5D/route.go)。同一个 Vercel 项目包含 React 页面和 Go API。正式环境通过已有环境变量配置 Postgres、Supabase Auth 和可选的 Upstash，`/api/health` 返回 `backend: "go"`。

## 数据与架构

```mermaid
flowchart TB
  UI["浏览器工作台"]
  subgraph web["Vercel · Next.js"]
    Go["Go API"]
    SQL[/"内置 SQL"/]
    Import["导入处理器"]
    Demo[("进程内存")]
    Go -->|预览与合并| Import
    SQL -->|解析| Import
    Go -.->|Demo 模式| Demo
  end
  subgraph supa["Supabase"]
    Auth["Auth"]
    DB[("Postgres")]
  end
  subgraph optional["Upstash · 可选"]
    Jobs["QStash"]
    Redis[("Redis")]
  end
  UI -->|同源 API| Go
  Go -->|验证身份| Auth
  Go <-->|分流与审计| DB
  Import -->|暂存与合并| DB
  Import <-.->|投递与回调| Jobs
  Go -.->|读缓存| Redis
  style Go fill:#a84d32,color:#fff,stroke:#a84d32
```

[工作台](./src/client/http.ts)通过同源 `/api/*` 请求 [Go API](./src/server/api/)。Go 在编译时嵌入两份 [SQL 来源](./src/server/source/)。

正式站的 Go API 通过 Supabase Auth 验证用户身份，用 pgx 读写 Postgres。Demo 模式把样本数据保存在进程内存中，服务重启后会重置样本。Redis 不可用时，Go API 直接读取数据源。QStash 未配置或投递失败时，Go API 同步生成预览。

### 导入时序

在 Overview 的“内建数据刷新”区，Admin 可点“读取来源”生成预览。所有用户都可以点“查看来源样本”，查看 `vul.sql` 的首个 CVE 编号和 `comp.sql` 的首个组件 PURL。Admin 点“合并更新”会将本次读取的整批来源记录写入工作台。

```mermaid
sequenceDiagram
  participant U as Admin
  participant G as Go API
  participant Q as QStash
  participant D as Postgres
  U->>G: POST /api/imports
  G->>D: 建立导入任务
  opt 配置了 QStash
    G->>Q: 发布任务
    Q->>G: POST /api/import-worker
  end
  G->>D: 解析来源并保存 checksum、stage 和 preview
  G-->>U: 展示来源记录数和样本
  U->>G: POST /api/imports/:id/merge
  G->>D: 批量合并暂存数据并写审计
  G-->>U: SUCCEEDED
```

持久化模型在 `prisma/schema.prisma`，Go 路由验证输入并返回与 `src/types/domain.ts` 对应的响应。详情见 [后端契约](./src/server/BUSINESS.md)。

## API 快速摘要

所有业务接口挂在 `/api` 下。成功响应使用 `{ data, meta? }`，错误响应使用 `{ ok: false, error: { message, details? } }`。

| 领域               | 路径                                                                                                                                                                                   |
| ------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| System             | `GET /api/health`、`GET /api/docs`、`GET /api/openapi.json`                                                                                                                            |
| Auth               | `GET /api/auth/providers`、`GET /api/auth/me`、`POST /api/auth/demo-login`、`POST /api/auth/login`、`GET /api/auth/oauth/:provider`、`GET /api/auth/callback`、`POST /api/auth/logout` |
| CVE                | `GET /api/cves`、`GET /api/cves/:cveId`、`GET /api/search`、`PATCH /api/cves/:cveId`、`PATCH /api/cves/:cveId/status`、`POST /api/cves/batch-status`、`DELETE /api/cves/:cveId`        |
| Component | `GET /api/components`、`POST /api/components`、`PATCH /api/components/:purl`、`DELETE /api/components/:purl`、`PATCH /api/cpe-candidates/:id` |
| Overview and audit | `GET /api/overview`、`GET /api/audit-events`                                                                                                                                           |
| Import             | `POST /api/imports`、`GET /api/imports/:id`、`POST /api/imports/:id/merge`、`POST /api/imports/:id/retry`、`POST /api/import-worker`                                                   |

Guest 可执行只读 GET；Admin 才能执行 mutation、批量状态和导入操作。Go 用 Supabase 验证会话并判断 Admin 权限。Go 路由由 `src/server/api/app.go` 注册，OpenAPI 由 `src/server/api/openapi.json` 提供。

## 开发与验证

在使用 Demo 配置的主目录运行检查和生产构建。

```bash
pnpm install --frozen-lockfile
pnpm db:generate
pnpm check
pnpm exec playwright install chromium
pnpm build
pnpm start
```

另开终端，用同一构建运行浏览器测试。

```bash
PLAYWRIGHT_BASE_URL=http://127.0.0.1:3000 pnpm test:e2e
```

`pnpm check` 包含 ESLint、Prettier、Next 类型生成、TypeScript 类型检查、Vitest、Go 单元测试、格式和静态检查。CI 另验 Prisma schema、迁移文件、Go race、生产构建和 Demo 浏览器交互。真实数据库和 Auth 走下方隔离验收。

发布后回读对应提交的 CI、Vercel 部署和 `/api/health`、`/api/docs`、`/api/openapi.json`，按当次提交记录浏览器、权限和数据验证结果。

### 隔离数据库验收

在独立的本地 Supabase 堆栈中创建空数据库 `argus_verification`，启用 Email 登录并关闭邮件确认。只使用该堆栈的 publishable key，不使用正式账号或 service role。将下列测试变量指向它；连接字符串中的密码仅保存在当前终端环境中。

```bash
export ARGUS_TEST_DATABASE_URL='postgresql://USER:PASSWORD@127.0.0.1:PORT/argus_verification'
export ARGUS_TEST_SUPABASE_URL='http://127.0.0.1:API_PORT'
export ARGUS_TEST_SUPABASE_PUBLISHABLE_KEY='sb_publishable_...'
export DATABASE_URL="$ARGUS_TEST_DATABASE_URL" DIRECT_URL="$ARGUS_TEST_DATABASE_URL"
pnpm db:generate
pnpm prisma validate
pnpm db:migrate
pnpm db:seed
pnpm db:migrate
pnpm prisma db seed
pnpm exec playwright install chromium
pnpm exec tsx scripts/verify-database.ts
```

脚本只接受 localhost／127.0.0.1 和指定数据库名，在端口 3111 启停带原生 Go 路由的 Next.js，不改写 `.env.local`。它注册临时 Auth 账号，通过真实页面执行 CVE 查询／修改／删除与 Maven Component CRUD，以 HTTP 响应和直接 SQL 核对写入，再重启两次验证持久化及审计记录。HTTP、SQL、截图和日志保存在 `output/database-verification/<run-id>/`，不保存密码、Cookie 或令牌。

**这是破坏性测试，只能使用可丢弃数据库。** 验收会删除一条来源 CVE；临时组件创建后删除，临时 Auth 账号留在隔离堆栈中。重跑前先重新 seed，验收结束后可销毁该测试堆栈。不要将这些测试变量指向日常开发或正式环境。

## 部署到 Vercel

部署前确认：

- 仓库包含 `src/server/source/comp.sql` 和 `src/server/source/vul.sql`。
- `DEMO_MODE=true` 只适合公开体验，数据修改不持久化，也不提供真实单管理员认证。
- 真实持久化部署已填写 `DATABASE_URL`、`DIRECT_URL` 和 Supabase 变量。
- 使用 QStash 时已填写 Upstash API 地址、token、两把签名密钥和 Argus 的公网 `IMPORT_WORKER_URL`。
- 部署后回读 Go 健康检查与 Guest 读取。登录、Admin 写入和持久化使用授权测试数据验收。

## 项目结构

```text
Argus/
├── src/app/                    # 页面、layout、全局样式和 API adapter
├── src/client/                 # Axios、QueryProvider、hooks、Jotai state
├── src/components/             # 页面切片与 UI
├── src/constants/              # 状态、分页、主题和产品常量
├── src/i18n/                   # 客户端与服务端文案
├── src/server/                 # 按职责组织的 Go 后端包
├── cmd/argus-seed/             # Go 数据初始化命令
├── prisma/                     # schema 与 migration
├── tests/                      # Vitest
├── e2e/                        # Playwright
├── scripts/verify-database.ts  # 独立本地数据库的 UI／HTTP／SQL 验收
├── .github/workflows/ci.yml   # CI jobs
└── .env.example                # 环境变量模板
```

## 文档路由

| 主题                                 | 文档                                                     |
| ------------------------------------ | -------------------------------------------------------- |
| 代理规则、文档路由、数据和安全不变量 | [AGENTS.md](./AGENTS.md)                                 |
| UI 视觉与交互契约                    | [DESIGN.md](./DESIGN.md)                                 |
| 当前功能与入口 | [功能范围](#功能范围) |
| 后端结构、权限、导入与验证           | [src/server/BUSINESS.md](./src/server/BUSINESS.md)              |
| 验证命令与覆盖 | [开发与验证](#开发与验证) |
| 发布条件 | [部署到 Vercel](#部署到-vercel) |
| AI 来源记录                          | [docs/ai-log.md](./docs/ai-log.md)                       |

## 参考与致谢

- [Next.js 16](https://nextjs.org/docs/app/guides/upgrading/version-16)
- [Next.js 原生 Go 路由](https://nextjs.org/docs/app/api-reference/file-conventions/route-go)
- [Jotai](https://jotai.org/)
- [Axios](https://axios-http.com/)
- [Prisma 7 系统要求](https://www.prisma.io/docs/orm/v7/reference/system-requirements)
- [Supabase + Prisma](https://supabase.com/docs/guides/database/prisma)
- [WCAG 2.2](https://www.w3.org/TR/wcag/)
- [ARIA Authoring Practices](https://www.w3.org/WAI/ARIA/apg/)

- `src/components/ui/delete-button.tsx` 和 `src/components/ui/notification-bell.tsx` 是仓库中的自有 UI 文件，保留其来源与授权链接；Rare UI 不作为运行时依赖安装。
- [Rare UI](https://www.rareui.com/)：Delete Button 与 Notification Bell 的来源／授权参考。
- Tabs、Sheet、Select 和 [Accordion](https://animate-ui.com/docs/primitives/radix/accordion) 直接使用 `@animate-ui/react` 2.2.1 的 Radix／React Aria primitive，配合 Motion 14；不自行重写焦点、键盘和动画底层。
- [Magic UI Number Ticker](https://magicui.design/docs/components/number-ticker) 与 [Animated Circular Progress Bar](https://magicui.design/docs/components/animated-circular-progress-bar)：官方 registry 源码的本地版本，保留 locale、真实 CVSS 值与 reduced motion。
- [Cult UI Copy Button](https://www.cult-ui.com/docs/components/copy-button)：官方源码的本地版本，调整产品文案、失败反馈与 Dialog 内的复制焦点。
- 导入区以解析、核对、合并三个阶段展示真实 job，数量标明为来源记录，样本通过 Accordion 展开；Admin 核对后合并，Guest 只读。刷新复用项目原有 Button，保留防重复提交与读屏反馈；不再包含授权未明确的 Aceternity registry 改造文件。
- Magic UI／Cult UI 的 MIT 版权及许可全文、Animate UI 的 MIT 加 Commons Clause 说明保留在 [第三方 UI 声明](./THIRD_PARTY_NOTICES.md)。
