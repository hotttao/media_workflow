# 资源与流程服务边界

[服务地图](../CONTEXT-MAP.md) · [术语](CONTEXT.md) · [原有能力](../../diff/media_workflow/migration.md)

同一服务内按变更原因分五个领域。Job 必须能在素材网站离线时独立完成。服务只知道声明、权限、输入、调用与产物，对产品、虚拟人、素材分类和具体模型参数的业务含义不做推断。

| 领域 | 核心对象 | 该领域独占的决定 |
|---|---|---|
| [资源声明](domain/0001-resource_definition/resource_definition.md) | ResourceDefinition、SchemaVersion | 稳定类型 ID，精确版本、字段身份、声明校验 |
| [能力与生成方式](domain/0002-capability/capability.md) | Capability、Recipe、WorkerBinding | 接口签名、如何从资源构造调用、谁有资格执行 |
| [流程定义](domain/0003-workflow_definition/workflow_definition.md) | WorkflowDefinition、WorkflowVersion、Compilation | 节点依赖、版本闭包、发布资格 |
| [执行](domain/0004-execution/execution.md) | Job、StepRun、Dispatch、Decision | 幂等提交、有效尝试、选中候选、取消与完成 |
| [资源实例](domain/0005-resource/resource.md) | Resource、Artifact、Provenance | 真实对象、可读性、生成来源与保留权 |

**协作约束**　身份服务证明主体，Workflow 验证其对工作区、定义、能力和每个实例的权限。Worker 注册不能授予能力，上传成功不能宣布节点完成。引擎回执证明任务投递状况，Workflow 基于当前代次、对象核验和持久记录裁定业务成功。素材消费延迟不阻塞结果可见。

**判断边界的反例**　素材弃用某个分类不影响已发布的同版本计划。撤销使用授权时，即使计划固定，也要拒绝下一次分发或读签名。用户删除素材标签不能触发 S3 删除。两个 App 都叫 Image 的类型通过声明 ID 区分，名字不用于授权或自动关联。

应用层由[资源与能力登记](workflow/0003-registration/registration.md)、[编译发布](workflow/0001-publication/publication.md)、[运行与恢复](workflow/0002-execution/execution.md)、[产物登记与消费](../workflow/0001-resource_delivery/resource_delivery.md)连接。项目中的 `biz/workflow` 是应用编排层，用户声明的 Workflow 是业务对象。
