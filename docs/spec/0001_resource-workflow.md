# 0001　资源声明、能力调用与 Workflow 独立接入

**评审稿**　2026-12-26 · [需求](../human/0001_resource-workflow/0002_flow-abs.md) · [服务地图](../ddd/CONTEXT-MAP.md) · [迁移与取证](../diff/workflow/migration.md)

**已确认**　采用全新设计。资源 IDL 使用 Protobuf 字段号与动态描述符。从空库和新接口开始验收。旧接口、数据库、数据、Worker 协议及 UI 均无兼容或迁移要求。目标是面向 Agent 的插件式工作流。用户可自定义资源、发布 Worker 节点，Agent 通过 MCP 编辑画布。执行端通过 Web API 接入，也能由用户在本地拉取任务。下述领域拆分和业务规则为建议。文中 ID、方法名与记录为设计示例，实际可运行范围见[仓库首页](../../README.md)。

**资产归属已确认**　[资产管理](../ddd/assets/BOUNDARY.md)归 media-agent，负责人物、商品、分类、Scope、检索和入库策略。`workflow` 只解释通用资源与生成关系。`legacy/assets` 仅供迁移比对。

**本轮评审**　[源码依据](../human/0001_resource-workflow/0003_agent-nodes.md) · [发布节点](#31-用户如何发布-worker-节点) · [Agent 构图示例](#32-agent-如何编辑画布) · [远端与本机执行](#33-同一节点怎样交给-web-api-或本机执行)

## 1. 建议首先确定的边界

一次流程定义应回答“哪些输入，经过哪些已获准的能力，产生哪些输出”。建议由 `workflow` 服务（平台 ID 为 `media-workflow`）承担资源声明、能力与生成方式、流程定义、作业执行、资源实例五个领域。它向平台发布 ServiceSpec，多个 App 可以使用。外部使用方只依赖资源契约和结果查询，Workflow 不回调资产子域来判定类型、授权文件写入或确认执行完成。

| 使用方拿到什么 | 例子 | 谁分配和解释 |
|---|---|---|
| 类型身份 `definition_id` | `brief` | Workflow 在首次登记时返回，使用方保存本地映射 |
| 当前结构 | `Brief` 的描述符、约束和摘要 | 每个声明一份，编辑时按字段号预检影响 |
| 具体实例 `resource_id` | `r17` | Workflow 验收内容后可读。每次新生成可有不同 ID |
| 发布身份 `workflow_id + version` | `brief-to-summary@1` | 定义方选定全部依赖，服务保存并核验计划 |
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
# 资源类型以稳定 ID 引用，节点和能力的 @ 标记发布版本。
recipes:
  write@1:
    inputs: {brief: brief}
    capability: draft-text@2
    request:
      - {to: [10], from: {port: brief, path: [1]}}
      - {to: [20], from: {port: brief, path: [2]}}
    outputs: {document: draft}
    response:
      - {to: {port: document, path: [1]}, from: [1]}
  summarize@1:
    inputs: {document: draft}
    capability: summarize-text@1
    request:
      - {to: [3], from: {port: document, path: [1]}}
    outputs: {result: summary}
    response:
      - {to: {port: result, path: [1]}, from: [1]}
workflow:
  inputs: {brief: brief}
  nodes:
    - {id: compose, node_ref: write@1, binding_ref: writing-api, bind: {brief: input.brief}}
    - {id: shorten, node_ref: summarize@1, binding_ref: my-laptop, bind: {document: compose.document}}
  outputs: {summary: shorten.result}
```

1. 使用方分别登记输入、中间、输出类型。执行者登记能力契约，管理员授予执行范围。Agent 查询可用类型和生成方式，只组合有权使用的节点。
2. 编辑器把可读路径编译成根类型与一串字段号。`input.brief`、`compose.document` 是图内稳定端口键，显示名独立。发布前解析所有引用，拒绝隐式选最新版、悬空端口、环、类型或基数不匹配、未赋值必需项和冲突赋值。示例没有歧义地选定两个 Recipe。
3. 提交 `brief-to-summary@1(brief=r17)`。执行时检查 r17 的空间、状态、类型和字段要求。按固定描述符读出 #1 和 #2，向能力请求 #10、#20 写值。Worker 只收到 `{"prompt":"春季展览","locale":"zh"}` 对应的类型化内容和交付上下文，不需要理解简报或资产。
4. 验收 `DraftResponse.#1`，投影到 `Draft.#1`，登记 r18。下游读 r18 的 #1 赋给 `SummaryRequest.#3`。最终 r19 的 #1 来自 `SummaryResponse.#1`。只对外返回 `summary=r19`，有权限时可沿 `r19 ← j8/shorten ← r18 ← j8/compose ← r17` 回溯。
5. 换成资产场景时，`ShotBrief + ReferenceImage → FirstFrame → Video` 复用同一过程。图片字段用受控附件引用，交付时临时换取只读权限。GPT、豆包只是能力实现。资产的商品关联、标签、检索和发布记录均留在资产子域。

## 3. 字段与调用规则

**声明契约**　由发布者离线编译自包含的 `FileDescriptorSet`，指定根消息全名及约束。服务使用私有描述符池和动态消息，限制集合大小、依赖数、递归、消息大小和集合长度。不得执行用户插件、脚本或联网解析 import。服务端业务 API 的 .proto 由仓库工具链生成，租户声明作为业务数据注册，无需重编译后端。

- `FieldPath = (definition_id, root_message, field_numbers[])`。字段名用于展示，变更按号码定位。一个类型只保留一份当前声明。已运行任务通过计划和输入记录解释当时的字段。
- [字段删除与工作流引用检查](../ddd/workflow/workflow/0005-field_change/field_change.md)先列出受影响的读写映射和图，可改流程、明确确认删除关联流程或取消。删除字段时必须已无有效工作流引用。删除后保留原编号和名称。兼容性依据见 [Protobuf 二进制演进](https://protobuf.dev/programming-guides/proto3/#updating)和 [ProtoJSON 限制](https://protobuf.dev/programming-guides/json/)。
- 每条映射有确定的源、目标、类型、基数和缺失规则。建议首期提供 `field`、`literal`、`list`、有界的纯文本插值和 `attachment_ref`。模板仅能读声明过的字段，不能访问环境、网络、当前时间或随机数。多输入按具名端口定位，有序列表保序，禁止隐式展开和字符串转数字。
- 缺少存在性语义的标量不能用于区分未提供与零值。要求显式存在时用 `optional` 并校验 presence。空字符串、空列表、文件类型、大小和业务范围需显式声明。默认值只允许在契约里确定。Worker 输出执行相同的反向校验。
- 代码生成提供静态访问与编解码。运行时仍要验证描述符合法、实例约束、对象归属、摘要和当前权限。Agent 编辑期间可试算，用例运行时只按冻结计划求值。
- 确定性覆盖计划、参数映射、选中结果和下游输入。模型采样可能产生不同内容。投递重试重送原回执，用户主动重生开启下一代。不要把重新运行等同于重放已选结果。

**选型依据**　[Avro 规范](https://avro.apache.org/docs/1.12.0/specification/)采用字段名与可选别名解析。稳定数字路径需要另设身份映射。[Protobuf 字段号](https://protobuf.dev/programming-guides/proto3/#assigning-field-numbers)与 [Go dynamicpb](https://pkg.go.dev/google.golang.org/protobuf/types/dynamicpb)符合已选方案。[ProtoJSON 的名称语义](https://protobuf.dev/programming-guides/json/)决定了 JSON 键只适合作为输入输出表示。

### 3.1 用户如何发布 Worker 节点

借用 [ComfyUI 后端的节点发现、图表示与输出校验](../human/0001_resource-workflow/0003_agent-nodes.md)。把插件的安装动作简化成发布声明和授权执行。一个工作区可以只有用户自建节点，Workflow 无需安装任何模型、Python 扩展或厂商 SDK。

| 谁在做什么 | 写入的事实 | 写入后能做什么 |
|---|---|---|
| 用户声明自己的 `Brief`，导入一份内容 | ResourceDefinition 与当前结构，另有通过验收的 Resource `r17` | 可用 `brief` 设计任意流程，也可在运行时选择 `r17`。分享类型不会分享内容 |
| 作者发布“写初稿” | 一份节点声明含名称、用途、具名资源端口、能力签名或引用、参数约束、双向映射和副作用说明 | 目录展示 `write@1`。对应上例的 `recipes.write@1` 和 `draft-text@2`。若单端口与消息完全相同，可以自动生成同字段映射 |
| 执行者配置运行环境，工作区授权 | 精确节点版本、执行主体、方式与受控目标组成 WorkerBinding | `writing-api` 可执行 `write@1`。同一服务可实现多个节点。同一节点也可提供多个独立绑定 |
| Agent 把节点放进图 | `compose` 是图内实例键，`write@1` 是类型，`writing-api` 是绑定 | 可重复放置同类型节点，分别连线。改显示名和位置不改变调用 |

**节点类型只有一份定义。** WorkerNode 是已发布 Recipe 面向 UI 和 Agent 的视图，类型标识直接用 `recipe_id@version`。Capability 定义 Worker 接收和返回的消息。Recipe 解决资源怎样转为这些消息。作者可一次提交，服务按依赖顺序登记并返回逐项状态。使用者可以先选节点，发布流程前再指定获准的绑定。

举例说，用户想把“摘要”分享给同事。用户发布 `summarize@1` 后，同事能据此接好输入和输出。若发布者只分享了契约，同事就需要自己接入实现，或申请使用发布者提供的执行服务。分享节点不会开放 `my-laptop`。

`ServiceSpec` 让平台发现 Workflow 服务。用户发布一个节点只更新该服务内的目录。目录返回可见的端口、参数、用途、执行方式和就绪状态，隐藏 URL、密钥和未授权绑定。能发现节点、能使用执行配额、能把输入交给对应执行主体是三项独立判断。插件描述和返回内容均当作数据处理，不授予 Agent 工具权限。

### 3.2 Agent 如何编辑画布

假设用户说“把我的简报写成初稿，再在我的电脑上生成摘要，先让我看流程”。需求理解、缺口判断及是否登记类型由 Agent 完成。Agent 先从用户选中的 `r17` 读取类型标识 `brief`。查询 `summary` 的生成方式，看到 `summarize@1` 需要 `draft`，再查到 `write@1` 可以消费已有的 `brief`。搜索按输出类型反查，按可用输入和授权过滤，限制深度并记录已访问类型。存在多种可行路径时返回备选及差异，不在运行时改选。

下面是上例的 MCP `tools/call` 参数。图中每个输入的 `bind` 就是连线来源。`input` 为保留的流程入口，图内键和端口键不可含点。此时还没有读取 `r17` 的内容，也没有调用写作服务。

```json
{
  "name": "apply_workflow_patch",
  "arguments": {
    "request_key": "create-brief-summary-1",
    "base_revision": 0,
    "ops": [
      {"op": "put_input", "key": "brief", "type_ref": "brief"},
      {"op": "put_node", "key": "compose", "node_ref": "write@1",
       "binding_ref": "writing-api", "bind": {"brief": "input.brief"}},
      {"op": "put_node", "key": "shorten", "node_ref": "summarize@1",
       "binding_ref": "my-laptop", "bind": {"document": "compose.document"}},
      {"op": "put_output", "key": "summary", "from": "shorten.result"}
    ]
  }
}
```

首次创建省略 `workflow_id`，返回 `workflow_id=brief-to-summary`、`revision=1`、画布链接、变更键和诊断。用户打开即可见 `简报 → 写初稿（Web API） → 摘要（本机） → 摘要资源`。到这里就停，用户只要求看图。后续编辑必须指明流程和当前修订。`put` 完整替换对应键的对象，删除与重连可在同一批完成。服务验证整批应用后的图。

| 调用意图 | 拟议工具 | 权限和副作用 |
|---|---|---|
| 确认输入 | `list_resources` | 只读可见实例的身份、声明 ID 和就绪状态，不默认获取文件或消息内容 |
| 找节点 | `list_workflow_nodes` | 按输入、目标输出、执行方式分页。可见但尚未绑定的节点标明原因 |
| 读图和改图 | `get_workflows`、`apply_workflow_patch` | 前者读授权快照，后者只修改草稿。与画布共用编辑用例 |
| 检查与发布 | `validate_workflows`、`publish_workflows` | 校验只读，发布需另有权限且固定修订。发布不会产生一次执行 |
| 运行与跟踪 | `submit_jobs`、`get_jobs` | 提交要有运行、数据交付和绑定使用权，传已发布版本及实例 ID。按 Job 查询输出和进度 |

**Agent 如何改错。** 若误接 `shorten.document ← input.brief`，返回 `PORT_TYPE_MISMATCH`、操作索引 2、目标 `shorten.document`、期望 `draft`、实际 `brief`、受影响输出 `summary`。整批无写入。Agent 可用新请求键将来源修为 `compose.document` 后重试。未连接的必填端口则允许先存草稿，标出待补位置。发布检查所有输出，拒绝部分有效、环、游离节点及未授权绑定。

**人和 Agent 如何协作。** 服务端只保存一份语义图。画布通过修订通知重读，自动排布新增节点，保留用户已摆好的位置。拖动只改 `layout_revision`。双方同时接线时按 `revision` 条件写，冲突方重读再生成补丁。运行状态按 Job、计划版本和节点键叠加在对应快照上。关闭浏览器不影响构图与执行。详见[构图时序](../ddd/workflow/workflow/0004-authoring/authoring.md)。

现有 `preview_workflow_bindings` 只接受无状态样例，无法承担持久化、发布或付费调用。拟议工具按[仓库 MCP 规范](../../harness/contributing/mcp.md)分开授权。单图补丁共享一个修订和事务，建议每次 1 至 64 个操作，拒绝重复写同一目标、空批及超限。其余独立目标按 `ids` 或 `items` 批量授权、按序返回逐项结果。查询列表单独按条件分页。编辑键在草稿存续期间有效，超时先按原键查证。

### 3.3 同一节点怎样交给 Web API 或本机执行

`compose` 与 `shorten` 均由 Conductor 判断依赖是否就绪。只有 Workflow 网关与调度后端交互，向获准的执行者交付同一逻辑调用，隐藏整张图和其他节点的数据。

| 交付方式 | 谁发起 Web 请求 | 执行与交付 |
|---|---|---|
| `web_api` | 受信转发器拉取任务，按绑定向服务发起 `POST /execute` | 发送节点版本、调用 ID、截止时间、类型化请求和必要的临时附件授权。`200` 返回类型化结果。长任务可约定 `202` 返回操作 ID，转发器只在同一已授权服务上查证和请求取消，另向 Workflow 续租 |
| `local_pull` | 用户进程向 Worker Web API 主动发起 `poll → heartbeat → complete / fail` | 本机函数或私有 HTTP 服务处理同一请求。无需暴露入站端口，也不发放 Conductor 凭据。本机离线时显示等待，超出计划期限报告不可用 |

同一节点版本可分别绑定远端和本机实现，切换只改绑定再发布。工作区决定可用执行主体，Agent 只能提交绑定 ID，不能填写任意 URL 或凭证。已选本机离线或撤权时，禁止静默转发到云端。第三方鉴权、模型加载、供应商轮询和错误转换由插件作者实现。

每轮生成使用稳定 `invocation_id` 作为执行端幂等键。重投分配新 `dispatch_id`，只接受当前租约的首次有效回执。同次交付确认丢失时重送原回执。外部副作用不明先按调用 ID 查证，不能查证且不保证幂等时暂停自动重试。主动重生才开启新轮。文件只写本次获准的暂存位置，选定候选后由 Workflow 核验、登记 S3 资源，再交给下游。详见[执行时序](../ddd/workflow/workflow/0002-execution/execution.md)。

## 4. 对外契约与调用方

以下为拟议操作，未登记为生产接口。每个写操作接受客户端稳定请求键，按已验证的空间、主体和操作去重。同键异内容拒绝。同类独立对象按 `items[]` 处理，保留原序、逐项授权和错误码。整张图作为一个校验和发布单位。

| 意图 | 最小输入 | 成功 / 拒绝 |
|---|---|---|
| 登记或查找类型 | 命名空间、根消息、描述符、规则 | 类型 ID、当前摘要 / 引用缺失或非法 |
| 登记能力和生成方式 | 能力签名、执行要求，或端口与双向表达式 | 固定版本、逐路径诊断 / 越权、未知字段、类型错误 |
| 修改声明或删除字段 | 声明 ID、原摘要、拟议变化 | 影响位置及修复入口，删除字段须工作流引用为零 |
| 导入资源 | 声明 ID、内容、附件上传 ID、导入键 | 实例 ID 与 pending 或 ready / 内容不符 |
| 发布节点、授权执行 | 节点声明及范围，另行指定主体、节点版本和受控连接或执行池 | 节点引用、绑定 ID / 无权发布或授权 |
| 编辑草稿 | 可选流程 ID、预期修订、操作列表和请求键 | 流程 ID、画布链接、修订及诊断 / 冲突、非法连线 |
| 校验、发布图 | 流程 ID、草稿修订、发布键 | 诊断或版本和状态 / 修订冲突 |
| 查询流程版本摘要 | 已授权的工作区、端口条件、分页或一批精确版本 | 有权查看的定义、输入输出声明及执行可用情况 / 不暴露隐藏目标 |
| 申请、查证、释放保留权 | 获准持有方、资源 ID、用途引用 | 该引用的有效状态 / 越权或已停用 |
| 提交、查询、取消 | 计划版本、具名实例、请求键，按 Job ID 或原提交身份和请求键查证与取消 | Job、节点进度、输出 / 不可用、不可读、冲突 |
| 审批或重生 | 节点、轮次、选择、决定键 | 选择记录或下一轮 / 旧轮次 |
| Worker 领取、续租、交付 | 独立执行凭证、绑定、派发与代次、结果摘要 | 受限请求、租约或交付确认 / 撤权、过期、冲突 |
| 读实例、订阅 | 授权身份和实例 ID 或消费游标 | 元数据、短期读授权或事件 / 无权不泄露存在性 |
| 查询来源和下游 | 授权身份、资源 ID、方向、深度、数量上限和游标 | 可见资源及实际输入输出关系、后续游标 / 无权不泄露存在性 |

**平台接入**　按 [ServiceSpec 示例](../../deploy/0001_platform/0001_service.yaml)申请 service_id 和目标 origin，签发短期注册令牌后 `PUT /services/v1/spec`。上线前把示例 URL 替换为服务真实 HTTPS 地址。工作区启用同一 ID 和 URL。ServiceSpec 只描述目录，资源、能力、租户与运行时权限由 Workflow 管理。[当前面板](0002_workflow/0001_catalog.md#平台接入)使用 `ui_panel: media-workflow`，通过 `infra service apply` 安装或复用插件后再登记服务，未提供删除回调。

多 App 共享时建议使用服务自身 OAuth 授权并校验绑定的工作区。专属 App 可选平台签名的调用者声明并验证受众、主体和工作区。`X-Workspace-ID`、会话 ID、目录令牌均不能独立授权业务。Worker 使用独立可撤销的执行凭证，经网关领取，不能直接从共享 Conductor 任意选队列。独立 SaaS 和面板另行授权。工作区删除通知只触发归属核对。

**来源查询建议**　[资源来源](../ddd/workflow/domain/0005-resource/resource.md#provenance)与就绪状态一并提交。沿输出资源查选中的步骤和实际输入，沿输入资源查消费它的输出，跨 Job 复用沿同一资源 ID 继续。导入资源是查询起点。尚无来源 IDL 或查询实现。评审时核对[输出序号和证据范围](../ddd/workflow/domain/0005-resource/resource.md#provenance)、[入库与就绪的两个提交点](../ddd/workflow/0001-resource_delivery/resource_delivery.md)及[执行端重投](../ddd/worker/workflow/0001-delivery/delivery.md)。

## 5. 决策与验收

| 选择 | 收益 | 放弃或代价 | 验证 |
|---|---|---|---|
| 资源、执行同服务分领域 | 登记产物和确认节点可一次提交 | 独立资源服务更利于多引擎共享，但会引入跨库确认 | S3 成功后进程退出，恢复只补登记 |
| 资源就绪时固定实际来源 | 后续编辑或重新生成不改变已交付结果 | 写入和查询需要维护反向索引与逐项授权 | 从空库导入一份输入，跨两个 Job 复用，验证双向查询、重复交付去重及撤权隔离 |
| Recipe 独立且精确引用 | 可替换生成方式、允许纯导入 | 类型内联默认方式更短，却需要解决循环引用和隐式选路 | 同一输出注册两种能力，未选明确版本拒绝发布 |
| 编译时固定，运行时复查权限 | 防止声明漂移和撤权后继续读取 | 要保存精确快照，不能自动切换新版本 | 发布后改草稿、撤权，分别验证结果 |
| 受控暂存和正式对象分离 | 外部执行者没有正式写权限 | 需要额外复制、核验和回收 | 伪造元数据、重复 PUT、迟到提交均不能覆盖产物 |
| 固定 MCP 工具和可查询节点目录 | 用户上架节点后 Agent 就能发现 | 每节点一个工具便于直接调用，但工具清单会不断扩大，直接执行也要另外校验 | 无需重新发布服务即可找到新节点，未获授权者不能执行 |
| 保存语义图与独立布局 | 无浏览器可编辑，拖动不使计划失效 | 比整图覆盖多一套修订管理 | 两端改线冲突，用户拖动时 Agent 新增节点成功 |
| 绑定决定交付方式 | 同一张图可混用 Web API 与本地 Worker | 额外维护连接、租约与离线状态 | 本机断开不外发，重投不重复计费，过期回执拒绝 |
| Conductor 经适配器执行 | 复用拉取、重试和任务调度 | 引擎状态与业务事实需要独立对账 | 启动超时、回执丢失、取消竞争、重复派发 |

领域细节见[边界和逻辑记录](../ddd/workflow/BOUNDARY.md)，流程见[登记](../ddd/workflow/workflow/0003-registration/registration.md)、[构图](../ddd/workflow/workflow/0004-authoring/authoring.md)、[发布](../ddd/workflow/workflow/0001-publication/publication.md)、[运行](../ddd/workflow/workflow/0002-execution/execution.md)和[交付](../ddd/workflow/0001-resource_delivery/resource_delivery.md)。上表为目标验收场景，已经执行的验证单列在仓库首页。

## 6. 待确认

1. **谁决定生成方式？** 建议资源页列出所有获准方式，Agent 创建图时显式选择。若允许默认值，仅在编辑期解析并固定，运行时不再选择。
2. **授权到哪一层？** 建议用户私有声明和 Worker 起步，允许显式共享到工作区。跨工作区共享定义时不连带开放实例、执行资格或文件。
3. **怎样保留中间结果？** 建议先保留所有已选节点产物和关系，按未选候选、失败暂存、正式资源分别设置期限。消费者保留权和计费责任需确认后再确定具体时长。
4. **首期图表达力？** 建议具名多输入、多输出、并行分支、人工选择与有界重生。通用循环、任意代码和运行时让模型动态改图会改变可复现边界，待单独评估。
5. **发布节点是否附带执行服务？** 建议只发布契约，独立授权执行绑定。若发布者提供算力，需另行明确允许使用的工作区、数据交付范围和配额归属。
6. **长任务首期如何接入？** 建议把已有同步调用和本地拉取作为首条验证路径。远端服务若需要异步受理，再验证按调用 ID 查证、取消和断线恢复的协议。
