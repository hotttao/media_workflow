# 能力执行端

[服务地图](../CONTEXT-MAP.md) · [执行协议](../media_workflow/workflow/0002-execution/execution.md) · [旧实现](../../../media_worker/README.md)

个人 Worker、自定义 Worker 和托管执行器可实现同一版本的能力。个人及自定义 Worker 向 Workflow 领取已授权任务，托管执行器通过受控池接收。内部渲染、复用、恢复和完成任务由 Workflow 自己消费。

| 对象 | 本地事实 | 权威边界 |
|---|---|---|
| WorkerInstance | 实例标识、支持版本与并发能力 | Workflow 验证凭证和绑定，决定分发 |
| ProviderInvocation | 供应商请求标识、输出与错误分类 | 执行器负责幂等和不明回执的查证 |
| PendingResult | 本地待交付的原结果与交付键 | 收到对应 Dispatch 确认才停止重送。过期结果留作诊断 |

第三方实现只接触本次允许读取的字段和短期对象授权。不得拿到平台凭证、工作流数据库、Conductor 管理权限或桶密钥。GPT、豆包适配保留在执行端，供应商密钥不进入流程。受托处理明文前需明确用户授权。
