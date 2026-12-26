# Media Workflow 服务地图

[需求原文](../human/0001_resource-workflow/0002_flow-abs.md) · [跨服务评审](../spec/0001_resource-workflow.md) · [迁移对照](../diff/media_workflow/migration.md)

基线为 `media_agent@fd8facd`，原样导入提交 `1094dba`。以下为全新模型。原代码只用于溯源和复用技术组件，无旧接口、旧表、数据迁移或多版本兼容要求。独立服务按 `nap.service/v1` 发布，一个服务 ID 可供多个 App 选择。用户扩展的单位是资源类型与 Worker 节点。Agent 通过固定的 MCP 工具编辑工作流草稿。

| 业务上下文 | 代码和边界 | 最终决定 |
|---|---|---|
| 资源与流程 | [media_workflow](../../media_workflow/) · [边界](media_workflow/BOUNDARY.md) · [术语](media_workflow/CONTEXT.md) | 声明是否有效、计划能否发布、哪次尝试的哪个输出成为可读资源 |
| 能力执行 | [media_worker](../../media_worker/) · [边界](media_worker/BOUNDARY.md) | 托管转发器或用户本地执行器持有的任务、供应商请求与待交付回执。模型和 SDK 由外部实现维护 |
| 素材管理 | [旧版联调模块](../../media_materials/) · [边界](media_materials/BOUNDARY.md) | 自有业务属性、用户能否将资源编入素材库、如何展示与检索 |
| 平台目录和身份 | 外部 media_infra 的 control_plane、identity、agent_gateway | 目录发布、平台授权、工作区绑定与代理。Workflow 自行裁定资源权限 |

Conductor 决定任务就绪，S3 保存字节。`ui_workflow` 与 Agent 共享服务端草稿，独立显示布局和执行进度。运行组件可以复用旧 `cmd/managed_worker` 的转发方式。旧站点和旧委托适配器的现状见[源码核对](../human/0001_resource-workflow/0003_agent-nodes.md)。

```mermaid
flowchart LR
  U[用户或 Agent] -->|工作区工具| G[agent_gateway]
  G -->|MCP| W[media_workflow]
  M[素材管理或其他应用] -->|声明类型、提交和查询| W
  W -->|发布计划、启动、查证| C[Conductor]
  V[用户画布] <-->|同一草稿与修订| W
  T[托管转发器] <-->|领取、续约、回执| W
  T -->|标准 Web API| E[远端 Worker]
  P[用户本地 Worker] -->|主动领取、心跳、提交候选| W
  W -->|写入实例、核验、签读| S[(S3)]
  P -. 限定暂存写 .-> S
  E -. 限定暂存写 .-> S
  M -. 短期只读 .-> S
  W -->|投递 ResourceReady| M
```

**已明确**　Workflow 对外独立，用户能声明资源与能力，流程输入输出均为已声明资源，Job 串起生成关系，素材是使用方。资源协议采用 Protobuf 字段号与动态描述符，按精确版本解释。Agent 能自主构图，节点包括 Web API 与用户本地拉取两种执行方式。服务不内置模型运行时。参见[讨论记录](../human/0001_resource-workflow/0001_index.md)。

**待验证**　首期类型范围、共享授权、对象保留期、外部 Worker 信任边界见[评审稿](../spec/0001_resource-workflow.md)。独立的资源服务会让 Job 完成和产物登记跨库，本稿建议先共用服务和本地事务。
