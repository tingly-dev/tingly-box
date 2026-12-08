# Antigravity Code Assist 适配设计

Tingly Box 通过 Google 格式客户端连接 Antigravity OAuth 服务。本设计规定
账号配置、请求封装、流式响应与失败处理的行为，供实现维护和回归验收使用。

## 范围与状态

当前实现包含 CLI 配置修复、Code Assist 请求适配和响应完整性修复。
本地客户端与 CLI 测试覆盖接口契约；真实账号的权限、模型可用性与配额尚未验证。
账号级模型发现、配额查询、元数据端点回退及多轮思维状态属于后续工作。

本文以接口和验收条件表达需求，避免依赖某个外部项目的代码结构、算法组织或命名。
前期研究曾接触外部实现资料；重写设计文档不构成严格人员隔离的 clean-room 证明。

## 账号配置

Antigravity 账号使用以下配置：

| 字段 | 契约 |
| --- | --- |
| `api_base` | `https://cloudcode-pa.googleapis.com` |
| `api_style` | `google` |
| OAuth issuer | `antigravity` |
| OAuth metadata `project_id` | 内容生成所需的 Code Assist 项目标识 |

CLI 和 Web 登录创建的账号应使用一致的服务地址与协议类型。
CLI 保存账号时必须保留 Google 协议类型；该要求也适用于 Gemini CLI OAuth。
保存流程须保留令牌及发现的项目元数据。

已有账号不自动迁移。修复其地址或协议类型时保留 provider UUID，避免破坏路由引用。
缺少 `project_id` 的账号应重新认证；生成调用须在联系服务端前给出可操作的错误。

## 请求契约

生成调用从 Google SDK 的模型路径转换到对应的内部操作路径：

| SDK 操作 | 服务端路径 |
| --- | --- |
| `generateContent` | `/v1internal:generateContent` |
| `streamGenerateContent` | `/v1internal:streamGenerateContent` |

保留 URL 查询参数。请求体必须是 JSON 对象，不能在解析失败后继续发送已被消耗的请求体。
封装字段如下：

| 字段 | 契约 |
| --- | --- |
| `project` | 账号的项目标识 |
| `model` | 从生成请求路径取得的模型标识 |
| `request` | SDK 请求对象，移除其中的顶层 `model` 字段 |
| `requestId` | `agent/<conversation>/<unix milliseconds>/<unique ID>/<message count>` |
| `userAgent` | `antigravity` |
| `requestType` | 按下表选择，可省略 |

`requestType` 的选择以请求内容为依据：

| 条件，按优先级排列 | 值 |
| --- | --- |
| 输出模态包含 IMAGE，忽略大小写 | `image_gen` |
| 存在非空工具定义，或历史消息包含函数调用或函数结果 | `agent` |
| 其余请求 | 省略，使用服务端默认行为 |

同一 provider 的同一显式会话使用稳定的 conversation 标识；不同 provider 或会话相互隔离。
该标识不包含原始会话值或客户端 IP。空会话和仅有 IP 回退的请求不共享稳定会话标识。
每次生成请求仍须有独立的完整 request ID，避免会话稳定性变成请求 ID 复用。
该 conversation 标识不等同于服务端的多轮状态管理能力。

请求内容中的大整数、小数、工具结果和扩展字段须保持 JSON 值的精度。
适配器不得通过浮点数中转任意 JSON 数字。

## HTTP 行为

遵守 Go `http.RoundTripper` 的调用约定：复制调用方的 URL 和 headers 后修改，
不改变 SDK 持有的原始对象；正确关闭消费过的请求体，并提供与出站请求体一致的
`GetBody` 和 `ContentLength`。

SDK API key 转换为 Bearer 认证后从 headers 移除。没有 SDK key 时保留已有 Bearer 认证。
清除 SDK 客户端标识、quota-project header 和失效的显式长度字段；保留业务 headers。
生成请求的服务端 User-Agent 与当前项目发现流程保持一致，不能据此推断客户端版本最新。

## 响应与流式处理

成功的普通 JSON 响应提取顶层 `response` 字段；没有该字段或解析失败时原样传递。
更新响应体后同步长度属性与 header。

成功的流式响应按完整 SSE 行处理，不能把一次网络读取当作一条完整消息。
只展开 `data:` 行中的 JSON `response` 封装；保留注释、事件字段、空行、结束标记、
无封装 JSON 和无法解析的数据。

读取行为必须满足：

