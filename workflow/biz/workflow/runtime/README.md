# Workflow 本地任务

先按[独立站启动方式](../../../../README.md)应用 catalog 迁移，打开「运行」。选择已发布的版本，上传 PNG、JPEG 或 GIF，再运行。可点击任意输入、输出或来源边上的资源 ID 进行追溯，也可以把已有图片用于下一次任务。单次上传最多 1 MiB、1200 万像素。图片按照声明 ID 校验归属，保存为独立附件，不解析成任意 Protobuf 业务字段。

- 本地执行支持原图复制、水平翻转、灰度、顺时针旋转和中心特写。特写默认保留中间一半宽高，指定 size 后按像素裁切，不放大。旋转默认 90 度。GIF 的变换只取第一帧，复制保留原始字节。
- 发布计划按拓扑顺序执行。每个根节点读取 inputs.image，各步按 links 的具名端口消费上游结果。Job.outputs.image 是最后一步的输出，所有已完成分支可从 steps[].outputs 读取。外部设备允许多个具名输入。每个节点的资源、端口、来源和任务进度原子保存。
- 任务、每次发布的计划副本及不可变附件保存在 PostgreSQL。此版本使用数据库轮询，不依赖 S3、Conductor 或收费供应商。资源引用释放仅解除保留关系，不回收原始数据。
- 取消使当前租约失效，已选中间结果仍可追溯。任务失败或取消后，重试会按原发布和输入创建新 Job，重做全部步骤。已撤下的版本拒绝新任务，之前提交的运行保留原计划。

## 可信设备示例

在专用队列发布一个能力为 builtin.copy、绑定为 pull:demo 的节点。提交后在受信任的本机终端运行下列命令。凭据需具备该主体的写权限，旧版未设角色的可写令牌可操作该主体的所有队列。新接入应按下文配置角色。不要把令牌交给未受信设备。

```sh
read -rs CATALOG_WORKER_TOKEN
export CATALOG_WORKER_TOKEN
python3 -IB worker/tools/catalog/pull_copy.py --port 18093 --device demo
unset CATALOG_WORKER_TOKEN
```

示例通过 MCP 的 claim_job_step 领取一个任务，get_resource 取图，complete_job_step 完成交付。续租用 renew_job_step，传 job_id、operation_id 和 lease_id。60 秒内未续租只允许原队列重新领取，操作编号保持不变。reconcile=true 时应按原操作编号查证供应商状态。未能确认结果时停下，不再发起收费调用。已知失败可用 failed=true 代替 content_base64。回执丢失用原 request_key 重投，过期或取消后的新回执被拒绝。查证和供应商去重由接入者实现。

## 复验

在 workflow 模块运行 `go test ./biz/workflow/runtime ./cmd/catalog`。提供 RUNTIME_TEST_DSN 时增加隔离 schema 的 PostgreSQL 集成测试，账户需要建 schema 权限。测试覆盖链式变换、重复复用、跨任务来源、租约过期、取消、失败重试、回滚重投和逆序降级。

## App 下单与设备自动交付

将专用 Catalog 数据库升级至 `000009_automatic_image`，再启动新版服务。旧能力的自动标记默认为 `false`。已有自动能力（含已撤下）、任务快照或自动交付资源时，回退迁移会被拒绝。

1. 由有权登记的操作者为该主体配置专用 Worker 队列与图片声明。使用新键调用 `publish_workflow_capability`，例如

```json
{"items":[{"request_key":"auto-setup-1","input":{"key":"example.auto","automatic_image":true,"ports":["images"],"binding":"pull:studio","definition_id":"<photo>"}}]}
```

2. App 通过 `list_workflow_capabilities` 核对标记、队列与图片类型，按产品规则确认后调用 `invoke_workflow_capability`。下例是 `POST /api/catalog` 的请求体。提示词去除首尾空白后为 1 至 7500 字符，按顺序提供 0 至 4 个同类型 PNG 或 JPEG 资源 ID，每张最多 1 MiB、1200 万像素。重试同一次下单要保留原请求键和输入。

```json
{"name":"invoke_workflow_capability","request_key":"auto-cup-1","input":{"capability":"example.auto","inputs":{"images":[],"prompt":"白色背景中的蓝色杯子"}}}
```

