---
name: domain-modeling
description: 设计限界上下文、服务边界与领域对象归属，记录已确认架构决策，或进一步维护术语、Domain、Workflow 及实现一致性。适用于分阶段领域建模与模型审查。
---

# 领域建模

## 按用户目标选择深度

| 请求 | 执行范围与停止点 |
|---|---|
| 服务划分、每个服务有哪些对象、整理已达成的决定 | 按 [BOUNDARY-FORMAT.md](BOUNDARY-FORMAT.md) 做战略设计。更新全局地图、服务边界页与相应决策后停止。仅评估方案时可直接返回评审意见 |
| 统一术语或记录一项决策 | 按 [CONTEXT-FORMAT.md](CONTEXT-FORMAT.md) 或 [ADR-FORMAT.md](ADR-FORMAT.md) 更新相关内容及索引 |
| 设计具体 Domain、聚合、Workflow | 使用下文的详细设计规范，只展开指定能力 |
| 核对实现与设计、从代码恢复模型 | 分别按文末 review、rebuild 执行。仅审阅服务方案不触发实现审查 |

优先识别用户指定的阶段和排除项。目标设计以已确认的业务约束和决策为准，当前代码用于交叉核对。实现审查与反向恢复以实现证据为准。已被新决策取代的旧稿保留为历史依据，不再要求用户重复裁决。只在影响范围且现有信息无法解决的矛盾上请求澄清。

## 文档归属

全局入口为 `docs/ddd/CONTEXT-MAP.md`，服务边界页为 `docs/ddd/<service>/BOUNDARY.md`。记录架构取舍时遵循 [ADR-FORMAT.md](ADR-FORMAT.md)。各层文档按需创建，服务名与实际目录一致。先确定职责与对象归属，再在详细设计时识别聚合和流程。不要从表或代码目录直接推导限界上下文。

## 详细设计（仅在进入对应阶段时使用）

### DDD 建模对象

建模时必须区分以下层次，禁止把它们混称为 domain：

| 层次 | 回答的问题 | 文档位置 |
|:---|:---|:---|
| 限界上下文（Bounded Context） | 哪套统一语言和模型在什么边界内有效 | `docs/ddd/CONTEXT-MAP.md`、`docs/ddd/<service>/CONTEXT.md` |
| Domain | 同一变化原因下的一组业务能力和规则 | `docs/ddd/<service>/domain/<nnnn-domain>/<domain>.md` |
| 聚合（Aggregate） | 哪些实体和值对象必须在一个一致性边界内修改 | Domain 文档“聚合与不变量” |
| 实体/值对象 | 什么有身份和生命周期；什么只由值定义 | Domain 文档数据模型之前 |
| Domain Event | 聚合已经发生且其他能力需要知道的业务事实 | Domain 文档“领域事件” |
| Application Workflow | 如何跨 Domain、跨事务、跨服务或协调外部副作用 | service/global `workflow` 文档 |

数据库表是聚合的持久化设计，不是划分 Domain 的起点。一个 Domain 可以有多个聚合和表；一个 Workflow 不拥有业务事实表，只协调各 Domain 的能力。

### 聚合边界判定

满足以下任一条件的实体通常属于同一聚合：必须原子维护同一个不变量、没有聚合根就不能独立修改、生命周期完全依附聚合根。仅因为存在外键、页面一起展示或接口一次返回，不能归入同一聚合。

跨聚合只保存 ID；跨服务不得建立数据库外键。强一致只覆盖单聚合或同库明确事务边界，跨服务使用幂等命令、Outbox/Inbox、Saga 或补偿。

### Workflow 判定

出现以下任一情况，必须评估并通常创建 Workflow：

- 协调两个及以上 Domain/聚合；
- 调用外部服务、对象存储、消息系统或第三方系统并需要处理失败；
- 跨多个本地事务或持续时间明显超过一次同步请求；
- 需要幂等键、重试、超时、补偿、恢复或至少一次事件消费；
- 同一业务目标包含“先提交本地事实，再触发外部副作用”。

以下情况不创建 Workflow：单聚合内部状态机、单个仓库事务、纯查询组合、简单 DTO 转换。聚合自己的状态机与不变量写入 Domain；不要为了让每个 Domain 都有 Workflow 而创建空壳流程。

### Workflow 质量要求