- 任意网络分片和 UTF-8 字符边界都不改变最终输出。
- 保留 LF 或 CRLF 行尾，不额外插入换行。
- 支持超过普通扫描器默认大小的单条事件。
- 最后一行即使没有换行也能输出；同次读取附带错误时，先交付已读数据再报告错误。
- 消费方使用任意缓冲区大小时，输出和结束语义一致。

流式变换后无法预知总长度，应清除原响应长度。
非成功响应不按 SSE 展开；保留状态码、错误体与 `Retry-After`，交给现有策略层处理。
适配器内不额外增加账号轮换或重试循环。

SSE 和 JSON 展开由 Antigravity 与 Gemini CLI 共享，修改时须覆盖两条路径的回归。

## 验收与验证边界

```sh
go test ./internal/client ./internal/command -count=1
```

现有 HTTP 测试服务器需要本地网络权限。验收至少覆盖：

| 场景 | 判定条件 |
| --- | --- |
| CLI 创建 Antigravity 和 Gemini 账号 | 保存 Google 协议，保留 issuer 和项目元数据 |
| 请求封装与回放 | 路径、查询参数、JSON 内容和长度正确；调用方对象不被修改 |
| 普通、工具和图像请求 | 按请求内容选择 request type |
| 会话标识 | 显式会话稳定且隔离，IP 回退不形成共享会话 |
| 非法或不完整配置 | 错误请求不发送到服务端 |
| SSE 网络分片 | 遍历样本的每个切分点，并覆盖逐字节读取 |
| SSE 边界与异常 | UTF-8、CRLF、大事件、无换行末行和终止错误均保持内容 |
| JSON 数字 | 大于整数安全浮点范围的值和长小数不丢失精度 |
| 服务端错误 | 错误内容与重试提示保持可用 |

本地回归只能证明适配器满足上述契约。真实账号验证需单独记录授权环境、测试输入、
脱敏的请求与响应及预期结果，不将单元测试通过表述为服务端兼容性保证。

## 后续设计输入

新增协议行为应先形成可审阅的接口证据，包括服务方公开规范、获授权的黑盒观测、
脱敏测试样本，以及能够重现的输入和输出。规格应分开标明观察事实、产品选择和待验证假设。
若后续要求严格的 clean-room 流程，须由未接触受限实现材料的实施者仅依据批准的规格工作，
保留输入清单和独立验证记录；不能用删除引用或改写术语替代该隔离过程。

## 2026-12-08 支持核对与许可证边界

核对基线为 `a8c89f86b73872d0b65679f6d153c85e62752080`，包含 #2600 的
传输修复和 #2760 的模型目录更新。本轮仅阅读 TB 自有实现、服务方公开文档和
其他项目的公开仓库元数据（未阅读或复制其实现）。

### 产品能力与证据

| 能力 | 当前判断 |
| --- | --- |
| OAuth 登录、项目发现、CLI/Web 账号配置 | 已有实现及本地测试；真实授权仍需核验 |
| 普通生成、SSE、工具调用、图片请求分类 | 已有传输适配及契约测试；不代表上游承诺支持所有请求 |
| 模型目录 | 静态列表；不能代表账号权限或实时可用性 |
| 账号级模型发现、配额查询 | 尚未实现，不应将静态模型或本地计数显示成上游实时数据 |
| 企业身份、区域和项目配置 | 官方企业产品支持独立配置；TB 当前固定服务地址适配不能据此宣称兼容 |
| 官方 CLI/SDK 的 agent、Orchestrator 能力 | 不等同于 Google 内容生成 API，不作为 TB 模型端点支持的依据 |

公开证据（2026-12-08 访问，均返回 HTTP 200）：

