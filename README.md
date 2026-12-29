# Media Workflow

[设计评审](docs/spec/0001_resource-workflow.md) · [服务地图](docs/ddd/CONTEXT-MAP.md) · [五个领域](docs/ddd/workflow/BOUNDARY.md) · [旧代码来源](docs/diff/workflow/migration.md)

目标是让用户发布资源类型和 Worker 节点，让 Agent 通过 MCP 与用户共同编辑一张画布。执行端可以是远端 Web API，也可以在用户本机拉取任务。media-workflow 只负责资源、编排、调度与存储。新设计没有旧版兼容目标。

[ComfyUI 后端阅读笔记](docs/human/0001_resource-workflow/0003_agent-nodes.md) · [Agent 构图示例](docs/spec/0001_resource-workflow.md#32-agent-如何编辑画布) · [执行端边界](docs/ddd/worker/BOUNDARY.md)

## 子服务与术语

| 目录 | 职责 |
|---|---|
| [workflow](workflow/) | 维护资源声明、节点、流程和作业，核验产物及其来源 |
| [worker](worker/) | 执行获授权的节点，处理供应商调用和本地任务 |

**资产管理是 [media-agent 的子域](docs/ddd/assets/BOUNDARY.md)。** 本仓库的 [legacy/assets](legacy/assets/) 只作旧版迁移样本，保留在 Go 工作区是为了跑旧版联调测试。运营人员在资产库选商品，流程通过资源 ID 读取本次选用的输入。服务目录和 Go 模块末段使用上表名称。本机 worker 主动领取任务，独立管理适配器的 Compose 服务名为 `worker-mcp`。平台目录的服务 ID 仍为 `media-workflow`。新系统从空库验收，无需启动旧服务或导入历史数据。[基线记录](docs/diff/workflow/migration.md)只说明样本来源。

## 资源声明与草稿

[Agent 通过 MCP 调用 Worker 和 Muse 视频](workflow/biz/workflow/runtime/README.md#通过-mcp-直接调用-worker)

[工具契约与启动配置](docs/spec/0002_workflow/0001_catalog.md) · [实施计划](docs/plan/0001_workflow/0001_catalog.md) · [字段删除流程](docs/ddd/workflow/workflow/0005-field_change/field_change.md)

在 `workflow/` 下为新服务配置专用 PostgreSQL 数据库 `CATALOG_DSN`。接入 Infra 时配置[签发方和 JWKS 地址](deploy/0001_platform/0003_local.md#运行身份)。仅使用本地账户时配置 `CATALOG_AUTH_FILE`。运行 `go run ./cmd/catalog -migrate`。默认监听 `127.0.0.1:18093`。可经 MCP 注册类型、保存和修改草稿、检查影响并在引用清零后删除字段。在画布绑定能力和图像声明后可发布、存为模板、执行任务并追溯上游与下游。见[工作流运行与设备接入](workflow/biz/workflow/runtime/README.md)。

## 独立页面与平台接入

**Workflow 是 Media Infra 的共享基础服务。** 提供者独立发布 [`media-workflow` ServiceSpec](deploy/0001_platform/0001_service.yaml)。Media App 等应用通过 Infra 引用它。登录目标平台后先查 [本机服务目录](http://127.0.0.1:18000/api/mcp-catalog)，按服务 ID 核对地址。目录发布、用户授权、角色绑定和 Worker 上线分别验收。详见[本机发布与调用](deploy/0001_platform/0003_local.md)。

在仓库根目录构建[工作流前端](ui_workflow/README.md)。按上面的工具契约配置工作流数据库和服务凭据。

```sh
(cd ui_workflow && yarn install --frozen-lockfile && yarn build:catalog)
(cd workflow && go run ./cmd/catalog -migrate -web ../ui_workflow/dist/catalog)
```

浏览器访问 [工作流编辑页](http://127.0.0.1:18093/)，使用工作流访问令牌登录。新建声明后可编辑节点输入，在字段删除前查看受影响的草稿并跳到对应工作流。页面和 MCP 使用相同的声明、草稿和删除规则。

[平台注册脚本](deploy/scripts/0002_platform/0001_register.py)将声明和已构建的 JS 交给 `infra service apply`，默认离线预览。下面使用同级 Infra 仓库构建 CLI，示例的回环地址适用于本地测试进程。在 Docker 中部署 Infra 时使用[专用网桥和发布目录](deploy/0001_platform/0003_local.md)。

```sh
export INFRA_CLI="$(mktemp -d)/infra"
(cd ../media_infra && go build -o "$INFRA_CLI" ./control_plane/cmd/infra)
python3 -IB deploy/scripts/0002_platform/0001_register.py --platform-url http://127.0.0.1:18000 --service-origin http://127.0.0.1:18093 --plugin --version 1.0.0
```

[接入步骤与权限边界](docs/spec/0002_workflow/0001_catalog.md#平台接入)说明插件安装、服务登记与应用启用。去掉 `--plugin --version 1.0.0` 会保留 `ui_panel`，实际登记时平台须已有唯一且启用的面板。内部服务使用 Infra 的定向凭据。未启用内部模式的独立部署仍可选用单实例 OAuth。

## 先看一条链路

[登记](docs/ddd/workflow/workflow/0003-registration/registration.md) → [构图](docs/ddd/workflow/workflow/0004-authoring/authoring.md) → [发布](docs/ddd/workflow/workflow/0001-publication/publication.md) → [执行](docs/ddd/workflow/workflow/0002-execution/execution.md) → [产物和消费](docs/ddd/workflow/0001-resource_delivery/resource_delivery.md)

[评审稿](docs/spec/0001_resource-workflow.md)用“简报 → 初稿 → 摘要”演示双向字段绑定。下面的**本地试算原型**仅投影请求内提供的消息，使用示例输出代替模型生成。它没有注册存储、用户身份、Job、供应商或 S3 权限。请使用非敏感样例。此试算进程不读写上方登记服务的数据。

从仓库根目录执行，使用 Go 1.26.3、支持 proto3 optional 的 protoc 和 Python 3。两个终端分别运行下面的命令。

```sh
go run ./workflow/cmd/binding_preview
```

```sh
python3 deploy/scripts/0001_tests/0001_binding_preview.py
```

脚本将 [writing.proto](examples/writing.proto) 编译为描述符，通过 `POST /mcp` 完成握手、发现和 `preview_workflow_bindings` 调用。测试 `Brief.#1 → DraftRequest.#10` 及其余三个投影，检查混合结果、重复 ID、空批和空映射。服务默认监听 `127.0.0.1:18092`。只支持单个无 import 的 proto3 文件、显式 optional 的平面标量和完整目标赋值，单批 1 到 8 项。约束见[输入 Schema](workflow/biz/handler/binding_preview/input.json)。

## 迁移基线和验证

| 位置 | 说明 |
|---|---|
| `1094dba` | 旧 Workflow、Worker、UI、S3 相关代码和测试的原样快照。`git diff --stat 1094dba..HEAD` 查看后续变化 |
| [workflow](workflow/) | 根进程仍是迁入的旧业务。`cmd/binding_preview` 是独立新入口，不依赖旧服务配置 |
| [internal/hertz_gen](internal/README.md) | 由 IDL 生成的配置、协议模型与服务客户端，使用独立 Go 模块 |
| [internal/hertz_infra](internal/hertz_infra/) | 手写的 Hertz 基础设施，由 internal/go.mod 管理 |
| [internal/objectstorage](internal/objectstorage/) | 从旧资产模块提取的 S3 适配器。已用临时 SeaweedFS 检查条件写、冲突、预签名读写 |
| [worker](worker/) · [旧资产样本](legacy/assets/) | 供迁移对照。以临时 PostgreSQL、Conductor 和 SeaweedFS 验证过[两项内部执行与结果复用测试](workflow/e2e/result_reuse_roundtrip_test.go) |
| [ui_workflow](ui_workflow/) | `yarn build` 创建独立站和面板包，开发与构建共用编排页。[旧组合站](legacy/ui_combined/)保留作对照 |
| [Harness](harness/contributing/architecture.md) | `git config --local core.hooksPath harness` 启用暂存区校验。上游文档中的平台路径参见同级 media_infra 仓库 |

```sh
go test ./harness/... ./internal/... ./internal/hertz_gen/... ./media-cli/... ./legacy/assets/... ./worker/... ./workflow/...
go test -race ./workflow/biz/policy/binding/... ./internal/objectstorage/...
python3 -IB -m unittest discover -s worker/tools -p 'test_*.py'
```

默认 Go 测试会跳过需要外部设施的场景。S3 真实检查仅面向隔离测试桶，需设置 `MEDIA_STORAGE_E2E=1`、`MEDIA_STORAGE_ENDPOINT`、`MEDIA_STORAGE_BUCKET`、`MEDIA_STORAGE_REGION`、`MEDIA_STORAGE_ACCESS_KEY` 和 `MEDIA_STORAGE_SECRET_KEY` 后运行 `go test -count=1 ./internal/objectstorage/...`。旧全栈项目的单服务 README、Compose 和 Makefile 是来源快照，不能据此推断整套旧平台已经部署。
