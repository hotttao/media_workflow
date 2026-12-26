---
name: resource_definition
description: 为用户或应用声明的资源分配稳定身份和明确的结构版本
dependencies: []
related_workflow: [registration, authoring, publication, resource_delivery]
---

# 资源声明

为用户或应用声明的资源分配稳定身份和明确的结构版本。

## 边界

声明决定实例的形状。生成方式独立演进，实际内容由资源实例领域管理。允许多租户使用相同显示名，无跨版本兼容要求。

## 能力清单

| 能力 | 决定 | 接口 |
|---|---|---|
| 声明与发版 | 注册或创建精确版本 | 待 IDL 定义 |
| 查找与停用 | 按授权发现，停止新采用 | 待 IDL 定义 |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 不变量 |
|---|---|---|---|
| ResourceDefinition | SchemaVersion、约束集 | 单个声明的修订和版本序列 | 版本内容不可覆盖，版本内消息名和字段路径唯一 |

## 领域事件

无独立对外事件。

## 数据模型

以下为新模型的逻辑记录。跨领域 ID 为逻辑引用，精确物理类型与 DDL 待评审。

### `resource_definitions`

| 字段 | 类型 | 含义 |
|---|---|---|
| definition_id | uuid | 稳定类型身份 |
| namespace_id | uuid | 所属空间 |
| key | text | 空间内名称 |
| revision | bigint | 并发修订 |
| state | text | active 或 retired |

#### 约束与索引

主键 definition_id。唯一 (namespace_id, key)。停用后保留 ID。

### `schema_versions`

| 字段 | 类型 | 含义 |
|---|---|---|
| definition_id | uuid | 所属声明 |
| version | int | 服务分配的正整数 |
| root_message | text | 完整消息名 |
| descriptor_set | bytea | 自包含的 FileDescriptorSet |
| constraints | jsonb | 必需字段、长度、数量、附件策略 |
| digest | bytea | 规范化声明和约束的摘要 |

#### 约束与索引

主键 (definition_id, version)。同一声明内摘要唯一。依赖解析限制在本次集合。

## 能力详细说明

1. 声明方提交命名空间、名称、根消息、描述符集合、规则和预期修订。限制大小、深度和数量，拒绝缺依赖、重复符号、未知根、非法字段路径和规则冲突。不能动态下载 import 或执行插件。
2. 首次分配 ID 与版本。相同声明和内容重送返回已有版本。相同名称不同内容须明确发版并匹配 revision，冲突不覆盖。更名后按新版本选择相应描述符。旧计划不自动迁移。
3. 读取只返回已获授权的版本。停用禁止新发布和新提交。历史数据保留其精确描述符以解释当时的输入，访问仍受实时权限约束。

## 关联关系

[生成方式](../0002-capability/capability.md)和[资源](../0005-resource/resource.md)引用该类型，参与[构图](../../workflow/0004-authoring/authoring.md)、[编译](../../workflow/0001-publication/publication.md)与[登记](../../../workflow/0001-resource_delivery/resource_delivery.md)。联合声明见[登记流程](../../workflow/0003-registration/registration.md)。参见[术语](../../CONTEXT.md)。
