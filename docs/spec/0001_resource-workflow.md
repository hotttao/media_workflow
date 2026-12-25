# 0001　资源声明、能力调用与 Workflow 独立接入

**评审稿**　2026-12-26 · [需求](../human/0001_resource-workflow/0002_flow-abs.md) · [服务地图](../ddd/CONTEXT-MAP.md) · [迁移与取证](../diff/media_workflow/migration.md)

**已确认**　采用全新设计。资源 IDL 使用 Protobuf 字段号与动态描述符。保留第一份导入提交供比较。旧接口、数据库、数据、Worker 协议及 UI 无兼容要求。下述领域拆分和业务规则为建议。文中 ID、方法名与记录为设计示例，实际可运行范围见[仓库首页](../../README.md)。

## 1. 建议首先确定的边界

一次流程定义应回答“哪些输入，经过哪些已获准的能力，产生哪些输出”。建议由一个独立基础服务 `media-workflow` 承担资源声明、能力与生成方式、流程定义、作业执行、资源实例五个领域。它向平台发布 ServiceSpec，多个 App 可以使用。外部使用方只依赖资源契约和结果查询，Workflow 不回调素材服务来判定类型、授权文件写入或确认执行完成。

| 使用方拿到什么 | 例子 | 谁分配和解释 |
|---|---|---|
| 类型身份 `definition_id` | `brief` | Workflow 在首次登记时返回，使用方保存本地映射 |
| 精确结构 `definition_id + version` | `brief@1` | Workflow 校验描述符并冻结，版本只在该声明内有意义 |
| 具体实例 `resource_id` | `r17` | Workflow 验收内容后可读。每次新生成可有不同 ID |
| 发布身份 `workflow_id + version` | `write@3` | 定义方选定全部依赖，服务保存并核验计划 |
| 运行身份 `job_id` | `j8` | 一次运行的稳定查询入口，关联输入、选择和结果 |

**关键判断**　同一张图能由 GPT 生图、用户自定义 Worker 或外部导入获得。把生成方式写进类型本身会将执行策略变动变成类型变动。建议以 Recipe 维护“某个输出结构可怎样生成”。资源详情页按输出声明反查可选 Recipe。用户可以在同一次操作中声明资源和生成方式，返回各自 ID 和逐项状态。没有生成方式的资源仍能导入。

## 2. 从简报到摘要，逐步推导调用

为避免把图片或视频当成前提，先看通用的“简报 → 初稿 → 摘要”。下列签名来自[可编译的演示 IDL](../../examples/writing.proto)。字段名供人阅读，引用按消息类型和号码定位。

| 角色 | 声明 | 示例内容 |
|---|---|---|
| 输入资源 | `Brief` | `#1 topic = "春季展览"`，`#2 language = "zh"` |
| 写作能力 | `DraftRequest → DraftResponse` | 请求 `#10 prompt`、`#20 locale`，返回 `#1 body` |
| 中间资源 | `Draft` | `#1 text` |
| 摘要能力 | `SummaryRequest → SummaryResponse` | 请求 `#3 source`，返回 `#1 abstract_text` |
| 最终资源 | `Summary` | `#1 text` |

```yaml
# 概念示例，@ 表示精确版本。产品通过已授权的 ID 引用各声明。
recipes:
  write@1:
    inputs: {brief: brief@1}
    capability: draft-text@2
    request:
      - {to: [10], from: {port: brief, path: [1]}}
      - {to: [20], from: {port: brief, path: [2]}}
    outputs: {document: draft@1}
    response:
      - {to: {port: document, path: [1]}, from: [1]}
  summarize@1:
    inputs: {document: draft@1}
    capability: summarize-text@1
    request:
      - {to: [3], from: {port: document, path: [1]}}
    outputs: {result: summary@1}
    response:
      - {to: {port: result, path: [1]}, from: [1]}
workflow:
  inputs: {brief: brief@1}
  nodes:
    - {id: compose, recipe: write@1, bind: {brief: input.brief}}
    - {id: shorten, recipe: summarize@1, bind: {document: compose.document}}
  outputs: {summary: shorten.result}
```

