# 基线取证与目标归属

旧仓库 `media_agent@fd8facdec45a6f4064ae5f88f88ab87ca607acb7` → 本仓库 `1094dba`。提取提交树中 1,163 个文件，已逐项比对路径、模式和 Git 对象 ID。排除两份 .env、本机数据、工作树未提交修改。工作区、Harness、重分层、S3 提取和新原型都在基线之后。原始模块仍沿用 `media_agent/...` 本地模块名，无需读取源仓库。

**范围**　Workflow 后端、IDL、模型和客户端、28 对迁移、个人和托管 Worker、旧 MCP、管理站点、CLI 的 Workflow 命令包及两项上传验收、所需 Hertz 包、Conductor 和 SeaweedFS 的 Compose。S3 端口和业务校验分散在旧素材模块，结果复用测试还直接装配了其仓储，所以保留该模块作来源样本。没有导入旧平台鉴权服务、统一网关、完整 CLI 主程序或运行数据。

**阅读方法**　下表核对[Workflow IDL](../../../idl/media_workflow/) 的 50 个 RPC 和[素材 IDL](../../../idl/media_materials/) 的 42 个 RPC，以及非 IDL 入口。`covered` 指设计有承接者，`external-owner` 指目标由外部系统承接，`deprecated-with-reason` 指明确舍弃的旧能力。此表只作追溯，不表示有同名新 API 或已经实现。新功能验收另见[首页](../../../README.md)。

| 原能力 | 目标上下文 | Domain | 聚合或读模型 | Workflow | 状态 |
|---|---|---|---|---|---|
| ListCapabilities、GetCapabilityVersion | media_workflow | capability | Capability | 只读 | covered |
| CreateTemplate、UpdateTemplate、GetTemplate、GetTemplateVersion、ListTemplates、ArchiveTemplate、PublishTemplate | media_workflow | capability | Recipe | 生成方式登记与发布 | covered |
| GrantTemplate、ListTemplateGrants、RevokeTemplate、ChangeTemplateVisibility | media_workflow | capability | 生成方式授权 | 发布及运行前校验 | covered |
| CreateWorkflow、UpdateWorkflow、GetWorkflow、GetWorkflowVersion、ListWorkflows、ArchiveWorkflow、PublishWorkflow、ValidateWorkflow | media_workflow | workflow_definition | WorkflowDefinition、WorkflowVersion | publication | covered |
| GrantWorkflow、ListWorkflowGrants、RevokeWorkflow、ChangeWorkflowVisibility | media_workflow | workflow_definition | 流程授权 | publication、execution | covered |
| SubmitJob、GetJob、ListJobs、CancelJob、RetryJob、GetStepRun、RetryStepRun | media_workflow | execution | Job、StepRun | execution | covered |
| ConfirmStepRun、RegenerateStepRun | media_workflow | execution | Decision | execution | covered |
| ClaimStepRun、CompleteStepRun、FailStepRun | media_workflow | execution | Dispatch | 旧处理器已返回 410，统一使用派发 | deprecated-with-reason |
| ImportIncompleteExecution、ImportCompletedExecution、ResumeJob | 旧历史工具 | — | — | 全新实例无需续跑历史导入 | deprecated-with-reason |
| RegisterWorker、PollWorkerTask、HeartbeatWorkerTask、CompleteWorkerTask、FailWorkerTask | media_workflow | capability、execution | WorkerBinding、Dispatch | execution | covered |
| PrepareWorkerArtifactUpload | media_workflow | resource | Upload | resource_delivery | covered |
| ImportHistoricalVideoPush、GetHistoricalVideoPush、ListHistoricalVideoPushes | 素材或发布服务 | 发布业务 | 发布记录 | 外部业务管理 | external-owner |
| 两份 Health 声明及 Hertz 配置驱动的健康、诊断和文档路由 | 各自进程 | 运维 | 无 | Hertz suite | covered |
| PrepareInternalLibraryObjectUpload、UploadLibraryObject、ResolveLibraryObject、ResolveInternalLibraryObject | media_workflow | resource | Upload、Resource | resource_delivery | covered |
| UpsertGeneratedAsset、VerifyReusableGeneratedAsset | media_workflow | resource | 实例登记与读取核验 | resource_delivery | covered |
| ImportGeneratedAsset、GetImportedGeneratedAsset | 旧历史工具 | — | — | 去掉历史专用格式，使用通用导入 | deprecated-with-reason |
| GetGeneratedAsset、ListGeneratedAssets、ListGeneratedAssetsBySource、DeleteGeneratedAsset | 素材服务 | 素材目录 | 生成资源引用 | 消费和解绑 | external-owner |
| RegisterAssetKind、GetAssetKind、ListAssetKinds、UpdateAssetKind、DeleteAssetKind、BatchGetAssetKind | 素材服务 | 分类 | 分类到声明的映射 | 自有目录 | external-owner |
| CreateMaterial、GetMaterial、ListMaterials、UpdateMaterial、DeleteMaterial | 素材服务 | 素材 | 素材条目 | 自有目录 | external-owner |
| CreateProduct、GetProduct、ListProducts、UpdateProduct、ArchiveProduct、DeleteProduct | 素材服务 | 商品 | 商品 | 自有目录 | external-owner |
| CreateVirtualIp、GetVirtualIp、ListVirtualIps、UpdateVirtualIp、ArchiveVirtualIp、DeleteVirtualIp | 素材服务 | 虚拟人 | 虚拟人 | 自有目录 | external-owner |
| AssetReachability、CheckProductAccessible、CheckVirtualIPAccessible、ResolveVirtualIpForReachability、ResolveAssetByKind、AssetRead | 素材服务 | 业务对象权限 | 素材可见性 | 消费方再授权 | external-owner |

