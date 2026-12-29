# 当前资源声明与可编辑的字段引用

2026-12-26 · [领域边界](../../ddd/workflow/BOUNDARY.md) · [删除流程](../../ddd/workflow/workflow/0005-field_change/field_change.md) · [整体方案](../0001_resource-workflow.md)

`workflow/cmd/catalog` 是通用工作流的登记和编辑入口，默认监听 127.0.0.1:18093。独立使用 `workflow/migrations/catalog`，从空库运行。服务不依赖原资产表、旧运行时、Conductor 或模型服务。原 `preview_workflow_bindings` 仍只投影临时样例，不能承担持久化和删字段授权。新增工具按查询、保存、预检和删除分别授权。

## 两个入口共用的调用约定

运行环境为 Go 1.26.3、Hertz、官方 MCP Go SDK 和独立 PostgreSQL 数据库。进程读取 `CATALOG_DSN`。内部服务按[运行身份](../../../deploy/0001_platform/0003_local.md#运行身份)配置信任来源。独立部署使用 `CATALOG_AUTH_FILE`，这是仅服务端可读的 JSON 数组。每项为 `{"token":"至少32个字节的随机值","owner":"标识","read_only":false}`。配置缺失、令牌重复、空主体时拒绝启动。首期在回环地址联调，服务各有自己的凭据与主体映射。调用方通过 Authorization Bearer 传令牌。工作区请求头、Agent 指令和 Scope 不能指定归属。只读身份的清单不列写工具，直接调用也拒绝。启用内部模式后，普通用户静态令牌只用于独立站登录，设备令牌只能使用授权的 MCP 操作。

`GET /health` 检查数据库。`POST /mcp` 支持 initialize、tools/list 与 tools/call，使用无状态 JSON 响应，拒绝未知 Origin 和未认证调用。工具输入的 JSON Schema 与 Go 入参同源。单次 `{"items":[{"request_key":"客户端稳定键","input":{}}]}`，1 至 16 项，写入必填 request_key，查询省略。按请求顺序逐项处理，各项独立提交。响应的 structuredContent.results 按原序返回 `{"data":{...}}` 或 `{"code":"...","details":...}`，带同值 text。部分失败保留成功项。协议或工具不可见返回 JSON-RPC 错误，业务失败返回安全错误码，服务端记录错误类型但不记录凭据、输入正文或 DSN。

每项写入先按 owner 在事务内串行化，随后查询 `catalog_receipts(owner,tool,request_key,digest,result)`。前三列联合主键。摘要绑定工具和规范化输入，同键同内容返回原成功结果，同键异内容返回 `request_conflict`。业务变更和成功回执同一事务提交。冲突、取消及失败整体回滚该项。只读预检不持锁等待人确认。首期每个 owner 是一个独立授权边界，回执保留至该边界销毁。生产共享前须细分主体、撤权和保留期。

实现中 `biz/handler` 绑定工具，`biz/workflow` 协调事务，`biz/service` 执行用例，`biz/domain` 和 `biz/policy` 表达规则，`biz/dal/repo` 使用事务上下文。单服务内保存业务事实，不跨库写表。主键使用服务生成的 UUID。私有对象无权与不存在统一返回 `not_found`。请求异常为 `invalid_input`，并发覆盖为 `revision_conflict`。

## 资源声明

`catalog_definitions(owner text, definition_id uuid, key text, root_message text, descriptor_set bytea, digest text)` 同一 owner 内 key 和 ID 唯一。定义只保留当前值。使用私有描述符池离线解析 base64 FileDescriptorSet，限制解码后 256 KiB、16 个文件、4096 个字段、16 层消息嵌套，拒绝缺失依赖、非 proto3 和找不到根消息。字段路径为从根消息出发的正字段号数组，最多 16 层。保留号和名称写入描述符。输入输出的名字是 MCP 协议，严禁引入人物、商品等业务类型判断。

| 工具 | input | 结果和校验 |
|---|---|---|
| create_definition | key、root_message、fields | 编辑器用 1 至 512 个 `{name,number,type,repeated}` 字段生成 proto3 描述符，统一走登记校验。类型支持 string、int32、int64、double、bool、bytes |
| describe_definition | definition_id | 返回声明摘要和字段的名称、类型、重复标志、编号路径。递归边停止，路径、深度和标签字节有限，truncated 为真时用 get_definition 看原始描述符 |
| register_definition | key、root_message、descriptor_set | 返回 definition_id、key、root_message、digest。相同声明返回同一身份，重名异内容拒绝。注册不能覆盖现有字段 |
| get_definition | definition_id | 当前声明含 descriptor_set。另提供 list_definitions 按可选 after、limit 检索摘要，默认 20，最多 100，返回 items 和 next_after |
| inspect_field_removal | definition_id、path | 返回当前 digest、待删字段名、引用清单 impacts 和可否删除。按 workflow_id 去重并保留节点与参数位置 |
| remove_definition_field | definition_id、path、expected_digest | 同一 owner 写锁下重新读取声明与引用。摘要过期拒绝，存在引用返回 field_in_use 和最新影响。无引用才更新当前描述符、保留原编号和名称并返回新摘要 |

删除嵌套字段时按实际声明消息和字段号匹配所有复用路径。删除父字段影响整条子路径。整条消息和父消息透传均视作引用。其他字段不受影响。对不能安全处理的特殊声明返回明确错误，不静默改写。拒绝给不再存在的字段新建引用。后续扩展声明修改时，新增可选字段、保号改名需验证原有 reserved 集合、按名映射和基数，禁止通过整份覆盖绕过依赖检查。

## 草稿与依赖

`catalog_workflows(owner text,workflow_id uuid,name text,revision bigint,draft jsonb)` 保存唯一当前草稿。`catalog_field_refs(owner text,workflow_id uuid,definition_id uuid,node_key text,port text,path integer[],kind text)` 为该图内每处字段引用，按 owner、definition_id 建反查索引。kind 为 draft、publishing 或 executable。草稿写入 draft 索引。已发布版本从 catalog_releases 的冻结图读取，预检也保守处理独立的 publishing、executable 记录。已受理 Job 另存冻结证据。

| 工具 | input | 结果和校验 |
|---|---|---|
| save_workflow_draft | name、nodes，更新另给 workflow_id、expected_revision | 每个节点为 `{key,inputs:[{port,definition_id,path}]}`。path 为空数组表示整条消息。可选字段用途和连线见下文。新增修订从 1 起。整图替换时校验字段路径、节点和端口唯一，同事务重建 draft 引用 |
| list_workflow_drafts | 可选 after、limit | 按 ID 升序返回 items 和 next_after。只含 workflow_id、name 和 revision，默认 20，最大 100 |
| get_workflow_draft | workflow_id | 返回 workflow_id、name、revision、nodes |
| delete_workflow_draft | workflow_id、expected_revision、confirm=true | 仅显式确认的草稿可删。存在可执行发布项时拒绝，保留历史证据。删字段命令不得隐式删除草稿 |

### 连线与发布

每张图最多 256 个节点。以下示例为 save_workflow_draft 的 input。将示例 UUID 换成实际登记的图像声明。每个根节点读取同一个作业 image，非根节点通过 links 读取具名上游输出。节点列表的先后不产生依赖。保存时检查唯一键、字段路径、目标重复赋值、环路和类型。未指定能力、图像类型或执行绑定可保存草稿，发布返回 unbound_node。

```json
{
  "name": "特写",
  "nodes": [
    {"key":"crop","inputs":[],"definition_id":"00000000-0000-4000-8000-000000000001","binding":"local","capability":"builtin.crop","params":{"size":256}},
    {"key":"finish","inputs":[],"definition_id":"00000000-0000-4000-8000-000000000001","binding":"local","capability":"builtin.rotate","params":{"angle":90},"links":[{"port":"image","source":"crop","output":"image"}]}
  ]
}
```

| 工具 | 输入与效果 |
|---|---|
| list_workflow_capabilities | 空对象返回内置能力及当前主体可用的设备能力。local 的图像端口固定为 image。crop 的 size 为 1 至 4096，rotate 的 angle 可选 90、180、270。pull:设备名 支持指定外部能力和最多 32 个互不重名的目标端口，设备名用于队列路由 |
| publish_workflow | 传 workflow_id 和 expected_revision。按稳定键拓扑排序，冻结节点、参数、绑定、引用声明的根消息和描述符，描述符原始字节合计最多 2 MiB。一次事务写入 catalog_releases 和回执。相同修订仍在发布时复用 version_id，发布新修订不会撤下旧版本 |
| retire_workflow | 传 version_id 和 confirm=true，阻止新作业。已受理作业继续使用原快照。撤下后重新发布生成新的版本身份 |
| list_workflow_releases | 可传 workflow_id、after 和 limit，按版本 UUID 升序，每页默认 20 条、最多 100 条，含已撤下版本 |
| get_workflow_release | 传 version_id 获取冻结图、状态和摘要。删除当前草稿后仍可查询 |

使用[本地执行器](../../../workflow/biz/workflow/runtime/README.md)时，发布与撤下只改变本地可执行入口。未接外部引擎发布、设备独立身份或连接凭据托管。节点 inputs 的 usage 可标注 input、template、condition、constraint、recipe、output，用于记录显式依赖和定位。图像执行器不会解析任意表达式或运行这些元数据。节点 definition_id 指向整条图像消息，保守阻止删除其任何字段。

### 能力和生成方式目录

在「生成方式」可以按名称或图像类型筛选，发布设备能力和从已有模板创建草稿。工具均复用单主体事务和逐项授权，注册不分发凭据、不检查实时在线状态，也不启动作业。

| 工具 | 输入与效果 |
|---|---|
| publish_workflow_capability | 传 key、binding、definition_id、ports。示例键 comfy.image，绑定 pull:comfy，端口 ["image"]。声明须对当前主体可读。设备名和能力键使用 1 至 96 个 ASCII 字母、数字、点、下划线或连字符，首字符为字母或数字。builtin. 前缀保留。根节点只能接收 image，其他节点可声明 1 至 32 个互不重名的输入端口，输出固定为同类型 image |
| list_workflow_capabilities | 可传 definition_id、query、after、limit，按能力键升序，每页 1 至 100 项，默认 20 项。内置能力可用于任意图像类型，外部能力必须匹配声明、绑定和完整端口集。每项的 binding、ports、output 描述其签名 |
| retire_workflow_capability | 传 key 和 confirm=true。仍有有效发布版本使用时返回 workflow_in_use。停用后不能按原键重新登记。新签名使用新键，旧草稿须明确更换能力 |
| register_workflow_recipe | 传 name 和 version_id。仅接受当前主体仍在发布的完整图，核对字段、端口和绑定后登记 recipe_id。同一版本最多保留一个有效生成方式。绑定源版本的不可变计划和摘要，不接受客户端替换图 |
| list_workflow_recipes | 可传 definition_id、query、after、limit。按 recipe_id 升序，每页默认 20、最多 100。默认仅返回可复用项，include_retired=true 可查历史。可用返回的 version_id 读取完整快照 |
| create_draft_from_recipe | 传 recipe_id 和可选 name。重查源版本、设备与当前字段，按常规保存路径创建修订 1 的独立草稿及字段索引。新草稿可以改名、换能力和重新发布。原始模板保持不变 |
| retire_workflow_recipe | 传 recipe_id 和 confirm=true，停止新复制。直接撤下来源版本也会阻止复制。既有草稿、历史发布和已受理作业保持独立 |

生成方式由不可变的发布版本支撑。字段预检通过该版本定位源工作流和节点，复制稿会产生独立的命中项。撤下源版本后复制稿仍能阻止误删字段。已撤下的模板不再接受新复制，原成功写入使用相同请求键重试时仍返回原回执。

### 字段变更的独立确认

预检读取最新草稿和所有仍可执行版本，按流程展示具体节点、端口、usage、版本与路径。先修改保存、撤下仍使用该字段的发布项，再次预检后可用 remove_definition_field 单独删除字段。

只有用户明确允许永久删除清单中的完整流程时，才使用独立写工具 cascade_remove_definition_field。传 definition_id、path、expected_digest、预检返回的 confirmation 和 confirm=true。确认绑定主体、声明摘要、字段路径、流程修订、命中位置以及受影响流程的所有有效版本。若清单变化则返回 confirmation_changed 和最新影响，须重新核对。遇到无法由本服务撤下的独立发布引用，不返回确认摘要。

每个批次项在同一事务内撤下已确认的全部版本、删除关联草稿、重新查证零引用、更新声明并写回执。失败全项回滚。已提交的独立编辑、历史快照、作业和产物保留。多项请求仍按项提交。可用专用 PostgreSQL 的 GRAPH_TEST_DSN 执行 `go -C workflow test ./cmd/catalog -run TestPublicationLifecycle -count=1`。测试只在临时 schema 内操作。


## 本地联调

启动前为此进程准备独立的空 PostgreSQL 16 数据库与权限为 0600 的 JSON 凭据文件。只允许回环监听。凭据按进程加载，撤销后重启进程。单次请求上限 2 MiB，单次 MCP 调用最多 25 秒，超时写入按原键确认。`-migrate` 显式启用磁盘 SQL 升级，使用专用库的 `schema_migrations`。缺表时拒绝启动。仅在空的验收库或备份后才执行降级，按编号逆序回退。生产环境的外部来源和真实工作区授权须单独验收。

从 `workflow/` 运行 `go run ./cmd/catalog -migrate`。原试算入口独立保留。预检根据当前主体的草稿 JSON 和生效发布引用重新计算，草稿索引缺失、残留都不能单独决定删除结果。每次检查需扫描该主体草稿，后续根据数据规模优化候选过滤。

```json
{"name":"inspect_field_removal","arguments":{"items":[{"input":{"definition_id":"00000000-0000-4000-8000-000000000001","path":[3]}}]}}
```

返回 `impacts[].workflow_id` 和 `locations[]`。按标识读取草稿并提交完整修改，保存成功后再用 `remove_definition_field`，传入原字段路径、最新 expected_digest 与该项 request_key。可选字段、真实 oneof 和 map 字段均可删除，不能直接修改 map 合成消息的键值字段。相同编号在其他消息里独立解析。

## 独立编辑页

[独立前端](../../../ui_workflow/README.md)默认构建工作流独立站和平台面板。两者共用 FlowGram 节点选择、输入编辑和引用定位。视图位置不进入草稿，节点顺序不产生依赖关系。`-web ../ui_workflow/dist/catalog` 开启同源静态站。`POST /api/session` 以本服务令牌创建 15 分钟 HttpOnly、SameSite=Strict 会话，`GET` 返回当前服务主体及只读状态，`DELETE` 注销。Cookie 写操作检查 Origin，站点仅在本机回环 HTTP 上提供。`POST /api/catalog` 接收单项 `{name,input,request_key?}`，复用 MCP 的输入校验、权限和命令执行，返回 data 或 code 与可选 details。页面提供当前声明与草稿的读写，更新提交所读修订。可修改受影响草稿并重新检查，或明确确认级联删除。发布记录页提供版本快照与撤下操作。

## 平台接入

1. Workflow 提供方维护 [ServiceSpec](../../../deploy/0001_platform/0001_service.yaml)。[发布工具](../../../deploy/scripts/0002_platform/0001_register.py)用明确的服务与平台 origin 调用 `infra service apply`。默认仅预览。`--apply` 提交，注册令牌需覆盖服务 ID 和所有来源。
2. 首次发布先运行 `npm --prefix ui_workflow run build:plugin`。使用 `--plugin --version 新版本号` 将 JS 与声明放入同一目录。CLI 使用 `PLUGIN_ADMIN_TOKEN` 预检、安装或复用 `media-workflow-web`，核对元数据后才用 `REGISTRATION_TOKEN` 提交携带插件摘要的完整声明。[面板归属](../../../deploy/0001_platform/0002_plugin.json)和运行时注册均须匹配 `ui_panel: media-workflow`。若已安装但登记失败，用同一份制品加 `--spec-only` 补交。省略插件参数时仍检查唯一启用的面板，不校验指定版本。
3. 平台应用或工作区按 ID `media-workflow` 和完全一致的 `/mcp` 地址启用。Agent 走网关。面板先读取 `GET /_saas/media-workflow/session`，再经 `POST /_saas/media-workflow/catalog` 访问服务。服务按凭据判定权限。工作区头仅作上下文。
4. [Linux 本机发布](../../../deploy/0001_platform/0003_local.md)保留面板声明，网桥允许会话读取与业务操作，禁止经桥接登录和退出。公网部署另需 HTTPS 入口，反向代理应正确设置上游 Host，避免公开本机登录和静态站。

## 任务、授权与验收

[运行与设备适配](../../../workflow/biz/workflow/runtime/README.md)覆盖图像输入、租约和结果查证。`list_workflow_releases` 按首个根节点返回 definition_id，发布时要求所有根节点接受同一类型。历史已撤下版本仍可查询。`assemble_clip` 使用本机 FFmpeg 将 1 至 6 个有序图片资源合成为静音竖屏 MP4，生成独立 Job 和有序来源边。服务不决定哪些成片可以投放。

未配置 Infra 定向凭据时，可选 `CATALOG_OAUTH_ORIGIN` 配本服务无尾斜杠的来源，`CATALOG_OAUTH_CALLBACK` 配预先批准的完整平台回调。二者必须同时设置，使用 HTTPS 或 127.0.0.1 本机 HTTP。代理保留配置的 Host。仅公开所需 OAuth、MCP 和代理接口，保留本机登录边界。OAuth 支持授权码、S256 PKCE、刷新轮换、撤销和只读降权。单实例进程内保存授权，重启后重新授权。账户、API 密钥及设备身份由部署方隔离，设备名只选择队列。

## 能力直接调用与外部视频

2026-12-27 · [设计、取舍、消息与验证](../../../../media_infra/docs/spec/0016_worker-capability-mcp.md)。复用目录、单项授权、幂等和队列。新增直接执行权限，将运行与声明发布、设备回执分开。视频能力引用独立输出类型，接受有序图片与文字。原图像流程和旧版本端口保持原行为。详见[授权、发布和调用示例](../../../workflow/biz/workflow/runtime/README.md#通过-mcp-直接调用-worker)。