Workflow 不是步骤标题清单。仅写成 `鉴权 -> 写库 -> 调服务 -> 完成` 的单行箭头不合格，因为它无法指导实现，也无法审查一致性和失败语义。每份重要 Workflow 必须让程序员仅阅读该文档就能回答：

1. 谁触发流程，各参与者按什么顺序交换命令、结果和事件；
2. 每个本地事务提交哪些业务事实，外部副作用发生在事务之前还是之后；
3. 哪个 Domain/聚合决定状态转换，Workflow 只协调什么；
4. 客户端连接、后台任务、业务状态等不同生命周期是否相互影响；
5. 每个可能重复的步骤使用什么幂等键，结果不明确时是查询、重试、补偿还是人工恢复；
6. 中途失败、超时、取消、晚到消息和部分成功分别产生什么可观察结果；
7. 用户身份、Workspace、服务身份和凭证从哪里取得，哪一方执行最终资源授权。

执行时间线必须使用 Mermaid sequenceDiagram 或等价的多参与者文本时序，标出关键事务边界和外部调用；图后必须解释容易误实现的步骤。涉及生命周期时增加状态图或状态转换表，并写出终态、并发和晚到事件规则。简单 Workflow 可以省略不适用的章节，但不得用抽象词替代关键语义，例如只写“失败后重试”而不说明重试条件和幂等边界。

### 详细文档路径

```
/
├── docs/
│   ├── ddd/                                        # 领域驱动设计文档统一根目录
│   │   ├── CONTEXT-MAP.md                          # 全局上下文关系、职责与决策索引
│   │   ├── adr/                                    # 全局系统级架构决策记录
│   │   ├── workflow/                               # 全系统跨服务工作流
│   │   │   └── 0001-<workflow>/<workflow>.md
│   │   └── <service>/                              # 服务层 DDD 文档
│   │       ├── BOUNDARY.md                         # 服务职责、对象归属与协作边界
│   │       ├── CONTEXT.md                          # 服务层业务术语
│   │       ├── domain/                             # 服务层领域文档归档，0001- 仅在 domain 内编号
│   │       │   └── 0001-<domain>/
│   │       │       ├── <domain>.md                 # 服务层领域文档
│   │       │       └── change.md                   # 服务层领域变更记录
│   │       └── workflow/                           # 服务层工作流文档归档，0001- 仅在 workflow 内编号
│   │           └── 0001-<workflow>/
│   │               ├── <workflow>.md               # 服务层工作流文档
│   │               └── change.md                   # 服务层工作流变更记录
│   ├── spec/                                       # 实现规格，按需创建
│   │   ├── 0001_control_plane/                      # 服务级规格，保留代码目录名
│   │   │   └── 0001_workspace.md                    # 单份文档也编号
│   │   └── 0002_resource-cleanup.md                 # 跨服务规格直接放在 spec 下
│   ├── plan/                                       # 落地计划，按需创建
│   │   ├── 0001_control_plane/
│   │   │   ├── 0001_workspace.md                    # 服务级落地计划
│   │   │   └── 0002_workspace-rollout.md            # 后续里程碑
│   │   └── 0002_resource-cleanup.md                 # 跨服务计划直接放在 plan 下
│   └── review/                                     # 设计与实现一致性审查（不属于 ddd 目录）
```

> `<service>/` 下通过 `domain/` 与 `workflow/` 两个子目录区分领域与工作流：`0001-` 数字编号仅在各自子目录内计数，互不干扰。这样 `0001-auth`（domain）与 `0001-wecom-login-bind`（workflow）分属不同目录，无需打开文件即可辨别类型。

文件采用懒创建机制：仅在有内容需要记录时新建文件。
- 若无 `CONTEXT.md`，敲定第一个业务术语后再创建；
- 若无 `docs/ddd/adr/` 目录，需要撰写第一条架构决策记录时再创建。

### 详细建模与覆盖矩阵

先检查边界页和词典中的同名术语，区分同一概念的别称与不同上下文的含义。通过真实写路径、失败场景、约束与测试核实设计差异。

完整迁移建模或实现审查时必须先枚举事实来源中的全部能力（旧路由、IDL、命令、定时任务、事件消费者和管理入口），建立：

```text
原能力 -> 目标限界上下文 -> Domain -> 聚合/读模型 -> Workflow -> 状态
```

状态只能是 `covered`、`external-owner`、`deprecated-with-reason`、`missing`。存在 `missing` 时不得宣称完整迁移覆盖；`external-owner` 必须指出外部服务，`deprecated-with-reason` 必须记录删除原因。

