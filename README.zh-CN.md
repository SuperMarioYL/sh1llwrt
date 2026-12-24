[English](./README.md) · [Website](https://sh1llwrt.lei6393.com) · [GitHub](https://github.com/SuperMarioYL/sh1llwrt)

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/hero-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/hero-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/hero-dark.svg">
  <img src="./assets/presentation/hero-light.svg" width="960" alt="Hero diagram">
</picture>

# sh1llwrt

**先读建议的 Shell 命令，再决定执行。**

sh1llwrt 将请求与 Shell、工作目录、文件名上下文组合，向本地模型请求结构化响应，再输出建议命令及解释。

## 为什么需要它

命令建议了解当前 Shell 与文件名时更有用。把这些上下文放入 prompt，再返回可在终端检查的命令。

- **包含 Shell 上下文** — 请求携带 shell、cwd 与文件名。
- **检查结构化输出** — JSON 保留命令与解释。
- **离线体验接口** — mock 无需配置模型即可运行解析链路。

## 架构

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/architecture-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/architecture-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/architecture-dark.svg">
  <img src="./assets/presentation/architecture-light.svg" width="960" alt="Architecture diagram">
</picture>

BuildPrompt 构建 Shell 请求；模型缓存为 CLIRunner 准备 GGUF，后者调用外部 llama-cli 进程。ParseReply 提取 command、safe、explain，并在回复被截断、缺少结束标签时仍恢复命令；Print、JSON 与内联插入集成器展示结果；插入路径对破坏性命令先做 y/N 确认。--mock 通过同一解析器处理确定性响应。

| 组件 | 职责 |
| --- | --- |
| `Request context` | internal/prompt/template.go |
| `GGUF cache` | internal/model/cache.go |
| `CLI or mock runner` | internal/llama/runner.go |
| `Reviewable output` | internal/shell/integration.go |

## 安装与快速上手

安装最新发布二进制——无需工具链（macOS Apple 芯片 + Intel、Linux x64）：

```bash
curl -fsSL https://raw.githubusercontent.com/SuperMarioYL/sh1llwrt/main/scripts/install.sh | sh
```

安装脚本从 GitHub Releases 下载对应平台的发布包到 `~/.local/bin`；若没有匹配的发布包，则回退为从源码 `go install`。然后接入 Shell：

```bash
sh1llwrt init
```

也可以从源码构建（需要 Go 1.24+，演示需要 Python 3）：

```bash
git clone https://github.com/SuperMarioYL/sh1llwrt.git
cd sh1llwrt
go build ./cmd/sh1llwrt
```

两个完整 mock 请求生成结构化建议，不执行建议命令。

```bash
python3 examples/presentation_demo.py
```

## 实际运行示例

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/process-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/process-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/process-dark.svg">
  <img src="./assets/presentation/process-light.svg" width="960" alt="Process diagram">
</picture>

该示例返回一条标记为 false 的 tar 解压建议和一条标记为 true 的 Pod 列表建议；两条命令都不会执行。

```text
{"command":"tar -xzf foo.tar.gz -C /tmp","safe":false,"explain":"extract gzipped tarball into /tmp"}
{"command":"kubectl get pods -n kube-system","safe":true,"explain":"read-only pod listing"}
```

完整命令与输出保存在 [docs/demo-results.json](./docs/demo-results.json)。输入与复现代码均随仓提供。

![已有终端录制](./assets/demo.gif)

保留已有录制供参考；上方文字示例给出当前可复现的操作。

## 用法

安装后在仓库根目录运行以下命令；处理自己的数据时替换相应路径。

```bash
go run ./cmd/sh1llwrt ask --mock --json "list kube-system pods"
# With llama-cli and the model available:
go run ./cmd/sh1llwrt ask --shell bash --cwd "$PWD" --glob clip.mov "convert clip.mov to mp4 h264"
```

把 `?` 前缀与 Ctrl-Space 快捷键接入你的 Shell（之后重启终端）：

```bash
go run ./cmd/sh1llwrt init
# zsh: ? extract foo.tar.gz to /tmp   -> 命令直接落在光标处
#      Ctrl-Space 让模型重写当前行
# bash: ? 打印命令供复制；bash 4+ 上 Ctrl-Space 重写当前行
#      （macOS 自带的 /bin/bash 3.2 会打印提示，不绑定 Ctrl-Space）
# 破坏性命令会先询问 proceed? [y/N]；除 y 以外的回答（含 EOF）一律拒绝插入。
```

## 配置

SH1LLWRT_CACHE_DIR 选择 GGUF 缓存；SH1LLWRT_MODEL_URL 与 SH1LLWRT_MODEL_SHA256 指定来源和期望摘要；SH1LLWRT_LLAMA_CLI 指定可执行文件。--threads、--max-tokens（默认 96）与 --temperature 控制生成。--glob 提供文件名，不任意读取文件内容。init 写入 Shell 集成块（`?` 前缀 + Ctrl-Space 快捷键，zsh 与 bash），校验 --shell，zsh 下遵循 $ZDOTDIR，原子更新标记块，并在 $SHELL 不是 zsh 或 bash 时打印提示；快速上手示例不修改 Shell 配置。

## 集成与职责分工

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/integrations-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/integrations-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/integrations-dark.svg">
  <img src="./assets/presentation/integrations-light.svg" width="960" alt="Integrations diagram">
</picture>

根据工作流选择输入与输出路径。本文本地示例验证其中明确说明的子流程。

| 路径 | 已实现职责 |
| --- | --- |
| Bash / Zsh context | Prompt grammar selection |
| GGUF file | Local model cache |
| llama-cli | External inference executable |
| Text / JSON | Command proposals |
| Mock backend | No-model examples |

## 限制与路线图

- 记录的建议来自关键词 mock 响应，不衡量模型质量、热缓存延迟或硬件性能。
- safe 字段以模型自身的分类为起点，本地动词与重定向启发式只会让它更严格、绝不会更宽松；它仍是启发式判断而非保证。CLI 只打印或插入建议，绝不执行；--insert 在破坏性命令到达光标前先问 y/N。
- 无标签回复按保守规则解析：跳过说明标签与说明行，真实命令行仍会胜出；没有可解析命令时返回解析错误，而不是把说明文字当作命令。
- 真实推理需要单独安装 llama.cpp CLI 和 GGUF。内置期望 SHA256 为空，须配置 SH1LLWRT_MODEL_SHA256 才会进行摘要核验。

打包推理运行时与有代表性的命令质量基准仍是后续方向。光标插入已于 v0.2.0 发布（zsh `?` 经 print -z 插入；Ctrl-Space 在 zsh 与 bash 4+ 中重写当前行；macOS 自带的 bash 3.2 会打印提示，`?` 仍只打印供复制）。v0.5.0 加固了 Shell 接入：组件内的破坏性确认从终端读取，安装的 Shell 块传入自身 Shell，被中断的模型下载会清理残留文件。

## 许可与贡献

许可见 [LICENSE](./LICENSE)，发布历史见 [CHANGELOG.md](./CHANGELOG.md)。 反馈问题时请提供最小输入、执行命令和实际输出。