1. 使用方分别登记输入、中间、输出类型。执行者登记能力契约，管理员授予执行范围。Agent 查询可用类型和生成方式，只组合有权使用的节点。
2. 编辑器把可读路径编译成根类型与一串字段号。`input.brief`、`compose.document` 是图内稳定端口键，显示名独立。发布前解析所有引用，拒绝隐式选最新版、悬空端口、环、类型或基数不匹配、未赋值必需项和冲突赋值。示例没有歧义地选定两个 Recipe。
3. 提交 `write@3(brief=r17)`。执行时检查 r17 的空间、状态、类型及版本。按固定描述符读出 #1 和 #2，向能力请求 #10、#20 写值。Worker 只收到 `{"prompt":"春季展览","locale":"zh"}` 对应的类型化内容和交付上下文，不需要理解简报或素材。
4. 验收 `DraftResponse.#1`，投影到 `Draft.#1`，登记 r18。下游读 r18 的 #1 赋给 `SummaryRequest.#3`。最终 r19 的 #1 来自 `SummaryResponse.#1`。只对外返回 `summary=r19`，有权限时可沿 `r19 ← j8/shorten ← r18 ← j8/compose ← r17` 回溯。
5. 换成素材场景时，`ShotBrief + ReferenceImage → FirstFrame → Video` 复用同一过程。图片字段用受控附件引用，交付时临时换取只读权限。GPT、豆包只是能力实现。素材的商品关联、标签、检索和发布记录均留在素材服务。

## 3. 字段与调用规则

**声明契约**　由发布者离线编译自包含的 `FileDescriptorSet`，指定根消息全名及约束。服务使用私有描述符池和动态消息，限制集合大小、依赖数、递归、消息大小和集合长度。不得执行用户插件、脚本或联网解析 import。服务端业务 API 的 .proto 由仓库工具链生成，租户声明作为业务数据注册，无需重编译后端。

- `FieldPath = (definition_id, version, root_message, field_numbers[])`。号码只在所属消息中唯一。每层按当前描述符查字段，只有明确的嵌套消息可以继续。重命名时新声明可继续使用原路径，发布者显式选择并重编译。不同版本不自动互读。记录保存二进制与精确版本，ProtoJSON 只用于边界展示。
- 每条映射有确定的源、目标、类型、基数和缺失规则。建议首期提供 `field`、`literal`、`list`、有界的纯文本插值和 `attachment_ref`。模板仅能读声明过的字段，不能访问环境、网络、当前时间或随机数。多输入按具名端口定位，有序列表保序，禁止隐式展开和字符串转数字。
- 缺少存在性语义的标量不能用于区分未提供与零值。要求显式存在时用 `optional` 并校验 presence。空字符串、空列表、文件类型、大小和业务范围需显式声明。默认值只允许在契约里确定。Worker 输出执行相同的反向校验。
- 代码生成提供静态访问与编解码。运行时仍要验证描述符合法、实例约束、对象归属、摘要和当前权限。Agent 编辑期间可试算，用例运行时只按冻结计划求值。
- 确定性覆盖计划、参数映射、选中结果和下游输入。模型采样可能产生不同内容。投递重试重送原回执，用户主动重生开启下一代。不要把重新运行等同于重放已选结果。

