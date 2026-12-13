# llama.cpp 后端

TB 保留现有 SQLite 驱动和 CGO 构建。Infer 使用 yzma v1.35.0 动态加载 llama.cpp b13171，支持 CGO_ENABLED=0。
按 [README](README.md) 准备可信库目录。单文件、目录及 TB 原生模式均以 [catalog.go](catalog.go) 中的 SHA-256 验证模型，文件名不影响选择。

## 动态库安装

在 infer 目录执行。每次选择同一 TARGET，默认跟随本机，macOS 使用 Metal，Windows 和 Linux 使用 CPU。

```sh
task llama:fetch
task llama:check
task start MODEL=.local/qwen.gguf
```

| TARGET | 发行包 | amd64 或 arm64 |
|---|---|---|
| mac、mac:metal、mac:cpu | macOS 通用后端包 | 按架构选择 |
| win:cpu、linux:cpu | Windows CPU、Ubuntu CPU | 按架构选择 |
| win:amd、linux:amd | Vulkan，选择 AMD 显卡 | 按架构选择 |
| win:cuda、linux:cuda | CUDA 和配套 cudart 两个包 | x64 为 Windows 12.4、Linux 12.8，arm64 为 13.5 |

例如在 Windows AMD 主机分别运行 `task llama:fetch TARGET=win:amd`、`task llama:check TARGET=win:amd`、`task start TARGET=win:amd`。fetch 可跨平台下载，CPU_ARCH 可指定 amd64 或 arm64。check 和 start 只运行本机配置。驱动由系统提供。CUDA 首次下载数百 MiB，解压时还需同时容纳压缩包和动态库。

默认路径为 `infer/lib/b13171/<系统>-<架构>-<配置>/`。重复 fetch 校验并复用现有目录。校验失败时先将旧目录移出 lib，再重新 fetch。task start 不会自动联网。LIB 优先于 YZMA_LIB，二者均未指定时采用 auto。手工指定的目录须可信，不使用安装清单校验。CPU 可用 `task start LIB=none` 指定 GoInfer。

直接运行 CLI 时可从 infer 目录传 `-lib auto`。TB 原生模式继续显式传 TINGLY_INFER_LIB，例如 Apple Silicon 指向 `infer/lib/b13171/darwin-arm64-metal` 的绝对路径，并按需设置 GPU 层数。动态库和模型分别安装，Qwen 示例仍走 GoInfer CPU。

## M7 新增权重