### 实时同步更新 CONTEXT.md
详细设计阶段敲定的术语同步写入 `CONTEXT.md`，禁止攒到最后批量修改；文档格式严格遵循同目录 `CONTEXT-FORMAT.md`。

`CONTEXT.md` 仅用作纯术语词典，严禁写入任何代码实现细节。不可将它当作需求文档、临时草稿，也不能存放各类技术实现决策，仅此一个用途。

### 实时更新 `<domain>.md` 和 `workflow.md`
更新受影响的详细设计，按需同步关联的 Domain 和 Workflow。文档格式严格遵循同目录 `DOMAIN-FORMAT.md` 和 `WORKFLOW-FORMAT.md`。

这两个文档记录的是最新达成的设计目标，里面不应该包含任何记录，为什么这么变更，以及变更历史。同目录下的 `change.md` 文件用于记录每次变更的详细信息，文件格式参考 `CHANGE-FORMAT.md`。

每次新增或修改 Domain 后，必须执行一次 Workflow 审查：检查该 Domain 的每个写能力、后台任务和领域事件是否触发跨聚合/跨服务协作。需要 Workflow 时同步创建或更新；不需要时无需创建占位文档。

### plan 与 spec 文档规范

`plan` 与 `spec` 是从设计文档落地到工程实现的两类文档，遵循**与领域文档一致的服务分层**：服务级与跨服务分开放置。

#### 目录与编号

`docs/spec/` 与 `docs/plan/` 和 `docs/ddd/` 同级。保留这两个一级目录的名称，内部**服务目录和所有文档**必须使用四位十进制序号及下划线，从 `0001_` 开始。此规则只约束本节的规格与计划，`docs/ddd/` 和 `docs/diff/` 保留各自的命名方式。

| 适用范围 | 实现规格 | 落地计划 |
|---|---|---|
| 单个服务的代码或数据迁移 | `docs/spec/NNNN_<service>/NNNN_<topic>.md` | `docs/plan/NNNN_<service>/NNNN_<topic>.md` |
| 多个服务或全系统基础设施 | `docs/spec/NNNN_<topic>.md` | `docs/plan/NNNN_<topic>.md` |

1. 一个服务在各自的根目录中只建一个目录。先去掉已有目录名开头的 `NNNN_` 查找服务，保留实际服务名中的下划线。例如 `0001_control_plane` 对应 `control_plane`。按主题或里程碑拆分文档，只有一份也要编号。
2. 每个父目录独立计数。同一层的服务目录与跨服务文档共享一组序号，服务目录内的文件重新从 `0001_` 起算。新增时取历史上已分配的最大序号加一，编辑或同目录改名保留原号，删除不补号。
3. `spec` 与 `plan` 各自按创建顺序编号。计划中用相对链接指向实际规格，不能根据编号相同推断两者对应。更多约定见[仓库规范](../../../harness/contributing/repository.md)。

**spec（实现规格）**：自包含的技术实现规格——研发只看本文即可完成实现，不必再翻阅领域文档拼凑细节。基于 `<workflow>.md`、`<domain>.md`、`change.md` 与 `Harness 架构规范` 生成，内容通常包括：概述与边界、目录结构、数据模型（表/字段）、接口契约（IDL/路由）、关键能力实现、配置项等。spec 记录"实现成什么样"，不记录"为什么这么设计"（那是 ADR），也不记录"怎么排期落地"（那是 plan）。

**plan（落地计划）**：基于 spec 的工程化拆解——把 spec 的实现内容切成可执行的阶段（P1/P2/...）与带勾选的 checklist，并标注阶段间依赖、风险与对策、验收标准。plan 只描述"怎么把 spec 落地"，不重复 spec 的设计内容。

**与文档更新流程的关系**：spec 先于 plan。spec 定稿后才有 plan；plan 变更若触及设计，须先回改 spec 与领域文档，再同步 plan。

文件采用懒创建机制：仅在 spec/plan 真正需要撰写时创建对应目录与文件。

### Harness 架构规范
通常每一个 service 都会有自己的 Harness 架构规范文档，架构规范文档里会详细记录 domain 和 workflow 在代码中的位置。在对齐设计文档与实现时，需要详细参考 Harness 文档的规范，建立设计与代码的映射视图。

### 详细设计更新顺序

