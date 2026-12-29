# Media Workflow

本工程独立交付 Workflow 的声明与草稿编辑器。平台面板和独立站共用 [WorkflowApp](src/pages/catalog/workflow.tsx)。原工作流的[资源列表](src/foundation/components/resource-list-layout.tsx)和 [FlowGram 画布](src/domains/workflows/components/workflow-graph.tsx)支持节点间连线、图像操作、执行绑定和字段依赖。选择节点，用「图像来源」连接上游。布局只用于查看，连线随草稿保存。保存后发布，在「发布记录」查阅冻结图或撤下，在「运行」检查作业和来源。

在「发布记录」展开有效版本的「登记生成方式」，填写名称保存。到「生成方式」按名称或图像类型筛选，选择「创建副本草稿」。换用设备时，先在同一页面发布设备能力，登记图像类型、设备名和具名输入端口，再在草稿的执行能力中选用。撤下生成方式或其源发布版本会阻止新复制。

## 本地启动

在 ui_workflow 内使用 Node 24 与 Yarn 1.22，按[配置说明](../docs/spec/0002_workflow/0001_catalog.md)为 Workflow 设置 CATALOG_DSN 和 CATALOG_AUTH_FILE。

```sh
yarn install --frozen-lockfile
yarn build
(cd ../workflow && go run ./cmd/catalog -migrate -web ../ui_workflow/dist/catalog)
```

访问 [独立站](http://127.0.0.1:18093/)，使用本服务令牌登录。开发时保持 Go 进程运行，另开终端运行 `yarn dev`，访问 [Vite](http://127.0.0.1:5173/)。开发代理保留原始 Host 以匹配会话检查。无需旧仓库、资产前端或平台。

## 构建与验证

- `yarn build` 和 `yarn build:catalog` 均生成 `dist/catalog` 与 `dist/catalog-plugin/media-workflow.js`。也可分别运行 `yarn build:standalone` 和 `yarn build:plugin`。FlowGram 的连线插件需要应用显式安装 styled-components 这个 peer 依赖。
- [插件入口](src/plugin.tsx)只注册 media-workflow，借助平台的工作区代理访问 Workflow。`yarn build:plugin` 会把样式内联到单文件脚本。用 [Infra CLI 发布插件与目录项](../deploy/0001_platform/0003_local.md)，已安装的同一制品可以单独补交服务声明。
- `yarn test`、`yarn dep-check`、`yarn knip`、`yarn i18n:check-keys` 和 [浏览器测试](contributing/e2e.md)。旧模板、作业与业务页面的测试随[组合站样本](../legacy/ui_combined/)保留。