3. 作业在受理时冻结模式、绑定和提示词。设备使用独立 Worker 凭据调用 `claim_job_step`，核对 `node.automatic_image=true`、`node.prompt` 与有序输入，持当前租约读取参考图并续租。失租重领时按 `operation_id` 查证，结果不明用 `pause_job_step` 报告 `result_unknown`，禁止重复提交。仅在确定尚未提交时允许以 `login_required` 或 `browser_unavailable` 暂停，获准操作者可用 `resume_job` 恢复。重领后的这两种暂停会转为 `result_unknown`。
4. 设备通过 `complete_job_step` 回传一张 PNG 或 JPEG，大小限制同输入。交付响应丢失时按原回执键和内容重试。App 用 `get_job` 读取 `outputs.image`，再用 `get_resource` 取得资源与 `evidence_kind=worker_generated`。此标记说明交付方式，无法证明具体生成来源。

```json
{"items":[{"request_key":"auto-delivery-1","input":{"job_id":"<job>","operation_id":"<operation>","lease_id":"<lease>","content_base64":"<PNG or JPEG base64>","evidence_kind":"worker_generated"}}]}
```

自动与交互式生图互斥，均只支持单步调用。两类任务分别只接受 `worker_generated` 和 `user_selection`。面板展示能力和来源，画布排除这两种签名。

## 本人选图的桌面任务

交互式签名由迁移 `000008_interactive_image` 引入。已登记相关能力、作业或产物时不能回退此迁移。此能力仅支持单步调用，未加入多节点画布。桌面端保管浏览器配置，用户自行在网页提交、下载，在桌面预览并选择一张结果。Workflow 只核验任务、输入、派发和交付的文件，不认证具体网站、模型或账号生成了图片。

1. 为托管主体登记可用的图片资源声明。配置一条由本人这台设备独占的队列，如 `pull:chatgpt`。在 `CATALOG_AUTH_FILE` 中为同一主体单独配置 `role=worker`、`read_only=false` 和这一 `binding`。不要复用用户令牌或工作区令牌，勿将设备凭据传给网页。
2. 在有发布权限的独立页面打开「生成方式 → 发布设备能力」，执行方式选「交互式生图」，填写能力标识、设备名和图像类型。示例设备名 `chatgpt`，无需输入 `pull:` 前缀。也可以用获准的管理员身份调用 `publish_workflow_capability`。替换图片声明 UUID 后，MCP 工具参数例如

```json
{"items":[{"request_key":"desk-setup-1","input":{"key":"chatgpt.image","interactive_image":true,"ports":["images"],"binding":"pull:chatgpt","definition_id":"<photo>"}}]}
```

3. 发现时读取 `list_workflow_capabilities` 返回中每项的 `interactive_image`、`image_inputs`、`binding`、`definition_id` 和 `output`。发布不表示设备在线。App 经 Infra 用户授权后，可在本人确认后调用 `invoke_workflow_capability`。仅获准查阅或建稿的 Agent 不会获得执行权。示例为纯提示词请求

```json
{"items":[{"request_key":"cup-1","input":{"capability":"chatgpt.image","inputs":{"images":[],"prompt":"白色背景中的蓝色杯子"}}}]}
```

4. 提示词去除首尾空白后为 1 至 7500 字符。传入 0 至 4 个同类型 PNG 或 JPEG 资源 ID，每张至多 1 MiB、1200 万像素。零图显式使用空数组。设备领取后按 `node.interactive_image`、`node.prompt` 和 `inputs.image_01` 至 `image_04` 核对。无图时 `inputs` 为空对象。通过 `get_resource` 读取参考图时，传当前 `lease` 和 `include_content=true`。同一张图重复使用时保留每个位置。
5. 设备按租约续期。仅在本人选定 PNG 或 JPEG 后交付，限制同输入。调用 `complete_job_step` 时，使用原派发与回执键。例如

```json
{"items":[{"request_key":"cup-selected-1","input":{"job_id":"<job>","operation_id":"<operation>","lease_id":"<lease>","content_base64":"<PNG or JPEG base64>","evidence_kind":"user_selection"}}]}
```

6. 服务端校验回执与冻结签名一致，成功后从 `get_job.outputs.image` 取得结果。通过 `get_resource`、`list_resources` 或 `trace_resource.resources` 查看 `evidence_kind=user_selection` 与来源任务 `job_id`，纯提示词请求仍有任务来源。手动导入的普通文件没有任务证明。
7. 设备可调用 `pause_job_step` 暂停。只有确认未交接、原因是 `login_required` 或 `browser_unavailable` 时，获准操作者才能用 `resume_job` 继续。结果不明时使用 `result_unknown`，禁止自动重发。失租重领后只核对原操作，不能用登录或浏览器故障绕过核查。撤销工作流任务不会撤销网页上已经发生的操作。

## 连接本机 ComfyUI