在请求范围内，按依赖依次更新术语、已有边界与决策、相关 Workflow 和 Domain。按模板规则记录 change；首次建模不为“创建文档”写变更。仅在用户要求落地时编写 spec 或 plan。

详细设计检查术语一致、写流程判定、幂等和失败语义，以及与 Harness 的对应关系。完整迁移额外要求覆盖矩阵无 `missing`。仅做战略设计时使用边界模板的完成检查。

## Command: review

当用户想检测代码实现是否与设计文档一致时，使用 `review` 命令。

### 目标

在 `docs/review/` 目录下，按照 `docs/ddd/<service>/` 的目录层级创建 domain 和 workflow 的 review 文档，文件名同 domain 和 workflow 文档名。里面记录所有实现与设计文档不一致的地方。`review` 是审查产物，保留在 `docs/review/`，不迁入 `docs/ddd/`。

### 输入

- domain name.
- workflow name.

Examples:

```text
review --domain domain_name
review --workflow workflow_name
```

### 执行过程

1. 如果没有指定 domain 或者 workflow，找出当前所有 service 的所有 domain 和 workflow。
2. 对所有 domain 和 workflow，按照依赖关系排序，不依赖其他的靠前，依赖越多的靠后。
3. 按照排序后的 domain 遍历，参考 Harness 架构规范，找出 domain 所有代码文件。
4. 对比术语、聚合不变量、状态机、数据模型、接口、事件和错误语义。
5. 遍历所有写入口、后台任务和事件消费者，检查是否有遗漏 Workflow。
6. 若存在迁移清单，生成能力覆盖矩阵并列出 `missing` 项。


## Command: rebuild

当用户希望从**当前实现**反向恢复可信的领域模型时，使用 `rebuild`。它适用于缺少文档、文档长期失真或大型重构后的重新基线化；不用于把新需求直接写成目标设计，新设计仍遵循正常的文档更新流程。

### 输出目标

在 `docs/ddd/<service>/` 下生成或刷新：

1. `CONTEXT.md`：仅收录能由实现和业务入口证实的统一语言；
2. `domain/<nnnn-domain>/<domain>.md`：符合 `DOMAIN-FORMAT.md`；
3. `workflow/<nnnn-workflow>/<workflow>.md`：符合 `WORKFLOW-FORMAT.md`，只为确实存在的跨聚合、跨事务、跨服务或外部副作用流程创建；
4. 本次分析报告：事实来源、能力覆盖矩阵、候选边界、冲突与未决项。分析报告在响应中输出，不写入 DDD 文档。

`rebuild` **不得创建或修改 `change.md`、ADR、spec 和 plan**。它记录当前实现，不伪造设计变更历史，也不替实现推断历史决策理由。

### 事实与证据规则

事实来源按以下优先级交叉验证，不能只看某一层：

1. 数据库约束、事务代码、状态转换与实际持久化行为；
2. 对外 IDL/路由、命令、事件消费者、定时任务和管理入口；
3. application/domain service、仓储、外部客户端、消息与任务代码；
4. 测试用例、fixture 和运行配置；
5. 现有 CONTEXT、Domain、Workflow、ADR、spec 与 Harness 文档。

代码注释、类型名、目录名和旧文档只能作为线索，不能单独证明业务规则。每条重要能力、不变量、状态转换、事务边界和失败语义必须能定位到至少一个实现证据；涉及跨层语义时应有两个相互印证的来源。无法证实的内容标记为“未确认”，不得补全成确定事实。

现有文档与实现冲突时：

- `--dry-run` 中同时列出“文档声明、实现行为、证据位置和影响”；
- 普通执行只按实现刷新可观察行为，不擅自解释哪一方是目标设计；
- 若冲突涉及术语含义、Domain 归属、不可逆数据语义或安全边界，暂停对应部分写入并向用户确认；其他无冲突部分继续处理。

### 输入

- `--service <service_name>`：必填，必须能映射到实际服务目录和 `docs/ddd/<service>/`；名称不确定时先通过仓库结构解析，不猜测。
- `--domain <domain_name>`：可选，仅重建指定 Domain；仍须扫描该服务全部入口，以发现对它的调用和相关 Workflow。
- `--workflow <workflow_name>`：可选，仅重建指定 Workflow；仍须读取所有参与 Domain 和外部适配器。
- `--dry-run`：可选，只输出分析报告和拟变更文件，不修改文件。

