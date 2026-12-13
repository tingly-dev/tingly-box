# 计算后端与硬件边界

## 实现选择

Infer 复用成熟引擎的模型计算图和算子。平台按请求准入，llama.cpp 还可按解码步骤合批，当前没有接管 GGML 计算图或逐算子分派。新的后端需要向 [chatModel](../cpu.go) 提供输入编码、词表大小和逐 token 解码函数，再通过 [newEndpoint](../control.go) 接入准入、能力和释放逻辑。

| 路径 | 执行责任 | 主要限制 |
|---|---|---|
| [TinyStories](../transformer.go) | Go 实现矩阵向量乘、RMSNorm、旋转编码、带 KV 的注意力和前向循环 | 独立参考路径，用于逐层数值调试，只有单轮贪心文本 |
| [GoInfer](../cpu.go) | decoder.Load 解析权重和执行模型。Generate 负责自回归循环，Infer 提供采样参数、停止 ID 和约束处理器 | 取消后要排空 token 通道，避免提前复用槽位。只有支持的 CPU 模型可启用批解码 |
| [llama.cpp](../llama.go) | yzma 调用 libllama 加载权重、建图并 Decode。Go 逐批预填充，取最后一行 logits、施加语法约束并用 GoInfer 采样器选择下一 token | 默认每次请求创建独立 context，显式会话可复用，[动态批处理](resources.md)共享多序列 context。借用的 logits 在下一次 Decode 之前消费。取消发生在批次或生成步骤之间 |

[model.go](../model.go) 保留 TinyStories 的权重和分词文件校验。正式后端均按摘要识别 GGUF。Qwen2.5、Qwen3、Qwen3.5、Inkling 2 Mini 的特定权重由两者共享。SmolLM2 Q8_0 与 Qwen2.5 Q4_K_M 仅对 llama 开放。具体文件及验证范围见 [LLAMA.md](../LLAMA.md)。

## 量化与设备

- GoInfer CPU 默认 W8A8。W4A8 降低投影权重占用，w4a8-head4 继续压缩输出相关权重。Inkling 使用原始专家量化和 W4A8，要求 inkling2 模板。文件的 GGUF 量化名与加载后的执行布局要分开看。
- GoInfer 的 CUDA 与 Metal 使用可选构建标签注册。显式 GPU 模式检查编译支持、实际后端、驻留状态与窗口容量。生成期间遇到 resident declined 也返回错误。见 [backend.go](../backend.go)。
- llama.cpp 使用 GGUF 原始权重布局，拒绝 GoInfer 重量化参数。同一进程固定一个可信库目录。函数表在进程内存续，模型由 ModelFree 释放，上下文由 Free 释放。原生库存在 ABI 和进程级崩溃风险。
- [llama_gpu.go](../llama_gpu.go) 枚举本机 GPU 和集成 GPU，排除 RPC。默认 CPU，显式请求时将单个设备传给 GGML，固定设备列表的内存到加载结束。非零层数打开 KQV 和算子卸载。实际驻留、设备支持的算子、缓冲分配仍由 GGML 决定。

## 构建和验收

Infer 独立模块使用 Go 1.27，CGO_ENABLED=0 可构建，llama 模式还需本机动态库。TB 沿用原 SQLite 驱动与 CGO，原生接入使用根目录 [native.work](../../native.work) 和 infer 标签。
[GPU 测试及基准](../llama_gpu_test.go) 包含设备选择、缺失拒绝、可选真机生成和 CPU/GPU 基准。Linux CPU 已验证。darwin/arm64 交叉编译与设备参数检查不能证明 Metal 加速。CUDA、Metal、Vulkan、ROCm 的实际性能和覆盖均需目标机器验证。

## Task 平台构建

[Taskfile](../Taskfile.yml) 将目标系统、CPU 架构、设备配置分开。原生默认宿主架构，交叉构建默认 macOS arm64、Windows 和 Linux amd64。CPU_ARCH 可指定 amd64 或 arm64。输出到 .local/bin/系统-架构-设备/，Windows 使用 .exe。start 在构建前检查宿主系统和架构。

所有配置均使用 CGO_ENABLED=0。链接参数 main.deviceProfile 设置启动默认值，普通 go build 保持 CPU 默认值。GPU 配置通过 [profile.go](../cmd/tingly-infer/profile.go) 在 yzma 枚举的本地设备中按后端和可选的精确设备名选择，随后复用已有 GPU 卸载、预算和调度。多卡时可用 -list-gpus 和 -gpu-device 指定。Vulkan 的厂商匹配依赖设备描述，无法识别时拒绝启动。-gpu-layers 0 可显式关闭卸载。

产物只含 Go 程序，权重、驱动、llama.cpp 动态库由部署环境提供。Linux amd64 上已交叉构建 Windows amd64 和 macOS arm64 并验证文件格式。实际运行验证覆盖 Linux CPU、无 GPU 时拒绝 AMD 配置、Qwen2.5 问答和本地服务健康检查。其他平台及 GPU 仍需真机验证。

## 动态库安装与发现

[安装程序](../script/llama/main.go) 在宿主机执行，按 Task 的系统、架构、设备三元组查[固定发行清单](../script/llama/assets.go)。升级时同步核对 yzma ABI、版本、GitHub release 的文件名、字节数与 SHA-256。CUDA 还需配套运行库。下载的每个归档都先检查长度与摘要，再提取原生依赖、Metal 资源和许可证到同一临时目录。版本化库的别名用目录内硬链接还原。全部成功后原子改名到 lib/b13171/ 对应目录，失败清理临时目录。Git 忽略 lib/。

[目录校验](../internal/llamapack/pack.go) 在本地写入 .sha256.json。重复 fetch、自动发现和检查均校验文件集合及各文件摘要，避免意外增删或损坏插件。该清单无法防御有权同时修改目录和清单的用户，lib/ 应由部署者独占写权限。显式 LIB 路径保留原有信任边界。只有 CPU 且整套库缺失时允许自动使用 GoInfer，校验失败直接报错。检查任务通过 yzma 加载库并复用设备匹配逻辑，无需加载模型，不代表已实测 GPU 推理。

Linux amd64 已实测本机 CPU 包下载、重复校验、设备检查和 task start 自动加载 Qwen2.5 Q4。另验证 macOS arm64 Metal、Windows x64 CPU 和 Vulkan 包的下载与解压。CUDA 包与非 Linux 设备加载待真机验证。


### Metal 设备识别

b13171 的 [ggml-metal.h](https://github.com/ggml-org/llama.cpp/blob/b13171/ggml/include/ggml-metal.h) 将 GGML_METAL_NAME 定义为 MTL，设备名形如 MTL0。CLI 将后端注册名 MTL 和 Metal 都匹配到 metal 配置，设备 ID 保持原样，供精确选择和卸载使用。没有本地 GPU 时单独报错，匹配失败时列出设备和注册名。回归测试覆盖默认、显式、跨后端拒绝及空列表。
