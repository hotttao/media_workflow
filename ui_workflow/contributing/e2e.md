# Workflow 浏览器测试

在本工程安装依赖并完成 `yarn build`，首次运行时用 `yarn playwright install chromium` 准备浏览器。运行 `yarn test:e2e` 会自动在 127.0.0.1 的 14173 端口预览独立产物。已有 Chromium 可设置 `E2E_CHROMIUM_EXECUTABLE`。

[独立页用例](../e2e/workflow.spec.ts)使用只读 API 样例验证桌面及窄屏下的节点选择、可见高度和请求边界。真实服务、授权失败、草稿改图、声明删除、平台代理和面板由 media_infra 的 `deploy/scripts/0003_tests/0036_media_catalog.py --web` 联调。旧组合站的登录与业务用例保存在 [迁移样本](../../legacy/ui_combined/)，不参与当前测试。
