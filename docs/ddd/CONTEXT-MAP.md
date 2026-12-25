# Media Workflow 服务地图

[需求原文](../human/0001_resource-workflow/0002_flow-abs.md) · [跨服务评审](../spec/0001_resource-workflow.md) · [迁移对照](../diff/media_workflow/migration.md)

基线为 `media_agent@fd8facd`，原样导入提交 `1094dba`。以下为全新模型。原代码只用于溯源和复用技术组件，无旧接口、旧表、数据迁移或多版本兼容要求。独立服务按 `nap.service/v1` 发布，一个服务 ID 可供多个 App 选择。

| 业务上下文 | 代码和边界 | 最终决定 |
|---|---|---|
| 资源与流程 | [media_workflow](../../media_workflow/) · [边界](media_workflow/BOUNDARY.md) · [术语](media_workflow/CONTEXT.md) | 声明是否有效、计划能否发布、哪次尝试的哪个输出成为可读资源 |
| 能力执行 | [media_worker](../../media_worker/) · [边界](media_worker/BOUNDARY.md) | 本地执行、供应商请求与待交付回执。也允许外部 Worker 实现同一协议 |
| 素材管理 | [旧版联调模块](../../media_materials/) · [边界](media_materials/BOUNDARY.md) | 自有业务属性、用户能否将资源编入素材库、如何展示与检索 |
| 平台目录和身份 | 外部 media_infra 的 control_plane、identity、agent_gateway | 目录发布、平台授权、工作区绑定与代理。Workflow 自行裁定资源权限 |

Conductor 是任务引擎，S3 是字节存储，均由适配器隔离。`cmd/internal_worker` 和 `cmd/managed_worker` 是 Workflow 的运行组件。`ui_workflow` 为旧管理站点，`media_worker/cmd/media_worker_mcp` 是旧委托协议适配器。它们都不拥有另一份 Job。

```mermaid
flowchart LR
  U[用户或 Agent] -->|工作区工具| G[agent_gateway]
  G -->|MCP| W[media_workflow]
  M[素材管理或其他应用] -->|声明类型、提交和查询| W
  W -->|发布计划、启动、查证| C[Conductor]
  P[个人或自定义 Worker] -->|领取、心跳、提交候选| W
  W -->|写入实例、核验、签读| S[(S3)]
  P -. 限定暂存写 .-> S
  M -. 短期只读 .-> S
  W -->|投递 ResourceReady| M
```

**已明确**　Workflow 对外独立，用户能声明资源与能力，流程输入输出均为已声明资源，Job 串起生成关系，素材是使用方。资源协议采用 Protobuf 字段号与动态描述符，按精确版本解释。参见[讨论记录](../human/0001_resource-workflow/0001_index.md)。

**待验证**　首期类型范围、共享授权、对象保留期、外部 Worker 信任边界见[评审稿](../spec/0001_resource-workflow.md)。独立的资源服务会让 Job 完成和产物登记跨库，本稿建议先共用服务和本地事务。
