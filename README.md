[简体中文](./README.zh-CN.md) · [Website](https://sh1llwrt.lei6393.com) · [GitHub](https://github.com/SuperMarioYL/sh1llwrt)

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/hero-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/hero-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/hero-dark.svg">
  <img src="./assets/presentation/hero-light.svg" width="960" alt="Hero diagram">
</picture>

# sh1llwrt

**Read the proposed shell command before running it.**

sh1llwrt combines a request with shell, working-directory and filename context, asks a local model for a structured reply, and prints the proposed command with an explanation.

## Why use it

A command suggestion is more useful when it knows the shell and names you are working with. Keep that context in the prompt and return a command you can review at the terminal.

- **Include shell context** — The request carries shell, cwd and named files.
- **Review structured output** — JSON retains the command and explanation.
- **Try the interface offline** — Mock mode exercises parsing without model setup.

## Architecture

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/architecture-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/architecture-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/architecture-dark.svg">
  <img src="./assets/presentation/architecture-light.svg" width="960" alt="Architecture diagram">
</picture>

BuildPrompt constructs a shell-scoped request. The model cache prepares the GGUF for CLIRunner, which invokes an external llama-cli process; ParseReply extracts command, safe and explain fields, and recovers the command when a reply is cut off before its closing tag. Print, JSON and inline-insert integrators display the result; the insert path gates destructive replies on a y/N confirmation. --mock supplies deterministic responses through the same parser.

| Component | Responsibility |
| --- | --- |
| `Request context` | internal/prompt/template.go |
| `GGUF cache` | internal/model/cache.go |
| `CLI or mock runner` | internal/llama/runner.go |
| `Reviewable output` | internal/shell/integration.go |

## Install and quickstart

Install the latest release binary — no toolchain needed (macOS Apple silicon + Intel, Linux x64):

```bash
curl -fsSL https://raw.githubusercontent.com/SuperMarioYL/sh1llwrt/main/scripts/install.sh | sh
```

The installer downloads the release tarball for your platform from GitHub Releases into `~/.local/bin`, falling back to `go install` from source when no release matches. Then wire the shell:

```bash
sh1llwrt init
```

Build from source instead (needs Go 1.24+ and Python 3 for the demo):

```bash
git clone https://github.com/SuperMarioYL/sh1llwrt.git
cd sh1llwrt
go build ./cmd/sh1llwrt
```

Two complete mock requests produce structured proposals without executing them.

```bash
python3 examples/presentation_demo.py
```

## Recorded demo

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/process-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/process-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/process-dark.svg">
  <img src="./assets/presentation/process-light.svg" width="960" alt="Process diagram">
</picture>

The fixture returns a tar extraction proposal marked false and a pod-listing proposal marked true; neither command runs.

```text
{"command":"tar -xzf foo.tar.gz -C /tmp","safe":false,"explain":"extract gzipped tarball into /tmp"}
{"command":"kubectl get pods -n kube-system","safe":true,"explain":"read-only pod listing"}
```

The complete command and output are recorded in [docs/demo-results.json](./docs/demo-results.json). Inputs and reproduction code are included in the repository.

![Existing terminal recording](./assets/demo.gif)

The existing recording is retained for context; the text example above documents the reproducible scenario.

## Usage

Run these commands from the repository root after installation. Replace paths for your own data.

```bash
go run ./cmd/sh1llwrt ask --mock --json "list kube-system pods"
# With llama-cli and the model available:
go run ./cmd/sh1llwrt ask --shell bash --cwd "$PWD" --glob clip.mov "convert clip.mov to mp4 h264"
```

Wire the `?`-prefix and the Ctrl-Space widget into your shell (restart it afterwards):

```bash
go run ./cmd/sh1llwrt init
# zsh: ? extract foo.tar.gz to /tmp   -> the command lands at your cursor
#      Ctrl-Space rewrites the current line through the model
# bash: ? prints the command for copy; on bash 4+ Ctrl-Space rewrites the line
#      (stock macOS /bin/bash 3.2 prints a notice and leaves Ctrl-Space unbound)
# A destructive reply asks proceed? [y/N] before anything is inserted;
# anything other than y (including EOF) declines — nothing is inserted.
```

## Configuration

SH1LLWRT_CACHE_DIR chooses the GGUF cache; SH1LLWRT_MODEL_URL and SH1LLWRT_MODEL_SHA256 select its source and expected digest; SH1LLWRT_LLAMA_CLI selects the executable. --threads, --max-tokens (96 by default) and --temperature control generation. --glob supplies named files rather than reading arbitrary file content. init writes the shell integration block (`?`-prefix plus Ctrl-Space widget, zsh and bash), validates --shell, honours $ZDOTDIR for zsh, updates its marked rc block atomically, and prints a notice when $SHELL is neither zsh nor bash; the quickstart demo does not modify shell configuration.

## Integrations and responsibilities

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="./assets/presentation/integrations-mobile-dark.svg">
  <source media="(max-width: 600px)" srcset="./assets/presentation/integrations-mobile-light.svg">
  <source media="(prefers-color-scheme: dark)" srcset="./assets/presentation/integrations-dark.svg">
  <img src="./assets/presentation/integrations-light.svg" width="960" alt="Integrations diagram">
</picture>

Choose the input and output route that matches your workflow. The local example below exercises the stated subset.

| Route | Implemented role |
| --- | --- |
| Bash / Zsh context | Prompt grammar selection |
| GGUF file | Local model cache |
| llama-cli | External inference executable |
| Text / JSON | Command proposals |
| Mock backend | No-model examples |

## Limits and roadmap

- The recorded proposals come from keyword-based mock responses. They do not measure model quality, warm-cache latency or hardware performance.
- The safe flag starts as the model's own classification; a local verb-and-redirect heuristic can only make it stricter, never safer, and it remains a heuristic rather than a guarantee. The CLI prints or inserts suggestions and never executes them; --insert asks y/N before a destructive command reaches the cursor.
- Tagless model replies are parsed conservatively: prose labels and prose lines are skipped, a real command line still wins, and a reply with no command returns a parse error instead of inserting prose.
- Real inference needs a separately installed llama.cpp CLI and the GGUF. The built-in expected SHA256 is empty; checksum verification requires SH1LLWRT_MODEL_SHA256.

Packaged inference runtime and a representative command-quality benchmark remain future work. Cursor insertion shipped in v0.2.0 (zsh `?` inserts via `print -z`; Ctrl-Space rewrites the line in zsh and bash 4+; stock macOS bash 3.2 prints a notice and keeps `?` print-for-copy). v0.5.0 hardened the shell wiring: destructive confirmations inside the widget read from the terminal, installed blocks pass their own shell, and interrupted model downloads clean up their partial files.

## License and contributions

See [LICENSE](./LICENSE) and [CHANGELOG.md](./CHANGELOG.md) for release history. When reporting an issue, include a minimal input, the command, and the observed output.
