# App 下单后由 image-use 自动交付

从 `media_workflow` 根目录执行。按[自动交付协议](../../../workflow/biz/workflow/runtime/README.md#app-下单与设备自动交付)为同一用户登记图片类型和能力。此 Worker 只领取 `chatgpt.image.auto`、`automatic_image=true`、`ports=["images"]`、`binding=pull:chatgpt-auto` 的任务。为该用户和队列单独配置 `role=worker` 凭据。App 确认用户同意将提示词和 0 至 4 张有序参考图发送到指定 ChatGPT 账号后下单，保留返回的 `job_id`。

## 准备专用浏览器

使用安装了 Pillow 的 Python 3 环境。将 `MEDIA_WORKER_IMAGE_USE_CLI` 设为[桥接脚本](../image_use_bridge.py)固定版本的 image-use 文件绝对路径。确保 `chrome-use` 在 PATH，扩展已连接，专用浏览器已登录目标账号。执行 `chrome-use browsers --json`，将目标浏览器的完整 ID 写入 `MEDIA_IMAGE_USE_BROWSER_ID`。首次运行以下命令会打开专用会话并显示账号摘要，不发送提示词。

```bash
python3 -IB worker/tools/check_gpt_browser.py --image-use "$MEDIA_WORKER_IMAGE_USE_CLI" --open --enroll
```

核对浏览器和登录账号后，将 `account_sha256` 固定为 `MEDIA_IMAGE_USE_ACCOUNT_SHA256`。日常运行沿用已核对的值。更换账号前先处理未交付的旧任务。

## 领取一单

将独立队列凭据注入 `CATALOG_WORKER_TOKEN`，将 `JOB_ID` 设为 App 返回的任务 UUID。以下命令通过回环地址连接 Catalog，预检浏览器和账号后才领取。省略 `--job-id` 会领取该队列的下一单。运行期间保持浏览器连接，不编辑生成会话。

```bash
python3 -IB worker/tools/catalog/pull_image_use.py \
  --port 18093 --job-id "$JOB_ID" --timeout 600 \
  --state "$HOME/.local/state/media-workflow/chatgpt-auto"
```

任务成功后，App 通过 `get_job` 读取 `outputs.image`，再用 `get_resource` 核对 `evidence_kind=worker_generated`。普通 PNG、JPEG 按原字节交付。超过 1 MiB 或 1200 万像素时回传压缩的 JPEG 副本。私有状态目录包含输入、提示词和原图 `image-use/<生成键>/output.png`，权限设为 0700，不要放进仓库。

若断线或超时，先查作业状态。任务仍未完成且租约过期时，使用同一目录、账号和任务 ID 重领，仅查询原操作。账本丢失或身份不匹配时停止。若桥接要求人工核实，任务会暂停并报告 `result_unknown`。检查原会话，避免清空目录或重新下单导致重复生成。

离线验证使用 `python3 -IB worker/tools/catalog/test_pull_image_use.py`。测试替代生成调用，只在临时目录读写账本。