使用[ComfyUI HTTP API](https://docs.comfy.org/development/comfyui-server/comms_routes)。只在可信设备上使用自己检查过的图与节点。外部扩展可能有独立的网络访问或计费行为。适配器自身只连接 127.0.0.1，不跟随重定向。测试使用受控 HTTP 替身，未启动模型。

1. 在本机 ComfyUI 导出 API 格式 JSON。选一个 LoadImage 节点和一个只保存一张图片的 SaveImage 节点，记下节点编号。示例用 1、2。输出应小于等于 1 MiB、1200 万像素。
2. 在 Workflow 的「生成方式」中发布设备能力，能力键为 `comfy.image`，设备名为 `comfy`，图像类型使用输入声明，端口为 `image`。等价工具为 `publish_workflow_capability`，参数示例为 `{"key":"comfy.image","binding":"pull:comfy","definition_id":"声明 UUID","ports":["image"]}`。保存并发布使用该绑定的流程，在运行页提交一次任务。
3. 在仓库根运行下列命令。每次运行只领取一步。令牌、端口和文件由设备操作者提供。适配器只替换本机预选的 LoadImage 的图片名，忽略远端节点参数。

```sh
read -rs CATALOG_WORKER_TOKEN
export CATALOG_WORKER_TOKEN
python3 -IB worker/tools/catalog/pull_comfy.py --workflow /path/to/local-api.json --input 1 --output 2 --port 18093 --comfy-port 8188
unset CATALOG_WORKER_TOKEN
```

适配器在提交前将操作编号和本机配置摘要记录到 `.worker-state/comfy.sqlite3`。请保留该文件直到交付完成。以操作编号作为 prompt_id，收到响应后记录实际返回的编号。续租间隔约 20 秒。再次领取已投递任务时只能查询原有历史，默认等待 300 秒。若旧版本服务忽略客户端指定的编号且回复丢失，请人工核对原操作，避免重复提交。取消 Workflow 任务只停止接收后续结果，不会中断共享的 ComfyUI 队列。

在不启动 ComfyUI 的情况下，用 `python3 -IB worker/tools/catalog/test_pull_comfy.py` 验证成功、回执重投、提交响应丢失和无状态重领。

## 使用已授权的 LibTV 图像服务

安装并检查[官方脚本](https://github.com/libtv-labs/libtv-skills/tree/main/skills/libtv-skill/scripts)，保留其依赖文件。为单个账户发布独立的 `libtv.image` 设备能力，绑定 `pull:libtv` 和一个 image 端口。提交 Job 后，核对 Job、输入图像、设备账户、使用权和可能的费用。脚本一次只处理一个指定 Job 的一个步骤。用户在设备上提供提示词文件和自己的密钥。提示词要求仅生成一张图。上传和生成均需显式批准。

```sh
read -rs CATALOG_WORKER_TOKEN
read -rs LIBTV_ACCESS_KEY
export CATALOG_WORKER_TOKEN LIBTV_ACCESS_KEY
python3 -IB worker/tools/catalog/pull_libtv.py --scripts /path/to/libtv-skill/scripts \
  --job "$JOB_ID" --prompt /path/to/prompt.txt --approve-upload-and-charge
unset LIBTV_ACCESS_KEY CATALOG_WORKER_TOKEN
```

适配器按 [LibTV CLI 协议](https://github.com/libtv-labs/libtv-skills/blob/main/skills/libtv-skill/SKILL.md)建立会话、上传参考图、发送提示词并轮询。仅接收官方资源域名的一张 PNG 或 JPEG，附件限制同上。`.worker-state/libtv.sqlite3` 在发送生成请求前记录操作和会话，成功后保存输出。不要提交、清空或在不同账户间共享该文件。响应丢失时按原操作查询，缺少日志、结果不唯一、未知状态均需人工核查。撤销 Workflow Job 不会终止已发出的供应商请求。离线验证命令为 `python3 -IB worker/tools/catalog/test_pull_libtv.py`。本轮没有调用真实付费账户。

## 通过 MCP 直接调用 Worker

从仓库根目录进入 `workflow`，按[启动配置](../../../../docs/spec/0002_workflow/0001_catalog.md)设置专用 PostgreSQL、`CATALOG_AUTH_FILE` 和 `ffprobe`，执行 `go run ./cmd/catalog -migrate`。升级前备份数据库。迁移 000007 增加视频声明、分块暂存和 32 MiB 附件上限。已有直接作业等数据时禁止回滚。示例凭据文件需要 0600，下面的占位符分别替换为独立的高熵令牌，每个至少 32 个字符。

```json
[
  {"owner":"studio","read_only":false,"token":"<admin>"},
  {"owner":"studio","read_only":false,"role":"agent","token":"<agent>"},
  {"owner":"studio","read_only":false,"role":"worker","binding":"pull:desktop","token":"<device>"}
]
```

同一个 owner 共享资源、作业与能力。未指定角色的旧凭据保留原管理权限。只把 agent 凭据用于 Agent 和工作区 OAuth 授权，桌面程序单独使用 worker 凭据。设备只能领取该队列的作业，按当前租约读取该步输入及交付结果。每个 Muse 队列专用，其他能力使用其他队列。服务不宣称设备在线，离线时任务保持 waiting。角色限制同时生效于工具发现、直接调用和 Web 代理。

### 首次配置

在管理员 MCP 客户端连接 `http://127.0.0.1:18093/mcp`，发送 Bearer 凭据。使用已有的图片声明和单独的视频声明，或逐项调用 `create_definition`。所有工具的参数都是 `{"items":[{"input":{...}}]}`，写入项还需同级的 `request_key`。下面是两个定义的一次调用参数。

```json
{"items":[
 {"request_key":"photo-type","input":{"key":"photo","root_message":"Photo","fields":[{"name":"data","number":1,"type":"bytes","repeated":false}]}},
 {"request_key":"movie-type","input":{"key":"movie","root_message":"Movie","fields":[{"name":"data","number":1,"type":"bytes","repeated":false}]}}
]}
```

用返回的两个 definition_id 调用 `publish_workflow_capability`。队列固定在受理时的快照中。原图像画布的发布契约保持不变，视频暂只支持单步运行。

```json
{"items":[{"request_key":"publish-muse-v1","input":{"key":"muse.video","binding":"pull:desktop","ports":["images"],"definition_id":"<photo>","video_definition_id":"<movie>"}}]}
```

按[桌面执行说明](../../../../../media_desktop/README.md#muse-自动执行)启动 Worker。接入工作区时沿用 [media-workflow ServiceSpec](../../../../deploy/0001_platform/0001_service.yaml)，将示例域名换成可达的部署地址，配置 OAuth、工作区启用和 Agent 授权。无需暴露桌面入站端口。

### Agent 的调用顺序

1. `list_workflow_capabilities` 传 `{"items":[{"input":{"query":"muse"}}]}`。逐项读取 key、ports、definition_id、output 和 video_definition_id。顶层字段沿用本地图像默认值。
2. 选用同一主体、对应图片声明下的 2 至 8 个 PNG 或 JPEG 资源。需要导入时逐个调用 `import_resource`，input 含 definition_id 和 content_base64。每张至多 1 MiB 和 1200 万像素，单个 HTTP 请求上限 2 MiB。
3. 用下面的参数调用 `invoke_workflow_capability`，读取 `structuredContent.results[0].data.job_id`。同一请求重试沿用原键，改变图序或文案须另用新键。切勿在结果不明时换键重发。提示词去除首尾空白后 1 至 7500 字符。本地图片能力按声明端口顺序传 images，使用默认变换参数，省略 prompt。

```json
{"items":[{"request_key":"shot-01-v1","input":{"capability":"muse.video","inputs":{"images":["<image-id-1>","<image-id-2>"],"prompt":"让图 1 的圆球跳过图 2 的方块，固定镜头，5 秒无声。"}}}]}
```

4. 定期调用 `get_job`，传 `{"items":[{"input":{"job_id":"<job-id>"}}]}`。按项检查 code，成功以 `data.status == "succeeded"` 和 `data.outputs.video` 为准。用该 ID 调用 `get_resource` 或 `trace_resource`，input 含 resource_id。默认只取元数据。下载器可以单独请求一项并设置 include_content 为 true，避免把视频放进模型上下文。
5. paused 时读取 error，通知操作者。仅 browser_unavailable、login_required 可在排除问题后由管理员通过 `resume_job` 恢复。其余暂停需要人工核查，`cancel_job` 不能撤销已发生的站点操作。直接作业禁用 `retry_job`。

设备通过 `stage_job_video_part` 交付至多 64 片，每片最多 512 KiB。完成时 `complete_job_step` 核对同一租约、顺序、SHA-256、MP4 容器和视频流，要求声明的帧数与实际解码帧数一致。最大分辨率每边 8192 像素，时长大于 0 且至多 600 秒，解码超时 5 秒。超限、缺片和无法核验的文件不会登记为成功。每个输入按 image_01、image_02 等记录来源，允许多次引用同一张图。
