---
name: platform_access
description: Workflow 独立发布服务，按 Infra 核验的用户与来源接收命令，让用户和获准的 Agent 交接同一份数据。
participants: [提供者, Infra 管理员, identity, control_plane, agent_gateway, media_app, ui_workflow, workflow, worker]
domains: [resource_definition, capability, workflow_definition, execution, resource]
---

# Media Workflow 作为 Infra 内部服务接入

[领域边界](../../BOUNDARY.md) · [接入评审](../../../../../../media_infra/docs/spec/0028_workflow-onboarding.md) · [ServiceSpec 契约](../../../../../../media_infra/docs/interface/service_spec.md) · [双宿主时序](../../../../../../media_infra/docs/ddd/workflow/0001-service-panel/service-panel.md)

## 一句话说明

制片 Agent 新建草稿后，产品用户从 Media App 打开、保存，Agent 再读到新修订。三次操作都以同一位 Infra 托管用户为所有者，各自独立授权。普通 Infra 用户使用工作区面板另按本人身份访问。

## 触发与结果

| 场景 | 触发和前提 | 成功 | 失败 |
|---|---|---|---|
| 服务发布 | 提供方有该服务发布凭证，部署了可验签的 Catalog 和编辑器制品 | 平台切换当前声明、目录和独占脚本 | 候选未生效，先前生效版继续按当前许可服务 |
| 开通使用方 | 已登记的应用或工作区要求使用已生效操作 | 管理员独立授权，按需另绑定工作区 | 未审批、未启用或目标不符的请求不获得调用权 |
| 交接草稿 | 用户操作或 Agent 工具请求具备入口资格 | 已验证主体下的新对象或新修订可从获准入口重读 | 未授权不执行，业务冲突保留原图，断线按原请求核实 |
| 生成与入库 | 获准的调用者提交作业，执行者持有独立绑定 | Workflow 记录作业、产物与来源，App 自行决定是否接纳 | 设备下线不改投，撤销入口不伪造任务取消或资产入库 |

## 事实由谁决定

| 所有者 | 权威事实 | 本流程只引用什么 |
|---|---|---|
| Infra Identity | ServiceRegistration、ServiceAccessPolicy、UserIdentity、ServiceIdentity | 谁能发布、谁能从哪个入口调用、目标网络许可和本次签名身份 |
| Infra Control Plane | ServiceSpec、生效版本和候选、McpCatalogEntry、Plugin、Workspace、AppWorkspace | 平台选择的地址和面板、工作区所有者、托管角色、是否启用 |
| Infra Agent Gateway | 经核验的工作负载、会话与调用上下文 | 按请求取凭据，透传 MCP。工具说明随当前配置加载 |
| Media App | 产品登录、账号与外部 ID 的关系、Agent 角色选择、面板信任、资产和项目 | 调用者的产品意图及已确认输入。产品权限与托管主体由 App 先核对 |
| Workflow | 五个领域的所有者、定义、执行绑定、图与修订、作业和来源 | 本地操作是否允许、引用是否有效、写入是否已提交 |
| Worker / Desktop | 独立执行身份、当前派发及执行证据 | 仅处理获准的任务，不接收平台发布密钥、用户会话或 Agent 令牌 |

服务接入没有新的持久聚合。`ServiceSpec` 是提供者提交给平台的声明，`WorkflowVersion` 是一个用户发布的流程版本，`Capability` 是用户登记的执行能力。三者的变更互不触发自动发布。

## 执行时间线

### 一、发布与使用分开

管理员先登录 Infra。Identity 登记 `media-workflow` 与提供者，将只显示一次的发布凭证交给发布环境。服务端只配置受信签发者和固定 JWKS。制品由 Workflow 独立构建。页面和 Agent 均拿不到发布凭证。

