# 架构

本文档定义基于 Hertz 的 Go web 服务的架构规则。

## Coding Agent 工作流

设计、实现和评审业务行为前先读[程序设计规范](program-design.md)。先查已有机制、配置和测试，说明这次变化能否用现有机制表达。新增同类实例应只改配置。确需扩展时，指出现有机制缺少的能力，保留统一执行路径，补充机制测试。

涉及 MCP 目录、工具或调用时先读 [MCP 工具设计规范](mcp.md)。涉及错误返回、日志、重试、降级和后台任务时先读 [Go 错误与日志规范](logging.md)。评审时按两份规范检查失败路径与兼容性。

修改本项目时，Coding Agent 必须遵循如下流程：

1. 先阅读本架构文档，识别变更类型：API / IDL、handler、业务规则、用例、workflow、数据库 schema、repository / DAL、config。
2. 按本文档"DDD 目录结构"与"依赖与 import 规则"两节，把代码放到对应位置。
3. 不要移动 Hertz 生成文件（`internal/hertz_gen/**`、`router_gen.go`、`biz/router/<service>/<service>.go`、`biz/router/register.go`、`biz/dal/query/**`）。
4. 不要手工编辑生成的 router / model / query 文件，除非本文档"生成代码修改权限矩阵"明确标注为 🟡 谨慎修改。
5. IDL 变更后用项目脚本重新生成 Hertz 代码：`make hz-gen <app>`。
6. API 文档变更时，更新 `idl/<app>/*.proto` 的 `google.api.http` 与 `api.*` 双重注解，再运行 `make swagger-gen <app>`。
7. 数据库 schema 变更时，先添加或更新 `migrations/` 迁移，执行迁移，再按需重新生成 GORM Gen 代码（详见「biz/dal — 数据库 Migration」）。
8. 保持 handler 轻薄：请求绑定 → 转 Command → 调 `service` / `workflow` → 响应映射。
9. `service` 与 `policy` 远离 Hertz、生成 DTO 与具体基础设施（`internal/hertz_infra/**` 是唯一 import 入口）。
10. 完成前运行项目检查：
    - `gofmt -l .`
    - `go test ./...`
    - 在仓库根运行 `harness/pre-commit` 检查暂存版本
11. 如果某条规则确实无法遵守，必须在最终回复中解释原因，不允许默默绕过架构。

---

## 程序设计约束

- **机制与策略分离。** 代码实现稳定的控制流程，配置声明适用对象和参数。禁止在通用流程里按模型名、租户 ID 等具体实例追加特例。分支应表达能力、领域规则、状态转换或错误语义。
- **控制面与数据面分离。** 控制面校验声明、生成规则，数据面按规则处理请求。两者可在同一进程内实现，沿用现有分层与服务边界。
- **按业务约束选择一致性。** 本地原子变更使用事务。对允许延迟、可观测且可能偏离目标的资源，优先用声明式目标、状态机和幂等调和。一次性操作须保留执行标识和回执，结果未知时先核实。

