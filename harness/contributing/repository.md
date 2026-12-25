# 仓库规范 · docs、deploy 与根 Makefile

**已采纳**　命令定义见 [根 Makefile](../../Makefile) 与 [IDL 规则](../../deploy/idl.mk)。文中的 `make` 命令从仓库根目录执行。

| 要解决的问题 | 维护位置 |
|---|---|
| 用户提了什么需求、调研了哪些选项、为什么采纳或放弃 | `docs/human/NNNN_<topic>/` |
| 当前领域设计是什么、与 agent-platform 有哪些差异 | [docs/ddd](../../docs/ddd/CONTEXT-MAP.md) 与 [docs/diff](../../docs/diff/README.md) |
| 外部系统怎样接入和验收各组件、组合发布一个 App | [docs/interface](../../docs/interface/README.md) |
| 哪段提示词可以交给 Agent 重复使用 | `docs/prompts/NNNN_<agent>/` |
| 技术方案评审、实现规格和落地计划如何组织 | [评审与规格](../../docs/spec/README.md) 和 `docs/plan/` |
| 镜像如何制作、本地如何部署和验证 | `deploy/` |
| 开发者日常执行什么命令 | 根 `Makefile`，按项目模板、IDL、镜像、本地 Compose 四组组织 |

## docs 与 deploy 的统一编号

**编号适用于 `docs/human/`、`docs/prompts/`、`docs/spec/`、`docs/plan/` 和 `deploy/` 下的二级目录及其直属文件。** 从 `docs/` 或 `deploy/` 开始计算层级。每个序号由四位十进制数字加下划线组成，从 `0001_` 起递增。

**`docs/ddd/` 与 `docs/diff/` 不参与统一编号。** 领域设计的目录、文件和原有编号由 [domain-modeling](../../.agents/skills/domain-modeling/SKILL.md) 管理。差异记录直接使用 `docs/diff/<service>/<object>.md`，便于与代码目录及领域对象对应。

| 层级 | 文档示例 | 部署示例 |
|---|---|---|
| 一级目录，保留功能名 | `docs/human/` | `deploy/dockerfile.d/` |
| 二级目录，按同一父目录下的新增顺序编号 | `docs/human/0001_service-boundaries/` | `deploy/dockerfile.d/0001_base/` |
| 二级目录内的文件，在各自目录内从头编号 | `0001_index.md`、`0002_control-plane-scope.md` | `0002_go.Dockerfile`、`0003_python.Dockerfile` |

- **新增**时取同一父目录历史上已分配的最大序号加一。不同父目录独立计数。删除保留空号，合并分支时如有撞号，只调整尚未合入的新条目。`spec` 和 `plan` 的跨服务文档直接放在一级目录，也要编号，与同层服务目录共用序号。其他一级目录直属文件如 `docs/human/README.md`、`deploy/docker-compose/docker-compose.yml` 保持原名。
- **修改**已有内容或在同一目录内改名时保留序号。新一轮讨论需要单独留痕时，追加下一个编号并链接原问题。跨父目录移动时按目标目录分配新号，同步更新引用。
- **时间**以 Git 历史为准。序号反映首次归档顺序，后续编辑不重排。主题索引列出每篇的首次记录日期和最近实质更新日期，使用 `YYYY-MM-DD`。需要精确时间时用 `git log --follow --format="%cI %h %s" -- <文件路径>` 查看历次提交。
- 历史讨论按原讨论顺序归档，保留首次记录和最近更新日期。服务名、Agent 名和镜像名不带目录序号，调用方应显式映射实际路径。

## 1. docs

### human 按主题归档，一次讨论可包含多个问题

`human` 下只设一层主题目录。`docs/human/README.md` 索引主题，每个主题的 `0001_index.md` 索引问题、日期、当前进展与最终结论。正文直接放在主题目录内，后续追问继续递增编号，不继续建子目录。

