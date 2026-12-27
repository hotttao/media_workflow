# Media Workflow 开发约束

先读[全新设计评审](docs/spec/0001_resource-workflow.md)、[服务地图](docs/ddd/CONTEXT-MAP.md)和[原始需求](docs/human/0001_resource-workflow/0002_flow-abs.md)。旧项目的导入基线是 `1094dba`。新设计不承担旧接口、表、历史数据或资产依赖的兼容义务。

- 架构、编程、测试、MCP 和错误处理遵循 [Harness](harness/contributing/architecture.md)。Go 使用 Hertz 和按领域分层，Python 用于执行端工具和验证，管理页沿用 TypeScript。共享基础设施放入 `internal/`。资产管理归 media-agent 子域，包含商品、人物、分类、Scope 和入库规则。新流程核心只管理通用资源，不得依赖资产业务模块。
- 领域文档使用 [domain-modeling](.agents/skills/domain-modeling/SKILL.md)。技术评审按[仓库规范](harness/contributing/repository.md)写入 `docs/spec/` 并维护索引，记录建议、备选取舍、证据、未决项。一次只提交一个可核对的变化。
- `harness` 和脚手架来自 `media_infra@bf9d80f`。其中引用的平台服务、SDK、生成模板及平台命令示例在源仓库解释。当前仓库可执行命令见[首页](README.md)。Go 模块沿用 media_agent 根命名空间，子服务使用 workflow、worker，legacy/assets 仅为迁移样本，依赖由本地 `go.work` 解析。
- 提交前检查 `gofmt`、相关 Go 模块测试和 `harness/pre-commit`。新克隆可运行 `git config --local core.hooksPath harness`。不提交 .env、凭据、私有样本或本机执行数据。
