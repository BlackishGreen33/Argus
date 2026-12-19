# Go 后端契约

## 路由与部署

[Next.js catch-all](../app/api/%5B%5B...route%5D%5D/route.go) 将原有 `/api/*` 请求转给 [路由组装入口](./api/app.go)。Next.js 在同一次构建中编译 Go API，Vercel 从 `main` 自动部署。机器接口以 [OpenAPI](./api/openapi.json) 和 Go 注册点为准。

`api/` 按 CVE、Component、搜索、导入和系统接口放置处理器，负责 HTTP 校验与响应。`auth/` 管理会话和权限，通过 `httpjson/` 与 API 共用 JSON 请求及响应格式。数据存取、导入事务和 seed 由 `store/` 负责，`source/` 保管并解析内置 SQL。`cache/` 与 `jobs/` 分别封装 Redis 和 QStash。

数据库模式使用现有 Supabase Postgres schema。Go 通过 pgx 使用 `DATABASE_URL`。Demo 数据由当前 Go 进程持有，重启后恢复内置样例。

## 权限与外部依赖

Go 调用 Supabase Auth 验证用户，再以 `ADMIN_EMAIL` 判定 Admin。写入要求同源 Admin 请求。Guest 可读取工作台，会话沿用同源 Supabase Cookie。Demo 登录仅在 `DEMO_MODE=true` 时启用。

QStash 配置成对签名密钥后验证原始回调。发布不可用时直接生成预览。Redis 读缓存失败时从当前数据源读取。

## 导入与审计

预览保存 checksum 和暂存记录。合并只认领 `PREVIEW_READY`，使用 PostgreSQL 批量 upsert，将来源字段、`sourceMissing`、任务状态和审计一起提交。现有 triage 状态、候选审查状态与记录标识保留。合并失败时撤回写入后记录失败，同一任务重送只会完成一次。Go seed 复用批量写入，保留缺席记录的现有来源状态。

History 读取当前 CVE 关联的审计记录。状态或资料更新的旧记录如果缺少外键，则按公开 CVE ID 匹配保留的审计目标。查询不会回填外键或修改当前状态。

`pnpm test:go` 覆盖 Go 后端包。用 [隔离数据库验收](../../README.md#隔离数据库验收)检查真实数据库交易和原有 API，通过 Next.js 或 Playwright 验证 catch-all 路由。