```mermaid
sequenceDiagram
    actor M as 平台管理员
    participant P as Workflow 发布方
    participant I as Identity
    participant C as Control Plane
    participant A as 使用方
    M->>I: 管理员会话登记服务与提供者
    I->>I: I1 原子登记归属和凭证代次
    I-->>M: 仅首次返回发布凭证
    M-->>P: 密钥通道交付 SERVICE_CREDENTIAL
    P->>C: 凭证与完整 v2 声明、JS 做 preview
    C->>I: 核验发布者并比较所需权限
    C-->>P: 基准、缺口、移除项和绑定影响
    P->>C: submit，带基准、请求 ID 与必要的影响确认
    C->>C: C1 按服务核对并提交候选和暂存脚本
    opt 需批准或迁入
        M->>C: 按候选版本、摘要、授权修订决定
        C->>I: 将所选范围交给身份服务
        I->>I: I2 记录候选授权及回执
    end
    C->>I: 复核资格、现行授权和候选
    alt 授权齐全且基准与影响仍匹配
        C->>C: C2 同事务切换生效版、目录、独占制品
        C-->>P: status 中 current 匹配预期摘要
        A->>C: 需要 Agent 时按同一服务 ID 和 URL 绑定
    else 缺口、驳回、换绑或中断
        C-->>P: 回读 pending、缺口或已终结结果
    end
```

**步骤说明**

