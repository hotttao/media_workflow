# Swagger / OpenAPI 与 Skill 文档

> 适用项目：所有基于 Hertz 的 Go 微服务
> 适用对象：负责维护 API 文档、IDL 注解、生成流程的 Coding Agent
> 核心目标：IDL 是 API 文档唯一源；openapi spec 从 IDL 生成；swagger-ui 内嵌公共库；skill 文档从 spec 生成

---

## 0. 设计分工

| 关注点 | 归属 | 说明 |
|--------|------|------|
| OpenAPI spec（各服务私有） | 各服务 | 由本服务 IDL 生成、embed 进本服务二进制 |
| swagger-ui 静态资源（公共） | `internal/hertz_infra/serverhertz/swaggerui` | go:embed 内嵌，所有服务复用 |
| swagger-gen | 根 Makefile 引入 [deploy/idl.mk](../../deploy/idl.mk) | 按指定服务或全部服务生成 OpenAPI |
| UI 资源与 Skill 文档 | 按需接入 | 当前根命令只生成 OpenAPI |

swagger 不挂在 `serverhertz.ServerSuite`——因为 spec 各服务私有，suite 是公共库无法预知。
各服务在自己的 router 层（`customizedRegister`）注册 `/swagger/*any` + `/openapi.yaml`。

---

## 1. IDL 注解（前提）

每个 RPC 需要**两条** HTTP 注解（详见 [idl.md](idl.md) §2）：

| 工具 | 注解 | 作用 |
|------|------|------|
| `hz`（路由生成） | `option (api.get) = "/hello";` | 驱动 `hz update` 生成路由 |
| `protoc-gen-openapi`（文档） | `option (google.api.http) = { get: "/hello" };` | 驱动 `swagger-gen` 生成 OpenAPI |

**两条都必须写**。只写 `api.*` → openapi 文档 paths 为空；只写 `google.api.http` → 路由不生成。

测试专用 service（如 `test.proto`）不挂 `google.api.http`，并被 `swagger-gen` 排除，避免污染正式文档。

---

## 2. 从仓库根目录生成

```bash
make swagger-gen identity   # 生成 identity/swagger/openapi.yaml
make swagger-gen            # 逐个生成全部服务的文档
```

### swagger-gen

- 工具：`protoc-gen-openapi`（gnostic），`go install github.com/google/gnostic/cmd/protoc-gen-openapi@latest`
- 输入：本服务正式 service proto（排除 test.proto）
- 产物：`<app>/swagger/openapi.yaml`（OpenAPI v3）
- 约定：proto 用 `--openapi_opt=naming=proto`，字段名保持 proto 原名

### 可选的 Skill 文档生成

- 工具：`openapi-to-skills`（系统安装）
- 输入：`<app>/swagger/openapi.yaml`
- 产物：`skills/<服务名>/`（单层：`SKILL.md` + `references/`，name = 服务名）
- 别人拿到 `skills/` 目录即可按服务名找到对应接口 skill，指导如何调用 API
- `openapi-to-skills` 会在 `-o` 目录下再建一层 `--name` 子目录，故 `-o` 指向 `skills/`、`--name` 用服务名，产出正好 `skills/<服务名>/`（单层）
- `--groupBy=path` 按 path 分组

---

## 3. 服务实现时的集成示例（router 层）

spec 由服务自己 embed + 注册。在 hz 生成的 `customizedRegister`（`router.go`，非 DO NOT EDIT）里：

```go
import (
	_ "embed"
	"media_infra/internal/hertz_infra/serverhertz/swaggerui"
)

//go:embed swagger/openapi.yaml
var openapiSpec []byte

func customizedRegister(r *server.Hertz) {
	// ... 业务路由 ...

	// GET /swagger/*any → 公共 swaggerui 包内嵌的 swagger-ui 静态资源
	r.GET("/swagger/*any", swaggerui.StaticHandler("/swagger"))
	// GET /openapi.yaml → 本服务 embed 的 OpenAPI spec
	r.GET("/openapi.yaml", func(ctx context.Context, c *app.RequestContext) {
		c.Header("Content-Type", "application/x-yaml")
		c.Write(openapiSpec)
	})
}
```

- `swagger/openapi.yaml` 是生成产物，但需随源码提交（go:embed 要求 build 时存在；重新生成后提交）。
- `swagger-initializer.js` 的 spec url 已被 `swagger-ui-fetch` 改为 `/openapi.yaml`。

---

## 4. 公共 swagger-ui 资源

后续接入时，将 swagger-ui-dist 所需静态文件放到 `internal/hertz_infra/serverhertz/swaggerui/dist/`，由公共库 embed，向每个服务提供静态资源处理器。升级 UI 资源与重新生成接口文档分开处理。

## 5. 何时重跑

| 场景 | 动作 |
|------|------|
| IDL 新增或变更 RPC | 执行 `make swagger-gen <app>`，复核 spec。启用 Skill 文档时同步更新 |
| 升级 swagger-ui 版本 | 在公共库中显式更新和验证静态文件 |
| 新服务接入 Swagger | 接入根目录的服务清单，生成文档并在服务中注册路由 |