具体取舍见[模型输出处理示例](program-design.md#为模型选择输出处理方式)和[调和与恢复](program-design.md#调和与恢复)。

---

## 目录结构

### 仓库级 SDK 与共享包

- [pkg](../../pkg/README.md) 保存对外 SDK 与扩展契约。[pkg/ui-sdk](../../pkg/ui-sdk/) 与 [web](../../web/) 沿用原版实现，`internal/ui-sdk` 是兼容路径。新增前端使用独立的 [UI 模板](../../internal/templates/ui/)，不复制现有 Web。
- 服务端 SDK 预留在 `pkg/server-sdk/`。对外只暴露 SDK 自有类型和公开协议，不导入其他服务的 `biz/`，不直接操作平台数据库，不将服务端密钥或内部凭证传给浏览器。Go SDK 如需使用生成的客户端，在 `biz/shared/client/` 内完成适配。工作流依赖调用方声明的接口。
- 仓库内部共享实现放在 [internal](../../internal/README.md)。单个服务的下游客户端在本服务的 `biz/shared/client/` 装配。跨服务传递 ID 和公开契约，避免依赖对方的实现。
- SDK 变更需要验证公共导出、协议兼容性和包内测试。Go 的 `archcheck` 只检查 Go 依赖，Web 和 UI SDK 还需独立构建验证。

### Hertz Base

新项目用 `make new-server demo_api PORT=8080` 创建，详见[项目模板](../../internal/templates/README.md)。工具自动将新服务加入根 [go.work](../../go.work)。Go 模块路径统一使用 `media_infra` 前缀。各服务的 `go.mod` 同时通过 `require` 和相对路径 `replace` 引入[内部共享模块](../../internal/README.md)，保证关闭 workspace 时仍可独立编译。

```text
internal/
├── hertz_gen/                     # 共享模型和客户端，独立模块
├── hertz_infra/serverhertz/       # HTTP 启动和健康探测
└── templates/                     # 服务与前端项目模板
idl/demo_api/health.proto
demo_api/
├── .hz
├── go.mod
├── main.go
├── main_test.go
├── migrations/
└── biz/
    ├── handler/health/
    └── router/
```

服务模板提供健康检查和最小运行入口。数据库、共享配置和服务治理按实际需求接入。镜像和 Compose 定义遵循[仓库规范](repository.md)。

---

#### 术语约定

| 占位符 | 含义 | 示例 |
|--------|------|------|
| `<app>` | 微服务名（go module / proto package / IDL 一级目录） | `identity` |
| `<service>` | 协议文件名和 `go_package` 最后一段，亦为 handler/router 子目录名 | `user` |

> IDL 约定：`option go_package = "<app>/<service>";`

---

#### 通用映射规则

```text
idl/<app>/<file>.proto
  option go_package = "<app>/<service>";
        │
        ├── hz model  ──→ internal/hertz_gen/model/<app>/<service>/<file>.pb.go        🔴 共享 API DTO
        ├── hz client ──→ internal/hertz_gen/<app>/<service>_service/<service>_service.go                 🔴 调用服务的 client stub
        │                 internal/hertz_gen/<app>/<service>_service/hertz_client.go                      🔴
        └── hz update ──→ <app>/biz/handler/<service>/<service>_service.go    🟡 handler 骨架
                          <app>/biz/router/<service>/<service>.go             🔴 路由注册
                          <app>/biz/router/<service>/middleware.go             🟡 中间件 hook
                          <app>/biz/router/register.go                         🔴 路由聚合
```

#### 生成代码修改权限矩阵

| 文件 / 目录 | 来源 | 修改权限 | 说明 |
|------------|------|----------|------|
| `internal/hertz_gen/model/<app>/<service>/**` | `hz model` / `hz update` | 🔴 禁止 | API DTO，IDL 变更 → 重新生成 |
| `internal/hertz_gen/<app>/<service>_service/<service>_service.go` | `hz client` | 🔴 禁止 | 下游 client stub |
| `internal/hertz_gen/<app>/<service>_service/hertz_client.go` | `hz client` | 🔴 禁止 | client 聚合入口 |
| `<app>/biz/router/<service>/<service>.go` | `hz update` | 🔴 禁止 | 路由注册，每次 `hz update` 覆盖 |
| `<app>/biz/router/register.go` | `hz update` | 🔴 禁止 | 路由聚合入口 |
| `<app>/router_gen.go` | `hz new` | 🔴 禁止 | 生成器入口（除非项目 own 模板） |
| `<app>/biz/dal/query/**` | GORM Gen | 🔴 禁止 | 查询代码，schema 变更 → 重新生成 |
| `<app>/main.go` | `hz new` 骨架 | 🟡 谨慎 | 只允许初始化 / wiring，禁止业务逻辑 |
| `<app>/router.go` | `hz new` 骨架 | 🟡 谨慎 | 只允许非 IDL 自定义路由（健康检查、Swagger UI） |
| `<app>/biz/router/<service>/middleware.go` | `hz update` 扩展点 | 🟡 谨慎 | 路由组中间件，禁止动路由注册逻辑 |
| `<app>/biz/handler/<service>/<service>_service.go` | `hz update` 骨架 | 🟡 谨慎 | 仅填充函数体，保持轻薄；签名禁动 |
| `<app>/biz/middleware/**` | 手写 | 🟢 可改 | 全局中间件 |

#### 修改流程速查

| 想要的变更 | 正确路径 | 错误路径 |
|-----------|----------|----------|
| 新增 / 修改 HTTP 端点 | 改 `idl/<app>/<file>.proto` → `make hz-gen <app>` → `make swagger-gen <app>` | ❌ 直接编辑 `<app>/biz/router/<service>/*.go` |
| 修改下游 `<app>` 的 client 接口 | 改下游 IDL → `make hz-client <app>` | ❌ 直接编辑 `internal/hertz_gen/<app>/<service>_service/*.go` |
| 修改 API 请求 / 响应字段 | 改 IDL message → `make hz-model <app>` | ❌ 直接编辑 `internal/hertz_gen/model/<app>/<service>/*.pb.go` |
| 修改数据库查询 | 改 `<app>/biz/dal/model` 或迁移 → 重新跑 GORM Gen | ❌ 直接编辑 `<app>/biz/dal/query/**` |
| 实现 handler 业务逻辑 | 编辑 `<app>/biz/handler/<service>/<service>_service.go` 函数体（保持轻薄，调用 service 层） | ❌ 在 handler 写 SQL / 复杂规则 |
| 添加路由组中间件 | 编辑 `<app>/biz/router/<service>/middleware.go` | ❌ 编辑 `<app>/biz/router/<service>/<service>.go` |

### DDD
基于 DDD 易变性的分解：按"为何变化"组织代码，而非主要按业务实体。扩展后的 `<app>/biz` 目录结构如下:

```text
<app>/biz/
├── dal             # 数据访问层（DB / GORM / GORM Gen 唯一收口）
├── domain          # 稳定业务核心（实体、值对象、仓库接口）
├── handler         # Hertz HTTP handler（hz 生成骨架）
├── middleware      # 全局 Hertz middleware（手写）
├── policy          # 易变业务规则（纯决策逻辑）
├── router          # Hertz 路由注册（hz 生成）
├── service         # 用例 service（编排单 domain）
├── shared          # 稳定的应用级工具
└── workflow        # 跨 domain 业务流程编排
```

---

#### `biz/dal` — 数据访问层

数据库访问唯一收口。

```text
biz/dal/
├── db.go                # 数据库初始化（NewDB：gorm.Open）
├── migrate.go           # 启动期迁移（os.DirFS 读 migrations/ + golang-migrate Up）
├── transaction.go       # 事务抽象（TxRunner + ctx 传递 tx）
├── model/               # GORM / GORM Gen 行模型
├── query/               # 🔴 GORM Gen 生成的查询代码
└── repo/                # domain 仓库接口的实现
```

| 子目录 / 文件 | 职责 | 修改权限 |
|--------|------|----------|
| `db.go` | 连接初始化 | 🟢 手写 |
| `migrate.go` | 启动期迁移 | 🟢 手写 |
| `transaction.go` | 事务封装 | 🟢 手写 |
| `model/` | DB 行模型，承载 GORM tag | 🟢 手写 |
| `query/` | GORM Gen 生成的类型安全查询 | 🔴 禁改，schema 变更 → 重新生成 |
| `repo/` | 实现 `domain/<feature>` 中定义的仓库接口 repository；唯一可 import `dal/query` 的位置 | 🟢 手写 |

**职责边界**：
- `repo` 把 DB 行模型转为 domain 对象，禁止把 GORM 行模型泄漏给上层
- 业务规则禁止下沉到 repository 实现

##### 数据库 Migration

- **工具**：`golang-migrate/migrate`，SQL-first（纯 `.up.sql` / `.down.sql`），版本表 `schema_migrations`。
- **位置**：`<app>/migrations/`（项目根目录，🟢 手写）。
- **加载方式**：运行时从磁盘读取（不 embed）。`dal.Migrate(dir, cfg)` 用 `os.DirFS(dir)` + iofs source 读 `.sql`；故部署时需带上 `migrations/` 目录，或 prod 用 `migrate` CLI 单独跑（`migrate_on_start=false`）。
- **启动期执行**：`main.go` 在 `dal.NewDB` 之后、`NewServerSuite` 之前调 `dal.Migrate("migrations", cfg)`——幂等（已最新则 no-op，落后则执行到最新）。由 `database.migrate_on_start` 门控（local/dev 默认 true，prod 可关由运维单独跑 `migrate` CLI）。
- **独立连接**：`dal.Migrate` 按 `cfg.dsn` 新建独立 `*sql.DB` 执行迁移，不碰业务 `*gorm.DB`——golang-migrate 的 `m.Close()` 会关闭其驱动，复用 gorm 连接会导致业务连接被关。
- **与 GORM Gen 的关系**：schema 变更流程 = 先加 migration SQL → 执行迁移 → 重跑 GORM Gen（`<app>/tools/gormgen`）。migration 定义 schema，GORM Gen 生成查询，二者各司其职。
- **禁止**：用 GORM AutoMigrate 替代版本化迁移（仅适合原型，无版本/回滚/历史）。

如需 GORM Gen，在服务自己的 `tools/gormgen/` 中使用 PostgreSQL 连接，列出本服务的 `biz/dal/model` 类型并生成 `biz/dal/query`。按需配置 `gen.WithDefaultQuery` 和 `gen.WithQueryInterface`，生成代码禁止手改。Harness 不导入业务模型。

##### 事务（TxRunner + ctx 传递）

事务由用例决定开启边界，由 DAL 实现执行；通过 `context.Context` 隐式传递 tx，`*gorm.DB` 不泄漏给上层。service / workflow 在消费侧声明最小 `TxRunner` 接口，不能为了引用事务接口而 import `biz/dal`。初始化代码调用 `dal.NewTxRunner(db)` 并注入；Go 的结构化接口无需 DAL 反向依赖 service / workflow。

```go
// service/<domain>/service.go 或 workflow/<flow>：消费侧接口
type TxRunner interface {
    // RunInTx 在一个 DB 事务内执行 fn；fn 返回 error 回滚，nil 提交。
    // tx 经 ctx 向下传递，repo 用 dal.FromContext(ctx, db) 取连接。
    RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// dal/transaction.go：实现事务、将 tx 放入 ctx。
// dal/repo 取连接：ctx 带 tx 用 tx，否则用默认 *gorm.DB（非事务读）。
func FromContext(ctx context.Context, db *gorm.DB) *gorm.DB
```

**事务开启点（统一规则）**：

| 场景 | 开启位置 | 说明 |
|------|---------|------|
| 单 domain 用例 | `service/<domain>` 顶部 `RunInTx` | service 编排单聚合的状态变更 |
| 跨 domain 用例 | `workflow/<flow>` 顶部 `RunInTx` | workflow 是跨 domain 协调唯一合法入口 |
| service 内部方法 / repo | **不开事务**，只透传 ctx | 永远 `dal.FromContext(ctx, db)` 取连接 |

**跨 domain 事务模式**（以「点赞」为例：like domain 插入点赞记录 + counter domain 帖子点赞数 +1，同事务保证一致性）：

```go
// workflow/like_flow.go —— 持有 TxRunner，编排两个 domain 的 service
// 点赞 = 记录点赞关系（like）+ 帖子点赞数 +1（counter），二者须同事务，
// 避免「记了点赞但计数没涨」的不一致。
func (f *LikeFlow) Like(ctx context.Context, userID, postID string) error {
    return f.tx.RunInTx(ctx, func(txCtx context.Context) error {
        if err := f.likeSvc.Like(txCtx, userID, postID); err != nil {
            return err                  // 自动回滚
        }
        return f.counterSvc.IncrLikes(txCtx, postID)  // 任一失败整体回滚
    })
}

// service/like/service.go —— 不开事务，用传入 ctx
func (s *LikeService) Like(ctx context.Context, userID, postID string) error {
    return s.repo.Save(ctx, &Like{UserID: userID, PostID: postID})
}

// dal/repo/like/like.go —— 从 ctx 取连接（自动加入上层事务）
func (r *LikeRepo) Save(ctx context.Context, l *Like) error {
    db := dal.FromContext(ctx, r.db)
    return db.Create(l).Error
}

// service/counter/service.go —— 同样不开事务，透传 ctx
func (s *CounterService) IncrLikes(ctx context.Context, postID string) error {
    return r.repo.Incr(ctx, postID, "likes")
}
```

**规则**：
- `service/like` 不可 import `service/counter`（同层隔离）；跨 domain 一律经 workflow 持有 `TxRunner` 编排。
- `domain` / `policy` 不持有 `TxRunner`，不感知事务。
- `repo` 永远从 ctx 取连接，自身不开事务——这样无论上层是否在事务内，repo 行为一致。
- 跨系统流程（外部副作用）不在持有 DB 事务时调用外部系统，用 saga / outbox（见 workflow 节）。

---

#### `biz/domain` — 稳定业务核心

按 domain 子包组织的实体、值对象、domain 错误、domain 事件、仓库接口、稳定不变量。

```text
biz/domain/
├── shared/              # domain 安全的共享基础类型（ID、错误码、值对象）
├── <domain-a>/          # domain-a 实体、值对象、仓库接口
└── <domain-b>/          # domain-b 实体、值对象、仓库接口
```

#### `biz/middleware` — 全局 Hertz middleware

手写的全局中间件：auth token 解析、request id、日志、tracing、CORS、recovery、限流。

**职责**：提取技术上下文（request id、trace id、auth subject、tenant id），通过 `context.Context` 向后传递。

**不允许**：评估复杂业务权限（属于 `policy`）。

> 路由组级中间件应放在 `biz/router/<service>/middleware.go`，而非此处。

---

#### `biz/policy` — 易变业务规则

按 domain 组织的纯决策逻辑：权限决策、定价/折扣、订单取消、发布、注册等规则。

```text
biz/policy/
└── <domain>/
    └── policy.go
```

**职责**：接收 service 加载好的事实，返回决策结果。

**不允许**：自己加载数据（不查 DB / Redis / 外部 API）。

**协作模式**：`service 加载数据 → policy.CanXxx(...) → service 根据决策落地副作用`。

---


#### `biz/service` — 用例 service

按 domain 组织的用例编排，是 handler 与 domain / dal 之间的桥梁。

```text
biz/service/
├── command.go                    # 共享 command 类型（可选）
└── <domain>/
    ├── command.go                # 用例输入
    └── service.go                # 用例实现
```

**职责**：
- 接收 command（不收生成 DTO）
- 调用 domain 仓库接口完成持久化
- 为单个用例控制事务
- 通过可观测性接口记录业务事件

**协作边界**：跨 domain 编排归 `workflow`，service 只负责单 domain 的用例。

---

#### `biz/shared` — 稳定的应用级工具

应用层稳定通用类型：分页、Clock 接口、ID 生成器、可复用辅助类型。

包含 `client/` 子目录：业务级下游 client 实例装配层（`clients.go` 声明全局变量、`init.go` / `init_<downstream_app>.go` 初始化），消费 `internal/hertz_infra/clienthertz` 的治理能力。详见 [`contributing/client.md`](client.md) `7。

**命名规则**：用具体名字（`clock.go` / `id.go` / `pagination.go`），禁止 `utils.go` / `common.go` / `helper.go`。

---

#### `biz/workflow` — 跨 domain 业务流程编排

```text
biz/workflow/
├── <flow_a>_flow.go
└── <flow_b>_flow.go
```

**适用场景**：一个特性需协调多个 service / policy / 外部 client / 副作用 / 补偿步骤。

**职责**：
- 协调多个 domain service 与 policy
- 协调副作用
- 为更大的本地数据库流程控制事务
- 跨系统流程使用 saga / outbox / 事件模式

**事务推荐模式**：
1. 仅在本地状态变更周围开事务
2. 尽量在外部副作用前先 commit
3. 跨系统补偿用 outbox / event / saga

**禁止**：在调用外部系统时仍持有数据库事务。


#### Service vs Workflow 职责边界

文档里最容易混淆的颗粒度，单独拉通：

| 维度 | `service` | `workflow` |
|------|-----------|-----------|
| 粒度 | **单用例**（一个 Command） | **业务流程**（多个用例 / 多个步骤） |
| Domain 范围 | 单 domain（单聚合根的状态变更） | 跨多个 domain |
| 事务 | 单个本地数据库事务 | 多事务 / saga / outbox / 事件驱动 |
| 副作用 | 仅本地数据库写 | 可发外部调用、发事件、触发补偿 |
| 时间维度 | 同步、短 | 可异步、可长流程 |
| 失败处理 | 事务回滚 | 显式补偿（saga 反向操作） |
| 调用对象 | domain 仓库接口 + 同 domain policy | 多个 service + 多个 policy + 外部 client |
| 同层隔离 | `service/<a>` 不可 import `service/<b>` | workflow 是跨 domain 协调的唯一合法入口 |

判别原则：

- 这件事**单事务**就能做完 → `service`
- 这件事需要**跨 domain 协调**或**跨系统补偿** → `workflow`
- service 内**绝不**调用其它 domain 的 service；要跨 domain 必须由 workflow 编排


## 依赖与 import 规则

### Layer Overview

```
handler     接入层：API DTO ↔ Command 翻译，调用 service / workflow
workflow    流程编排：跨 domain / 跨系统的业务流程，处理副作用与补偿
service     应用服务：单用例、单事务，处理一个聚合的状态变更
policy      易变业务规则（纯决策、无副作用）
domain      稳定业务核心（实体 / 值对象 / 仓库接口 / domain 事件 / 不变量）
dal         数据访问：repo 实现 domain 仓库接口
shared      跨 domain 应用工具（分页 / Clock / ID 生成器，与业务无关）
model       生成 API DTO（internal/hertz_gen/model）
```

**Design goal**：每条 import 都有据可循——稳定核心绝缘、易变规则隔离、生成代码不入业务。

### Dependency Rules

#### 允许方向

```text
handler   → service / workflow / model / shared
workflow  → 多个 domain 的 service / policy / domain / shared
service   → domain / policy / shared
policy    → domain / shared
dal       → domain / shared
shared    → 标准库（不依赖任何业务层）
```

#### 禁止方向

```text
domain   ─X→ model / handler / dal / shared
policy   ─X→ model / handler / dal / 其它 policy domain 包
service  ─X→ model / handler / 具体 dal / dal query / dal model / 其它 service domain 包
handler  ─X→ 其它 handler service 包 / dal / dal query / dal model
workflow ─X→ handler / model / 原始 SQL / dal query / dal model
dal      ─X→ handler / model / service / workflow
shared   ─X→ domain / policy / service / workflow / dal / handler（不允许反向依赖任何业务层；仅 shared/client 可使用生成协议 model）
```

#### Rules of Thumb

- 任何文件 import `biz/dal/query` 或 `biz/dal/model` → 必须位于 `biz/dal/repo` 或 `biz/dal` 初始化代码
- 任何文件 import `internal/hertz_gen/model/**`（API DTO）→ 仅入口 `biz/handler/**` 与出站适配器 `biz/shared/client/**` 允许；出站 DTO 必须在适配器内转换，不得泄漏到 workflow / service / domain
- 任何文件 import `internal/hertz_gen/<app>/**`（下游 client stub）→ 仅 `<app>/biz/shared/client/` 允许（实例装配层）；`internal/hertz_infra/clienthertz/` 只提供治理能力，不 import client stub
- `domain` 不出现 JSON / query / form / ORM tag；不依赖日志、配置、框架
- `policy` 不查 DB / Redis / 外部 API；只接收 service 加载好的事实做决策

### 同层隔离

**规则**：同一层级内的子包**不可相互 import**，适用范围:

| 层 | 路径模板 | 强制级别 |
|----|---------|---------|
| domain | `biz/domain/` | 🔴 强制 |
| service | `biz/service/` | 🔴 强制 |
| policy | `biz/policy/` | 🔴 强制 |
| handler | `biz/handler/` | 🔴 强制  |

#### 禁止的横向依赖

```text
biz/domain/<a>   ─X→ biz/domain/<b>
biz/service/<a>  ─X→ biz/service/<b>
biz/policy/<a>   ─X→ biz/policy/<b>
biz/handler/<a>  ─X→ biz/handler/<b>
```

#### 跨 domain 协调的合法路径

跨 domain 不可在同层直接 import，必须**上提一层**由更高层编排。合法的编排入口有**两条**：

| 编排入口 | 适用场景 | 可协调对象 |
|---------|---------|-----------|
| `biz/workflow/<flow>` | 跨 domain 业务流程（多事务、跨系统、需补偿） | 多个 `service/<domain>` + 多个 `policy/<domain>` + 外部 client |
| `biz/service/<service>` | 单 domain 用例内需读取另一 domain 的数据（单事务内） | 通过稳定接口调用另一 domain 的查询能力，**不持有对方聚合** |

### 模型边界

四类模型按变化原因物理隔离：

| 模型类型 | 位置 | 变化原因 |
|---------|------|---------|
| API DTO / 生成模型 | `internal/hertz_gen/model/<app>/<service>/` | IDL、HTTP 请求/响应字段、tag |
| Command | `biz/service/<domain>/command.go` | 用例输入语义变化 |
| Domain Model | `biz/domain/<domain>/` | 核心业务概念变化 |
| DB 行 / Query 模型 | `biz/dal/model/` / `biz/dal/query/` | 数据库 schema、SQL、ORM 变化 |

转换链路：

```text
API DTO   ──(handler 翻译)──→  Command   ──(service 调用)──→  Domain Model
Domain Model  ──(dal/repo 翻译)──→  DB 行模型
```

### 提交前检查

新克隆在根目录执行一次 `git config --local core.hooksPath harness`。已有自定义钩子时，改为从原入口调用 [harness/pre-commit](../pre-commit)。需要 Python 3、相应模块的 Go 工具链，检查 Web 前运行 `make web-install`。根目录的 `biome.base.json` 沿用 `agent-platform@21a7476` 的配置。

钩子从 Git 暂存区导出临时副本，逐个检查本次涉及的项目。完整暂存的文件通过检查后自动写回格式化结果。部分暂存时，若暂存版本需要格式化，钩子会停止，保留原暂存内容和本地修改。可以先在根目录运行 `harness/pre-commit` 复查。

- 改动的 Go 文件执行 gofmt。按最近的 `go.mod` 定位模块并执行 `go test ./...`。含 `biz/` 的服务执行分层检查和重新导出检查。本机已安装 `staticcheck` 或 `deadcode` 时还会执行相应检查。提交时不自动下载这些工具。
- 修改 Harness 的 Go 文件或 `internal/templates/` 时，在暂存副本运行 Harness 模块的 `go test ./...`。若 `internal/hertz_gen` 只包含模块定义，先校验模块路径，生成代码后再运行包测试。
- 原版 Web 和新建前端的 JS、TS 和 JSON 使用各自的 Biome 配置和本地依赖，跳过 npm 锁文件。Python 文件做语法检查。

---

## 配置加载层

以下为引入共享配置模块后的设计约束。当前最小服务模板使用 `SERVER_ADDR`，不要求预先部署配置中心。

配置加载是跨服务共享的基础设施能力，收口在 `internal/hertz_infra/config/`。

### 模块定位

`internal/hertz_infra/config` 是独立 module（同 `internal/hertz_infra`），所有 hertz 微服务共享。它只依赖 `yaml.v3` + `fsnotify` + `godotenv` + `protojson`，**不依赖 Consul SDK**——Consul KV 源实现放在 `internal/hertz_infra/serverhertz/consul_kv.go`，通过 `Source` 接口解耦。

### Source 接口与 Loader

所有配置源（文件 / Consul KV / 未来 Nacos）实现统一接口，Loader 只依赖这一个抽象：

```go
type Source interface {
    Get() (map[string]any, error)
    Watch(onChange func()) error
    Close() error
    Priority() int                        // 数值低先合并，高优先级覆盖低优先级
}
```

- `file_source.go`：`priority=10`，`fsnotify` 监听 + 200ms 去抖；
- `serverhertz/consul_kv.go`：`priority=20`，Consul KV blocking-query 模式。

Loader 管理多个 Source，统一 reload + 通知订阅者：

```go
func NewLoader() (*Loader, error)                  // .env + APP_ENV → conf/<env>.yaml
func NewLoaderFromPath(path string) (*Loader, error)
func (l *Loader) Current() *Config                  // 当前合并后的配置快照
func (l *Loader) Attach(src Source) error           // 挂载额外源（nil 无操作）
func (l *Loader) Watch() error                      // 统一启动所有 source 的 watch
func (l *Loader) Subscribe(handler func(*Config))   // 注册配置变更回调
func (l *Loader) Close()                            // 统一 Close（必须 defer 调用）
```

### 加载链

```text
.env (godotenv)
  → APP_ENV
  → conf/<env>.yaml
  → expandEnv (shell ${VAR:-default}，isEnvName 过滤模板变量)
  → yaml.v3 unmarshal → map[string]any
  → [可选] Consul KV JSON deep-merge（按 priority 升序合并）
  → json.Marshal → protojson.Unmarshal → *configpb.Config
  → fsnotify / Consul KV blocking-query 触发 reload
  → 通知 Subscribe 回调
```

### 配置订阅职责切分

| 订阅方 | 订阅方式 | 原因 |
|---|---|---|
| ServerSuite 启动期固化能力（server options / middleware chain / registry） | 不订阅，一次性消费 `loader.Current()` | Hertz server 启动后不可变 |
| 可热更新能力组件（限流规则 / 熔断规则） | 在 `NewServerSuite` 内部 `loader.Subscribe` 自行订阅 | 组件自己最清楚哪些字段能热加载 |

`ServerSuite` 持有 `*config.Loader` 不持有 cfg 快照——`NewServerSuite(loader)` 收 loader 不收 cfg。

### 依赖与 import 规则

**允许**：
- `internal/hertz_infra/config` import `yaml.v3` / `fsnotify` / `godotenv` / `protojson`；
- `internal/hertz_infra/serverhertz/consul_kv.go` import `consul/api`（实现 `config.Source` 接口）；
- 业务层 `import config "media_infra/internal/hertz_infra/config"` 订阅配置。


### 配置 proto 与 YAML

配置结构由 `idl/config/config.proto` 定义，`protoc` 生成 `internal/hertz_gen/config/config.pb.go`。后端类型由 proto message 名锁定（`ConsulKVConfig`），不用字符串字段区分。YAML 顶级块与 proto message 一一对应：

```yaml
consul_kv:              # 对应 ConsulKVConfig
  enabled: ${CONSUL_KV_ENABLED:-false}
  address: ${CONSUL_KV_ADDR:-127.0.0.1:8500}
  data_id: ${CONSUL_KV_DATA_ID:-demo-api/config}
```

`consul:`（服务注册）、`consul_discovery:`（客户端发现）、`consul_kv:`（配置中心）三块物理隔离，不混字段。

## 非 HTTP Worker 的适用说明

Worker 由所属业务服务维护，沿用该服务的 Domain、Service 和 Workflow 分层。Worker 入口解析参数、构造命令、调用用例并回报执行结果。调度与业务执行的分工见[调度决策](../../docs/ddd/adr/0003-scheduling.md)。