- [模型选择](https://antigravity.google/docs/models/)：模型与思考档位因套餐而异。
- [CLI headless](https://antigravity.google/docs/cli/headless/)：公开 `agy models` 示例中
  20 个普通 Gemini slug 均已存在于 TB 目录；另两个 Orchestrator slug 是编排模式，
  在没有生成接口证据前不将其直接加入 TB 模型目录。
- [企业部署](https://antigravity.google/docs/enterprise/)：涉及企业身份、ADC、项目及区域，
  需分别验证，不与个人账号集成混同。

目录中标注 2026-11-30 计划移除的旧模型已过计划日期；不能仅依据计划日期断定
所有账号和接口均已下线。建议在获得授权的实时结果后再调整，避免破坏既有路由。

### 横向参考与独立方案

以下对照只使用 GitHub 仓库公开描述和许可证元数据，不代表对其实现或全部文件许可的审计：

| 项目 | 可参考的产品层面能力 | GitHub 标注许可证 |
| --- | --- | --- |
| [CLIProxyAPI](https://github.com/router-for-me/CLIProxyAPI) | 多协议统一入口，包括 Antigravity | MIT |
| [New API](https://github.com/QuantumNous/new-api) | 统一路由、访问控制、使用量和成本记录 | AGPL-3.0 |
| [LiteLLM](https://github.com/BerriAI/litellm) | 多提供商接口、负载均衡、记录与成本管理 | NOASSERTION（需逐文件核查） |

TB 使用 MPL-2.0 并提供独立商业许可（见根目录 `NOTICE`、`LICENSE.txt`、
`LICENSE-COMMERCIAL.txt`）。产品能力对照不需要引入第三方实现；本轮不引入外部源码、
依赖、测试样本或许可证文本。即使 MIT 允许较宽松的再使用，也须满足其通知保留等义务；
不得假设 AGPL 或混合许可材料可纳入 TB 的商业再许可。历史代码来源仍需独立追溯，
本轮审查不构成对既有代码的严格 clean-room 或法律合规证明。

建议优先顺序：先以获授权账号验证登录与模型生成，再通过公开、获授权的接口支持
账号级模型发现和能力状态；存在明确权限或配额错误时如实呈现，不伪造服务端状态、
不通过变更客户端身份或账号轮换规避服务限制。新增功能以 TB 自身接口及独立测试实现。

### 本轮本地验证

Go 1.26.8，三个 SDK 子模块均同步到主仓库锁定提交；以下四个包的测试全部通过：

```sh
go test ./internal/client ./internal/command ./internal/server/module/oauth ./ai/oauth -count=1
```

测试过程中的上游快进仅涉及前端规则卡片，未改变上述 Go 代码及依赖。
无真实 Antigravity 账号调用结果，因此不宣称实际模型权限、配额或服务端兼容性已通过验收。

## 协议转换专项：CLIProxyAPI / sub2api 对照

本轮细化公开测试覆盖面调查（仓库树、选定协议测试的测试函数名称，并未移植测试或实现）：

| 项目 | 固定参考版本 | 许可证 | 公开测试覆盖的协议维度 |
| --- | --- | --- | --- |
| CLIProxyAPI | [4b6f627](https://github.com/router-for-me/CLIProxyAPI/tree/4b6f627dd4bd86c76248fd5f3e1fbbc01545bdc2/internal/translator/antigravity) | MIT | Claude、Google、OpenAI Chat / Responses、Interactions 的独立转换；多工具关联、流式增量参数、结束原因、usage、媒体 |
| sub2api | [aa5d53f](https://github.com/Wei-Shaw/sub2api/tree/aa5d53fe81509314f371d53e3b3aa6495ac88b00/backend/internal/pkg/antigravity) | LGPL-3.0（仓库元数据） | Claude 请求、响应及流转换；角色、工具结果关联及媒体、usage-only 事件、JSON Schema |

这些覆盖面是测试需求的提示，而非上游 API 规范或测试结果。LGPL-3.0 材料不直接纳入本项目；
MIT 材料同样不直接复制，无新增依赖。具体实现依据 TB 自有代码及 Google SDK 类型
（尤其 `FunctionResponse` 的 `ID`、`Name`、`Response`、`Parts` 字段契约）。

### Client 与通用转换的职责

保留 TB 自身架构：

- `internal/protocol/request`：入口协议转换至 Google 请求类型。
- `internal/client/antigravity_client.go`：只处理 Antigravity 传输封装与响应解封。
- `internal/protocol/{stream,nonstream}`：将 Google 结果转换回入口协议。
- Google 原生透传不经过异构请求转换；不得套用其他供应商的私有扩展。

本轮独立修复（OpenAI Chat、Anthropic v1/Beta 共用 Google 转换路径）：

- 工具结果的 `id` 关联前序调用，`name` 使用真实函数名称，而非调用 ID；
  缺失前序调用保留原兼容行为，后续应设计显式错误处理。
- 纯文本或 JSON 工具结果使用 `response`，图片媒体独立使用 `parts`；
  Anthropic 的错误结果保留 error 语义。
- OpenAI 内联用户图片保留；Anthropic 内联图片先解码 Base64，再交由 SDK 编码。
- tool choice 的 none/required/any 不再错误降级为 auto。
- 转换层用 json.Number 保持工具 JSON 数字精度；原始 Anthropic SDK 输入及下游 SDK
  仍可能已经发生精度损失，不宣称整条链路无损。

新增本地测试分别检查公共请求转换及 SDK → Antigravity 封装 → SDK 解包的组合行为。
组合测试发现锁定 go-genai 的 `common.go:deepMarshal` 对 map[string]any 执行默认
json.Unmarshal，导致 9007199254740993 变为 9007199254740992；该问题发生在传输封装之前。
目前组合测试覆盖普通整数，公共转换测试另覆盖大整数。需在 SDK fork 独立解决并运行
其完整回归（类型转换及 URL 参数可能依赖 float64），不能在 RoundTripper 中猜测原始数值。

### 尚待核验的协议差距

| 维度 | 后续验收 |
| --- | --- |
| OpenAI Responses → Google | 当前转换矩阵缺少该入口；需同时设计请求、普通与流式响应 |
| Google → Chat / Messages | 普通文本与 thought 分离、tool delta/结束原因、usage-only 事件的完整性 |
| 多轮 reasoning | 仅保留真实服务端状态，隔离 provider/model/session；不伪造或替换签名 |
| Schema | 复杂关键字的支持范围、可验证降级与明确错误；不能默默丢弃关键约束 |
| Multimodal | 远程 URI、文档与模型能力限制需单独验证，不默认抓取任意 URL |
| 非文本输出 | 空候选、安全过滤、仅 usage、终止事件、异常 JSON 的契约测试 |

真实服务兼容性依赖授权账号验证；以上不包含对客户端身份、权限或服务限制的规避。

## Responses 双向协议实现

本阶段沿用 TB 的 Responses 历史规范化、Google 请求转换及 Responses 生命周期事件
状态机；Antigravity Client 仍仅负责传输封装，未迁移外部项目实现，也未修改 SDK 子模块。

- 请求：字符串/显式历史、system/developer 文本、内联媒体、普通函数工具声明、
  完整调用参数及工具结果、JSON schema 输出配置。调用结果经 call_id 关联，
  并行调用及结果分别合并为对应角色的 Google turn。
- 响应：Google 普通及流式返回转成 Responses wire 字段；不把 thought 文本混入
  assistant output_text。区分 fc_ 输出项 ID 与 call_id，缺失 call ID 时为本地
  协议关联生成唯一值。保留已存在的调用 ID，拒绝重复 ID。
- 流式：沿用 Responses 事件顺序及完成状态机；分别处理文本增量、完整结构化工具
  调用、终止原因、末尾 usage-only 帧。HTTP 预流错误保留状态码；中断不伪造成功完成。
- 明确边界：不支持仅传 previous_response_id、conversation 或存储项引用的跨厂商
  服务端历史；需传完整 input。后台响应不支持。Google SDK 标记 PartialArgs /
  WillContinue 非 Gemini API 支持字段，未获授权协议证据前不拼造参数，
  遇到不完整调用返回错误。思维签名跨协议回放、远程文件引用及供应商私有工具
  不在本轮宣称支持范围。真实账号仍需验证。

新增 `harness matrix --mode=antigravity`，以本地 Code Assist 模拟端点经过真实
网关和 Antigravity Client 验证两轮并行工具调用；第一轮返回工具调用，
第二轮反序送回工具结果，验证上游对应关系及最终文本。
`harness matrix --mode=single --source openai_responses --target google`
覆盖通用路径，包含普通/流式、工具、max_tokens、401/429/500 与中断场景。
SDK JSON 精度修复按要求暂停，等待确认。

本地验收结果：通用 Responses→Google 单跳矩阵 21 通过、0 失败、3 个仅流式场景的非流式模式跳过；
Antigravity 专项 harness 2 通过（普通/流式均完整两轮）。新增 Google 路由 wire golden 并复测通过。
协议、客户端、网关调度和 harness 包的相关 Go 回归均通过；记录仅代表本地模拟验证。
最终完整 `go test ./internal/protocoltest -count=1` 通过（163.859s）。缓存测试按 Google 原生协议验证
不透传 OpenAI 特有缓存字段；旧 failover 初始化错误测试改用确实不支持的 provider style，保留
初始化失败后继续路由的断言。SDK 子模块保持原锁定提交。