```text
docs/
├── human/
│   ├── README.md
│   ├── 0001_service-boundaries/
│   │   ├── 0001_index.md
│   │   ├── 0002_control-plane-scope.md
│   │   ├── 0003_service-boundaries.md
│   │   ├── 0004_table-map.md
│   │   ├── 0005_agent-flows.md
│   │   ├── 0006_service-boundary-review.md
│   │   ├── 0007_service-boundary-discussion.md
│   │   ├── 0008_external-service-abstraction.md
│   │   ├── 0009_scheduler-and-workers.md
│   │   ├── 0010_temporal-vs-river.md
│   │   ├── 0011_eventual-consistency.md
│   │   └── 0012_service-boundary-assessment.md
│   └── 0002_local-development/
│       ├── 0001_index.md
│       ├── 0002_local-environment.md
│       ├── 0003_migration-verification.md
│       ├── 0004_project-templates.md
│       └── 0005_service-bootstrap.md
├── prompts/
│   ├── 0001_shared/0001_review.md
│   └── 0002_codex/0001_review-service-boundary.md
├── spec/                                # 按需创建
│   ├── 0001_control_plane/0001_workspace.md
│   └── 0002_resource-cleanup.md
├── plan/                                # 按需创建
│   ├── 0001_control_plane/0001_workspace.md
│   └── 0002_resource-cleanup.md
├── ddd/
└── diff/
    └── control_plane/workspace-tag.md
```

- 序号后的主题名和问题名用小写英文和短横线。追问与原问题的关系写在索引和正文里，避免再引入 `05-01` 一类的复合序号。
- 每篇问题记录保留用户的原始诉求与约束、候选方案、支持和反对理由、用户反馈、当前结论与未决项。给出源码路径、基线版本或调研依据。用户明确采纳后再标为「已采纳」，保留被替代方案和原因。
- 例如，`0010_temporal-vs-river.md` 保留选型比较及用户对侵入性的追问，`0012_service-boundary-assessment.md` 汇总结论，正式决定链接到 [ADR 0003](../../docs/ddd/adr/0003-scheduling.md)。后续结论改变时，在原讨论中指向新决定，保留当时的判断依据。
- 领域设计和差异记录保留原有路径，例如 [服务边界](../../docs/ddd/control_plane/BOUNDARY.md) 与 [WorkspaceTag 差异](../../docs/diff/control_plane/workspace-tag.md)。

### spec 与 plan 按服务和主题组织

