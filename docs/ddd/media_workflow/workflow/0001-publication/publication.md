---
name: publication
description: 把声明和节点绑定编译为固定的执行计划
participants: [Agent, media_workflow, Conductor]
domains: [resource_definition, capability, workflow_definition]
---

# 编译并发布

Agent 或用户提交一张图，得到可提交 Job 的确定版本或逐项诊断。只校验时到编译为止。

| 触发 | 前置条件 | 成功结果 | 失败结果 |
|---|---|---|---|
| 发布指定草稿修订 | 已验证主体有发布权，类型、生成方式、能力均有固定版本，并已指定执行绑定 | 返回同一发布版本与计划摘要 | 输入错误无写入，引擎未知保留待核验版本 |

```mermaid
sequenceDiagram
  participant A as Agent
  participant W as 发布用例
  participant D as 声明与能力
  participant F as 流程定义
  participant R as 发布调和器
  participant C as Conductor
  A->>W: workflow_id, revision, key
  W->>D: 校验授权并读取固定版本的端口、描述符、生成方式和绑定
  W->>W: 检查类型、字段路径、拓扑和调用投影
  alt 图非法或引用越权
    W-->>A: 拒绝，无登记
  else 可编译
    W->>F: T1 BEGIN 校验修订、依赖有效性及键，写版本、计划和待发布记录 COMMIT
    W-->>A: version_id, publishing
    R->>F: 取待发布计划
    R->>C: 按精确版本登记，回读比较定义摘要
    alt 已确认且发布意图仍有效
      R->>F: T2 BEGIN 比较版本，置 published 并完成记录 COMMIT
    else 响应丢失或撤回
      R->>F: T2 BEGIN 记下次查询或标记已撤回 COMMIT
    end
  end
```

## 步骤说明与状态

1. 从已授权命名空间装载显式版本。节点只能读流程输入或祖先的具名端口。每个节点须固定可用于对应版本的绑定，复查允许的交付范围。拒绝重复 ID、环、游离节点、空输出、缺少必需参数、目标重复赋值、类型或基数不合。输入声明顺序无关的节点按稳定键拓扑排序。列表按声明顺序。
2. 从固定输入图生成一份引擎无关计划。包括描述符内容摘要、表达式、节点版本、绑定身份与交付方式、等待期限、审批和重试策略、编译器版本。剔除画布布局、在线状态、当前时间、临时凭证和 URL。本机暂时离线不影响计划合法性。用版本化确定编码计算摘要，避免对未规范化的 JSON 或不稳定序列化求摘要。
3. 流程版本拥有 `publishing → published → retired`，另允许 `publishing → rejected / retired`。修订并发变化拒绝，撤回后晚到成功不允许恢复。发布前置条件和提交时的实际权限分别检查。

## 关键参数与一致性

| 参数或事务 | 产生者和含义 | 边界 |
|---|---|---|
| workflow_id、revision、key | 编辑器或 Agent 提供预期修订和请求标识 | 同主体、工作区、草稿和键，同摘要重取，异摘要冲突 |
| T1 | WorkflowDefinition 固定发布版本和投递意图 | 不含引擎操作，重复校验摘要和授权版本 |
| T2 | 调和器核验目标名、版本与摘要 | 仅条件更新当前版本，完成后该版本可用 |

## 权限、重试与补偿

| 场景 | 处理 |
|---|---|
| 用户断线、会话结束 | 已提交的发布独立继续，以版本 ID 查证。Session 仅用于审计 |
| 权限失效、缺失或版本冲突 | 失败关闭，不暴露其他租户的声明，不自动改选版本 |
| 引擎暂时离线、超时 | 退避后先查询，确认不存在才用同一引擎键重新登记 |
| 同键不同定义、撤回 | 隔离冲突并告警。撤回的引擎定义不可启动，待确认无引用再回收 |

结果事件为本地发布记录的状态变化，提交方按版本读取，不依赖外部订阅。
