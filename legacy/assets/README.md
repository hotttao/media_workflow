# 旧资产模块迁移样本

此目录保留导入版本的数据库迁移、业务逻辑和测试，供迁移比对及旧版组合测试使用。对应的旧接口位于 [idl/assets](../../idl/assets/)。[资产管理](../../docs/ddd/assets/BOUNDARY.md)归 media-agent 子域。新工作流不得引入本模块的仓储、处理器或类型。

从仓库根执行 `go test ./legacy/assets/...`。旧服务的启动和部署配置只供隔离联调使用。