1. MCP 为 `POST /mcp`，管理基址为 `/api`，目录 ID 和面板 ID 均为 `media-workflow`，独占插件 ID 为 `media-workflow-web`，宿主协议为 `nap.panel/v1`。平台只识别通用的目标、来源、方法、路径、操作字符串及制品摘要。业务端点和操作组合见[评审中的操作表](../../../../../../media_infra/docs/spec/0028_workflow-onboarding.md#operations)。
2. 首次迁入保持已登记目标、参数、面板与回调一致，先在管理页明确核对原有调用者和私网用途。未选中的能力不进入本次声明。不得为了通过审批临时开放所有 Agent 或所有 App。上线后添加第二个 App 只在生效范围调整授权，无需重新发布或为 App API 新建工作区。
3. 发布与 [Infra 服务接入](../../../../../../media_infra/docs/ddd/workflow/0005-service-onboarding/service-onboarding.md)共享一个状态机。C1 不分发脚本。I2 新增许可只认对应候选。C2 缺少确认、插件被停用或检测到绑定变化时不切换。管理员等待和手工确认期间不持有数据库锁。

### 二、请求进入 Workflow

产品账号 A1 通过 App 登录。App 后端凭应用密钥和稳定的外部用户 ID 供给 U1，领取短期 `USER`，需要对话时按角色供给归 U1 的工作区 W。普通 Infra 账号 P1 持有自己的 `WEB` 登录会话。U1 不需要可登录 Infra 的账号或同名 P1 的关联。

| 请求方 | 进入 Infra 时的证据 | 代理请求 Identity 新签的凭据 | 目标和校验 |
|---|---|---|---|
| Agent | 网关验证工作负载、工作区绑定与适用的会话。控制面确认当前所有者及实际托管角色 | `S_agent`，`sub=owner(W)`，`source=agent`，`actor=agent_gateway` | `POST /mcp`。列工具和执行分别过滤。托管建稿须有已核准的角色和会话 |
| Infra Web | 浏览者 `WEB`、工作区 ID、写请求的同源证明。控制面核对可见性、启用和唯一面板归属 | `S_panel`，`sub=P1`，`source=panel`，`actor=control_plane` | `GET /api/session` 读取权限提示，`POST /api/catalog` 单独判定命令。两次凭据不能互换 |
| App 后端或其面板 | 产品会话只到 App。App 后端用 `USER` 请求 Infra，Identity 复核真实应用与托管关系 | `S_app`，`sub=U1`，`source=app`，`actor=control_plane`，含实际 `client_id` | `POST /api/catalog`。无需工作区、Infra Web Cookie 或 Workflow 登录 |
| 设备 | Workflow 独立的 Worker 凭据，直接进入受控设备入口 | 不经过上述平台用户签发 | 校验设备所属用户、队列与租约。用户及 Agent 无权领取和交付设备任务 |

```mermaid
sequenceDiagram
    participant G as 工作区 Agent 和网关
    participant C as Infra 控制面
    participant I as Identity
    participant W as Workflow
    participant A as App 和授权用户
    G->>C: 核对 W 的绑定、所有者 U1 与会话角色
    G->>I: 当前工作负载与目标，申请 Agent 操作
    I-->>G: S_agent 或拒绝
    G->>W: S_agent 调用 create_workflow_draft
    alt 无托管写授权或带有目标草稿
        W-->>G: 拒绝该项，无业务写入
    else 角色会话和操作均有效
        W->>W: W1 按 U1 锁定，建稿、维护引用、保存回执并提交
        W-->>G: D 与 revision 1
    end
    A->>C: USER 读取目录、清单与获信脚本
    C-->>A: 当前脚本，App 再校验本地批准
    A->>C: USER 经 SaaS 读取 D
    C->>I: 按当前服务和 App 重新签发
    I-->>C: S_app，sub 为 U1
    C->>W: S_app，get_workflow_draft
    W-->>C: U1 的草稿 D 与修订
    C-->>A: 交给产品会话
    A->>C: USER 保存 D，原修订 1 和稳定请求键
    C->>I: 为本次保存重新签发
    I-->>C: 新 S_app 或拒绝
    C->>W: 获准时发送 save_workflow_draft
    alt 修订仍为 1
        W->>W: W2 修订、图、字段引用与回执一起提交
        W-->>C: D 与 revision 2
    else 其他编辑已提交
        W-->>C: revision_conflict，不覆盖已提交内容
    end
    C-->>A: 原样返回结果
    G->>I: 再次核验后申请读取
    I-->>G: 新 S_agent
    G->>W: 以 U1 重读 D
    W-->>G: 返回获准访问的最新修订
```

**步骤说明**

1. 图中只画成功获得凭据后的转发。任一签发失败立即停止。平台取当前声明、当前许可和实际主体的交集，Workflow 再查签名、来源、实际命令与对象。代理不解析流程图或执行业务写入。服务固定 ES256、公钥来源、签发者、唯一受众 `service:media-workflow`、`purpose=service`、发放时间和最长 60 秒期限，并对照方法、路径和来源上下文。认证失败不尝试本地账号、第三方 OAuth 或直连。
2. 普通工作区由用户自己选择服务。托管角色的绑定由 AppSpec 选择。共享访问者向 W 发消息时，Agent 仍以 W 的所有者行动。个人 P1 打开 W 的 Infra 面板时只看 P1 自己的数据。所有者变化不转移已创建的对象，原托管角色授权失配时不再附加。
3. Agent 仅可按授权查询或新建。新建只接受名称与节点，不接受调用方指定所有者、目标 ID 或修订。App 用户可先创建 E，再供给 W 让 Agent 读取 E。反向流程不依赖 Agent 曾创建它。App 更新须传自己的目标与预期修订。详见[构图](../0004-authoring/authoring.md)。
4. Infra Web 按清单加载脚本并请求 `/_saas/media-workflow/session` 和 `/_saas/media-workflow/catalog`。App 从自己的后端加载同一制品，经 `host.invoke` 调获准动作，后端再访问同一目录代理。App 信任、App 产品授权、平台授权及 Workflow 最终校验均须通过。打开页面、读取历史卡片或载入脚本不产生草稿和授权。
5. 需要执行时用另一个获准命令提交 [Job](../0002-execution/execution.md)。已受理的 Job 以提交时的所有者执行。设备自行领取，产物和来源由 Workflow 确认，App 经授权查询后再执行资产接纳。结束对话、撤销服务权限或关闭标签页均不代替业务取消。

## 状态与不变量

| 对象 | 决定者和状态变化 | 并发与终态 |
|---|---|---|
| 服务候选 | 控制面从预览进入待审，随后生效、被替换、撤回或拒绝 | 一个服务至多一个待审候选。生效版只被后续生效版替代。过期决定不得覆盖新版本 |
| 运行许可 | Identity 增授、替换、撤销或停用 | 对后续签发有效。冻结发布保留运行许可。已送达请求和已发短期凭据不自动中止 |
| 面板 | 控制面选择已核准、未停用的版本，宿主另验版本与摘要 | 旧脚本地址不得取到新版。面板卸载后忽略旧响应。撤下面板再解除停用，不恢复已撤下的选择 |
| 草稿和作业 | Workflow 分别按修订和执行状态决定 | 服务移址、角色变化、会话失效不改变所有者，不隐式删除对象、撤销已提交写入或重跑作业 |

## 关键参数与一致性边界

| 边界 | 本地原子事实 | 事务外和恢复依据 |
|---|---|---|
| I1、I2 及独立授权 | Identity 按服务串行核对管理修订，保存登记或许可与管理回执 | `generation` 控制发布凭证，`revision` 控制管理变更。均不充当业务修订 |
| C1、C2 | Control Plane 分别提交候选和最终目录切换。切换时核对受影响的实际工作区集合 | 提交使用 `request_id`、`base_version` 和必要的 `replace_version`、`confirm_digest`。外部审批不在事务内 |
| W1、W2 | Workflow 在单项事务内按 `owner` 取写锁，按 `(owner, tool, request_key)` 查回执。校验输入、业务状态并提交图、引用、修订和结果。查询可共用读锁 | 仅锁定当前所有者，本人多个入口顺序提交。模型调用、面板加载和会话事件不持有这把锁。MCP 批次按项提交，不回滚成功项 |
| 交接 | 会话记录、App 资产关联和 Worker 交付各自独立 | 只引用经核实的业务 ID。未拿到成功回执不得宣布成功，未完成的外部动作由所属流程查证 |

## 幂等、重试与补偿

| 场景 | 处理 |
|---|---|
| 提交响应丢失 | 查当前、候选和请求回执。相同声明、制品和参数用原 ID 重试。新意图用新 ID。已生效版本的恢复按当前基准重发完整声明 |
| 已批但未切换 | 候选匹配、无缺口且确认有效时复核原候选。需重新确认时先预览，用新请求 ID、待替换版号和新确认摘要替换。旧地址不会自动改绑 |
| 业务结果未知 | 先按当前身份重查对象。保留原输入时才允许原键原命令重试。输入摘要不符报 `request_conflict`。丢失键时核对列表与作业记录，不以新键盲目重复 |
| 并发与晚到 | 编辑冲突保留本地内容，重读后由用户确认新修订和新键。撤权后先查调用资格，再决定能否返回旧回执。迟到卡片不构成对象当前状态 |
| 设备断线与取消 | 按已持有的派发和租约处理。供应商结果不明时暂停查证。取消只撤销本地可撤销的执行，迟到结果不得覆盖已确认终态 |

## 权限与失败

凭证不匹配拒绝认证。命令不在授权范围或来源不允许时不执行。跨主体读写按本地不可访问规则处理，不回显其他用户的数据。`get_resource` 可含文件内容，审批时按真实数据范围判断。`bridge`、平台删除通知和任意上游路径不在本次服务申请中。该设计不把 Worker 凭据授给平台用户。

## 结果事件

发布状态以平台回执和 `current` 为准，服务端无需消费新的发布事件。草稿、作业和资源的业务事实由各原有流程产生。聊天卡片只是可重读的引用。对话记录缺失不触发补删或重新生成。

[入口验签](../../../../../workflow/biz/shared/infragrant/verify.go) · [本地权限](../../../../../workflow/biz/handler/catalogmcp/auth.go) · [命令事务](../../../../../workflow/biz/workflow/catalogrun/run.go) · [回执锁](../../../../../workflow/biz/dal/repo/receipts/receipts.go) · [面板宿主](../../../../../ui_workflow/src/plugin.tsx)
