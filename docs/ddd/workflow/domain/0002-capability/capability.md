---
name: capability
description: 声明可执行的动作及其与资源的双向映射
dependencies: [resource_definition]
related_workflow: [platform_access, registration, authoring, publication, execution]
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
| 发现 Worker 节点 | 按类型和权限投影已发布的生成方式、可用绑定与就绪情况 | 待 IDL 定义 |
| 授权及撤销绑定 | 限定可领取的版本、所有者和执行者 | 待 IDL 定义 |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 不变量 |
|---|---|---|---|
| Capability | 版本化签名 | 一个能力版本 | 请求、响应与副作用约定不可变 |
| Recipe | 输入输出端口、表达式 | 一份生成方式版本 | 明确指向一个能力版本，每个必需目标恰好赋值一次 |
| WorkerBinding | 节点、主体、交付方式与目标 | 一个所有者授予的一项执行资格 | 身份、节点版本和目标不可替换，心跳不能扩大权限 |

### 带提示词的图片生成签名

由 Capability 冻结提示词约束、参考图顺序与数量范围、输出声明和执行方式。本人选图和自动交付均要求非空提示词、有序零到四张图、单图输出。`interactive_image` 与 `automatic_image` 互斥，设备队列和能力分别登记。两者均只接受单步调用。请求中可以没有资源输入，仍须明确输出的声明 ID。Recipe 映射参数与每个有序输入，禁止从第一张图猜测输出类型。空输入不能被旧画布解释为隐含根图。

WorkerBinding 仅授权该签名、主体与目标。交互式和无人值守的使用范围独立，不能因设备在线就扩大授权。发现结果应提供输入范围、输出声明及需要本人参与的事实。原图像变换与视频的约束分别按各自签名校验。详见[单步执行](../../workflow/0002-execution/execution.md#desktop-image)。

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
| policy | jsonb | 必需参数、超时、幂等和副作用语义 |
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
| presentation | jsonb | 节点名称、用途、参数说明和展示分组 |
| ports | jsonb | 具名输入输出、基数与各自声明 ID 与字段要求 |
| request_map | jsonb | 目标参数路径到表达式 |
| response_map | jsonb | 输出端口字段到结果表达式 |
| state | text | published 或 retired |

#### 约束与索引

主键 (recipe_id, version)。按输出类型 ID 建立发现索引。资源详情反查生成方式，不在两边维护副本。

### `worker_bindings`

| 字段 | 类型 | 含义 |
|---|---|---|
| binding_id | uuid | 授权记录 |
| principal_id | uuid | 执行主体 |
| owner | text | 能力归属的用户标识，和执行端身份独立 |
| node_ref | record | 获准的 Recipe ID 和版本，由此确定能力签名 |
| mode | text | web_api 或 local_pull |
| target_ref | record | 受控服务连接版本或本地执行池的引用，不含凭据 |
| usage_policy | jsonb | 使用主体、可交付数据范围和额度引用 |
| state | text | active 或 revoked |

#### 约束与索引

[平台接入](../../workflow/0006-platform_access/platform_access.md)时，能力和生成方式的私有命名空间都取已验证的所有者。相同执行主体、所有者、节点版本、方式和目标至多一个有效授权。工作区选择服务只影响入口，不能代替绑定或授予设备接单权。改目标须申请新绑定。凭据轮换不能改变连接的目标与所属方。

## 能力详细说明

1. 发布者注册类型化能力，声明重试与副作用语义。契约不接收任意服务器地址、脚本或凭证。提交签名不会自动获得运行资格。
2. 声明资源时可一并提出生成方式。先取得类型引用，再独立登记 Recipe。失败时保留已登记的类型，按生成方式键修正重试。必须能逐字段证明类型、基数和存在性。不能静态证明的实例约束逐次验收。
3. WorkerNode 直接使用 Recipe 的身份和版本。按调用者权限关联能力签名与绑定。展示可见、已授权、当前在线三种独立信息。一个服务能为多种节点提供执行端，用户可以只发布节点契约。
4. 有授予权的用户或管理者确认连接或本地池并授权。验证实例身份后，把它声明的支持范围与有效授权取交集。领取、续约和提交时复核，撤销后停止新派发，未接受的回执隔离。

## 关联关系

依赖[资源声明](../0001-resource_definition/resource_definition.md)，供[流程定义](../0003-workflow_definition/workflow_definition.md)和[执行](../0004-execution/execution.md)使用。参与[构图](../../workflow/0004-authoring/authoring.md)、[编译](../../workflow/0001-publication/publication.md)和[执行流程](../../workflow/0002-execution/execution.md)。联合声明见[登记流程](../../workflow/0003-registration/registration.md)。参见[术语](../../CONTEXT.md)。

端口映射按声明 ID 和字段号建立引用。发布后不能改写历史映射。涉及删除的依赖需通过[变更预检](../../workflow/0005-field_change/field_change.md)核对。
