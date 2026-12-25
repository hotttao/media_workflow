---
name: workflow_definition
description: 将一组可编辑的资源依赖转化为有明确版本的执行计划
dependencies: [resource_definition, capability]
related_workflow: [publication]
---

# 流程定义与发布

将一组可编辑的资源依赖转化为有明确版本的执行计划。

## 边界

只决定图的合法性、计划内容和是否可用于新作业。引擎调用归发布编排，运行实例与执行结果归执行领域。

## 能力清单

| 能力 | 决定 | 接口 |
|---|---|---|
| 编辑校验 | 检查输入端口、图和输出完整性 | 待 IDL 定义 |
| 冻结与发布 | 生成唯一快照并确认引擎登记 | 待 IDL 定义 |
| 停用 | 关闭新提交 | 待 IDL 定义 |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 不变量 |
|---|---|---|---|
| WorkflowDefinition | 草稿、节点、边和端口 | 一个草稿修订 | 拒绝并发覆盖，依赖可拓扑排序 |
| WorkflowVersion | Compilation、发布意图 | 单个发布版本 | 同一版本只有一份固定计划，未核验不能启动 |

## 领域事件

无独立对外事件。

## 数据模型

以下为新模型的逻辑记录。跨领域 ID 为逻辑引用，精确物理类型与 DDL 待评审。

### `workflow_definitions`

| 字段 | 类型 | 含义 |
|---|---|---|
| workflow_id | uuid | 流程身份 |
| workspace_id | uuid | 所属工作区 |
| revision | bigint | 草稿修订 |
| draft | jsonb | 声明端口、节点和绑定 |

#### 约束与索引

主键 workflow_id，按工作区查询。更新按 revision 比较。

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

1. 用户或 Agent 提交具名端口和节点。每个节点显式选一个 Recipe 版本，端口只能连接同一声明和版本。校验返回节点、端口、字段号和原因，允许保存未完整草稿。
2. 按修订冻结全部引用，含输入、能力、生成方式、输出规则、审批、重试和路由范围。校验成功才记录待发布版本。引擎实际定义匹配后才置为可提交。
3. 停用拒绝新 Job。再次编辑生成另一修订，已接受的 Job 不跟随草稿漂移。

## 关联关系

依赖[资源声明](../0001-resource_definition/resource_definition.md)与[能力](../0002-capability/capability.md)。[发布编排](../../workflow/0001-publication/publication.md)产生供[执行](../0004-execution/execution.md)使用的计划。参见[术语](../../CONTEXT.md)。
