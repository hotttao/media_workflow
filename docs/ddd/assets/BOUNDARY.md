# 外部使用方 · media-agent 的资产管理子域

[服务地图](../CONTEXT-MAP.md) · [登记与消费](../workflow/0001-resource_delivery/resource_delivery.md) · [字段变更](../workflow/workflow/0005-field_change/field_change.md)

商品、人物、分类及检索范围由 media_app 定义。商品与 Scope 是多对多关系。Agent 通过资产 MCP 或获准共享的知识库检索信息，来源服务按自身策略核验权限。平台工作区只提供调用上下文。

- 应用将业务资料需要的 Protobuf IDL 编译为描述符登记到 workflow，保存稳定 `definition_id`。只保留一个当前定义。需要删字段时先修改关联流程或明确确认删除相关流程，核实已无工作流引用后才允许删除字段。
- 资产资料有当前值。工作流以 `resource_id` 使用本次输入。资料内容变更后，下一次输入可登记为另一个资源。应用记下本次选用的资产、用途、位置和资源 ID。相同资源可能属于多个商品。
- 生成关系由 [workflow](../workflow/domain/0005-resource/resource.md#provenance)维护。技术来源可以跨 Job 反查，业务选择由应用解释。解除业务关联仅释放自己的引用，不能撤销历史作业或直接删除对象。
- 资产可读、资源可交给某个执行者、能够使用某个设备或付费连接是不同操作，分别由对应服务判断。通用工作流不解析商品和人物业务权限。
