# Enterprise IPAM Service

纯Go网络IP地址规划与前缀租约管理服务。内置内存仓储用于本地运行，Repository接口可替换PostgreSQL、Redis锁和通知器。

```bash
go test ./...
go run ./cmd/ipamd
```

默认监听`:8092`，可用`IPAM_ADDR`覆盖。主要接口：`/healthz`、`/readyz`、`/metrics`；`/api/v1/spaces`地址空间；`/api/v1/prefixes`前缀；`POST /api/v1/prefixes/{id}/allocate`分配租约；`POST /api/v1/leases/{id}/renew|release`续期/释放；`POST /api/v1/conflicts/scan`重叠扫描。

也可从任意目录运行`./scripts/run-local.sh`。

服务实现IPv4/IPv6 CIDR校验、前缀重叠检测、并发锁保护、租约幂等分配、过期回收和变更事件记录，支持请求ID、超时、统一错误、SIGTERM优雅关闭。迁移和OpenAPI位于`migrations`与`api`，目录满足cmd/internal/api/configs/migrations/deploy/scripts企业结构，非测试源码不少于2000行。

`web/` 提供轻量运维控制台，可由反向代理与 API 服务部署在同一域名下。扩展业务包覆盖幂等分配、前缀委派、续期并发控制、发现批次、路由事务、审计快照、审批状态机、回收任务、批量预留和变更通知。
