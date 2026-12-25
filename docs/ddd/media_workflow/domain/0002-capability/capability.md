---
name: capability
description: 声明可执行的动作及其与资源的双向映射
dependencies: [resource_definition]
related_workflow: [registration, publication, execution]
---

# 能力、生成方式与执行资格

声明可执行的动作及其与资源的双向映射。

## 边界

能力规定请求、响应、执行约束。生成方式把输入端口投影到请求，把返回投影到输出资源。Worker 注册只证明执行意愿与在线状态。供应商实现和凭据属于执行端。

## 能力清单

| 能力 | 决定 | 接口 |
|---|---|---|
| 发布能力 | 冻结契约和执行要求 | 待 IDL 定义 |
| 声明生成方式 | 校验输入和输出投影 | 待 IDL 定义 |
| 授权及撤销绑定 | 限定可领取的版本、空间和执行者 | 待 IDL 定义 |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 不变量 |
|---|---|---|---|
| Capability | 版本化签名 | 一个能力版本 | 请求、响应和执行类别不可变 |
| Recipe | 输入输出端口、表达式 | 一份生成方式版本 | 明确指向一个能力版本，每个必需目标恰好赋值一次 |
| WorkerBinding | 授权范围、主体 | 一个执行授权 | 在线心跳不能扩大权限 |

## 领域事件

无独立对外事件。

## 数据模型

以下为新模型的逻辑记录。跨领域 ID 为逻辑引用，精确物理类型与 DDL 待评审。

### `capability_versions`

| 字段 | 类型 | 含义 |
|---|---|---|
| capability_id | uuid | 能力身份 |
| version | int | 能力修订 |
| namespace_id | uuid | 所有者空间 |
| signature | bytea | 请求与响应描述符及入口消息 |
| policy | jsonb | 必需参数、超时、幂等、允许的执行池 |
| state | text | published 或 retired |

#### 约束与索引

主键 (capability_id, version)。同一能力所有版本归属一致。

### `recipe_versions`

| 字段 | 类型 | 含义 |
|---|---|---|
| recipe_id | uuid | 生成方式身份 |
| version | int | 生成方式修订 |
| namespace_id | uuid | 声明者空间 |
| capability_ref | record | 精确能力 ID 和版本 |
| ports | jsonb | 具名输入输出与各自声明版本 |
| request_map | jsonb | 目标参数路径到表达式 |
| response_map | jsonb | 输出端口字段到结果表达式 |
| state | text | published 或 retired |

#### 约束与索引

主键 (recipe_id, version)。按输出类型版本建立发现索引。资源详情反查生成方式，不在两边维护副本。

### `worker_bindings`

| 字段 | 类型 | 含义 |
|---|---|---|
| binding_id | uuid | 授权记录 |
| principal_id | uuid | 执行主体 |
| workspace_id | uuid | 可领取空间 |
| capability_ref | record | 获准版本 |
| pool | text | 授权池 |
| state | text | active 或 revoked |

#### 约束与索引

相同主体、空间、能力版本、池至多一个有效授权。

## 能力详细说明

1. 发布者注册类型化能力，声明重试与副作用语义。契约不接收任意服务器地址、脚本或凭证。提交签名不会自动获得运行资格。
2. 声明资源时可一并提出生成方式。先取得类型引用，再独立登记 Recipe。失败时保留已登记的类型，按生成方式键修正重试。必须能逐字段证明类型、基数和存在性。不能静态证明的实例约束逐次验收。
3. 管理者授予绑定。验证实例身份后，把它声明的支持范围与有效授权取交集。领取、续约和提交时复核，撤销后停止新派发，未接受的回执隔离。

## 关联关系

依赖[资源声明](../0001-resource_definition/resource_definition.md)，供[流程定义](../0003-workflow_definition/workflow_definition.md)和[执行](../0004-execution/execution.md)使用。参与[编译](../../workflow/0001-publication/publication.md)和[执行流程](../../workflow/0002-execution/execution.md)。联合声明见[登记流程](../../workflow/0003-registration/registration.md)。参见[术语](../../CONTEXT.md)。
