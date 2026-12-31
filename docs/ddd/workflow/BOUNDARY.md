# 资源与流程服务边界

[服务地图](../CONTEXT-MAP.md) · [术语](CONTEXT.md) · [原有能力](../../diff/workflow/migration.md)

同一服务内按变更原因分五个领域。Job 必须能在 media-agent 离线时独立完成。服务只知道声明、权限、输入、调用与产物，对产品、虚拟人、资产分类和具体模型参数的业务含义不做推断。

| 领域 | 核心对象 | 该领域独占的决定 |
|---|---|---|
| [资源声明](domain/0001-resource_definition/resource_definition.md) | ResourceDefinition、FieldReference | 稳定类型 ID、当前 Protobuf 声明、字段身份与变更影响 |
| [能力与生成方式](domain/0002-capability/capability.md) | Capability、Recipe、WorkerNode（目录视图）、WorkerBinding | 节点签名、生成映射、可见范围和执行绑定 |
| [流程定义](domain/0003-workflow_definition/workflow_definition.md) | WorkflowDefinition、CanvasLayout、WorkflowVersion、Compilation | 人和 Agent 的同一草稿、语义修订、布局修订、发布资格 |
| [执行](domain/0004-execution/execution.md) | Job、StepRun、Dispatch、Decision | 幂等提交、有效尝试、选中候选、取消与完成 |
| [资源实例](domain/0005-resource/resource.md) | Resource、Artifact、Provenance | 真实对象、可读性、生成来源与保留权 |

## 平台接入的边界

[服务接入与授权](workflow/0006-platform_access/platform_access.md)是一条跨服务协作流程。平台维护发布资格、服务声明、运行许可与面板归属。Workflow 提供声明和脚本，在入口将有效的平台身份映射为所有者和本次获准动作，交给上述五个领域。没有第六个授权领域、单独的本地租户映射或平台许可副本。

- 归属取已验证的 Infra 用户。工作区用来约束 Agent 和 Infra 面板入口，App 后端携托管用户可在首次对话前访问。禁止按工作区、应用名、角色名或会话分割同一用户的草稿和资源。
- 服务发布改变整项服务对外声明的接口和操作。发布流程图、声明类型、登记能力或更新设备队列只改变本人业务数据。两类发布使用独立的身份、修订和事务。
- 面板与 Agent 同属一个用户时复用业务事实，动作权限按入口单独判定。凭据只在请求内有效，写入采用按所有者的短事务，外部调用和用户审批均在事务之外。

**桌面生图设计**　[交互式单步执行](workflow/0002-execution/execution.md#desktop-image)复用能力、执行与资源领域。浏览器、站点身份和人工选图由 [Media Desktop](../../../../media_desktop/docs/ddd/desktop/BOUNDARY.md)持有。交互式绑定不授予无人值守资格，平台按可证明的事实描述资源来源。

**插件边界**　用户发布的是具名端口与调用契约。Workflow 验证和存储声明，调度授权执行者。插件代码、模型和第三方协议由发布者部署在 Web API 或本地进程。节点目录从已发布的 Recipe 和已授权的绑定生成，不为每个节点新增平台服务、MCP 工具或前端插件。

**协作约束**　身份服务证明主体，Workflow 按本服务的授权规则检查声明、能力、资源与执行绑定。调用工作区可用于定位执行环境，不能据此决定商品或人物的读取权。Worker 注册不能授予能力，上传成功不能宣布节点完成。引擎回执证明任务投递状况，Workflow 基于当前代次、对象核验和持久记录裁定业务成功。资产消费延迟不阻塞结果可见。

**判断边界的反例**　资产子域弃用某个分类不影响已发布的同版本计划。撤销使用授权时，即使计划固定，也要拒绝下一次分发或读签名。用户删除资产标签不能触发 S3 删除。两个 App 都叫 Image 的类型通过声明 ID 区分，名字不用于授权或自动关联。

应用层由[资源与能力登记](workflow/0003-registration/registration.md)、[改流程与删字段](workflow/0005-field_change/field_change.md)、[Agent 与画布构图](workflow/0004-authoring/authoring.md)、[编译发布](workflow/0001-publication/publication.md)、[运行与恢复](workflow/0002-execution/execution.md)、[产物登记与消费](0001-resource_delivery/resource_delivery.md)连接。项目中的 `biz/workflow` 是应用编排层，用户声明的 Workflow 是业务对象。
