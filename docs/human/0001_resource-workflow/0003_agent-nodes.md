# 从 ComfyUI 后端提取适合 Agent 的机制

2026-12-26 · [技术评审](../../spec/0001_resource-workflow.md) · [服务地图](../../ddd/CONTEXT-MAP.md)

## 需求和约束

用户希望 Agent 通过 MCP 在画布上创建流程。个人和应用都能定义资源、发布 Worker 节点。节点通过 Web API 接入，用户的本地 Worker 也能主动拉取任务。media-workflow 聚焦编排、调度和存储。模型支持、依赖和具体供应商调用都留给插件作者。

## 本地代码核对

阅读 `../ComfyUI` 的 `42fcf290e59d10fc02f0ffeda9a2be8232402b88`。这是 Python 后端。下列链接固定到本地提交对应的源码。只做静态阅读和图结构检查，未启动模型或执行插件。

| 源码入口 | 实际机制 | 对本项目的取舍 |
|---|---|---|
| [扩展加载](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/nodes.py#L2247-L2345) 与 [V3 示例](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/custom_nodes/example_node.py.example#L121-L130) | 同一扩展能返回多个节点类，注册表按节点类型 ID 索引 | 一名发布者或一个 Worker 服务可提供多个版本化节点。只接收声明，代码运行在发布者环境 |
| [Schema](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/comfy_api/latest/_io.py#L1848-L1898) 和 [object_info](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/server.py#L855-L924) | 类型、输入输出、提示、分类、输出及副作用等信息可供发现 | Agent 和 UI 使用同一份有权限过滤的目录。按目标输出和现有输入查找，避免每个插件增加一套 MCP 工具 |
| [画布文档](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/default_workflow.json) 与 [API 示例](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/script_examples/basic_api_example.py#L9-L96) | 画布含位置、大小和控件。API 图按节点 ID 给出 `class_type` 和 `inputs`，连线用上游 ID 与输出序号 | 服务端保留一份语义图，布局单存。引用用具名端口，字段映射用 Protobuf 字段号。Agent 无需推算坐标或输出位置 |
| [提交入口](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/server.py#L1176-L1259) 与 [校验](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/execution.py#L1258-L1415) | 选取输出，验证依赖，错误可定位节点及受影响输出。有效输出可以和其他输出错误并存 | 从显式目标反查缺失输入，返回 Agent 可修复的诊断。草稿可不完整，正式发布要求全部声明输出有效，防止部分成功掩盖缺失交付 |
| [依赖图](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/comfy_execution/graph.py#L153-L182)、[执行器](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/execution.py#L825-L931) 与 [队列消费](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/main.py#L366-L399) | 执行器按就绪依赖推进，节点有执行事件、缓存和动态扩图机制 | 复用依赖校验思路，调度只交给 Conductor。首期固定发布图，不引入动态扩图、模型驻留和跨 Job 缓存 |
| [API 节点](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/comfy_api_nodes/nodes_bytedance.py#L471-L500) 与 [远程操作](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/comfy_api_nodes/nodes_bytedance.py#L342-L362) | 节点实现内有供应商特有参数、请求和轮询 | 供应商适配放在外部 Worker，协议层只处理标准调用、租约、回执和资源 |
| [Agent 宿主](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/app/agent_host.py#L1-L31) 与 [路由装配](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/server.py#L1334-L1344) | 可选 `comfy-agent` 包挂载自己的路由。前端也由[独立包](https://github.com/Comfy-Org/ComfyUI/blob/42fcf290e59d10fc02f0ffeda9a2be8232402b88/requirements.txt#L1-L3)提供 | 此处只见宿主边界，无法据此判断外部包如何改画布。下面的 MCP 补丁和并发语义是本项目建议 |

**静态验证**　解析 `default_workflow.json` 得到 10 个节点、10 条连线。从 `basic_api_example.py` 的语法树取出内嵌 JSON，得到 7 个节点、9 条输入依赖，可完成拓扑排序。两份样本内容不同，只用于比较表达方式。API 示例的节点 9 读取节点 8 的输出 0。换成稳定端口可表示为 `save.image ← decode.image`。

## 已有实现能复用什么

- [FlowGram 画布](../../../ui_workflow/src/domains/workflows/components/workflow-graph.tsx)已有从步骤生成图和叠加执行状态的能力。当前注册的业务类型是 `generation_step`，`readonly: true`。应改为从节点目录渲染通用端口，通过服务端草稿同步编辑。
- [托管执行器](../../../media_workflow/biz/shared/client/managed_executor.go)已有带幂等键的 `POST /execute`。[托管循环](../../../media_workflow/biz/workflow/worker_gateway/managed_runner.go)已区分执行和重送结果。[个人 Worker](../../../media_worker/biz/client/worker_gateway/client.go)已经通过网关拉取，由 [Conductor 客户端](../../../media_workflow/biz/workflow/conductor/client.go)访问任务队列。可以让两者使用同一派发契约。
- [当前 MCP](../../../media_workflow/biz/handler/binding_preview/handler.go)仅做样例字段试算，无法保存草稿。平台内建与浏览器工具清单也没有此类画布写入能力。新工具归外部 ServiceSpec，详细建议回到[评审稿](../../spec/0001_resource-workflow.md)。

**待确认**　建议共享节点契约时不共享运行凭证和用户电脑。是否允许其他工作区消费发布者提供的执行配额，需要单独确认。
