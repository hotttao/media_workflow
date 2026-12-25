# 联调与验收

在仓库根执行。各项检查覆盖不同阶段，报告结果时注明实际使用的服务、数据和入口。

## 协议与生成代码

```sh
go -C harness test ./...
go -C harness run ./tools/archcheck -strict-idl
python3 harness/tools/check_service_contracts.py
```

协议检查核对 [IDL](../../idl/README.md)、表归属、迁移配对和服务内外键。对照原版行为时还要提供原版 OpenAPI 和结构快照。静态检查无法验证运行时鉴权、状态码和流式事件。

在临时工作副本中执行 `make idl` 和 `go -C internal/hertz_gen test ./...` 验证全量模型和客户端。`make hz-gen identity`、`make swagger-gen identity` 用于检查单个服务的路由与 OpenAPI。已有业务 handler 应在生成后检查变更。

## 已初始化的 Go 服务

在根目录运行 `go test -race $(go list -m -f '{{.Dir}}/...')` 和 `go vet $(go list -m -f '{{.Dir}}/...')` 检查整个工作区。下面用 identity 验证独立模块构建与容器启动，其他服务见[端口清单](../../README.md)。

```sh
GOWORK=off go -C identity test ./...
make build identity
make up identity
make smoke identity
curl -fsS http://127.0.0.1:18084/health
make down identity
```

确认 `GET /health` 返回 HTTP 200 和 `{"status":"ok"}`。未实现的处理器绑定请求后返回 HTTP 501。日后应按各对象的实际契约验证业务行为。交付前在临时副本运行 `make hz-gen`，核对已提交的生成代码、手写处理器及共享依赖。

## 新项目模板

在同一临时副本中，按[模板说明](../../internal/templates/README.md)创建未使用过的名称。下列操作只写入该副本。

```sh
make new-server demo_api PORT=18099
make hz-gen demo_api
go -C demo_api test ./...
make new-ui ui_demo
(cd ui_demo && npm ci && npm run build)
```

- 确认 `go.work` 只新增一个 `./demo_api`。服务在 `go -C demo_api run .` 启动后，`GET /health` 应返回 HTTP 200 和 `{"status":"ok"}`。重跑 IDL 生成应保留健康检查实现。
- 前端应通过 TypeScript 和 Vite 构建，`dist/index.html` 引用构建后的静态资源。
- 重复创建同名项目应失败，已有文件保持原样。更改模板只影响后续新建的项目。

## 本地 Compose

按照[本地部署说明](../../deploy/docker-compose/README.md)设置独立项目名、镜像标签和回环端口。先 `make config`，再 `make up && make smoke`。检查结束执行 `make down`，保留数据卷。冒烟测试覆盖静态 Web、路由与数据库连通性。

## 业务端到端测试

新用例随实际服务实现维护。根据[领域地图](../../docs/ddd/CONTEXT-MAP.md)确定负责服务与协作方，通过已定义的公开入口发起操作，断言调用方可观察的响应和最终业务状态。跨服务用例同时覆盖重复请求、超时和中断恢复。使用独立测试数据，只清理由本次运行创建的资源。依赖缺失时列出未执行的用例与原因。
