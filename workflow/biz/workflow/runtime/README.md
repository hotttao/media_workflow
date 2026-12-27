# Workflow 本地任务

先按[独立站启动方式](../../../../README.md)应用 catalog 迁移，打开「运行」。选择已发布的版本，上传 PNG、JPEG 或 GIF，再运行。可点击任意输入、输出或来源边上的资源 ID 进行追溯，也可以把已有图片用于下一次任务。单次上传最多 1 MiB、1200 万像素。图片按照声明 ID 校验归属，保存为独立附件，不解析成任意 Protobuf 业务字段。

- 本地执行支持原图复制、水平翻转、灰度、顺时针旋转和中心特写。特写默认保留中间一半宽高，指定 size 后按像素裁切，不放大。旋转默认 90 度。GIF 的变换只取第一帧，复制保留原始字节。
- 发布计划按拓扑顺序执行。每个根节点读取 inputs.image，各步按 links 的具名端口消费上游结果。Job.outputs.image 是最后一步的输出，所有已完成分支可从 steps[].outputs 读取。外部设备允许多个具名输入。每个节点的资源、端口、来源和任务进度原子保存。
- 任务、每次发布的计划副本及不可变附件保存在 PostgreSQL。此版本使用数据库轮询，不依赖 S3、Conductor 或收费供应商。资源引用释放仅解除保留关系，不回收原始数据。
- 取消使当前租约失效，已选中间结果仍可追溯。任务失败或取消后，重试会按原发布和输入创建新 Job，重做全部步骤。已撤下的版本拒绝新任务，之前提交的运行保留原计划。

## 可信设备示例

在专用队列发布一个能力为 builtin.copy、绑定为 pull:demo 的节点。提交后在受信任的本机终端运行下列命令。凭据需具备该主体的写权限，设备名只控制队列路由，同一主体的可写令牌可操作该主体的所有队列。不要把令牌交给未受信设备。

```sh
read -rs CATALOG_WORKER_TOKEN
export CATALOG_WORKER_TOKEN
python3 -IB worker/tools/catalog/pull_copy.py --port 18093 --device demo
unset CATALOG_WORKER_TOKEN
```

示例通过 MCP 的 claim_job_step 领取一个任务，get_resource 取图，complete_job_step 完成交付。续租用 renew_job_step，传 job_id、operation_id 和 lease_id。60 秒内未续租只允许原队列重新领取，操作编号保持不变。reconcile=true 时应按原操作编号查证供应商状态。未能确认结果时停下，不再发起收费调用。已知失败可用 failed=true 代替 content_base64。回执丢失用原 request_key 重投，过期或取消后的新回执被拒绝。查证和供应商去重由接入者实现。

## 复验

在 workflow 模块运行 `go test ./biz/workflow/runtime ./cmd/catalog`。提供 RUNTIME_TEST_DSN 时增加隔离 schema 的 PostgreSQL 集成测试，账户需要建 schema 权限。测试覆盖链式变换、重复复用、跨任务来源、租约过期、取消、失败重试、回滚重投和逆序降级。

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
