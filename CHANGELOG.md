# Changelog

## [0.5.0] — 2026-12-25

### Fixed

- **The zsh Ctrl-Space widget waits for destructive confirmation.** Under ZLE the widget's stdin is `/dev/null`, so `ask --insert` read EOF, declined immediately, and left the destructive line unrewritten — a `y` typed next was appended to the original command. The widget reads the `y/N` answer from `/dev/tty`, so the prompt blocks, consumes the answer, and rewrites the line. Scripted `ask --insert` with EOF still declines with no output.
- **Installed shell blocks pass their own shell.** All four `sh1llwrt ask` invocations in the zsh and bash blocks now pass `--shell zsh` or `--shell bash`, so `init --shell` overrides and nested shells prompt for the wired shell instead of the inherited `$SHELL`. Direct `sh1llwrt ask` without `--shell` still detects `$SHELL`.
- **The bash Ctrl-Space widget is guarded on bash 4+.** Stock macOS `/bin/bash` 3.2 has no `READLINE_LINE`; the block now skips binding Ctrl-Space there, prints a one-line notice, and keeps `?` printing for copy. `init`'s bash success message says the same.
- **`init` refuses to destroy an unreadable rc and writes atomically.** Only a missing file counts as empty; any other read error fails naming the path without writing. Updates resolve symlinks, preserve the file mode, write a sibling temp file, fsync, and rename over the target, so an interrupted write leaves the previous config intact.
- **Interrupted model downloads are cleaned up.** Ctrl-C during the one-time GGUF fetch now cancels through the error path so the partial `.gguf.download-*` temp is removed, and `Ensure` sweeps stale partial downloads older than 24 hours at startup while leaving a live concurrent download untouched.
- **`>& filename` is gated as a truncating redirect.** Only `>&N`, `>&-`, and `>&/dev/null` are descriptor operations; `echo hi >& notes.md` now sets `safe=false` and prompts before insertion.
- **Truncated-reply recovery preserves `<` in commands.** Only a tag-shaped tail (`<sa`, `</cm`) is trimmed from an unclosed `<cmd>` line, so `sort < input.txt` and quoted comparisons survive.
- **Tagless fallbacks reject prose.** Preamble lines whose first word is not a command or executable path (for example `Here is the command: ls -la` or `Use ls -la`) and prose-only replies now return the parse error instead of emitting prose as an exit-0 command; the real command behind a prose label still wins.
- **A failed GitHub release probe is reported as such.** `scripts/install.sh` prints the probe URL and downloader error and exits non-zero instead of claiming there is no release asset or running `go install`; the no-release fallback remains for a successful probe with no matching asset.

### Housekeeping

- Version surfaces bumped to 0.5.0 (`VERSION`, the `main.version` dev constant, `web/site.json` meta.content_version), a changelog section added, and `docs/demo-results.json` re-recorded from a real v0.5.0 mock run. Both READMEs state the bash 4+ caveat for the Ctrl-Space widget.

## [0.4.0] — 2026-11-21

### Fixed

- **A reply cut off before `</cmd>` no longer discards the command.** The 96-token generation cap routinely stops mid-line; the parser only accepted a closed `<cmd>…</cmd>` pair, then skipped the truncated command's own `<cmd>`-prefixed line, so `ask` exited with "no command found" and the zsh `?` alias inserted nothing. `ParseReply` now recovers the text after `<cmd>` on that line, strips a partially emitted tag, and keeps the command (safe stays false because no `<safe>` tag arrived).
- **The destructive gate reads redirects structurally.** The old test was `strings.Contains(s, ">") && !strings.Contains(s, ">>")`: `find . -name '*.go' 2>/dev/null` and `echo 'a > b'` prompted `proceed? [y/N]`, while `echo hi >> log && echo x > cfg` was ungated because one `>>` vetoed the whole command. Redirects are now scanned outside quotes: append (`>>`), descriptor dup (`>&`, narrowed to `>&N`, `>&-`, and `>&/dev/null` in 0.5.0) and `/dev/null` targets are safe, and any truncating `>` gates.
- **git push/reset/clean are caught behind global options.** `git -C repo clean -fd` and `git --no-pager reset --hard` used to be classified safe because the rule required the verb to be the token immediately after `git`. The subcommand is now found anywhere in the git segment, so the local gate agrees with the prompt's own unsafe list.
- **The installer uses the downloader it detected.** On a host with wget but no curl, `scripts/install.sh` resolved the release URL through wget and then ran `curl`, exiting 127 with "curl: command not found" after printing "downloading …". One downloader is now chosen for both requests, and the documented `go install` fallback runs when neither exists.

