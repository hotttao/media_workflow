# Media Workflow 服务地图

[需求原文](../human/0001_resource-workflow/0002_flow-abs.md) · [跨服务评审](../spec/0001_resource-workflow.md) · [迁移对照](../diff/workflow/migration.md)

基线为 `media_agent@fd8facd`，原样导入提交 `1094dba`。以下为全新模型。原代码只用于溯源和复用技术组件，不承担旧项目的接口、表或数据兼容。已部署的 Infra 服务登记须单独核对现有用户、绑定和许可后迁入。[平台接入](workflow/workflow/0006-platform_access/platform_access.md)采用 `nap.service/v2`。Workflow 提供者独立发布 `media-workflow`，多个应用按需使用同一目录项。用户扩展资源类型与 Worker 节点。Agent 通过已授权的 MCP 工具查询或新建草稿，人工编辑由各自宿主发起。

| 业务上下文 | 代码和边界 | 最终决定 |
|---|---|---|
| 资源与流程 | [workflow](../../workflow/) · [边界](workflow/BOUNDARY.md) · [术语](workflow/CONTEXT.md) | 声明是否有效、计划能否发布、哪次尝试的哪个输出成为可读资源 |
| 能力执行 | [worker](../../worker/) · [边界](worker/BOUNDARY.md) | 托管转发器或用户本地执行器持有的任务、供应商请求与待交付回执。模型和 SDK 由外部实现维护 |
| 外部应用 media_app | [资产管理子域](assets/BOUNDARY.md) · [迁移样本](../../legacy/assets/) | 自有业务属性、用户能否将资源编入资产库、如何展示与检索 |
| 平台目录和身份 | 外部 media_infra 的 control_plane、identity、agent_gateway | 平台持有服务登记、候选、独占面板、授权与工作区绑定。Workflow 核验签名并裁定对象权限 |

[桌面生图与交付](../../../media_infra/docs/ddd/workflow/0004-desktop-image/desktop-image.md)是基于当前 Catalog 的设计目标。桌面端保管浏览器配置和选图，Workflow 只认执行绑定、请求和交付证据。此次沿用 PostgreSQL 任务领取与附件，不依赖下述目标架构中的外部调度和存储。

目标架构中，Conductor 决定任务就绪，S3 保存字节。`ui_workflow` 与 Agent 共享服务端草稿，独立显示布局和执行进度。运行组件可以复用旧 `cmd/managed_worker` 的转发方式。旧站点和旧委托适配器的现状见[源码核对](../human/0001_resource-workflow/0003_agent-nodes.md)。

```mermaid
flowchart LR
  U[用户或 Agent] -->|工作区工具| G[agent_gateway]
  G -->|工作区所有者的服务凭据| W[workflow]
  M[Media App 后端] -->|托管用户| CP[Infra 控制面]
  V[Infra Web 面板] -->|当前登录用户| CP
  CP -->|按来源转发管理命令| W
  I[Infra 身份服务] -->|定向签发| CP
  I -->|定向签发| G
  W -->|发布计划、启动、查证| C[Conductor]
  A[Media App 面板] -->|产品会话| M
  T[托管转发器] <-->|领取、续约、回执| W
  T -->|标准 Web API| E[远端 Worker]
  P[用户本地 Worker] -->|主动领取、心跳、提交候选| W
  W -->|写入实例、核验、签读| S[(S3)]
  P -. 限定暂存写 .-> S
  E -. 限定暂存写 .-> S
  M -. 远期受限读取 .-> S
  W -->|投递 ResourceReady| M
```

## 两个项目的评审入口

| 范围 | 决定权与索引 |
|---|---|
| media_app | 独立应用。选用哪个商品与人物资料、哪些 Scope 适用、谁验收交付、什么结果入库。这里只存[外部契约](assets/BOUNDARY.md) |
| media_workflow / workflow | [五个领域](workflow/BOUNDARY.md)解释类型、能力、图、执行和资源，[产物交付](workflow/0001-resource_delivery/resource_delivery.md)决定生成关系 |
| media_workflow / worker | [执行事实](worker/domain/0001-invocation/invocation.md)与[交付恢复](worker/workflow/0001-delivery/delivery.md)，覆盖托管转发和用户本机两种模式 |

**边界检验**　两个不同商品可以引用完全相同的图片。workflow 能证明输入了哪张图，只有 media_app 保有当时选用哪个商品、用途和实际输入的证据。看得到生成结果不自动拥有读取上游、调用模型或操作原设备的权利。Catalog 已提供 `trace_resource`。此处 S3、外部引擎与订阅表示远期设计，平台接入不依赖它们。

**已明确**　Workflow 对外独立，用户能声明资源与能力，流程输入输出均为已声明资源，Job 串起生成关系，media-agent 的资产子域是使用方。资源协议采用 Protobuf 字段号与动态描述符，按当前声明校验，历史按当次输入证据解释。删除字段须[先消除工作流引用](workflow/workflow/0005-field_change/field_change.md)。Agent 可规划并在授权下新建图，修改已有草稿仍由获得授权的用户完成。节点包括 Web API 与用户本地拉取两种执行方式。服务不内置模型运行时。参见[讨论记录](../human/0001_resource-workflow/0001_index.md)。

**待验证**　首期类型范围、共享授权、对象保留期、外部 Worker 信任边界见[评审稿](../spec/0001_resource-workflow.md)。独立的资源服务会让 Job 完成和产物登记跨库，本稿建议先共用服务和本地事务。
