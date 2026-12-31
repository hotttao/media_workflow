# 能力执行端

[服务地图](../CONTEXT-MAP.md) · [执行协议](../workflow/workflow/0002-execution/execution.md) · [术语](CONTEXT.md) · [执行端调用](domain/0001-invocation/invocation.md) · [交付恢复](workflow/0001-delivery/delivery.md)

插件作者可为一个服务发布多个节点，每个节点固定资源端口、请求和结果签名。执行端实现模型、算法、第三方 API 和依赖。Workflow 仅解释声明、构造请求、调度和验收资源。

| 方式 | 谁访问谁 | 谁有权回执 |
|---|---|---|
| `web_api` | 托管转发器向 Workflow 领取任务，向预先绑定的 Web API 发送标准调用 | 持有派发租约的转发器。远端仅返回结果或操作 ID |
| `local_pull` | 用户本地进程主动通过 Worker Web API 领取、续租和回写。可调用本机函数或本机 HTTP 服务 | 持有派发租约的本地实例。无需公网入站服务 |

两个执行者使用同一套[所有者授权和执行绑定](../workflow/workflow/0006-platform_access/platform_access.md)、任务信封、幂等键和产物规则。用户在工作区启用服务不能授予设备接单资格。工作流内引用的是已授权的绑定，不能由 Agent 提供目标 URL、脚本或凭证。停用一个执行者只影响它的绑定。切换到另一个执行者需要明确重新选择并发布。

| 对象 | 本地事实 | 权威边界 |
|---|---|---|
| WorkerInstance | 实例标识、支持版本与并发能力 | Workflow 验证凭证和绑定，决定分发 |
| ProviderInvocation | 逻辑调用 ID、供应商操作标识、输出与错误分类 | 执行者负责幂等和不明回执的查证 |
| Web API 端点配置 | 实现地址、认证和撤销状态 | 经授权的运行环境解析连接引用，端点或信任主体变化须重新绑定 |
| PendingResult | 本地待交付的原结果与交付键 | 收到对应 Dispatch 确认才停止重送。过期结果留作诊断 |

第三方实现只接触本次允许读取的字段和短期对象授权。不得拿到平台凭证、工作流数据库、Conductor 管理权限或桶密钥。GPT、豆包适配保留在执行端，供应商密钥不进入流程。受托处理明文前需明确用户授权。
