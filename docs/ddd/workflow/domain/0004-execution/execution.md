---
name: execution
description: 确定哪一次派发产生了有效候选、哪份产物属于本次作业
dependencies: [workflow_definition, capability, resource]
related_workflow: [platform_access, execution, resource_delivery]
---

# 作业与节点执行

确定哪一次派发产生了有效候选、哪份产物属于本次作业。

## 边界

Job 保存执行请求与最终结果，节点可并发推进。引擎负责调度就绪任务，执行者负责供应商操作，资源领域确认可读性。引擎状态和连接状态均不能单独判定业务成功。

## 能力清单

| 能力 | 决定 | 接口 |
|---|---|---|
| 提交、重新运行与取消 | 按请求身份去重，控制终态 | 待 IDL 定义 |
| 领取、心跳与交付 | 按授权和有效租约确认回执 | 待 IDL 定义 |
| 选择与重生 | 冻结选择或递增生成轮次 | 待 IDL 定义 |
| 完成 | 核验端口并封存结果 | 待 IDL 定义 |

## 聚合与不变量

| 聚合根 | 包含对象 | 一致性边界 | 不变量 |
|---|---|---|---|
| Job | 计划、输入、终态 | 单次提交或终态竞争 | 已确认终态不可回退 |
| StepRun | 当前轮次、逻辑调用、候选、决定 | 节点的一次选择 | 每轮只允许一次有效决定，选中后禁止替换 |
| Dispatch | 实例、租约、回执摘要 | 一次尝试 | 只有当前实例可交付同一回执 |

### 图片单步执行

Job 的冻结节点携带交付方式。自动执行以 `operation_id` 关联本地生成记录，续租和重领不产生新的外部调用意图。自动模式只接受 `worker_generated`，交互模式只接受 `user_selection`。队列凭据、主体或证据不匹配时不得产出资源。

Job 接受单步能力快照作为计划。按授权主体和请求键查重，必须比对提示词、能力、目标、输出声明、交付方式与有序输入摘要。操作号在重领时保持不变，续租只延长本次派发。等待本人不构成网站受理。

| 状态 | 允许的变化 | 决定方 |
|---|---|---|
| 等待设备 | 固定目标领取后运行，撤销时取消 | Job、Dispatch |
| 运行中 | 有效交付才成功。交互中断或结果不明可暂停，失租重领仅核查原操作 | StepRun、Dispatch |
| 暂停 | 已证实未交接的阻塞可由获准操作者显式恢复。交接后未核实只能核对或取消，不得自动重排 | Job |
| 成功、取消、失败 | 终态只允许查证原确认，迟到回执不能覆盖终态 | Job |

