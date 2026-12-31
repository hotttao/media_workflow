---
name: resource
description: 确认声明下的具体内容何时可读并保存从输入到输出的关系
dependencies: [resource_definition]
related_workflow: [platform_access, execution, resource_delivery]
---

# 资源实例与来源

确认声明下的具体内容何时可读并保存从输入到输出的关系。

## 边界

内容由 Workflow 写入 S3，服务维护索引、授权和来源。消费者持有引用和自己的业务标签。相同内容摘要不意味着同一归属或同一次生成。

## 能力清单

| 能力 | 决定 | 接口 |
|---|---|---|
| 导入与预留 | 分配稳定实例身份 | 待 IDL 定义 |
| 登记与读取 | 按类型和校验结果开放只读访问 | 待 IDL 定义 |
| 查询来源 | 双向遍历获准访问的生成关系 | 待 IDL 定义 |
| 保留与释放 | 按持有者和用途申请、查证或释放保留权，停用与查证删除 | 待 IDL 定义 |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 不变量 |
|---|---|---|---|
| Resource | 记录、附件、直接来源 | 一个实例的可见性 | 内容冻结，必须先证实全部对象可读 |
| RetentionClaim | 引用者和保留范围 | 一项保留权 | 仅持有方能释放，禁止过早清理 |

## 领域事件

ResourceReady 在记录、附件和来源一并提交后产生。ResourceRetired 在关闭新读取后产生。事件携带事件 ID、作用范围与实例引用，授权消费者可重放。

## 数据模型

以下为新模型的逻辑记录。跨领域 ID 为逻辑引用，精确物理类型与 DDL 待评审。

### `resources`

| 字段 | 类型 | 含义 |
|---|---|---|
| resource_id | uuid | 实例身份 |
| owner | text | 由导入者或生产 Job 确定的所有者，不接受设备自行指定 |
| definition_id | uuid | 声明身份 |
| descriptor_digest | bytea | 写入时的结构摘要，用于核对解释依据 |
| source_key | text | 生成或导入幂等键 |
| record_key | text | 类型化记录的内部 S3 定位 |
| digest | bytea | 记录和附件清单摘要 |
| state | text | 可用性与回收状态 |
| intent | jsonb | 期望清单和待核验动作 |

#### 约束与索引

按 `(owner, resource_id)` 定位，生成或导入来源在 `(owner, source_key)` 下唯一。按归属、声明和状态索引。[跨入口访问](../../workflow/0006-platform_access/platform_access.md)逐项核对归属和用途，工作区绑定不隐含内容授权。不同来源可生成相同字节。

### `artifacts`

| 字段 | 类型 | 含义 |
|---|---|---|
| artifact_id | uuid | 附件身份 |
| resource_id | uuid | 所属实例 |
| field_path | int[] | 附件字段号路径 |
| ordinal | int | 列表顺序 |
| object_key | text | 正式对象键 |
| sha256 | bytea | 核验后的摘要 |
| size_bytes | bigint | 核验后的字节数 |
| content_type | text | 检查后的类型 |

#### 约束与索引

唯一 (resource_id, field_path, ordinal) 和 object_key。纯结构化实例可以没有附件。

### `provenance`

| 字段 | 类型 | 含义 |
|---|---|---|
| output_id | uuid | 输出实例 |
| source | text | import 或 generation，后者表示由作业交付 |
| evidence_kind | text | 交付证据类别，区分本人选图、可核验执行回执和缺少进一步证明 |
| job_id | uuid? | 生成时必填 |
| step_run_id | uuid? | 生成节点 |
| dispatch_id | uuid? | 获选派发 |
| candidate_id | text? | 候选身份 |
| output_port | text? | 输出端口 |
| output_ordinal | int? | 生成结果在该端口的序号，单值为 0 |
| inputs | jsonb | 具名输入实例、声明 ID、输入端口、序号、字段号路径和证据范围 |

#### 约束与索引

output_id 唯一，生成时按选中派发、候选、端口和输出序号唯一。导入无生成字段。按 job_id、step_run_id 和输入资源 ID 建反查索引。由 Job 固定计划定位流程版本、Recipe、能力与绑定。

