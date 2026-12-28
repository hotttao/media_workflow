# 在本机 Media Infra 发布 Workflow

Workflow 独立提供资源、编排、作业和来源查询能力。由提供者把 [ServiceSpec](0001_service.yaml) 提交到 Infra。Media App 和其他应用只消费同一个 `media-workflow` 服务。应用的 AppSpec、角色、提示词和数据库都不参与服务发布。

## 检查现有目录

登录 [本机 Infra](http://127.0.0.1:18000/)，查看 [服务目录](http://127.0.0.1:18000/api/mcp-catalog)。若已有 `id=media-workflow`，直接复用其完整 `url`。查不到时先核对目标平台和提供者部署。下文的发布操作只针对当前 Linux 主机上的单套 Docker Compose 平台。

## 部署方准备

- Workflow 服务监听 `127.0.0.1:18093`。保留本服务的专用数据库和权限为 0600 的 `CATALOG_AUTH_FILE`。启用内置 OAuth 时，在 Workflow 进程配置 `CATALOG_OAUTH_ORIGIN=http://127.0.0.1:18093` 和 `CATALOG_OAUTH_CALLBACK=http://127.0.0.1:18000/api/mcp-oauth/callback`。浏览器也使用 `127.0.0.1`。授权保存在单进程内存中，重启后须重新连接。
- 读取现有 Infra 网桥的实际网关和前缀。以下示例使用 `172.20.0.1/16`。网桥变更时需要同步调整来源、目录及使用方绑定。
- [本机工具](../scripts/0002_platform/0002_local.py) 仅用于可信开发机的专用 Docker 网段。它只向该网段转发 MCP、管理查询与操作、OAuth 发现和服务端换码请求。授权确认、站点、登录会话留在回环地址。它没有平台账号、Workflow 凭据或默认身份。公网部署使用受信的 HTTPS 入口和[标准发布工具](../scripts/0002_platform/0001_register.py)。

在 Workflow 仓库根目录运行以下命令。已有该监听时跳过 `serve`。需要持久运行时由本机服务管理器管理 `serve`，不要传入发布密钥。

```bash
docker network inspect media-infra_default --format '{{json .IPAM.Config}}'
python3 -IB deploy/scripts/0002_platform/0002_local.py preview --gateway 172.20.0.1/16
python3 -IB deploy/scripts/0002_platform/0002_local.py serve --gateway 172.20.0.1/16
```

## 独立发布

1. Infra 管理员按[发布协议](../../../media_infra/docs/interface/service.md)合并下列授权。保留其他提供者。调整既有授权的来源时更新修订号。
2. 在同一实例的 `MCP_PROXY_PRIVATE_ORIGINS`、`MCP_OAUTH_PRIVATE_ORIGINS` 和 `CONTROL_MCP_PROXY_PRIVATE_ORIGINS` 分别追加这个精确 origin，重载对应服务。每项只放行实际需要的来源。
3. 使用专属于 Workflow 的短期发布令牌。下述命令只发布 MCP 和管理 API。它会完整替换目录项，包括清除面板声明。已经安装面板的环境请使用标准发布工具。

```json
{
  "provider_id": "media-workflow",
  "service_id": "media-workflow",
  "allowed_origins": ["http://172.20.0.1:18093"],
  "grant_revision": "1"
}
```

```bash
# 由发布环境注入 REGISTRATION_TOKEN
python3 -IB deploy/scripts/0002_platform/0002_local.py publish --gateway 172.20.0.1/16
```

## 消费与验收

- 在 Infra 目录中确认独立条目和完整 URL。相同内容重发返回 `changed=false`。不需要发布或更新任何 App 才能查到这个条目。
- 使用方在 AppSpec 的 `mcp_servers.media-workflow.url` 引用目录值，只给需要的角色添加 `mcp` 绑定，保持 `identify_caller` 关闭。通过 [Infra 的 OAuth 流程](../../../media_infra/docs/interface/mcp.md#工作区所有者授权第三方服务)为实际工作区所有者授权。链接的普通平台账号与 App 托管用户是两种身份。
- Agent 经 Infra 网关调用 MCP。先做 `initialize`、`tools/list`，再用 `tools/call` 执行 `list_workflow_capabilities`，参数为 `{"items":[{"input":{"limit":10}}]}`。只读用户不应发现执行工具，缺少有效授权时服务返回 401。
- 应用需要管理 API 时，以有权限的用户身份向 Infra 的 `POST /_saas/media-workflow/catalog` 发送 `{"name":"list_workflow_capabilities","input":{"limit":10}}`。验证未授权账号不能读取，且只读授权不能写入。不要向前端分发 Workflow 的服务凭据。
- 视频生成另需该用户的能力声明、执行权限和在线 Worker。详见[Worker 接入](../../workflow/biz/workflow/runtime/README.md)。
