# Argus 技术决策记录

本文只记录会影响后续实现、迁移、验收或运维的长期选择。当前代码和机器 contract 仍是行为来源；修改决策时要写清影响范围，并同步检查 [README.md](../README.md)、[AGENTS.md](../AGENTS.md) 和测试矩阵。

| ID    | 决策            | 结论                                                                                                       | 取舍与约束                                                                                                          | 代码或配置来源                                                       |
| ----- | --------------- | ---------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| D-001 | Web 构建 | Next.js 16.5 App Router 和官方 Turbopack | 页面与公网 API 共用 Next.js 入口 | `package.json`、`next.config.ts` |
| D-002 | 前后端边界 | Next.js 原生 Go catch-all 与领域路由 | Next.js 挂载单入口，Go 处理同源 Cookie、输入校验、权限和响应。包边界见 [Go 后端契约](../src/server/BUSINESS.md) | `src/app/api/[[...route]]/route.go`、`src/server/api/` |
| D-003 | 客户端基础设施  | Axios 负责浏览器请求，TanStack Query 负责远端数据生命周期，Jotai 负责跨页 UI state                         | 不重复实现 request、cache 和全局 UI state；短生命状态留在组件内                                                     | `src/client/http.ts`、`src/client/hooks/`、`src/client/state/`       |
| D-004 | 数据库 | Supabase Postgres、Prisma 7、pgx | Prisma 管理 schema 与 migration。Go 通过 pgx 读写同一模型并执行 seed。连接配置使用 `DATABASE_URL` 和 `DIRECT_URL` | `prisma/schema.prisma`、`src/server/store/` |
| D-005 | 认证            | Supabase Auth + `DEMO_MODE`                                                                                | Demo 不因 OAuth 阻塞展示；真实环境由服务端 session 和 `ADMIN_EMAIL` 决定 Admin；前端状态不能授权                    | `src/server/auth.ts`、`src/server/api/routes/auth.routes.ts`         |
| D-006 | 队列与缓存      | QStash、Redis 都是可选整合                                                                                 | QStash 缺失时同步执行 worker；Redis 缺失或失败时回退数据库／内存；两者不能成为普通页面读取的硬依赖                  | `src/server/jobs/qstash.ts`、`src/server/cache/redis.ts`             |
| D-007 | 来源与 CVE 新增 | CVE 只从内置 SQL 导入，不提供人工新增                                                                      | 保留来源 checksum 和可重复 merge，避免人工资料与来源冲突                                                            | `src/server/data/parser.ts`、`src/server/services/import.service.ts` |
| D-008 | 导入安全 | 预览和合并复用 checksum、stage rows 与事务 | Go 在事务内锁定任务。重复回调不重复合并，失败记录可重试，来源缺失只标记 `sourceMissing`。旧版暂存格式仍可读取 | `prisma/schema.prisma`、`src/server/store/imports.go` |
| D-009 | 审计与删除      | CVE／Component 主数据硬删除前写入 `AuditEvent`                                                             | 满足删除验收并保留最小操作证据；审计记录不能替代数据备份                                                            | `src/server/services/`、`src/server/api/routes/`                     |
| D-010 | CPE 关系        | 前缀匹配只产生候选，默认由 Admin 确认或排除                                                                | UI 明确写“可能关联，需人工确认”；候选不能直接驱动自动修复                                                           | `src/server/services/cve.service.ts`、`src/constants/status.ts`      |
| D-011 | UI 基础         | 保留自有 CSS token；Tabs／Sheet／Select 直接使用 Animate UI 2.2.1 的 Radix／React Aria primitive；Motion 升至 14 满足 peer 要求 | 不自建相同动画底层；Magic／Cult 引入指定 registry 文件并保留来源；刷新复用原 Button，不纳入授权未明确的 Aceternity registry；验证入口为 UI E2E 和 build | `package.json`、`src/app/globals.scss`、`src/components/ui/`、`THIRD_PARTY_NOTICES.md` |
| D-012 | 语言            | 产品 UI 使用简体中文，品牌和展示标题保留英文；仓库 canonical 文档统一简体中文                              | 外部 CVE、PURL、来源描述保留原文；翻译只处理产品文案                                                                | `src/i18n/index.tsx`、`src/i18n/server.ts`                           |
| D-013 | API contract    | 成功响应使用 `{ data, meta? }`，错误响应使用 `{ ok: false, error: { message, details? } }`                 | Zod 在 API 边界验证不可信输入；README 只保留人工可读摘要，OpenAPI 作为辅助入口                                      | `src/server/api/schemas.ts`、`src/server/api/app.ts`                 |

## 决策记录规则

- 新增记录必须说明问题、选择、放弃的替代方案、影响和验证入口。
- 只记录长期取舍。临时 bug、某一轮截图和一次发布结果写入测试或发布记录。
- 当前实现与决策冲突时，先在 [docs/plan.md](./plan.md) 或 issue 中记录差异，再决定修实现或修决策。
- 改变本表后按 [AGENTS.md](../AGENTS.md) 的文件影响矩阵检查 README、DESIGN、测试、风险和发布文档。
