# 在现有 Media Infra 中发布 Workflow

Workflow 提供者独立发布 [ServiceSpec](0001_service.yaml) 和工作区面板。Media App 按目录 ID `media-workflow` 引用并绑定它。服务安装、工作区启用和用户授权分别核验。

## 运行身份

Infra 模式下，`workflow/cmd/catalog` 用部署方固定的签发者和 JWKS 地址验证平台凭据。按[运行授权设计](../../docs/ddd/workflow/workflow/0006-platform_access/platform_access.md)配置该实例的运行授权，确保服务地址、面板和操作范围一致。发布令牌只供发布任务使用。

以下命令从仓库根目录启动测试服务。先准备独立的测试数据库，注入 `CATALOG_DSN`，替换示例签发者和公钥地址。`CATALOG_INFRA_ISSUER` 要与 Infra 身份策略中的 `issuer` 完全一致。`CATALOG_INFRA_JWKS_URL` 指向该实例的 identity 公钥端点。两项同时配置，使用 HTTPS，回环联调可用 HTTP。

```bash
export CATALOG_INFRA_ISSUER=https://infra.example.com
export CATALOG_INFRA_JWKS_URL=https://infra.example.com/.well-known/jwks.json
(cd workflow && go run ./cmd/catalog -migrate -listen 127.0.0.1:18093)
```

| 请求 | Workflow 获取的主体及限制 |
|---|---|
| `POST /mcp` | Agent 由 `agent_gateway` 转发。签名主体为工作区所有者。清单和执行按 `operations` 过滤。获批的托管制片会话可新建草稿。不能修改、发布或执行 |
| `GET /api/session` | 面板由 `control_plane` 转发。签名主体为当前浏览者。`operations` 需含 `session.read`，`write_operations` 逐项给出写提示，非空时才返回 `read_only=false`。不创建 Workflow Cookie |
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

## 2. 打包和预览

管理员在 Infra 管理页为 `media-workflow` 登记实际提供者，将首次响应中的发布凭证交给受信的发布任务。已登记的服务先核对提供者，保留原 ID。**只在发布任务中注入 `SERVICE_CREDENTIAL`**。不用向面板、Worker 或 App 分发，也不需要插件管理员令牌。

先构建面板。若 PATH 中已有可信的 `infra` 可跳过前两行。下面的本机脚本固定连接 `http://127.0.0.1:18000`，只有 `prepare` 是离线操作。每份制品使用一个尚不存在的发布目录。

```bash
export INFRA_CLI="$(mktemp -d)/infra"
(cd ../media_infra && go build -o "$INFRA_CLI" ./control_plane/cmd/infra)
npm --prefix ui_workflow run build:plugin
python3 -IB -m unittest discover -s deploy/scripts/0002_platform
tool=deploy/scripts/0002_platform/0002_local.py
release=ui_workflow/dist/release-1.0.0
python3 -IB "$tool" prepare --gateway 172.20.0.1/16 --version 1.0.0 --release-dir "$release"
# 在凭证已经注入的发布任务中运行
python3 -IB "$tool" preview --release-dir "$release"
```

- `prepare` 固定 `service.yaml`、相对路径 `dist/media-workflow.js` 和 SHA-256。CLI 在上传前再次核对脚本。首次迁入要与已安装的独占插件版本、实际字节、懒加载方式和归属一致。新内容使用新版本号。
- [完整模板](0001_service.yaml)申请所有已集成的操作。逐项评估实际用途。仅供查询时可在 `prepare` 后追加 `--panel-read-only --exclude agent:create_workflow_draft --exclude app`。可多次使用 `--exclude 来源:操作`，移除面板写操作会同步移除会话提示。预览不足以授予调用权。
- 查看 `current`、`pending`、`missing`、`removed` 和 `affected_bindings`。只有批准对应的私网目标后代理才会转发。v2 的授权在线管理，无须修改网桥白名单文件。公网使用 [0001_register.py](../scripts/0002_platform/0001_register.py)，打包改用 `--service-origin https://实际服务域名`，在线命令配置 `PLATFORM_URL`。

## 3. 提交、授权与核对

```bash
# 首次登记基准为 0，以后填预览中的 current.version。REQUEST_ID 在同一次发布重试时保持不变。
python3 -IB "$tool" submit --release-dir "$release" --base-version 0 --request-id "$REQUEST_ID"
python3 -IB "$tool" status
# 如需撤回未生效的候选，使用 pending.version 和 pending.digest
# python3 -IB "$tool" withdraw --version "$PENDING_VERSION" --digest "$PENDING_DIGEST"
```

1. 若预览返回 `confirm_digest`，先核对受影响的工作区，再向提交命令传 `--confirm-digest`。替换候选须用新请求 ID，另带 `--replace-version` 指定待替换版。响应不明先查状态，再按原 ID 和原参数重试。
2. 管理员核对候选版本、摘要、`policy_revision` 和缺口。私网、脚本和需要的运行访问按[平台接入标准](../../../media_infra/docs/interface/service_spec.md)审批。App 只给实际客户 ID。Agent 建稿限定在指定用户、客户端和制片角色。面板 GET 与 POST 的写操作配对审批。不要把设备接单权限授予任何页面。
3. 以 `current.digest` 等于预览的声明摘要为准。插件版本、脚本摘要和服务声明版本是不同字段。候选未生效时保留原生效版。若已批准但未切换，先核对审批缺口和影响确认。已生效的回退按当前基准重新发布可信制品。

## 4. 消费与验收

1. 以测试账号核对服务目录、已启用插件清单和面板归属。使用方在 AppSpec 的 `mcp_servers.media-workflow.url` 引用目录中的完整地址，只给需要的角色添加 `mcp` 绑定，保持 `identify_caller` 关闭。登记本身不会自动开通工作区。
2. 分别检查 Agent 工作区所有者、App 托管用户和面板浏览者的签名主体。普通账号与 App 托管账号即使已绑定也不会自动共享数据。Agent 经 Infra 网关完成 `initialize`、`tools/list`，再调用 `list_workflow_capabilities`，参数为 `{"items":[{"input":{"limit":10}}]}`。
3. 打开已绑定工作区，验证懒加载的脚本注册了 `media-workflow`。按浏览器网络请求顺序检查 `GET /_saas/media-workflow/session` 返回的主体与只读状态，以及 `POST /_saas/media-workflow/catalog` 返回的业务数据。使用可写测试账号保存一条虚构草稿，重新打开核对修订号。只读身份不得写入。
4. 无绑定或禁用时检查入口，直接请求仍须授权。退出后换账号，确认前一主体的数据不可见。不要向浏览器分发 Workflow 服务凭据。面板加载成功不代表业务请求成功。视频生成另需[能力授权和在线 Worker](../../workflow/biz/workflow/runtime/README.md)。
