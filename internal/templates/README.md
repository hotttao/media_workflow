# 项目模板

[服务模板](server/) 和 [前端模板](ui/) 由 [new_server](../../harness/tools/new_server/) 和 [new_ui](../../harness/tools/new_ui/) 从工作区直接读取。修改模板后不用重编译生成器。原有服务、Web 和 UI SDK 均不参与复制。

## 在仓库根目录生成

```sh
make new-server demo_api PORT=8080
make new-ui ui_demo
```

也可单独运行 Go 工具，参数分别为服务目录名、应用名、端口和前端目录名。

```sh
go -C harness run ./tools/new_server demo_api demo-api 8080
go -C harness run ./tools/new_ui ui_demo
```

两组命令等价，选择一组即可。名称以小写字母开头，只用小写字母、数字和下划线。使用 Make 时应用名默认把下划线转成短横线，可传 `APP=demo-http` 覆盖。端口默认 `8080`，范围 `1025–65535`。需要 Go 1.26.3 或兼容版本，服务生成还需要 GNU Make、`hz` v0.9.8、`protoc` 和可用的 Go 依赖源或缓存。

生成器在临时目录完成 IDL 生成、测试和编译，使用 `GOWORK=off` 验证模块能独立构建。默认模式拒绝已有项目、同名 IDL、客户端、模型或部署文件。创建成功后，若仓库根存在 [go.work](../../go.work)，工具会执行 `go work use ./demo_api`。提交时将 workspace 变更和服务代码一起提交。

### 已有业务 IDL 的空骨架

当目录只有 `.hz`、文档、迁移或分层目录，且 `idl/<服务名>/` 已经有业务协议时，使用 `make new-server demo_api FROM_IDL=1 PORT=8080`。直接调用 Go 工具时，在目录名前加 `--from-idl`。该模式保留原文件，只新增 Go 入口、测试、生成代码和部署定义。宿主层注册 `GET /health`，不向业务 IDL 增加健康协议。已有 Go 源码或模块文件会阻止重复初始化。

服务初始化后更新协议用 `make hz-gen <服务名>`。[Hertz 模板](server/hertz.yaml) 让新生成的业务处理器在参数绑定通过后返回 HTTP 501，直到开发者补齐业务实现。重跑生成会保留同名处理器。

## 服务模板

| 模板来源 | 生成位置 |
|---|---|
| [service](server/service/) | `demo_api/` 下的 Go 模块、Hertz 启动入口、健康检查及测试、业务目录 |
| [idl](server/idl/) | `idl/demo_api/health.proto` |
| [deploy](server/deploy/) | `deploy/dockerfile.d/0002_services/NNNN_demo_api.Dockerfile`、专属忽略文件和 `deploy/docker-compose/docker-compose.demo_api.yml` |

生成器复用 [IDL 规则](../../deploy/idl.mk)，写入 `internal/hertz_gen/model/demo_api/`、`internal/hertz_gen/demo_api/` 及服务内路由。首次生成会同时写入缺少的公共注解包，遇到已存在但内容不同的共享模型时停止。以后 Make 通过服务目录的 `.hz` 和同名 IDL 目录识别服务。默认 Compose 仍只启动 Web 与 PostgreSQL。新服务的单独启动方式见生成目录的 README。用 `make build demo_api GO_IMAGE=<镜像>` 可以覆盖 Go 构建镜像。最终镜像通过 `/service -healthcheck` 探测本实例。[共享模块说明](../README.md) 介绍如何新增和引用公共包。

```sh
go -C demo_api test ./...
go -C demo_api run .
# 另开终端
curl http://127.0.0.1:8080/health
```

## 前端模板

使用与现有 Web 一致的 React、TypeScript、Vite 版本。生成时不安装依赖。进入生成目录使用 Node 24 运行 `npm ci`、`npm run build` 和 `npm run dev`。`npm ci` 安装本项目的 Biome，提交时按本项目配置检查暂存文件。升级依赖时同时更新包清单和锁文件。

## 维护模板

[共享生成逻辑](../../harness/tools/internal/scaffold/) 用 Go `text/template` 渲染 `.tmpl` 文件并去掉末尾的 `.tmpl`。其他文件按原始字节复制。服务模板变量为 `{{.Module}}`、`{{.App}}`、`{{.Port}}`、`{{.Image}}`、`{{.Dockerfile}}` 和 `{{.FromIDL}}`。前端使用 `{{.Name}}` 和 `{{.App}}`。新增普通源文件时直接加入相应模板目录，无需在 Go 工具内维护源码字符串。

在根目录运行 `go -C harness test -count=1 ./...`，再按[联调与验收指南](../../harness/contributing/e2e.md)验证生成结果。
