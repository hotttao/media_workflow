# 在现有 Media Infra 中发布 Workflow

Workflow 提供者独立发布 [ServiceSpec](0001_service.yaml) 和工作区面板。Media App 按目录 ID `media-workflow` 引用并绑定它。服务安装、工作区启用和用户授权分别核验。

## 运行身份

Infra 模式下，`workflow/cmd/catalog` 用部署方固定的签发者和 JWKS 地址验证平台凭据。按[服务身份设计](../../../media_infra/docs/spec/0018_service-spec-identity.md)配置该实例的运行授权，确保服务地址、面板和操作范围一致。发布令牌只供发布任务使用。

以下命令从仓库根目录启动测试服务。先准备独立的测试数据库，注入 `CATALOG_DSN`，替换示例签发者和公钥地址。`CATALOG_INFRA_ISSUER` 要与 Infra 身份策略中的 `issuer` 完全一致。`CATALOG_INFRA_JWKS_URL` 指向该实例的 identity 公钥端点。两项同时配置，使用 HTTPS，回环联调可用 HTTP。

```bash
export CATALOG_INFRA_ISSUER=https://infra.example.com
export CATALOG_INFRA_JWKS_URL=https://infra.example.com/.well-known/jwks.json
(cd workflow && go run ./cmd/catalog -migrate -listen 127.0.0.1:18093)
```

| 请求 | Workflow 获取的主体及限制 |
|---|---|
| `POST /mcp` | Agent 由 `agent_gateway` 转发。签名主体为工作区所有者。工具清单和实际调用都只允许列入 `operations` 的只读工具 |
| `GET /api/session` | 面板由 `control_plane` 转发。签名主体为当前浏览者。`operations` 需含 `session.read`，同时包含授权写命令才返回 `read_only=false`。不创建 Workflow Cookie |
| `POST /api/catalog` | 面板仍按浏览者授权，App 按托管用户授权。校验实际命令及其数据归属。设备专用命令均拒绝 |

服务核验 ES256 签名、`kid`、`iss`、`purpose=service`、唯一受众 `service:media-workflow`、用户、来源、工作区或应用、操作、请求方法及路径、策略修订号和有效时间。凭据最长 60 秒，公钥缓存最多一分钟。未知公钥按需刷新，失败时拒绝。审计日志使用 `correlation_id` 关联操作。无效的 Bearer 不会回退到静态用户、Cookie 或 OAuth。

只用 Infra 时无需 `CATALOG_AUTH_FILE`。若保留独立站或设备，请额外配置权限为 0600 的凭据文件。独立站加 `-web ../ui_workflow/dist/catalog`，本机普通账号通过 `POST /api/session` 登录，使用独立 Cookie。`role=worker` 的设备只能经 MCP 使用绑定队列，不能登录页面。只有两个 Infra 配置均未设置时才启用原有静态 Bearer 和可选 OAuth 模式。

## 1. 确认目标与网桥