技术方案评审稿统一放在 `docs/spec/`，更新 `docs/spec/README.md` 索引。评审结论和实现规格在原稿上持续维护，`docs/human/` 中的相关讨论可直接链接评审稿。`docs/plan/` 保存落地计划。服务目录和文档都从 `0001_` 起编号，跨服务文档直接在各自根目录编号。两棵目录独立计数，计划链接实际规格。按需创建，具体规则见 [domain-modeling](../../.agents/skills/domain-modeling/SKILL.md#目录与编号)。

### prompts 保存可复用的 Agent 提示词

通用提示词放 `0001_shared/`，特定 Agent 的目录在序号后使用 [agents](../../agents/) 下已有名称，例如 `0002_codex/`、`0003_claude-code/`。按用途命名，一份文件提供一段可直接复制的提示词。说明适用场景、输入变量、期望输出和使用示例，正文与说明分开。示例使用占位符，不保存真实凭证或用户数据。

讨论某段提示词的过程仍记在 `human`。已经由运行时代码、Web 或 Skill 加载的提示词保留原路径，文档引用原件。新增文档不会自动改变 Agent 的运行配置。

## 2. deploy

下图的基础镜像、后端服务和 Agent Dockerfile 用于演示命名。当前这三组各有一份 `0001_README.md`，首个镜像从 `0002_` 开始。Web 两条构建路径已接入 Compose。

```text
deploy/
├── docker-compose/                       # 本地联调与部署测试
│   ├── docker-compose.yml                # 默认组合
│   ├── prebuilt.yml                      # 使用本机已编译的 Web 产物
│   ├── .env.example                      # 可提交的本地配置模板
│   └── README.md                         # 端口、依赖、数据卷与排障
├── dockerfile.d/                         # 按镜像用途分组
│   ├── 0001_base/                        # 仓库自行维护的基础镜像
│   │   ├── 0002_go.Dockerfile
│   │   └── 0003_python.Dockerfile
│   ├── 0002_services/0002_control_plane.Dockerfile
│   ├── 0003_agents/0002_codex.Dockerfile
│   └── 0004_web/
│       ├── 0001_web.Dockerfile           # 容器内编译 Web
│       ├── 0001_web.Dockerfile.dockerignore
│       ├── 0002_prebuilt.Dockerfile      # 仅打包 web/dist
│       └── 0002_prebuilt.Dockerfile.dockerignore
├── scripts/                              # 按需提取的多步骤命令
│   ├── 0001_compose/0001_smoke.sh
│   └── 0002_images/0001_build-image.sh
└── idl.mk                                # 根 Makefile 已 include 的生成规则
```

**Compose 管本地运行。** 默认组合保留 Web 与 PostgreSQL，新服务具备镜像、配置和健康检查后再接入。可选组件按用途使用 `docker-compose.<group>.yml` 或 profile，默认启动不拉起可选组件。覆盖文件跟随主文件使用，项目名、网络和卷保持一致。端口默认绑定回环地址，真实 `.env`、密钥和运行数据留在本机。

**Dockerfile 管镜像内容。** 构建上下文统一为仓库根，Compose 的 `build.context` 为 `../..`，`dockerfile` 从上下文根解析。专属忽略文件与 Dockerfile 同目录，沿用主文件的编号和完整文件名，再追加 `.dockerignore`，两者作为一组分配序号。外部现成镜像如 PostgreSQL 直接引用。自建基础镜像集中在 `0001_base/`，消费方显式指定版本，常规服务构建不隐式重建全部基础镜像。

**脚本管多步骤操作。** Make 保留目标、参数、依赖和简短命令。复杂的遍历、条件分支、重试、等待或清理提取到 `deploy/scripts/`。脚本接受显式参数、失败返回非零、可独立执行。Compose 文件组合和镜像名只解析一次，构建、启动和探测使用相同配置。

例如，`smoke` 只负责传入 Compose 的文件参数。脚本用 `docker compose "$@" exec -T …` 依次执行 Web 资源检查和数据库查询，任一失败都让目标失败。

```makefile
COMPOSE_FILES := -f deploy/docker-compose/docker-compose.yml

.PHONY: smoke
smoke:
	@bash deploy/scripts/0001_compose/0001_smoke.sh $(COMPOSE_FILES)
```

根 Makefile 统一生成共享模型和客户端，Compose 按用途分组，独立外部工具按需提供 `deploy/tools/NNNN_<tool>/0001_README.md` 和 `0002_install.sh` 等脚本。仅在实际接入时创建目录。安装、更新和推送镜像都需要显式操作，日常 `make up` 不触发这些动作。

## 3. 根 Makefile

默认目标为 `help`，分组列出日常命令、默认行为与可选参数。公开目标使用小写短横线。

### 服务名直接跟在命令后面

统一写成 `make <动作> [服务名] [选项=值 ...]`。服务名一次只写一个。后端使用仓库目录名，例如 `control_plane`，Compose 使用服务键，例如 `postgres`。镜像标签、镜像引用和协议路径等选项保留 `TAG=dev`、`WEB_IMAGE=…`、`PROTO=…` 写法。

```sh
make idl identity
make hz-gen control_plane
make build web
make up postgres
make logs web
```

GNU Make 会把 `make up postgres` 解析成两个目标。根 Makefile 在执行任何命令前读取 `MAKECMDGOALS`，将第二项按动作校验，再传给已有的生成、构建或 Compose 规则。只为校验通过的服务名声明空目标，避免使用全局 `%:` 规则吞掉拼写错误。

- 只有省略服务名时才使用默认范围。`make up postgre`、`make idl web`、`make up web postgres` 必须在执行前报错并列出该动作支持的服务，不能先启动或生成再报错。
- 多个动作按顺序分开执行，例如 `make build web && make up web`。迁移期兼容旧写法 `make idl SERVICE=identity`，与 `make idl identity` 的结果相同。两种写法混用时报错。

### 创建项目

`make new-server` 和 `make new-ui` 从 [internal/templates](../../internal/templates/README.md) 读取模板。第二个参数是新目录名。后端生成器在测试和编译成功后写入服务，并将模块加入根 [go.work](../../go.work)。新服务必须有 `<服务>/.hz` 和 `idl/<服务>/*.proto` 才会进入根 Makefile 的服务清单。生成器将镜像定义放入 `deploy/dockerfile.d/0002_services/`。提供 `deploy/docker-compose/docker-compose.<服务>.yml` 后即可通过 Make 独立运行，不改变默认的 Web 和数据库组合。

### 日常命令

| 命令 | 约定 |
|---|---|
| `make new-server demo_api PORT=8080` | 从服务模板生成项目，默认应用名 `demo-api`，可传 `APP=` 覆盖。测试和编译通过后写入 |
| `make new-server demo_api FROM_IDL=1 PORT=8080` | 只用于已有 `.hz` 和业务协议且没有 Go 代码的骨架，保留原有文档与迁移 |
| `make new-ui ui_demo` | 从前端模板生成项目，保留独立的 npm 锁文件，安装依赖由开发者显式执行 |
| `make idl` | 为全部后端服务生成共享 model 和 client，输出到 `internal/hertz_gen/` |
| `make idl identity` | 只处理指定服务的业务 IDL。公共 proto 作为依赖，不单独生成业务客户端 |
| `make hz-gen identity` | 在模型和客户端生成后，更新该服务的 handler 和 router。仅更新共享代码时使用 `idl` |
| `make swagger-gen identity` | 按服务生成 OpenAPI，核对原始 HTTP 行为时同时查看 [IDL 契约说明](../../idl/README.md) |
| `make build` | 默认构建 Web 镜像，等价于 `make build web`。只构建，不启动或推送 |
| `make build identity TAG=dev` | 构建单个后端镜像。默认标签为 `local`，构建阶段可用 `GO_IMAGE` 覆盖基础镜像 |
| `make up` | 启动默认组合并等待健康。缺少必要的本地镜像时按需构建，已有镜像不强制重建 |
| `make up postgres` | 只启动默认组合中的 PostgreSQL。单启 Web 使用 `make up web` |
| `make up identity` | 使用该后端独立的 Compose 文件启动并等待健康。可指定与构建相同的 `TAG` |
| `make config identity`、`make smoke identity` | 校验单个后端配置、在该服务容器内执行 `/service -healthcheck` |
| `make local` | 快速联调。先在宿主机编译 Web，再用预构建 Dockerfile 打包，最后启动默认组合 |
| `make config`、`make smoke` | 分别验证 Compose 配置、探测运行中的 Web 与数据库。两者属于部署测试 |
| `make ps`、`make logs web`、`make restart web`、`make stop web` | 可在动作后指定一个 Compose 服务，省略时作用于当前组合 |
| `make down`、`make down identity` | 分别移除默认项目或指定后端的容器与网络，保留数据卷。Web 和 PostgreSQL 属于同一项目，暂停其中一个用 `make stop web` 或 `make stop postgres` |

**镜像名与启动参数必须一致。** Web 沿用 Compose 的 `WEB_IMAGE`，默认 `media-infra-web:local`。构建和启动自定义版本时，两条命令传入相同的 `WEB_IMAGE`。后端使用 `TAG`，将目录名中的下划线转成短横线，例如 `control_plane` 对应 `control-plane:local`。第三方镜像交由 Compose 拉取。使用 `make build-base go`、`make build-base web` 构建依赖镜像，`make deploy` 负责整套本地部署。

### 旧命令迁移对照

| 原入口 | 现行方式 |
|---|---|
| `image`、`build` | 统一对外推荐 `build`，迁移期保留 `image` 别名。原 `build SERVICE=postgres` 实际执行拉取，改用 `docker compose -f deploy/docker-compose/docker-compose.yml pull postgres` |
| `hz-model`、`hz-client`、`hz-update`、`pb-config`、`pb-grpc` | 保留在 `deploy/idl.mk`，作为单步生成入口。配置与 gRPC 生成仅在对应 IDL 存在时使用 |
| `web-install`、`web-build`、`image-local` | 作为 `local` 的实现步骤，保留单步排障能力。Web 开发命令 `web-dev` 归 Web 项目说明 |
| `run` | 拆分为 `make up` 和服务目录内的启动命令，避免同一目标有两种运行方式 |
| `fmt`、`arch-check`、`check` | 格式化和代码校验交给各项目 pre-commit。Compose 校验保留在 `config`，Harness 工具测试由其项目维护 |
| `test`、`tidy` | 测试保留项目原生命令，例如在相应 Go 模块执行 `go test ./...`。依赖整理按需显式执行 `go mod tidy`，不在提交时自动改依赖 |

## 4. 变更验收

本次迁移的复核范围和环境限制见[验收记录](../../docs/human/0002_local-development/0003_migration-verification.md)。

- 从[主题索引](../../docs/human/README.md)找到结论及其分析，核对指向讨论稿的链接。按 [IDL 说明](../../idl/README.md)重跑[契约检查](../tools/check_service_contracts.py)。
- 按[联调与验收指南](e2e.md)验证模板读取、新项目构建及同名保护。
- 在临时副本中运行 `make idl identity`，检查共享模型和客户端的输出范围，再执行全量生成。校验错误的服务名、重复参数、跨组参数都在执行前返回失败。
- 用独立的 `COMPOSE_PROJECT_NAME`、`WEB_IMAGE` 和宿主端口验证 `make config`、`make up postgres`、`make build && make up && make smoke` 和 `make local && make smoke`。单启数据库时不构建 Web。执行 `make down` 后，验证数据卷保留。
- [提交钩子](../pre-commit)按暂存文件分发检查。变更时在临时 Git 仓库验证正常提交、错误拦截、跨项目提交和部分暂存，确保未暂存内容保持原样。细节见[架构规范](architecture.md)。