### Docs

- Both READMEs and the website now state the real safety model: `safe` starts as the model's classification and a local verb/redirect heuristic can only make it stricter, never safer. The architecture text also notes the truncation recovery. `web/site.json` content version is 0.4.0.

## [0.3.0] — 2026-10-18

### Fixed

- **Tagless model replies are no longer mangled.** The no-tag fallback let the prompt's own `Answer:` label leak into the parsed command (`Answer: tar -xzf …`), and a prose line like "Sure! Here is what you want:" beat the real command on the next line — the fallback also handed back whole prose blobs as "commands". The fallback now strips the `Answer:` label, rejects sentence-punctuation first tokens, and returns a clean `parse reply` error instead of inserting prose.
- **The destructive gate catches what the prompt already teaches.** `mv`, `truncate`, and `git push`/`git reset`/`git clean` were missing from the local safety heuristic even though the prompt's own instructions declare them unsafe — so a model that mis-tagged `git reset --hard` as safe reached the cursor with no `proceed? [y/N]` prompt on `--insert`. The local heuristic now mirrors that unsafe-verb list.
- **`ask --insert --json` fails fast** with `--insert and --json are mutually exclusive` instead of silently running insert mode — whose destructive replies read stdin, hanging a script that expected one JSON line.
- **`init` warns when your shell isn't supported.** With `$SHELL` set to fish or anything else, the block still lands in `~/.bashrc`, but init now says so on stderr instead of claiming an install your shell will never read.

### Docs

- Both READMEs document the zero-toolchain install path first (latest release tarball via the one-line `curl … | sh` installer), and `scripts/install.sh` messages state the real release matrix (darwin/amd64 + darwin/arm64 + linux/amd64) instead of stale text.

## [0.2.0] — 2026-09-12

### Fixed

- **`?`-prefix wiring works on zsh now.** The v0.1 block defined `function ?()`, and the unquoted `?` is pathname-expanded when `.zshrc` is sourced — every zsh startup aborted the block with `no matches found: ?` and the trigger never existed. bash broke too whenever the working directory contained a 1-char filename (`?` glob-expanded to it). Both shells now wire `?` through a quoted alias, which is resolved before pathname expansion.
- **Cold start can finish.** A single 30s timeout wrapped the whole `ask` flow, so the one-time 941MB model download (30-90s on typical links) always died with `context deadline exceeded`. The download/verify now runs under its own 30-minute budget; inference keeps the 30s cap.
- **`ask --json` round-trips exactly.** The reply was double-escaped (a `"` came back as `\"`, a newline as `\n`) on the machine-readable surface. Output is now produced by `encoding/json`.
- **`--no-model` is no longer a silent no-op.** It was registered but never read, so `ask --no-model` still downloaded the model. It now fails fast: `--no-model requires --mock`.
- **`init --shell` validates its input** (`zsh`/`bash` only — `--shell fish` used to silently write the block into whatever rc was detected), the zsh override honours `$ZDOTDIR`, and `--dry-run` previews the exact per-shell block instead of a stale copy.

### Added — m2_shell_meet

- **`ask --insert`**: prints the command only, ready for `$(...)` capture by the shell function. Destructive replies gate on a `proceed? [y/N]` prompt read from stdin — anything other than `y`, including EOF, declines with no output (fail closed).
- **Cursor insertion + Ctrl-Space**: zsh `?` inserts the command at the cursor via `print -z`, and Ctrl-Space (`^@`) rewrites the current line via a ZLE widget; bash `?` prints for copy (a plain bash function cannot edit the readline buffer) and Ctrl-Space rewrites the line via `bind -x` + `READLINE_LINE`. Insert-only — you still press Enter.

### Housekeeping

- Version surfaces bumped to 0.2.0 (`VERSION`, the `main.version` dev constant, `web/site.json` meta.content_version), a version-consistency test pins the lockstep, and `docs/demo.tape` now demonstrates the v0.2 insert path (the committed demo gif stays a v0.1.0 recording; re-render it via the manual demo workflow).

## [0.1.0] — 2026-08-18

Initial release: `sh1llwrt ask` turns a sentence into a shell command offline via llama.cpp + Qwen2.5-Coder-1.5B (Q4_K_M, 941MB, sha256-verified one-time download), `sh1llwrt init` wires the `?`-prefix, curl|sh installer, and goreleaser binaries for darwin/arm64 + linux/amd64.