登录[本机 Infra](http://127.0.0.1:18000/)，查看[服务目录](http://127.0.0.1:18000/api/mcp-catalog)。如已存在服务，先核对地址和面板状态。以下示例使用 Linux 上已有的 Docker Compose 平台。所有命令从 Workflow 仓库根目录运行。

- 确认 Workflow 监听 `127.0.0.1:18093`，使用与本机平台一致的运行身份配置。
- 先读现有网桥的网关和前缀，替换下面的 `172.20.0.1/16`。容器里的回环地址不能访问宿主机。网段改变后需同步调整允许的来源、目录及使用方绑定。
- [本机工具](../scripts/0002_platform/0002_local.py)限定可信开发机上的专用网段，检查来源和 Host，拒绝浏览器 Origin。允许 `GET /api/session`、`POST /api/catalog`、`POST /mcp`。独立部署的可选 OAuth 仍有发现、注册、换码与撤销路由。仅转发允许的协议头和 Authorization。站点、登录、注销和授权确认保留在本机回环地址。公网使用受信任的 HTTPS 入口和[标准发布工具](../scripts/0002_platform/0001_register.py)。

```bash
docker network inspect media-infra_default --format '{{json .IPAM.Config}}'
# 已有桥接监听时跳过。需要启动时单独开终端，不传任何发布密钥。
python3 -IB deploy/scripts/0002_platform/0002_local.py serve --gateway 172.20.0.1/16
```

## 2. 构建插件与预览

按[前端说明](../../ui_workflow/README.md)安装 Node 24 和依赖。若可信的 `infra` 已在 PATH 中，可略过前两行。`INFRA_CLI` 是单个可执行文件路径。`preview` 固定使用目标 `http://127.0.0.1:18000`，调用 CLI 的 `--dry-run`，不需要凭据，不连接平台。版本由发布方分配，内容改变时换用新版本。

```bash
export INFRA_CLI="$(mktemp -d)/infra"
(cd ../media_infra && go build -o "$INFRA_CLI" ./control_plane/cmd/infra)
npm --prefix ui_workflow run build:plugin
python3 -IB -m unittest discover -s deploy/scripts/0002_platform
python3 -IB deploy/scripts/0002_platform/0002_local.py preview \
  --gateway 172.20.0.1/16 --plugin --version 1.0.0 \
  --release-dir ui_workflow/dist/release-1.0.0
```

`--release-dir` 指定一个尚不存在的目录，保留 `service.yaml` 和 `dist/media-workflow.js`，便于审核、移交和补交。未指定时用临时目录。脚本从模板渲染实际来源，保留 `ui_panel: media-workflow`。附加的 `plugin` 指定 `id: media-workflow-web`、版本、`lazy: true` 和相对路径 `./dist/media-workflow.js`。CLI 计算摘要，生成与[元数据](0002_plugin.json)一致的面板归属。只将摘要和引用写入服务登记请求。

## 3. 审核并发布

管理员按[接入标准](../../../media_infra/docs/interface/service_spec.md)核对提供者、服务 ID 与所有授权来源，保留其他提供者。下面是示例授权，实际修改授权时更新修订号。

```json
{
  "provider_id": "media-workflow",
  "service_id": "media-workflow",
  "allowed_origins": ["http://172.20.0.1:18093"],
  "grant_revision": "1"
}
```

仅向使用该来源的代理放行精确 origin。MCP 对应 `MCP_PROXY_PRIVATE_ORIGINS`，管理 API 对应 `CONTROL_MCP_PROXY_PRIVATE_ORIGINS`，内部模式不需要额外的 OAuth 来源授权。审批插件代码、ID、实际字节摘要、版本和平台地址后，由可信发布环境注入 `PLUGIN_ADMIN_TOKEN` 和短期 `REGISTRATION_TOKEN`，用前一步核准的同一目录发布。

```bash
export PLATFORM_URL=http://127.0.0.1:18000
"$INFRA_CLI" service apply -f ui_workflow/dist/release-1.0.0/service.yaml
```

- CLI 先预检插件，按需安装，再登记服务。检查回执中的 `plugin.state`、`catalog.state`、`catalog.changed` 和 `correlation_id`。同一插件串行发布。完全相同的重试应复用插件并返回 `changed=false`。
- 如果插件已安装且登记失败，保留制品，查清目录错误并修复。只注入 `REGISTRATION_TOKEN`，在上一条命令后追加 `--spec-only`，按同一摘要补交。上传结果未知时先查插件管理清单，避免盲目重发。
- 在受控流水线中也可将 `preview` 换为 `publish` 并省略 `--release-dir`，直接从已审核的构建结果发布。`publish --plugin --version 1.0.0 --spec-only` 可按当前构建产物提交引用。省略 `--plugin --version` 时保留面板声明，平台必须已有唯一、启用并声明该面板的插件，此时不校验具体插件版本。

## 4. 消费与验收

1. 以测试账号核对服务目录、已启用插件清单和面板归属。使用方在 AppSpec 的 `mcp_servers.media-workflow.url` 引用目录中的完整地址，只给需要的角色添加 `mcp` 绑定，保持 `identify_caller` 关闭。登记本身不会自动开通工作区。
2. 分别检查 Agent 工作区所有者、App 托管用户和面板浏览者的签名主体。普通账号与 App 托管账号即使已绑定也不会自动共享数据。Agent 经 Infra 网关完成 `initialize`、`tools/list`，再调用 `list_workflow_capabilities`，参数为 `{"items":[{"input":{"limit":10}}]}`。
3. 打开已绑定工作区，验证懒加载的脚本注册了 `media-workflow`。按浏览器网络请求顺序检查 `GET /_saas/media-workflow/session` 返回的主体与只读状态，以及 `POST /_saas/media-workflow/catalog` 返回的业务数据。使用可写测试账号保存一条虚构草稿，重新打开核对修订号。只读身份不得写入。
4. 无绑定或禁用时检查入口，直接请求仍须授权。退出后换账号，确认前一主体的数据不可见。不要向浏览器分发 Workflow 服务凭据。面板加载成功不代表业务请求成功。视频生成另需[能力授权和在线 Worker](../../workflow/biz/workflow/runtime/README.md)。
