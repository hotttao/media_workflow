# 请求入口与 Agent 出口

实现前核对[服务地图](../../docs/ddd/CONTEXT-MAP.md)、[网关边界](../../docs/ddd/agent_gateway/BOUNDARY.md)和[协议说明](../../idl/README.md)。保留原版 Web 和 UI SDK 所用的路径、响应结构及流式行为。

| 流量 | 归属与验证方式 |
|---|---|
| Web 及管理接口 | [Nginx 模板](../../web/nginx.conf.template)在本地将 `/api`、`/_cg`、`/_proxy`、`/_saas` 交给 `BACKEND_URL`，保留请求路径。根据具体接口和主机定位后端，不能统一改成新的 API 前缀 |
| Agent 主动调用平台、MCP 或回调 | 由 [agent_gateway](../../agent_gateway/) 核验工作负载和会话上下文，按 [IDL](../../idl/agent_gateway/) 转发。业务授权和写入归各服务 |
| 平台访问 Agent | 通过 [agent_client](../../internal/agent_client/) 直连或经 [环境隧道](../../internal/env_tunnel/) 访问。实例放置、连接和生命周期归 environment |
| 渠道 Webhook | [channel](../../channel/) 负责渠道入口与消息处理，保留原始请求体和签名验证语义 |

## 实现约束

- MCP 发现、调用和代理遵循 [MCP 工具设计规范](mcp.md)。检查批量参数、逐项授权和部分失败。把内部故障转成安全的协议结果时，按 [Go 错误与日志规范](logging.md)保留诊断信息。
- 保持 HTTP 方法、路径参数、查询参数、状态码和媒体类型。在路由层保留需要原始字节的请求和顶层数组响应。主机分流、SSE、WebSocket 和文件代理单独验证。
- 区分用户身份、工作负载身份、会话凭证和注册凭证。向下游仅传递该调用所需的身份与授权上下文，日志不记录令牌或请求密钥。
- 网关不维护业务表。跨服务写入超时时，按业务操作的幂等与状态查询约定处理，不能仅根据连接断开判断操作结果。
- 本机联调使用 [Compose 配置](../../deploy/docker-compose/README.md)。当前静态 Web 与数据库的冒烟检查无法代替真实后端的路由、身份与流式测试。