不允许把取消、失租或重领解释为网站未执行。详情见[交互式单步执行](../../workflow/0002-execution/execution.md#desktop-image)。

## 领域事件

无独立对外事件。启动、节点完成与取消意图用于内部可靠投递。

## 数据模型

以下为新模型的逻辑记录。跨领域 ID 为逻辑引用，精确物理类型与 DDL 待评审。

### `jobs`

| 字段 | 类型 | 含义 |
|---|---|---|
| job_id | uuid | 作业身份 |
| source_job_id | uuid? | 主动重新运行时的来源 |
| owner | text | 由本次授权确定的作业所有者 |
| tool | text | 原始提交动作，例如 `submit_job` 或 `invoke_workflow_capability` |
| request_key | text | 幂等键 |
| request_digest | bytea | 计划、输入和执行选项的摘要 |
| plan_ref | record | Workflow 版本或直调签名和计划快照，包含执行方式与参数摘要 |
| inputs | jsonb | 端口到实例 ID 和摘要 |
| outputs | jsonb | 端口到最终实例 ID |
| engine_id | text | 引擎执行身份 |
| state | text | 作业状态 |
| delivery | jsonb | 启动或取消意图和查证时间 |

#### 约束与索引

按 `(owner, job_id)` 读取，原始提交按 `(owner, tool, request_key)` 去重。已绑定 engine_id 唯一。[平台调用上下文](../../workflow/0006-platform_access/platform_access.md)不要求每个作业都有工作区。

### `submission_cancellations`

| 字段 | 类型 | 含义 |
|---|---|---|
| owner, tool, request_key | 文本、文本、文本 | 指向原提交的身份与动作，区别于取消命令自身的请求键 |
| cancelled_at | 时间 | 已授权的提前取消决定 |

#### 约束与索引

按三项联合唯一。与 Job 创建串行判定，至少覆盖原请求可重放期。仅授权提交主体可取消自身委托。已经有 Job 时按既有终态处理，禁止用此记录覆盖实际结果。

### `step_runs`

| 字段 | 类型 | 含义 |
|---|---|---|
| step_run_id | uuid | 节点运行身份 |
| job_id | uuid | 所属作业 |
| node_key | text | 固定节点键 |
| generation | int | 当前生成轮次 |
| invocation_id | uuid | 当前轮逻辑调用的稳定身份 |
| attempt | int | 当前尝试 |
| wait_until | timestamptz | 本轮等待可用执行者的截止时间 |
| state | text | 节点状态 |
| chosen | jsonb | 候选 ID 与结果端口 |
| delivery | jsonb | 待回写任务与查证信息 |

#### 约束与索引

唯一 (job_id, node_key)。状态改变必须匹配预期代次。

### `dispatches`

| 字段 | 类型 | 含义 |
|---|---|---|
| dispatch_id | uuid | 派发身份 |
| step_run_id | uuid | 节点运行 |
| generation | int | 轮次 |
| invocation_id | uuid | 本轮重试共用的调用身份 |
| attempt | int | 尝试 |
| worker_id | uuid | 执行实例 |
| binding_id | uuid | 计划指定的执行绑定 |
| operation_id | text? | 远端异步受理后供同目标查证的标识 |
| task_id | text | 引擎任务 |
| lease_until | timestamptz | 服务时间截止 |
| state | text | 租约及交付状态 |
| input_evidence | jsonb | 冻结请求中每个输入的端口、序号、实例、声明 ID、字段号路径和当次解释依据与摘要 |
| receipt | jsonb | 回执键、摘要、候选清单或失败类别 |

#### 约束与索引

唯一 (step_run_id, generation, attempt)。同一节点至多一个未失效租约。同一轮次的派发必须复用逻辑调用与绑定，按 invocation_id 可查历次派发。

### `decisions`

| 字段 | 类型 | 含义 |
|---|---|---|
| step_run_id | uuid | 节点运行 |
| generation | int | 决策轮次 |
| decision_key | text | 决策幂等键 |
| subject_id | uuid | 审批人或自动策略身份 |
| choice | jsonb | 选定候选或重新生成及原因 |

#### 约束与索引

主键 (step_run_id, generation)。重复同键同决定返回原结果。

## 能力详细说明

1. 校验主体、输入可读性与计划状态，同键同内容复用 Job，否则拒绝冲突。终态后主动重新运行需使用新键创建新 Job，并保留来源 Job 引用。取消先冻结新派发，待引擎核实后终结。
2. 只给计划绑定内符合节点和资源所有者授权的本地 Worker 或托管转发器当前租约。缺少在线实例时仅等待至约定期限。禁止在重试时切换执行主体或交付方式。区分同一次供应商调用的交付重试、基础设施重试和用户主动重生。未决的外部副作用须先查证。
3. 只接受该轮候选中的一项，禁止客户端提交任意输出替换。重生保持相同输入与固定计划，另开新轮并留下原记录。
4. 节点确认时同库核验资源可读和派发归属。所有声明输出可读且引擎已核实才可成功。

5. 在返回派发前固定请求实际引用的输入。列表保留顺序和重复位置。任何同轮重投必须匹配输入、绑定与调用身份，过期的尝试不能替换证据。流程图上的可选连线本身不构成实际输入。
6. 回执丢失时允许按原提交主体、动作与请求键只读查证，不创建新 Job。取消若早于首次提交到达，应为相同键留下取消决定，后到提交不能启动。取消键与创建请求在同一幂等范围竞争。已接受的 Job 走正常取消，保留实际终态。

## 关联关系

依赖[计划](../0003-workflow_definition/workflow_definition.md)、[执行资格](../0002-capability/capability.md)和[资源](../0005-resource/resource.md)。参与[执行](../../workflow/0002-execution/execution.md)与[登记](../../../workflow/0001-resource_delivery/resource_delivery.md)。参见[术语](../../CONTEXT.md)。