**选型依据**　[Avro 规范](https://avro.apache.org/docs/1.12.0/specification/)采用字段名与可选别名解析。稳定数字路径需要另设身份映射。[Protobuf 字段号](https://protobuf.dev/programming-guides/proto3/#assigning-field-numbers)与 [Go dynamicpb](https://pkg.go.dev/google.golang.org/protobuf/types/dynamicpb)符合已选方案。[ProtoJSON 的名称语义](https://protobuf.dev/programming-guides/json/)决定了 JSON 键只适合作为输入输出表示。

## 4. 对外契约与调用方

以下为拟议操作，未登记为生产接口。每个写操作接受客户端稳定请求键，按已验证的空间、主体和操作去重。同键异内容拒绝。同类独立对象按 `items[]` 处理，保留原序、逐项授权和错误码。整张图作为一个校验和发布单位。

| 意图 | 最小输入 | 成功 / 拒绝 |
|---|---|---|
| 登记或查找类型 | 命名空间、根消息、描述符、规则 | 类型 ID、版本、摘要 / 引用缺失或非法 |
| 登记能力和生成方式 | 能力签名、执行要求，或端口与双向表达式 | 固定版本、逐路径诊断 / 越权、未知字段、类型错误 |
| 导入资源 | 类型版本、内容、附件上传 ID、导入键 | 实例 ID 与 pending 或 ready / 内容不符 |
| 校验、发布图 | 图、草稿修订、发布键 | 诊断或版本和状态 / 修订冲突 |
| 提交、查询、取消 | 计划版本、具名实例、请求键，后续按 Job ID | Job、节点进度、输出 / 不可用、不可读、冲突 |
| 审批或重生 | 节点、轮次、选择、决定键 | 选择记录或下一轮 / 旧轮次 |
| Worker 领取、续租、交付 | 独立执行凭证、绑定、派发与代次、结果摘要 | 受限请求、租约或交付确认 / 撤权、过期、冲突 |
| 读实例、查来源、订阅 | 授权身份和实例 ID 或消费游标 | 元数据、短期读授权或可见关系 / 无权不泄露存在性 |

**平台接入**　按 [ServiceSpec 示例](../../deploy/0001_platform/0001_service.yaml)申请 service_id 和目标 origin，签发短期注册令牌后 `PUT /services/v1/spec`。上线前把示例 URL 替换为服务真实 HTTPS 地址。工作区启用同一 ID 和 URL。ServiceSpec 只描述目录，资源、能力、租户与运行时权限由 Workflow 管理。未提供面板及删除回调，省略对应字段。

多 App 共享时建议使用服务自身 OAuth 授权并校验绑定的工作区。专属 App 可选平台签名的调用者声明并验证受众、主体和工作区。`X-Workspace-ID`、会话 ID、目录令牌均不能独立授权业务。Worker 使用独立可撤销的执行凭证，经网关领取，不能直接从共享 Conductor 任意选队列。独立 SaaS 和面板另行授权。工作区删除通知只触发归属核对。

## 5. 决策与验收

| 选择 | 收益 | 放弃或代价 | 验证 |
|---|---|---|---|
| 资源、执行同服务分领域 | 登记产物和确认节点可一次提交 | 独立资源服务更利于多引擎共享，但会引入跨库确认 | S3 成功后进程退出，恢复只补登记 |
| Recipe 独立且精确引用 | 可替换生成方式、允许纯导入 | 类型内联默认方式更短，却需要解决循环引用和隐式选路 | 同一输出注册两种能力，未选明确版本拒绝发布 |
| 编译时固定，运行时复查权限 | 防止声明漂移和撤权后继续读取 | 要保存精确快照，不能自动切换新版本 | 发布后改草稿、撤权，分别验证结果 |
| 受控暂存和正式对象分离 | 外部执行者没有正式写权限 | 需要额外复制、核验和回收 | 伪造元数据、重复 PUT、迟到提交均不能覆盖产物 |
| Conductor 经适配器执行 | 复用拉取、重试和任务调度 | 引擎状态与业务事实需要独立对账 | 启动超时、回执丢失、取消竞争、重复派发 |

领域细节见[边界和逻辑记录](../ddd/media_workflow/BOUNDARY.md)，流程见[登记](../ddd/media_workflow/workflow/0003-registration/registration.md)、[发布](../ddd/media_workflow/workflow/0001-publication/publication.md)、[运行](../ddd/media_workflow/workflow/0002-execution/execution.md)和[交付](../ddd/workflow/0001-resource_delivery/resource_delivery.md)。上表为目标验收场景，已经执行的验证单列在仓库首页。

## 6. 待确认

1. **谁决定生成方式？** 建议资源页列出所有获准方式，Agent 创建图时显式选择。若允许默认值，仅在编辑期解析并固定，运行时不再选择。
2. **授权到哪一层？** 建议用户私有声明和 Worker 起步，允许显式共享到工作区。跨工作区共享定义时不连带开放实例、执行资格或文件。
3. **怎样保留中间结果？** 建议先保留所有已选节点产物和关系，按未选候选、失败暂存、正式资源分别设置期限。消费者保留权和计费责任需确认后再确定具体时长。
4. **首期图表达力？** 建议具名多输入、多输出、并行分支、人工选择与有界重生。通用循环、任意代码和运行时让模型动态改图会改变可复现边界，待单独评估。