| 模型 ID | 权重来源 | Linux amd64 CPU 验收 |
|---|---|---|
| smollm2-135m-instruct-q8-0 | [SmolLM2 135M Q8_0](https://huggingface.co/bartowski/SmolLM2-135M-Instruct-GGUF/resolve/09816acd5d99df7be770d85ea30822623dab342c/SmolLM2-135M-Instruct-Q8_0.gguf) | 流式文本。采用 libllama 的 smollm 分词，只有模板控制段解析特殊标记。未开放工具 |
| qwen2.5-0.5b-instruct-q4-k-m | [Qwen2.5 0.5B Q4_K_M](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct-GGUF/resolve/9217f5db79a29953eb74d5343926648285ec7e67/qwen2.5-0.5b-instruct-q4_k_m.gguf) | 工具调用、结果回传及流式文本，与 Q8_0 分开注册 |
| inkling-2-mini-iq2-xxs | [Inkling 2 Mini 准备说明](README.md) | 512 token 窗口、单并发，验证单个强制工具调用。自动工具选择未验收 |

继续支持原有 Qwen2.5、Qwen3、Qwen3.5 三个 Q8_0 权重。前两项新增权重只在 llama 后端识别。
在 infer 目录设置 YZMA_LIB、TINGLY_SMOL、TINGLY_QWEN_Q4 和 TINGLY_INKLING 为对应目录或文件的绝对路径后复验，未配置权重的用例会跳过。

```sh
CGO_ENABLED=0 go test -timeout 15m -count=1 -v -run '^TestLlama(Smol|Tools|InklingTool)$' .
```

## GPU 卸载

GPU 能力取决于加载的 GGML 动态库与本机驱动。CPU 发行包不包含 CUDA 等 GPU 后端。
选择和 b13171 匹配的 GPU 发行包，校验来源和散列，将整套库放到专用目录。
yzma 会从该目录加载原生插件，禁止使用用户上传路径。进程启动后切换库需要重启。
无需 GoInfer 的 cuda 或 metal 构建标签。

在 infer 目录执行。示例中的 CUDA0 必须替换成实际枚举到的设备名。

```sh
CGO_ENABLED=0 go build -o tingly-infer ./cmd/tingly-infer
./tingly-infer -lib "$YZMA_LIB" -list-gpus
./tingly-infer -backend llama -lib "$YZMA_LIB" -model "$TINGLY_QWEN" \
  -gpu-device CUDA0 -gpu-layers 12
```

| Worker 参数 | TB 启动环境 | 语义 |
|---|---|---|
| -lib | TINGLY_INFER_LIB | 可信 llama.cpp 动态库目录 |
| -gpu-layers | TINGLY_INFER_GPU_LAYERS | 0 默认 CPU，-1 请求所有层，1 至 65535 请求指定层数 |
| -gpu-device | TINGLY_INFER_GPU_DEVICE | 精确匹配设备名，省略时选第一个本机 GPU。指定设备需要非零层数 |
| -vram-mib | TINGLY_INFER_VRAM_MIB | 单设备预留上限，和下一项同时指定 |
| -vram-context-mib | TINGLY_INFER_VRAM_CONTEXT_MIB | 每序列 KV 与工作区估值，见[预算及调度](.design/resources.md) |
| -parallel / -batch | TINGLY_INFER_PARALLEL / TINGLY_INFER_BATCH | 并发槽数和批处理开关，默认 1 和 false |

TB 原生模式在 [注册及启动](NATIVE.md) 两步均提供环境变量。例如在同一个 shell 执行以下设置，再运行 infer connect --native 和 start。

```sh
export TINGLY_INFER_LIB="$YZMA_LIB"
export TINGLY_INFER_GPU_LAYERS=-1
export TINGLY_INFER_GPU_DEVICE=CUDA0
```

选择单个独显或集成 GPU，禁用跨卡拆分，开启 KQV 和算子卸载。默认单并发。支持多序列的模型可用 -batch -parallel 2 启用动态批处理。
找不到设备或模型加载失败时返回错误，不重试 CPU。单个目录内各模型独立分配资源，显存不足时优先减少层数、上下文或加载的模型数量。
CPU 模式需同时取消设备和层数设置。不会修改 GoInfer 的 cuda、metal 路径。

### 复验与边界

- 独立服务的 /healthz 提供 gpu_device、gpu_layers_requested。原生模式使用启动日志和 Runtime.GPUOffload()。resident 仍仅描述 GoInfer 的驻留解码。
- 这些字段表示选中的设备和请求层数。实际分配取决于 GGML，检查加载日志中的 offloaded 层数、设备缓冲区和硬件监控。部分算子可能仍由 CPU 执行。采样与工具约束仍在 Go 侧。
- GPU 主机上设置 YZMA_LIB、TINGLY_QWEN 和 TINGLY_INFER_GPU_DEVICE 后运行下列测试。未指定设备时仅验证设备缺失和拒绝路径。硬件测试需确认实际层数后，再以相同模型、提示和上下文对比 CPU 的首 token 延迟、生成速度和显存峰值。

```sh
CGO_ENABLED=0 go test -count=1 -v -run '^TestLlamaGPUCheckpoint$' .
```

执行以下基准可比较 CPU 与指定 GPU。未设置设备名时只测 CPU。
每个样本包含上下文初始化、预填充和最多 48 个输出 token，排除权重加载。
ms/first-text 记录首段可见文本延迟，output-tok/s 以整次请求耗时计算。

```sh
CGO_ENABLED=0 go test -run '^$' -bench '^BenchmarkLlamaChat$' -benchtime=5x .
```

## Apple Silicon 上的 Metal

llama.cpp 通过 yzma 加载支持 Metal 的 macOS arm64 库。将 YZMA_LIB 指向可信的 b13171 发行包内包含 libllama.dylib 的目录，保留配套 GGML 动态库与 Metal 资源。
GoInfer 的 -tags metal 和 -backend metal 仅用于 GoInfer。下面的 llama.cpp 路径不需要它们。

在 Mac 上设置好 YZMA_LIB 和 TINGLY_QWEN，进入 infer 目录执行以下命令。

```sh
CGO_ENABLED=0 go build -o tingly-infer ./cmd/tingly-infer
./tingly-infer -lib "$YZMA_LIB" -list-gpus
```

b13171 的 Metal 后端注册名为 MTL。复制第一列实际设备名，例如 MTL0。使用 Task 时运行 `task llama:check TARGET=mac`，默认自动选择，无需手填设备名。

```sh
export TINGLY_INFER_GPU_DEVICE=MTL0
export TINGLY_INFER_GPU_LAYERS=-1
export TINGLY_INFER_MODEL="$TINGLY_QWEN"
export TINGLY_INFER_LIB="$YZMA_LIB"
CGO_ENABLED=0 go test -count=1 -v -run '^TestLlamaGPUCheckpoint$' .
./tingly-infer -backend llama -lib "$YZMA_LIB" -model "$TINGLY_QWEN" \
  -gpu-device "$TINGLY_INFER_GPU_DEVICE" -gpu-layers "$TINGLY_INFER_GPU_LAYERS"
```

TB 原生模式可直接沿用上述四个 TINGLY_INFER 环境变量，按 [原生接入](NATIVE.md) 注册并启动，无需启动独立进程。
Apple Silicon 使用统一内存，设备枚举显示的内存值不能视为独占显存。验证时检查 llama.cpp 的 Metal 初始化、实际卸载层数和活动监视器的 GPU 历史记录。
当前已用 CGO_ENABLED=0 交叉编译 darwin/arm64 的 Infer 命令与测试程序，Metal 真机推理待验证。