`--domain` 与 `--workflow` 可以同时使用，表示重建二者及其关联关系；都不指定时重建整个服务。局部重建不得删除、重编号或顺带重写未选中的 Domain/Workflow。

```text
rebuild --service control_plane --dry-run
rebuild --service control_plane
rebuild --service control_plane --domain workspace
rebuild --service control_plane --workflow workspace-lifecycle
rebuild --service control_plane --domain workspace --workflow workspace-lifecycle
```

### 执行过程

#### 1. 确定作用域与架构映射

- 定位服务目录、IDL、migration、测试、Harness 架构规范及现有 DDD 文档；
- 按 Harness 规则建立 `入口 -> application/workflow -> domain -> repository/adapter` 映射；
- 记录缺失的事实来源。缺少 Harness 文档不阻止分析，但必须报告采用的代码分层依据。

#### 2. 枚举全部能力入口

枚举 HTTP/RPC 路由、公开方法、CLI、定时任务、队列/事件消费者、后台 worker、管理入口和数据库迁移脚本，先建立能力覆盖矩阵：

```text
入口 -> 用例 -> 写入事实/读模型 -> 候选 Domain -> 聚合 -> Workflow -> 证据 -> 状态
```

状态沿用 `covered`、`external-owner`、`deprecated-with-reason`、`missing`。不得从现有文档反推能力清单后就停止扫描。

#### 3. 沿写路径恢复 Domain

从每个写入口追踪到事务和持久化结果，识别：

- 业务事实的所有者及同一变化原因；
- 聚合根、实体、值对象、生命周期和原子不变量；
- 命令校验、授权位置、唯一约束、并发控制和错误语义；
- 领域事件及其真实生产、持久化和消费方式。

数据库表不是 Domain，repository 目录不是聚合，函数复杂度不是业务重要性。纯 CRUD 且没有独立业务规则的能力可以归入已有 Domain，不为每张表创建 Domain。

#### 4. 沿跨边界调用恢复 Workflow

对每个写能力、后台任务和领域事件执行 Workflow 判定，追踪完整调用链，明确参与者、每次本地事务、外部调用时机、状态所有者、幂等键、重试、超时、补偿、取消、晚到消息、身份与凭证传递。只读组合和单聚合事务不创建 Workflow。

#### 5. 反向校验与命名

- 从表、事件、任务和外部客户端反查是否存在未覆盖入口；
- 用测试和错误分支校验正常路径之外的边界行为；
- 将实现中的同义词和歧义词汇总，与 `CONTEXT.md` 核对；
- Domain/Workflow 名称使用业务语言，不直接照搬 handler、表名或技术组件名；
- 新目录编号取对应 `domain/` 或 `workflow/` 下下一个可用编号；已有对象保持原编号，禁止重排。

#### 6. 先报告，再写入

在修改文件前先给出精简分析摘要：扫描范围、识别出的 Domain/Workflow、能力覆盖状态、文档冲突、未确认项和拟变更文件。没有需要用户裁决的高风险冲突时可继续写入；存在高风险冲突时仅暂停受影响文件。

写入顺序为 `CONTEXT.md -> Workflow -> Domain`。仅写当前可证明的实现，不把候选项或分析过程写进正式文档。更新已有文件时保留仍被实现证实的人工说明和稳定编号，禁止整篇覆盖导致有效信息丢失。现有 Domain/Workflow 若已找不到实现证据，只标记为“疑似失效”并请求确认；`rebuild` 不自动删除文档或添加 `-del`。

### 完成门禁

只有同时满足以下条件才能宣称 rebuild 完成：

1. 作用域内全部入口都进入能力覆盖矩阵，且没有 `missing`；
2. 每个 Domain 都能映射到写入口、聚合/读模型和实现证据；
3. 每个写能力、后台任务和领域事件均完成 Workflow 判定；
4. 每个 Workflow 满足本 skill 的时序、事务、一致性、失败恢复和身份传递质量要求；
5. CONTEXT、Domain、Workflow 互相引用一致，并与 Harness 分层可映射；
6. 没有把未确认推断写成事实，没有修改 `change.md`、ADR、spec 或 plan；
7. 最终报告列出修改文件、未修改原因、外部所有者、废弃能力和仍需人工确认的事项。

存在 `missing` 或高风险未决项时，结果只能标记为“部分完成”，并明确下一步所需证据或用户决策。