自动图片任务保存 `worker_generated` 及所属 Job。输出内容可能是执行端为满足附件大小限制生成的副本，资源摘要只对应实际交付的字节。没有参考图时，仍按 Job 追溯来源。

[交互式单步执行](../../workflow/0002-execution/execution.md#desktop-image)的本人选图必须标明证据类别，展示为“任务交付 · 本人选图”。可回溯原 Job、能力声明、操作号、原序号和交付摘要。请求指定的目标网站不能当作产物来源证明。零参考图保留作业来源，输入边为空。脱离任务手动导入的图片只记导入。证据类别按冻结的交付方式及实际证据裁定，不能由客户端自报升级。

同一资源可多次出现在输入列表中。保留每个位置，展示节点可去重，边不能丢失。依赖只能来自获选派发已固定的输入。对外区分“本次请求提供”“能按输出映射证明”和“执行端附带证据”。若生成模型一次返回多张图片且没有逐项证据，每张图仅可展示共同请求范围，不能断定每张图用了某张参考图。

### `retention_claims`

| 字段 | 类型 | 含义 |
|---|---|---|
| resource_id | uuid | 被保留实例 |
| holder | text | 工作流、作业或消费者的授权身份 |
| reference | text | 持有方引用 |
| expires_at | timestamptz? | 到期或显式释放 |

#### 约束与索引

主键 (resource_id, holder, reference)。释放时重查有效引用。

### `uploads`

| 字段 | 类型 | 含义 |
|---|---|---|
| upload_id | uuid | 上传凭据对应的记录 |
| subject_id | uuid | 获准写暂存的主体 |
| source_ref | text | 派发或导入请求 |
| manifest | jsonb | 暂存键、大小、摘要和类型 |
| expires_at | timestamptz | 上传期限 |
| state | text | 待验收、已消费或作废 |

#### 约束与索引

暂存键唯一，按到期时间扫描。

### `resource_events`

| 字段 | 类型 | 含义 |
|---|---|---|
| event_id | uuid | 消费去重键 |
| scope | uuid | 订阅范围 |
| position | bigint | 范围内的提交顺序 |
| resource_id | uuid | 实例 |
| kind | text | ready 或 retired |

#### 约束与索引

唯一 (scope, position)。同一范围用事务锁分配提交顺序，避免并发事务产生跳过的游标。

## 能力详细说明

1. 外部导入以请求标识去重，生成按节点运行、轮次、输出端口和序号去重。拒绝同键不同内容。所有对象键由服务产生。
2. 类型化记录和附件逐一核验。按 ID 查读时按本服务规则验证调用主体、资源授权和 ready 状态，返回描述符引用、摘要和短期 GET 权限。
3. 通过 output_id 回溯或按输入反查。逐条校验可见性，截断无权分支，不能泄漏隐藏节点的提示词和 ID。
4. 回收先关闭新读取，检查保留权和未决操作，再按清单删除并核实。保留最小审计标记，不能从消费者删标签推断可回收。

5. 对有权访问的起点按上游或下游展开。以输入、输出、端口、序号和字段范围标识关系。跨 Job 复用沿相同资源继续，不创建虚假生产者。按节点、关系数与深度限制，分页重查权限，不显示无权分支的标识、参数或数量。显式区分导入终点、已授权但已回收的审计记录和分页未完。来源缺失属于故障，不能将其解释为导入。
6. 以持有方、用途引用与资源身份申请、查询、释放保留权。可读且获准的实例才允许新增。去重后返回同一保留凭据，同一用途不借用其他消费者的引用。释放不级联删除其他人的资产或已有来源。

## 关联关系

依赖[声明](../0001-resource_definition/resource_definition.md)，供[执行](../0004-execution/execution.md)引用。登记与对外交付见[资源交付](../../../workflow/0001-resource_delivery/resource_delivery.md)。参见[术语](../../CONTEXT.md)。

**内容与结构**　Resource 保存本次不可变输入或输出，绑定稳定声明 ID。当前读取使用当前描述符。历史查证以当次计划内固定的必要字段说明、输入摘要、原始二进制和实际端口为准。结构摘要本身不能还原字段。新提交仍检查当前规则和字段可用性。
