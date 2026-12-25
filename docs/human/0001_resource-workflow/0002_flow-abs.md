## workflow 抽象
media-agent 里现在的 workflow 设计的不够抽象。内部跟素材管理有很大程度的偶尔。

我希望的是 media-workflow 提供的是非常基础的 workflow 抽象能力。agnet 能使用 workflow 动态创建 workflow 来完成复杂任务的确定性执行。

## 方案
我设想的方案是这样：
1. workflow 应该支持声明式定义资源定义，素材管理现在的资源对象，可以通过自己定义声明文件注册到 workflow 中
2. 为了避免声明对象字段名的更改，资源定义应该使用 Avro 这种 idl 格式。做到向前向后兼容
3. 工作流引用的是，资源以及资源的字段名，这个地方是不是可以参考 avro 引用字段的编号。
4. avro 支持代码生成是不是也能解决生成对象的校验问题。
5. workflow 里维护所有声明的资源，工作流定义的输入和输出都是声明的资源。所有真实创建的资源，都保存在是s3的服务里。workflow 负责写，素材管理服务负责读。
6. 用户可以声明注册自己的资源，并基于自定义的资源创建 workflow。
7. 因为 conductor 的 pull job 的方式，用户也可以自定义生成资源的 worker。这样就可以闭环。

workflow 提供的是资源声明，workflow 执行，通过 job 建立的资源生成关系链条。

素材管理请求 workflow 声明资源，workflow 返回声明的资源 id。id 是两边的协议。workflow 按照 id 保存资源实例，素材管理按照 id 管理素材。

workflow 可以内置抽象的 worker,就比如现在已有的操作 gpt 生图的能力，操作豆包生视频的能力。用户也可以向 workflow 注册某种能力。

资源可以在定义的时候，声明如何使用能力生成。workflow 的核心则是定义如何将 workflow 里节点的输入，和能力声明，转换为对能力的调用。这个地方需要详细设计。