## 非 IDL 入口

| 原能力 | 目标上下文 | Domain | 聚合或读模型 | Workflow | 状态 |
|---|---|---|---|---|---|
| `/api/auth` 下 login、callback、logout、me | 平台 identity 提供身份，服务验证并管理本地会话 | 身份 | 已验证主体 | OAuth | external-owner |
| [定时循环](../../../media_workflow/main.go)中的 publication、start、review delivery | media_workflow | workflow_definition、execution | 计划和命令意图 | 发布、执行调和 | covered |
| 第四个循环 DispatchPendingResume、media_ai_history_migrate、media_ai_workflow_migrate、素材 media_ai_migrate | 历史导入 | — | — | 无历史迁移目标 | deprecated-with-reason |
| [内部任务](../../../media_workflow/cmd/internal_worker/main.go) render、finalize | media_workflow | capability、resource | 输入和选定结果 | execution、resource_delivery | covered |
| 内部任务 restore、check_result_reuse | 历史实现 | — | — | 首期省去历史续跑与跨 Job 内容缓存，保留同一请求幂等 | deprecated-with-reason |
| managed_worker 与 media_worker 注册、拉取、心跳、上传、交付、失败、本地恢复、GPT 与豆包执行器 | media_worker 和 media_workflow | capability、execution | 绑定、派发、待交付回执 | execution | covered |
| [旧工具目录](../../../media_worker/biz/policy/media_management/tools.go)中 templates 和 workflows 的 list、get、create、publish，workflows_validate，jobs_list、jobs_get、jobs_submit、capabilities_list | media_workflow | 定义、能力、执行 | 类型化读写用例 | 发布、执行 | covered |
| 旧工具 virtual_ips、materials、generated_assets 的 list 与 get | 素材服务 | 素材读模型 | 目录 | 消费方工具 | external-owner |
| [CLI 命令包](../../../media-cli/cmd/media_workflow/) 的 workflow、capability、template、job、step-run 与 submit-job，以及 [UI](../../../ui_workflow/src/domains/) 的流程与作业操作 | media_workflow | 定义、能力、执行 | 同一应用用例 | 发布、执行 | covered |
| CLI historical-publication，UI 的 asset-kinds、generated-assets、materials、products、virtual-ips | 素材服务 | 业务管理 | 外部读模型 | 消费方 | external-owner |

## 可复用事实与明确移除的依赖

- [语义编译](../../../media_workflow/biz/workflow/semantic/compiler.go)已分离领域快照与引擎编译。`string / resource_ref / resource_ref_list` 和固定媒体类型无法表达任意结构化消息。新方案按精确消息、字段号与约束编译。
- [旧执行入口](../../../media_workflow/biz/workflow/job/service.go)、[内部 Worker](../../../media_workflow/cmd/internal_worker/main.go)与[上传授权](../../../media_workflow/biz/workflow/worker_gateway/artifact_upload.go)依赖素材客户端、媒体 MIME 和组织路径。第一份提交在 `biz/service/job`，分层后移入 `biz/workflow/job`。新方案关闭对素材的反向依赖。
- [旧交付代码](../../../media_workflow/biz/workflow/worker_gateway/result_delivery.go)以引擎任务确认结果，不能仅凭旧 README 或 `worker_result_inbox` 建表脚本推断运行行为。新方案明确区分回执、选定、登记与引擎确认。
- [S3 适配器](../../../internal/objectstorage/)由 `media_materials/biz/shared/objectstorage` 提取。旧路径生成和素材白名单仍只属于导入样本。新授权以资源和派发为范围。
- [生成的路由聚合](../../../media_workflow/biz/router/register.go)没有挂载独立 health 包。旧服务通过 Hertz suite 按配置注册健康检查。IDL 条目计数不等于实际开放端点数。
- 旧 `media_worker_mcp` 验证旧网关专用委托。不能把新平台目录直接指向它。新 MCP 试算工具只看请求内样例，私有读写需另行接入已验证身份。
