---
name: execution
description: 将具名资源输入转为可追踪的节点调用
participants: [Agent, media_workflow, Conductor, Worker, S3]
domains: [workflow_definition, resource, capability, execution]
---

# 接受 Job 到选定输出

| 触发 | 前置条件 | 成功结果 | 失败结果 |
|---|---|---|---|
| 以指定计划和具名 resource_id 提交 | 主体有运行权限，每个实例可读且类型版本精确相等 | Job 返回具名输出 ID 和生成关系 | 明确失败、已取消或结果待查证，保留已登记节点产物 |

```mermaid
sequenceDiagram
  participant A as 用户或 Agent
  participant W as 执行用例
  participant J as Job 与 Dispatch
  participant C as Conductor
  participant P as Worker
  participant S as 资源登记
  A->>W: 计划版本、输入、提交键
  W->>J: T1 BEGIN 校验输入并固定快照，Job 和启动意图 COMMIT
  W-->>A: job_id
  W->>C: 调和器按 Job 关联键启动并查证
  W->>J: T2 BEGIN 绑定唯一引擎执行，更新运行态 COMMIT
  P->>W: 使用 Worker 凭证拉取
  W->>C: 在有权的池领取就绪任务
  W->>S: 读取选定上游实例，按字段号构造请求
  W->>J: T3 BEGIN 校验当前代次、资格，登记派发与租约 COMMIT
  W-->>P: 受限请求、派发 ID、截止时间
  P->>W: 心跳，提交执行回执与候选
  alt 取消、过期或旧尝试
    W-->>P: 拒绝新结果，保留审计
  else 当前尝试
    W->>J: T4 BEGIN 去重并固定候选及回执，结束租约 COMMIT
    opt 明确审批
      W-->>A: 候选与决策轮次
      A->>W: 选择或重新生成
      W->>J: T5 BEGIN 只接受该轮一次决定 COMMIT
    end
    W->>S: 按选中候选登记，见资源交付
    S-->>W: 可读实例、已持久化的节点完成意图
    W->>C: 调和节点完成并释放下游
    W->>J: T6 BEGIN 核对引擎终态与所有输出，记录 Job 终态 COMMIT
  end
```

## 步骤说明与状态

- Job 属于执行领域。`accepted → running → succeeded / failed`，可在非终态进入 `cancelling → cancelled`。引擎结果不明时保留未完成意图，释放前先对账。审批等待是节点状态，独立分支仍可继续。
- StepRun 从等待到可领取、执行中、待选或待登记、已完成。单候选且无需审批时自动选中。拒绝本轮重生递增 generation，基础设施重试递增 attempt。已完成节点不可改写。只有被选中并完成登记的端口才能供下游读取。
- Dispatch 从持有租约到已接受、失败、失效三种终态之一。每次心跳重查绑定与代次，旧 Worker 不能续新租约。引擎轮询和数据库之间中断时，通过原任务 ID 对账或等租约释放，不凭客户端陈述创建派发。

## 关键参数与一致性边界

| 事务 | 参数来源及原子事实 | 事务外 |
|---|---|---|
| T1 | 调用方提供 key，服务按主体、工作区、键去重，固定计划、输入、Job、启动意图 | 启动引擎 |
| T2 | 引擎返回 execution_id，条件绑定 Job，重复执行实例隔离 | 领取任务 |
| T3 | 服务分配 dispatch_id，绑定 step、generation、attempt、worker、租期 | 签发本次文件权限，调用供应商 |
| T4 | Worker 报告回执键和结果摘要，服务固定候选集或失败分类 | 大文件已写隔离暂存区，不在事务中上传 |
| T5 | 主体提交 decision_key、generation 和候选 ID，锁定本轮决定或生成下一轮意图 | 重生重新派发，接受走[资源交付](../../../workflow/0001-resource_delivery/resource_delivery.md) |
| T6 | 无待执行节点、所有输出已就绪且引擎成功才确认成功 | 外部投影可能滞后 |

## 权限、幂等与补偿

| 失败或竞争 | 规则 |
|---|---|
| 未授权或用户撤销 | 工作区来自已验证身份，调用前重查授权。单独校验 Worker 所有者与能力范围。断开 Agent Session 不取消 Job |
| 提交响应丢失 | 以相同键和语义摘要返回同一 Job，参数不同报冲突。引擎超时先按关联键核实 |
| 回执重送或晚到 | 已验证同一 Worker 的已接受同摘要回执可重放确认。不同摘要报冲突。旧租约未曾接受的结果不得登记 |
| 供应商超时或进程重启 | 同一次逻辑生成使用稳定调用键，已确定失败才按策略退避重试。无幂等且无法查询时转人工核实，禁止自动再次计费 |
| 两人审批、取消和完成竞争 | 同轮首个条件写生效，后者重取当前状态。发起取消时先持久化禁止派发的意图，再终止引擎。已完成资源保留，未发布暂存对象回收 |
| 引擎回写失败 | 重读持久化的完成意图，只重送同一结果。终态不匹配时隔离查证，不重跑供应商 |

结果事件由资源交付产生。对外可按 Job ID 查询执行状态、输入输出及每一条有权限的来源关系。
