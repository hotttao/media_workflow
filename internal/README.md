# 共享 Go 包

根目录通过 [go.work](../go.work) 管理工作区。服务使用 `media_agent/<服务名>`，共享包使用同一个模块前缀，保留 Go 的 internal 访问边界。

| 目录 | 内容 |
|---|---|
| [hertz_gen](hertz_gen/) | 独立的 `media_agent/internal/hertz_gen` 模块。包括配置、协议模型和调用客户端 |
| [hertz_infra](hertz_infra/) | [手写共享模块](go.mod) 中的 Hertz 服务、客户端、配置和 MCP 适配器 |
| [authn](authn/)、[tracecontext](tracecontext/) | 不依赖 Hertz 的调用身份和链路上下文 |
| [objectstorage](objectstorage/)、[testpostgres](testpostgres/) | 对象存储适配器和 PostgreSQL 测试辅助包 |

仓库根运行 `make pb-config` 生成配置、`make idl` 生成协议模型和客户端。使用 `make hz-gen workflow` 可同步 Workflow 的服务路由。旧资产样本的服务目录在 `legacy/assets`，按 IDL 包名使用 `make hz-gen assets`。健康路由由 ServerSuite 按配置注册。生成命令见 [deploy/idl.mk](../deploy/idl.mk)。

生成工具使用 hz v0.9.8、protoc 3.21.12、protoc-gen-go v1.36.11。生成文件随协议一起提交。服务路由仍在各自服务内，迁移目录时同步核对模块替换和镜像构建上下文。
