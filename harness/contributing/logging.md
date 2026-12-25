# Go 微服务的错误体系、传递与日志

适用于本仓库 Hertz 微服务及其 worker。依据[《go 错误处理》第二、三节](https://hotttao.github.io/posts/program/go/practice/design/go_design_2/)，将错误的构造、判断、诊断和最终处理分开。**一个故障保留一条因果链，在首次能定位故障的位置采栈，在决定最终结果的位置输出一次。**

设计一个可能失败的用例时，先回答三个问题。

1. 调用方需要依据哪些错误改变行为？这些判断构成接口契约。
2. 错误从哪里产生，经过哪些层，哪一层能真正处理它？
3. 哪一层会把 `error` 变成响应、任务结果或降级结果？这一步之前必须还能取到故障原因和栈。

## 1. 如何组合错误

### 1.1 先区分错误和异常

| 情形 | 表达方式 | 处理责任 |
|---|---|---|
| 正常结束，如可选查询无匹配、预期 EOF | 按接口约定用正常结果，或在知道语义的层消费 EOF | 不制造故障。要求完整读取时的意外 EOF 仍是错误 |
| 可预期的领域拒绝，如名称冲突、无权操作 | domain 定义稳定的错误值或有必要字段的错误类型 | 调用方按契约分支，通常无需采栈或打印故障日志 |
| 运行时故障，如存储失败、下游超时、响应损坏、配置缺失 | 返回 `error`，保留底层 cause、操作上下文和一次故障栈 | 能恢复则处理，否则向上传递。未知的非空错误按系统故障处理 |
| 取消 | 保留 `context.Canceled` 等原始原因 | 确认调用方取消或正常停机后停止工作。超时、取消前已发生的故障、结果不明的写入分别处置 |
| 程序异常，如越界、空指针、不变量被破坏 | `panic` 走独立恢复路径 | 在可隔离的入口记录现场并使本次执行失败。禁止用 panic 实现校验、业务拒绝或常规 I/O 失败 |

**业务判定与故障原因可以共存。** 例如“身份服务不可用”决定对外返回 503，“查询所有者时超时”决定排障方向。映射成 503 后仍要保留超时原因。

### 1.2 只公开调用方需要判断的部分

按以下顺序选择，避免每个函数、每种数据库错误都导出一个新错误类型。

| 调用方需求 | 设计 | 判断方法 |
|---|---|---|
| 无需区别原因 | 返回不透明的 `error`，没有新增信息时原样上返 | `err != nil` |
| 根据行为处理，如是否超时 | 消费方定义最小接口，避免依赖某个驱动 | `var t interface{ Timeout() bool }`，用 `errors.As(err, &t) && t.Timeout()`。截止时间另用 `errors.Is(err, context.DeadlineExceeded)` |
| 判断稳定的离散语义 | 在拥有该语义的包定义哨兵错误，如 [workspace.ErrMissing](../../control_plane/biz/domain/workspace/lifecycle.go) | `errors.Is(err, workspace.ErrMissing)` |
| 分支需要额外数据 | 定义携带必要字段的错误类型，如 `workspace.Undrained{ID: id}` | `var e workspace.Undrained`，用 `errors.As(err, &e)` 取字段。与实际返回的值或指针类型保持一致 |

- domain 和 policy 不依赖 Hertz、SQL 驱动、日志与栈采集。业务错误归领域包，跨领域用例的失败语义归 service 或 workflow，HTTP 状态与公开文案映射归协议适配层。
- 通用库返回可检查的错误，交给使用它的服务决定如何包装和记录。数据库约束、SDK 私有类型只在适配层识别。例如 [PatchWorkspace](../../control_plane/biz/dal/repo/workspace_patch.go) 只把指定约束的唯一键冲突转换为 `workspace.ErrSlugTaken`。其他写入失败不得归为名称冲突。
- `Error()` 文本用于人读，禁止据此匹配分支。禁止依赖直接类型断言或 `switch err` 穿透包装。超时只说明调用发生了什么，重试还需检查幂等性、剩余预算和写入结果。

## 2. 如何构造、包装和传递

### 2.1 一条主因果链

下图是工作区更新时查所有者失败的**目标结构**。每层只有新增信息时才包装。

```text
调用方向    handler → workspaceedit.Patch → Identity.Owners → HTTP
返回方向    HTTP 原始错误（如 *url.Error → context.DeadlineExceeded）
              ↑ 第一个服务适配点保留 cause，记录操作 identity.owners 和一次栈
              ↑ workflow 增加 ErrIdentity 语义，保留原链
              ↑ handler 同时得到公开映射依据、超时原因、操作和栈
              ├─ 对外  503 + 原契约文案
              └─ 对内  一条带请求标识、错误链和故障栈的日志
```

| 位置 | 应当做什么 | 禁止做什么 |
|---|---|---|
| 本服务首次产生系统故障，或首次接住外部库、共享 client 的故障 | 在此处补稳定操作名，保留可检查的原因。未携带栈时采一次，已有栈则复用 | 在全局哨兵初始化时采栈，或等到 handler 才为所有故障采栈 |
| repo / client 适配 | 识别明确的领域结果，转换成领域契约。技术故障保留诊断链，私有实现细节不成为上层判断依据 | 把所有查询失败当成未找到，把所有网络错误换成同一句 `errors.New` |
| service / workflow | 无新信息直接 `return err`。补操作用 `fmt.Errorf("resolve owner: %w", err)`。需新增可判定语义时用下述组合方式 | 每层打印再返回、每层重新采栈、用 `%v` 或 `errors.New(err.Error())` 截断链 |
| 处理边界 | 对同一个原始 `err` 分别做协议映射和诊断提取，然后交付结果 | 提前转字符串，丢掉 cause 后让上层猜测如何记录 |

### 2.2 操作、语义和栈如何组合

以下是推荐的 Go 标准库实现示例，说明包装器必须满足的行为。示例名 `fault` 表示服务内部的技术包，仓库尚未提供这个包。领域包无需依赖它。

```go
// failure 仅用于技术故障。tag 可选，只接受稳定的、可比较的哨兵值。
type failure struct {
    op    string
    tag   error
    cause error
    pcs   []uintptr
}

func (f *failure) Error() string { return f.op + ": " + f.cause.Error() }
func (f *failure) Unwrap() error { return f.cause }
func (f *failure) Is(target error) bool {
    return f.tag != nil && target == f.tag
}

func Wrap(op string, tag, cause error) error {
    if cause == nil {
        return nil
    }
    f := &failure{op: op, tag: tag, cause: cause}
    var prev *failure
    if !errors.As(cause, &prev) {
        pcs := make([]uintptr, 32)
        n := runtime.Callers(2, pcs) // 跳过 Callers 和 Wrap
        f.pcs = pcs[:n]
    }
    return f
}
```

- `Unwrap` 只指向真正的原因。`Is` 只匹配本层语义，继续向下查找由 [errors.Is / As](https://pkg.go.dev/errors) 完成。仅需补操作时不必加 tag。无需新增语义或操作时也无需调用 `Wrap`。
- 示例只演示同一包装器的去重。接入自带栈的依赖时，在适配处识别已有栈并统一提取。诊断端要沿链找到实际持有栈的节点，最外层包装可能没有栈。用 [runtime.CallersFrames](https://pkg.go.dev/runtime#CallersFrames) 解析函数、文件和行号。
- 参考文章中的 [pkg/errors](https://pkg.go.dev/github.com/pkg/errors) 对应做法是故障源用 `New/Errorf` 或首次接入用 `Wrap/WithStack`，向上仅用 `WithMessage` 或透传。仓库采用标准库示例，无需引入该依赖。`fmt.Errorf("%w", err)` 保留错误链但不采栈，`%+v` 对普通标准库错误也不会自动产生调用栈。
- [多个 `%w`](https://pkg.go.dev/fmt#Errorf) 和 `errors.Join` 生成错误树。已有的[工作区列表](../../control_plane/biz/workflow/workspacelist/list.go)同时包装 `ErrUnavailable` 和下游错误，判断时须保留两个分支。遍历时同时支持 `Unwrap() error` 与 `Unwrap() []error`，只循环 `errors.Unwrap` 会漏掉多分支。多个独立失败要明确主次，不能把首次匹配到的任意子错误当成整次操作的结果。

## 3. 工作区更新如何保持原响应

现有 [Owners 客户端](../../internal/workspaceread/client/workspace_read.go)返回请求错误，[Patch 工作流](../../control_plane/biz/workflow/workspaceedit/patch.go)用 `return out, ErrIdentity` 替换了它，[HTTP handler](../../control_plane/biz/handler/workspace/patch.go)将 `err.Error()` 写入响应。这会丢失原始原因。只改工作流又会把新包装的内部文本暴露给调用方。两处应配套修改。

```go
// workflow 在这里首次接收共享 client 的错误，组合语义和原始原因。
names, err := s.Identity.Owners(ctx, []string{owner})
if err != nil {
    return out, fault.Wrap("identity.owners", ErrIdentity, err)
}
```

```go
// handler 已决定返回，report 是此路径唯一的故障日志出口。
case errors.Is(err, workspaceedit.ErrIdentity):
    report(ctx, "workspace.patch", err)
    c.JSON(503, map[string]string{"error": workspaceedit.ErrIdentity.Error()})
    return
```

这里取固定哨兵的公开文案，保持 `{"error":"Identity unavailable"}`。对同一次超时，`errors.Is(err, workspaceedit.ErrIdentity)` 和 `errors.Is(err, context.DeadlineExceeded)` 均应成立。前者决定响应，后者决定日志中的原因。若改为由统一中间件输出，handler 必须把完整错误交给它并移除本地 `report`。

## 4. 如何将错误输出到日志

### 4.1 找到最后一个持有完整错误的处理者

- **HTTP / MCP / SSE** 由 handler 或统一错误中间件二选一。访问日志只记请求摘要。将故障转换为 MCP 文本、`isError`、流结束事件或安全响应后若返回 `nil`，转换前必须完成记录。HTTP 200 也可能包含工具失败，流已开始时按流协议结束。
- **worker / goroutine** 有等待方时通过返回值、任务组或通道交付原错误，跨 goroutine 前保留出错处的栈。无等待方时，任务入口负责记录、标记失败或安排补偿。返回队列以触发重试时要明确由哪一层记录最终失败，禁止记录后返回 `nil` 误确认成功。
- **重试、降级与清理** 重试中按需记录尝试摘要，耗尽时只输出一次完整故障。降级、跳过、补偿后不再上返的故障由决定者记录原因和结果。检查 `defer` 中的关闭、刷新与回滚。主操作失败又发生清理故障时保留二者，主因决定响应，清理故障单列。主操作成功但必要的提交或刷新失败时必须返回失败。
- **跨服务** 错误链止于本进程。服务端记录本地根因，客户端根据公开协议构造本地依赖错误，通过 trace ID 或请求标识关联。不得把私有错误链、栈或驱动文本放进跨服务响应。
- **panic** 只在同一 goroutine 可隔离的入口用 `defer` 和 `recover` 捕获，立即用 `debug.Stack()` 保存现场，再输出一次脱敏堆栈并使请求或任务失败。已有 Hertz recovery 时明确唯一负责人。无法恢复的异常继续抛出，禁止空 recover。普通库和业务代码禁止 `log.Fatal`、`os.Exit`。

只有按契约真正解决了问题才可以消费错误。禁止用空分支、`_ =`、无说明的 `continue`、空结果或只写一条日志替代必要的错误返回、回滚和状态更新。

### 4.2 统一出口 report 的职责

1. **独立判断原因和结果。** 先确定主错误和已知业务分支，再分析主因链中的超时、依赖、配置或内部错误。结合上下文核对主动取消，不能用 `ctx.Err() != nil` 掩盖独立故障。预期业务拒绝和正常取消只需访问或审计记录。降级用 WARN，最终系统故障和已捕获的 panic 用 ERROR。
2. **提取安全诊断。** 从外到内收集操作、稳定语义码、根因类型与安全原因，附加原始故障栈。对未知错误保留类型和阶段。栈只保留必要的函数、相对文件与行号。禁止直接输出整条 `err.Error()`、原始 `%+v`、panic 值、SQL 参数、token、签名 URL 或请求响应正文。
3. **合成一条事件。** 用 `slog.Logger.LogAttrs` 或等价结构化接口显式带上服务、操作、请求或任务标识。错误链和栈作为同一事件的字段，不能每层打一行。服务入口配置 JSON 输出到标准错误流，由部署环境采集。服务名与请求标识可在入口用 `logger.With` 绑定，传递 `ctx` 本身不会自动添加字段。

业务映射和通用诊断分开实现。handler 的映射提供 `operation`、`error_code` 和响应状态。诊断组件从错误链提取 `error_kind`、安全原因、操作序列和栈。日志出口无需针对每个业务错误和技术原因的组合增加分支。

下面是 `report` 内部的简化示例。入口已给 `logger` 绑定服务名、请求标识和本次响应的 `error_code`、`http_status`。示例只展开超时与未知故障两种原因。`operations` 和 `frames` 为已提取并脱敏的字符串切片，栈帧由内向外排列。

```go
kind, cause := "internal", "unclassified failure"
causeType := fmt.Sprintf("%T", err)
if errors.Is(err, context.DeadlineExceeded) {
    kind, cause = "timeout", context.DeadlineExceeded.Error()
}
var reqErr *url.Error
if errors.As(err, &reqErr) {
    causeType = fmt.Sprintf("%T", reqErr) // 不打印含地址的原始错误文本
}
logger.LogAttrs(ctx, slog.LevelError, "operation failed",
    slog.String("operation", op), slog.String("outcome", "failed"),
    slog.String("error_kind", kind), slog.String("cause_type", causeType),
    slog.String("cause", cause), slog.Any("operations", operations),
    slog.Any("stack", frames))
```

示意输出省略时间和具体行号。

```json
{
  "level": "ERROR", "msg": "operation failed",
  "service": "control_plane", "operation": "workspace.patch",
  "request_id": "req-example", "outcome": "failed", "http_status": 503,
  "error_code": "identity_unavailable", "error_kind": "timeout",
  "operations": ["workspace.patch", "identity.owners"],
  "cause_type": "*url.Error", "cause": "context deadline exceeded",
  "stack": ["workspaceedit.Service.Patch (workspaceedit/patch.go)", "workspace.patch (workspace/patch.go)"]
}
```

## 5. 验收

| 注入场景 | 必须验证 |
|---|---|
| 领域冲突、未找到、主动取消 | 包装后仍可判断，协议保持原样，无误报的系统错误日志 |
| 依赖超时，经过两层包装 | 语义和根因均可检视，`errors.As` 能提取原类型。捕获日志只有一次，栈从首次接入点开始，响应不含内部文本 |
| 未知错误、失败后降级、后台任务重试耗尽 | 最终状态与事实一致，能按请求或任务标识定位原因。没有静默成功或逐层重复日志 |
| 主操作与清理同时失败、批量部分失败 | 主因决定处理结果，次生错误和失败项可查，不被单个可忽略分支覆盖 |
| panic 与敏感数据 | 同一 goroutine 记录一次现场，执行失败。用假令牌和带签名 URL 的错误验证响应与日志均已脱敏 |
