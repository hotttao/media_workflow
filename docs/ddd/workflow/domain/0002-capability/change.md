# 变更记录

## 2026-12-31　[自动生图交付](../../../../../../media_infra/docs/spec/0025_chatgpt-image-use.md)

自动图片能力与交互式能力互斥，使用独立绑定。

## 2026-12-31　[Workflow 接入 ServiceSpec v2](../../workflow/0006-platform_access/platform_access.md)

区分工作区选用服务、主体拥有能力和执行端领取租约。App 后端无需工作区即可使用本人的已授权能力。

## 2026-12-26　[Agent 画布与插件式 Worker 评审](../../../../spec/0001_resource-workflow.md)

WorkerNode 由已发布的 Recipe 投影。执行资格按节点版本和连接或本地池独立授予，用户可共享契约并保留自己的执行配额。

## 2026-12-26　资产与通用资源的边界复核

资源端口改为引用稳定声明和字段。追踪映射间接依赖，删除字段后禁止选用已失效的映射。

## 2026-12-30　[桌面生图设计](../../../../../../media_infra/docs/spec/0025_chatgpt-image-use.md)

扩展现有签名与绑定规则，允许纯提示词、有序参考图和交互式交付，避免放宽其他能力的入参约束。
