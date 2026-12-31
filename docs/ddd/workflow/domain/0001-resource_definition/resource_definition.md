---
name: resource_definition
description: 维护同一资源类型的当前 Protobuf 声明，识别字段变化会影响的使用方
dependencies: []
related_workflow: [platform_access, registration, field_change, authoring, publication, resource_delivery]
---
# 资源声明

## 边界

media_app 维护商品、人物等业务含义。应用或用户以 Protobuf IDL 注册通用结构，workflow 接收自包含描述符、根消息和规则。同一类型只维护一份当前声明，按稳定 `definition_id` 引用。业务方无需发版、选择版本或同时维护两套类型。实例内容和运行时证据分别归资源和执行领域。

[当前 MCP 契约](../../../../spec/0002_workflow/0001_catalog.md)　登记、读取、列举、字段删除预检和提交已经可用。一般性结构变更与停用待实现。

## 能力清单

| 能力 | 决定 | 接口 |
|---|---|---|
| 登记和查找 | 按命名空间和名称定位稳定类型 | 待 IDL 定义 |
| 预检字段变化 | 按字段号检查兼容性、受影响的映射及流程 | 待 IDL 定义 |
| 确认修改、取消或停用 | 复核影响范围，零工作流引用后删除字段，保留原编号和名称 | 待 IDL 定义 |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 不变量 |
|---|---|---|---|
| ResourceDefinition | 当前描述符、规则和保留号 | 一个类型的当前状态 | 同一消息内字段号不可另作他用。编号路径、声明身份和用途不能混淆 |

FieldPath 以声明 ID、根消息和逐层字段号定位。嵌套消息中的编号只在各自消息内唯一。父字段删除涉及整条子路径和所有复用该消息的路径。直接传完整消息的工具也算依赖。FieldReference 是由写入方维护的依赖索引，可从定义和映射恢复。

## 领域事件

无独立的对外业务事件。变更结果由调用者按请求身份查询。应用可重取当前声明核对本地映射。

## 逻辑数据模型

### `resource_definitions`

| 字段 | 类型 | 含义 |
|---|---|---|
| definition_id, namespace_id, key | 标识、命名空间、名称 | 稳定类型及其归属 |
| root_message, descriptor_set | 名称、二进制 | 当前根消息与自包含描述符 |
| constraints, reservations | 规则、集合 | 约束与各消息禁止复用的号和名称 |
| digest | 摘要 | 当前结构与约束的并发校验，不作为用户可选择的版本 |
| state | 状态 | 生效或停用 |

#### 约束与索引

[平台接入](../../workflow/0006-platform_access/platform_access.md)时私有命名空间由已验证的所有者确定。Catalog 按 `(owner, definition_id)` 定位，`(owner, key)` 唯一。同一用户通过各入口读到同一份当前声明，不能用工作区或应用 ID 覆盖命名空间。同键同内容重试返回原结果。停用保留身份与保留号。

### `field_references`

| 字段 | 类型 | 含义 |
|---|---|---|
| definition_id, root_message, path | 类型引用、消息、字段号序列 | 被引用的字段或整条消息 |
| consumer, location | 类型化对象引用、位置 | Recipe 输入输出映射、规则、草稿节点或已发布计划中的使用位置 |
| access | 枚举 | 读取、写入、约束或整条透传 |

#### 约束与索引

按声明和路径前缀反查，按引用方和位置去重。新引用与维护索引同事务提交。索引不可证实时禁止自动确认破坏性改动。

## 能力详细说明

1. 登记前离线检查根消息、依赖、大小深度、字段号和约束。禁止动态联网引入描述符。新增可选字段、保号同义改名等通过检查后原地更新。MCP 或 JSON 按名输入时还要核查名称引用。
2. 改字段值只改变一次输入内容，不触发删字段。删除字段、改类型、收紧约束和改变基数时先查依赖。字段号改变视为删除原字段和新增字段，禁止将原号重新用于别的含义。即便没有流程引用，破坏既有二进制解读的改动也须采用新号，保留旧号。
3. 发现引用时交由[字段变更流程](../../workflow/0005-field_change/field_change.md)列明影响，用户可改工作流、确认删除关联流程或取消。无论选择哪种处理，删字段前都必须核实有效工作流引用为零。停用阻止新使用。已发生的运行保留必要的输入和解释依据。

## 关联关系

[术语](../../CONTEXT.md) · [生成方式](../0002-capability/capability.md) · [流程定义](../0003-workflow_definition/workflow_definition.md) · [资源](../0005-resource/resource.md) · [登记](../../workflow/0003-registration/registration.md)
