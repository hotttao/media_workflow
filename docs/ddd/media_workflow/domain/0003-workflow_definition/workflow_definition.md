---
name: workflow_definition
description: 将一组可编辑的资源依赖转化为有明确版本的执行计划
dependencies: [resource_definition, capability]
related_workflow: [authoring, publication]
---

# 流程定义与发布

将一组可编辑的资源依赖转化为有明确版本的执行计划。

## 边界

管理可编辑的语义图和独立布局，决定图的合法性、计划内容和是否可用于新作业。引擎调用归发布编排，运行实例与执行结果归执行领域。

## 能力清单

| 能力 | 决定 | 接口 |
|---|---|---|
| 编辑校验 | 检查输入端口、图和输出完整性 | 待 IDL 定义 |
| 保存画布布局 | 按独立布局修订提交位置 | 待 IDL 定义 |
| 冻结与发布 | 生成唯一快照并确认引擎登记 | 待 IDL 定义 |
| 停用 | 关闭新提交 | 待 IDL 定义 |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 不变量 |
|---|---|---|---|
| WorkflowDefinition | 草稿、NodeInstance、端口和编辑回执 | 一个草稿修订 | 连线只从输入引用推导，拒绝并发覆盖，依赖可拓扑排序 |
| CanvasLayout | 节点位置、大小与分组 | 一个布局修订 | 仅影响展示，不能改连线或发布状态 |
| WorkflowVersion | Compilation、发布意图 | 单个发布版本 | 同一版本只有一份固定计划，未核验不能启动 |

## 领域事件

WorkflowDraftChanged 在草稿提交后通知有权查看的客户端。修订只用于提示重新读取，不产生执行副作用。

## 数据模型

以下为新模型的逻辑记录。跨领域 ID 为逻辑引用，精确物理类型与 DDL 待评审。

### `workflow_definitions`

| 字段 | 类型 | 含义 |
|---|---|---|
| workflow_id | uuid | 流程身份 |
| workspace_id | uuid | 所属工作区 |
| revision | bigint | 草稿修订 |
| draft | jsonb | 流程端口和节点。节点含稳定键、精确节点类型、可选执行绑定、参数、输入来源 |

#### 约束与索引

主键 workflow_id，按工作区查询。更新按 revision 比较。

### `workflow_edit_receipts`

| 字段 | 类型 | 含义 |
|---|---|---|
| workspace_id | uuid | 调用空间 |
| subject_id | uuid | 已验证的操作者 |
| request_key | text | 编辑操作的稳定请求键 |
| request_digest | bytea | 目标、预期修订和有序操作的摘要 |
| workflow_id | uuid | 创建或编辑的流程 |
| revision | bigint | 已提交的语义修订 |

#### 约束与索引

主键 (workspace_id, subject_id, request_key)。首次创建尚无流程 ID，重试仍能取回同一结果。与草稿原子写入，保留至草稿删除。

### `workflow_layouts`

| 字段 | 类型 | 含义 |
|---|---|---|
| workflow_id | uuid | 对应流程 |
| layout_revision | bigint | 布局独立修订 |
| positions | jsonb | 按节点键保存位置、大小与分组 |

#### 约束与索引

主键 workflow_id。按布局修订条件更新。未配置布局时由画布自动排版。布局不进入计划摘要。

### `workflow_versions`

| 字段 | 类型 | 含义 |
|---|---|---|
| workflow_id | uuid | 流程 |
| version | int | 发布序号 |
| revision | bigint | 来源修订 |
| snapshot | bytea | 固定图、引用闭包和编译器版本 |
| plan_digest | bytea | 计划摘要 |
| engine_ref | text | 唯一登记身份 |
| state | text | 发布状态 |
| delivery | jsonb | 投递键、尝试及下次查证时间 |

#### 约束与索引

主键 (workflow_id, version)。唯一 (workflow_id, revision) 与 engine_ref。扫描未完成发布。

## 能力详细说明

1. 用户或 Agent 提交具名端口和节点。每个节点显式选一个 Recipe 版本，端口只能连接同一声明和版本。允许缺少必填来源或尚未选择绑定，拒绝悬空连线、越权引用和环。校验返回节点、端口、字段号和原因，允许保存未完整草稿。
2. 按修订冻结全部引用，含输入、能力、生成方式、输出规则、审批、重试和每个节点的执行绑定。绑定必须属于所选节点版本且授权有效。校验成功才记录待发布版本。引擎实际定义匹配后才置为可提交。
3. 停用拒绝新 Job。再次编辑生成另一修订，已接受的 Job 不跟随草稿漂移。

## 关联关系

依赖[资源声明](../0001-resource_definition/resource_definition.md)与[能力](../0002-capability/capability.md)。[构图](../../workflow/0004-authoring/authoring.md)保存草稿。[发布编排](../../workflow/0001-publication/publication.md)产生供[执行](../0004-execution/execution.md)使用的计划。参见[术语](../../CONTEXT.md)。
