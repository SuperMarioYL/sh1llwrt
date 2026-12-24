package shell

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFunctionBlocksAreGlobSafe(t *testing.T) {
	zsh := FunctionBlock("zsh")
	if !strings.Contains(zsh, "alias '?'='noglob sh1llwrt_ask'") {
		t.Fatalf("zsh block must wire ? through the quoted noglob alias:\n%s", zsh)
	}
	if strings.Contains(zsh, "function ?(") {
		t.Fatalf("zsh block must not define a bare ? function (glob-expanded at source time under default zsh options):\n%s", zsh)
	}
	if !strings.Contains(zsh, `out=$(sh1llwrt ask --insert --shell zsh "$*"); then`) {
		t.Fatalf("zsh ? path must pass --shell zsh:\n%s", zsh)
	}
	if !strings.Contains(zsh, `out=$(sh1llwrt ask --insert --shell zsh "$BUFFER" </dev/tty); then`) {
		t.Fatalf("zsh widget must pass --shell zsh and read confirmation from /dev/tty:\n%s", zsh)
	}
	if n := strings.Count(zsh, "</dev/tty"); n != 1 {
		t.Fatalf("only the Ctrl-Space widget reads stdin from /dev/tty; found %d redirects:\n%s", n, zsh)
	}
	for _, want := range []string{"print -z -- \"$out\"", "zle -N _sh1llwrt_widget", "bindkey '^@' _sh1llwrt_widget"} {
		if !strings.Contains(zsh, want) {
			t.Fatalf("zsh block missing %q:\n%s", want, zsh)
		}
	}

	bash := FunctionBlock("bash")
	if !strings.Contains(bash, "alias '?'='sh1llwrt_ask'") {
		t.Fatalf("bash block must wire ? through the quoted alias:\n%s", bash)
	}
	if !strings.Contains(bash, `sh1llwrt ask --shell bash "$@"`) {
		t.Fatalf("bash ? path must pass --shell bash:\n%s", bash)
	}
	if !strings.Contains(bash, `sh1llwrt ask --insert --shell bash "$READLINE_LINE"`) {
		t.Fatalf("bash widget must pass --shell bash:\n%s", bash)
	}
	if !strings.Contains(bash, "BASH_VERSINFO[0] >= 4") {
		t.Fatalf("bash widget must be guarded on bash 4+:\n%s", bash)
	}
	if !strings.Contains(bash, `bind -x '"\C-@": _sh1llwrt_widget'`) {
		t.Fatalf("bash block must bind Ctrl-Space via bind -x:\n%s", bash)
	}
}

func TestZshBlockSourcesCleanly(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not available on this machine")
	}
	dir := t.TempDir() // empty cwd: no 1-char files for a bare ? to glob
	script := FunctionBlock("zsh") + `
print -r -- SOURCE-OK
whence -w sh1llwrt_ask > /dev/null && print -r -- ASK-OK
alias '?' > /dev/null && print -r -- ALIAS-OK
whence -w _sh1llwrt_widget > /dev/null && print -r -- WIDGET-OK
`
	cmd := exec.Command(zsh, "-c", script)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("zsh failed to source the block (the v0.1 block aborts with 'no matches found: ?'): %v\n%s", err, out)
	}
	for _, want := range []string{"SOURCE-OK", "ASK-OK", "ALIAS-OK", "WIDGET-OK"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("expected %s in zsh output:\n%s", want, out)
		}
	}
}

func TestBashBlockSourcesCleanly(t *testing.T) {
	bashPath := findBash(t, 0)
	major := bashMajorVersion(t, bashPath)
	dir := t.TempDir()
	script := FunctionBlock("bash") + `
echo SOURCE-OK
declare -F sh1llwrt_ask > /dev/null && echo ASK-OK
alias '?' > /dev/null && echo ALIAS-OK
declare -F _sh1llwrt_widget > /dev/null && echo WIDGET-OK || echo WIDGET-ABSENT
`
	cmd := exec.Command(bashPath, "-c", script)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash failed to source the block: %v\n%s", err, out)
	}
	for _, want := range []string{"SOURCE-OK", "ASK-OK", "ALIAS-OK"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("expected %s in bash output:\n%s", want, out)
		}
	}
	if major >= 4 {
		if !strings.Contains(string(out), "WIDGET-OK") {
			t.Fatalf("bash %d must define the Ctrl-Space widget:\n%s", major, out)
		}
		return
	}
	if strings.Contains(string(out), "WIDGET-OK") {
		t.Fatalf("bash %d must not define the Ctrl-Space widget:\n%s", major, out)
	}
	for _, want := range []string{"requires bash 4+", "? still prints the command for copy"} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("bash %d must print the version-guard notice %q:\n%s", major, want, out)
		}
	}
}

func TestInstallRejectsUnknownShell(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	if _, err := Install("fish"); err == nil {
		t.Fatal("Install must reject shells other than zsh/bash (v0.1.0 silently wrote the block into the detected rc)")
	}
}

func TestInstallZshOverrideHonoursZDOTDIR(t *testing.T) {
	home := t.TempDir()
	zdot := filepath.Join(home, "zdot")
	if err := os.MkdirAll(zdot, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", zdot)
	t.Setenv("SHELL", "/bin/bash") // detection alone would say bash + ~/.bashrc
	path, err := Install("zsh")
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if want := filepath.Join(zdot, ".zshrc"); path != want {
		t.Fatalf("--shell zsh must honour $ZDOTDIR (v0.1.0 wrote $HOME/.zshrc): got %s, want %s", path, want)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("block not written: %v", err)
	}
	if !strings.Contains(string(b), "noglob sh1llwrt_ask") {
		t.Fatalf("zsh block content missing the alias wiring:\n%s", b)
	}
}

func TestSpliceBlockReplacesInPlace(t *testing.T) {
	content := "export A=1\n\n" + blockFor("zsh") + "\nexport B=2\n"
	updated := spliceBlock(content, blockFor("bash"))
	if strings.Count(updated, markerStart) != 1 || strings.Count(updated, markerEnd) != 1 {
		t.Fatalf("re-running init must replace, not duplicate, the block:\n%s", updated)
	}
	if !strings.HasPrefix(updated, "export A=1\n") || !strings.Contains(updated, "export B=2") {
		t.Fatalf("content outside the markers must survive:\n%s", updated)
	}
	if !strings.Contains(updated, "alias '?'='sh1llwrt_ask'") {
		t.Fatalf("replacement block must be the new one:\n%s", updated)
	}
}

// --- m18: rc read errors and atomic replacement -----------------------------

func TestInstallFailsOnUnreadableRC(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses the file mode used to make the rc unreadable")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("SHELL", "/bin/bash")
	rc := filepath.Join(home, ".bashrc")
	original := []byte("export KEEP=1\n")
	if err := os.WriteFile(rc, original, 0o200); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(""); err == nil {
		t.Fatal("Install must return the rc read error instead of treating the file as absent")
	} else if !strings.Contains(err.Error(), rc) {
		t.Fatalf("error must name the rc path %s, got %v", rc, err)
	}
	fi, err := os.Stat(rc)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o200 {
		t.Fatalf("unreadable rc mode changed to %o", fi.Mode().Perm())
	}
	if err := os.Chmod(rc, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("unreadable rc bytes changed: got %q, want %q", got, original)
	}
}

func TestInstallPreservesContentModeAndIdempotency(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("SHELL", "/bin/bash")
	rc := filepath.Join(home, ".bashrc")
	if err := os.WriteFile(rc, []byte("export KEEP=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := Install(""); err != nil {
			t.Fatalf("Install #%d: %v", i+1, err)
		}
	}
	got, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	if !strings.HasPrefix(s, "export KEEP=1\n") {
		t.Fatalf("content outside the block must survive:\n%s", s)
	}
	if strings.Count(s, markerStart) != 1 || strings.Count(s, markerEnd) != 1 {
		t.Fatalf("repeated init must leave exactly one block:\n%s", s)
	}
	fi, err := os.Stat(rc)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("existing rc mode = %o, want 600 preserved", fi.Mode().Perm())
	}

	// A missing rc is created with the block and mode 0644.
	missing := filepath.Join(home, ".zshrc")
	t.Setenv("ZDOTDIR", "")
	t.Setenv("SHELL", "/bin/zsh")
	if _, err := Install(""); err != nil {
		t.Fatalf("Install missing rc: %v", err)
	}
	info, err := os.Stat(missing)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("new rc mode = %o, want 644", info.Mode().Perm())
	}
	b, err := os.ReadFile(missing)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(b), markerStart) != 1 {
		t.Fatalf("new rc must contain exactly the sh1llwrt block:\n%s", b)
	}
}

func TestInstallPreservesSymlinkTarget(t *testing.T) {
	home := t.TempDir()
	dotfiles := filepath.Join(home, "dotfiles")
	if err := os.MkdirAll(dotfiles, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dotfiles, "zshrc")
	if err := os.WriteFile(target, []byte("export KEEP=1\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".zshrc")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("SHELL", "/bin/zsh")

	path, err := Install("zsh")
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if path != link {
		t.Fatalf("Install returned %s, want the logical rc path %s", path, link)
	}
	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("init replaced the symlink with a regular file")
	}
	if resolved, err := filepath.EvalSymlinks(link); err != nil {
		t.Fatalf("resolve symlink: %v", err)
	} else if wantResolved, err := filepath.EvalSymlinks(target); err != nil {
		t.Fatal(err)
	} else if resolved != wantResolved {
		t.Fatalf("symlink target = %q, want %q", resolved, wantResolved)
	}
	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(b), "export KEEP=1\n") || !strings.Contains(string(b), markerStart) {
		t.Fatalf("symlink target content wrong:\n%s", b)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("symlink target mode = %o, want 640 preserved", info.Mode().Perm())
	}
}

func TestInstallAtomicWriteFailureLeavesRCUntouched(t *testing.T) {
	for _, tc := range []struct {
		name    string
		install func(t *testing.T)
	}{
		{
			name: "fsync failure",
			install: func(t *testing.T) {
				orig := syncRCFile
				syncRCFile = func(f *os.File) error {
					return os.ErrInvalid
				}
				t.Cleanup(func() { syncRCFile = orig })
			},
		},
		{
			name: "rename failure",
			install: func(t *testing.T) {
				orig := renameRCFile
				renameRCFile = func(oldpath, newpath string) error {
					return os.ErrPermission
				}
				t.Cleanup(func() { renameRCFile = orig })
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("ZDOTDIR", "")
			t.Setenv("SHELL", "/bin/bash")
			rc := filepath.Join(home, ".bashrc")
			original := []byte("export KEEP=1\n")
			if err := os.WriteFile(rc, original, 0o640); err != nil {
				t.Fatal(err)
			}
			tc.install(t)
			if _, err := Install(""); err == nil {
				t.Fatal("Install must fail when the atomic write step fails")
			}
			got, err := os.ReadFile(rc)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(original) {
				t.Fatalf("rc changed after failed write: got %q, want %q", got, original)
			}
			fi, err := os.Stat(rc)
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode().Perm() != 0o640 {
				t.Fatalf("rc mode = %o, want 640", fi.Mode().Perm())
			}
			entries, err := os.ReadDir(home)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), rcTempPrefix) {
					t.Fatalf("failed write left temp file %s", e.Name())
				}
			}
		})
	}
}

func TestInstallWriteFailureLeavesRCUntouched(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses the directory mode used to force a temp-file failure")
	}
	home := t.TempDir()
	rc := filepath.Join(home, ".bashrc")
	original := []byte("export KEEP=1\n")
	if err := os.WriteFile(rc, original, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(home, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(home, 0o755) })
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("SHELL", "/bin/bash")
	if _, err := Install(""); err == nil {
		t.Fatal("Install must fail when the rc directory is not writable")
	}
	got, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("rc changed after failed temp write: got %q, want %q", got, original)
	}
	os.Chmod(home, 0o755)
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), rcTempPrefix) {
			t.Fatalf("failed temp write left %s behind", e.Name())
		}
	}
}

// --- shared fixtures for CLI / pty tests -------------------------------------

type cliFixture struct {
	root        string
	binDir      string
	homeDir     string
	cacheDir    string
	sh1llwrtBin string
	llamaCLI    string
	replyPath   string
	logPath     string
}

// newCLIFixture builds the real binary and prepares a fake llama-cli plus a
// warm model cache so `ask` runs completely offline through the real
// prompt/parse/insert path. Both rc blocks are installed into the fixture HOME.
func newCLIFixture(t *testing.T, reply string) *cliFixture {
	t.Helper()
	root := t.TempDir()
	f := &cliFixture{
		root:     root,
		binDir:   filepath.Join(root, "bin"),
		homeDir:  filepath.Join(root, "home"),
		cacheDir: filepath.Join(root, "cache"),
	}
	for _, d := range []string{f.binDir, f.homeDir, f.cacheDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.sh1llwrtBin = buildSh1llwrt(t, f.binDir)
	// Warm-cache file so model.Ensure never downloads; DefaultModelSHA256 is
	// empty, so an existing file is trusted.
	if err := os.WriteFile(filepath.Join(f.cacheDir, "qwen2.5-coder-1.5b-instruct-q4_k_m.gguf"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f.replyPath = filepath.Join(root, "reply.txt")
	if err := os.WriteFile(f.replyPath, []byte(reply), 0o644); err != nil {
		t.Fatal(err)
	}
	f.logPath = filepath.Join(root, "prompts.log")
	f.llamaCLI = filepath.Join(f.binDir, "fake-llama-cli")
	script := `#!/bin/sh
{
  printf '===CALL===\n'
  for a in "$@"; do printf '%s\n' "$a"; done
} >> "$SH1LLWRT_TEST_LOG"
cat "$SH1LLWRT_TEST_REPLY"
`
	if err := os.WriteFile(f.llamaCLI, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.homeDir)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("SHELL", "/bin/zsh")
	if _, err := Install("zsh"); err != nil {
		t.Fatalf("install zsh block: %v", err)
	}
	if _, err := Install("bash"); err != nil {
		t.Fatalf("install bash block: %v", err)
	}
	return f
}

func buildSh1llwrt(t *testing.T, outDir string) string {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(outDir, "sh1llwrt")
	cmd := exec.Command("go", "build", "-o", out, "./cmd/sh1llwrt")
	cmd.Dir = root
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build sh1llwrt: %v\n%s", err, b)
	}
	return out
}

func (f *cliFixture) env(overrides map[string]string) []string {
	m := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	for _, k := range []string{"ZDOTDIR", "SH1LLWRT_MOCK", "SH1LLWRT_MODEL_SHA256"} {
		delete(m, k)
	}
	base := map[string]string{
		"HOME":                f.homeDir,
		"PATH":                f.binDir + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"SHELL":               "/bin/zsh",
		"SH1LLWRT_CACHE_DIR":  f.cacheDir,
		"SH1LLWRT_LLAMA_CLI":  f.llamaCLI,
		"SH1LLWRT_TEST_LOG":   f.logPath,
		"SH1LLWRT_TEST_REPLY": f.replyPath,
	}
	for k, v := range base {
		m[k] = v
	}
	for k, v := range overrides {
		m[k] = v
	}
	env := make([]string, 0, len(m))
	for k, v := range m {
		env = append(env, k+"="+v)
	}
	return env
}

func (f *cliFixture) ptyEnv(overrides map[string]string) map[string]string {
	m := map[string]string{
		"HOME":                f.homeDir,
		"PATH":                f.binDir + ":/usr/bin:/bin:/usr/sbin:/sbin",
		"SHELL":               "/bin/zsh",
		"TERM":                "xterm-256color",
		"SH1LLWRT_CACHE_DIR":  f.cacheDir,
		"SH1LLWRT_LLAMA_CLI":  f.llamaCLI,
		"SH1LLWRT_TEST_LOG":   f.logPath,
		"SH1LLWRT_TEST_REPLY": f.replyPath,
	}
	for k, v := range overrides {
		m[k] = v
	}
	return m
}

func readPromptLog(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, part := range strings.Split(string(b), "===CALL===\n") {
		if strings.TrimSpace(part) != "" {
			calls = append(calls, part)
		}
	}
	return calls
}

// --- pty helper --------------------------------------------------------------

const ptyHelperSource = `import os, pty, sys, json, select, time, signal, fcntl, termios, struct

cfg = json.load(open(sys.argv[1]))
argv = cfg["argv"]
env = os.environ.copy()
for k in cfg.get("env_unset", []):
    env.pop(k, None)
env.update(cfg.get("env", {}))
child_pid, fd = pty.fork()
if child_pid == 0:
    os.chdir(cfg.get("cwd", os.getcwd()))
    os.execvpe(argv[0], argv, env)
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack('HHHH', 24, 80, 0, 0))
out = b""

def read_once(wait):
    global out
    r, _, _ = select.select([fd], [], [], wait)
    if fd not in r:
        return False
    try:
        data = os.read(fd, 4096)
    except OSError:
        return False
    if not data:
        return False
    out += data
    return True

def drain():
    while read_once(0):
        pass

def fail(msg):
    print(json.dumps({"ok": False, "error": msg, "output": out.decode("utf-8", "replace")}))
    try: os.kill(child_pid, signal.SIGKILL)
    except Exception: pass
    sys.exit(0)

for step in cfg["steps"]:
    if "send" in step:
        drain()
        os.write(fd, step["send"].encode())
    if "sleep" in step:
        end = time.time() + step["sleep"]
        while time.time() < end:
            read_once(0.05)
    if "expect" in step:
        need = step["expect"].encode()
        end = time.time() + step.get("timeout", 5)
        while need not in out:
            if time.time() > end:
                fail("timeout waiting for %r" % step["expect"])
            read_once(0.1)
drain()
try: os.kill(child_pid, signal.SIGKILL)
except Exception: pass
print(json.dumps({"ok": True, "output": out.decode("utf-8", "replace")}))
`

type ptyStep struct {
	Send    string  `json:"send,omitempty"`
	Expect  string  `json:"expect,omitempty"`
	Sleep   float64 `json:"sleep,omitempty"`
	Timeout float64 `json:"timeout,omitempty"`
}

type ptyConfig struct {
	Argv     []string          `json:"argv"`
	Cwd      string            `json:"cwd"`
	Env      map[string]string `json:"env"`
	EnvUnset []string          `json:"env_unset,omitempty"`
	Timeout  float64           `json:"timeout,omitempty"`
	Steps    []ptyStep         `json:"steps"`
}

type ptyResult struct {
	OK     bool   `json:"ok"`
	Error  string `json:"error"`
	Output string `json:"output"`
}

func runPTY(t *testing.T, cfg ptyConfig) ptyResult {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available for pty tests")
	}
	dir := t.TempDir()
	helper := filepath.Join(dir, "pty_helper.py")
	if err := os.WriteFile(helper, []byte(ptyHelperSource), 0o700); err != nil {
		t.Fatal(err)
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 25
	}
	cfgPath := filepath.Join(dir, "cfg.json")
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(py, "-I", helper, cfgPath).CombinedOutput()
	if err != nil {
		t.Fatalf("pty helper: %v\n%s", err, out)
	}
	var res ptyResult
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("decode pty result: %v\n%s", err, out)
	}
	return res
}

func requireReady(t *testing.T, res ptyResult) {
	t.Helper()
	if !res.OK {
		t.Fatalf("pty session failed: %s\n%s", res.Error, res.Output)
	}
}

// --- m15: zsh Ctrl-Space widget asks for confirmation on the terminal --------

func TestZshWidgetPTYConfirmation(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not available on this machine")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available for pty tests")
	}
	f := newCLIFixture(t, "<cmd>mv orig proposed-target</cmd><safe>true</safe><explain>rename the file</explain>")

	readiness := func() []ptyStep {
		return []ptyStep{
			{Sleep: 0.8},
			{Send: "echo R''EADY\r", Expect: "READY", Timeout: 8},
			{Sleep: 0.8},
		}
	}

	t.Run("y waits, rewrites the line, and runs the proposed command", func(t *testing.T) {
		work := t.TempDir()
		if err := os.WriteFile(filepath.Join(work, "orig"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		steps := append(readiness(),
			ptyStep{Send: "mv orig original-target"},
			ptyStep{Send: "\x00"},
			ptyStep{Expect: "proceed? [y/N]", Timeout: 8},
			ptyStep{Sleep: 0.2},
			ptyStep{Send: "y\r"},
			ptyStep{Sleep: 0.8},
			ptyStep{Send: "\r"},
			ptyStep{Sleep: 0.5},
			ptyStep{Send: "echo R''EADY2\r", Expect: "READY2", Timeout: 8},
			ptyStep{Send: "exit\r"},
		)
		res := runPTY(t, ptyConfig{
			Argv:     []string{zsh, "-d", "-i"},
			Cwd:      work,
			Env:      f.ptyEnv(map[string]string{"SHELL": "/bin/zsh"}),
			EnvUnset: []string{"ZDOTDIR", "SH1LLWRT_MOCK", "SH1LLWRT_MODEL_SHA256"},
			Steps:    steps,
		})
		requireReady(t, res)
		if strings.Contains(res.Output, "declined — nothing inserted") {
			t.Fatalf("widget must block for the confirmation, not decline on EOF:\n%s", res.Output)
		}
		assertDirEntries(t, work, "proposed-target")
	})

	t.Run("n leaves the buffer unchanged and inserts nothing", func(t *testing.T) {
		work := t.TempDir()
		if err := os.WriteFile(filepath.Join(work, "orig"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		steps := append(readiness(),
			ptyStep{Send: "mv orig original-target"},
			ptyStep{Send: "\x00"},
			ptyStep{Expect: "proceed? [y/N]", Timeout: 8},
			ptyStep{Sleep: 0.3},
			ptyStep{Send: "n\r"},
			ptyStep{Expect: "declined — nothing inserted", Timeout: 8},
			ptyStep{Sleep: 0.3},
			ptyStep{Send: "\x15"},
			ptyStep{Sleep: 0.2},
			ptyStep{Send: "echo R''EADY2\r", Expect: "READY2", Timeout: 8},
			ptyStep{Send: "exit\r"},
		)
		res := runPTY(t, ptyConfig{
			Argv:     []string{zsh, "-d", "-i"},
			Cwd:      work,
			Env:      f.ptyEnv(map[string]string{"SHELL": "/bin/zsh"}),
			EnvUnset: []string{"ZDOTDIR", "SH1LLWRT_MOCK", "SH1LLWRT_MODEL_SHA256"},
			Steps:    steps,
		})
		requireReady(t, res)
		if !strings.Contains(res.Output, "proceed? [y/N]") {
			t.Fatalf("expected the y/N prompt in the transcript:\n%s", res.Output)
		}
		assertDirEntries(t, work, "orig")
	})
}

func TestZshWidgetDeclinesWithoutTTY(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not available on this machine")
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available for the detached-session test")
	}
	f := newCLIFixture(t, "<cmd>mv orig proposed-target</cmd><safe>true</safe><explain>rename the file</explain>")
	logPath := filepath.Join(t.TempDir(), "prompts.log")
	script := FunctionBlock("zsh") + `
BUFFER='mv orig original-target'
LBUFFER="$BUFFER"
RBUFFER=""
_sh1llwrt_widget
print -r -- "LBUFFER=$LBUFFER"
`
	// start_new_session detaches the child from any controlling terminal, so
	// the widget's </dev/tty redirect cannot open and the widget must decline.
	runner := `import subprocess,sys; sys.exit(subprocess.run(sys.argv[1:], stdin=subprocess.DEVNULL, start_new_session=True).returncode)`
	cmd := exec.Command(py, "-c", runner, zsh, "-c", script)
	cmd.Env = f.env(map[string]string{
		"SHELL":             "/bin/zsh",
		"SH1LLWRT_TEST_LOG": logPath,
	})
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("detached zsh failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "LBUFFER=mv orig original-target") {
		t.Fatalf("without /dev/tty the widget must leave the buffer unchanged:\n%s", out)
	}
	if strings.Contains(string(out), "proposed-target") {
		t.Fatalf("without /dev/tty the widget must not insert a command:\n%s", out)
	}
	if calls := readPromptLog(t, logPath); len(calls) != 0 {
		t.Fatalf("without /dev/tty the widget must not invoke the model; got %d call(s)", len(calls))
	}
}

func assertDirEntries(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(entries))
	for _, e := range entries {
		got = append(got, e.Name())
	}
	if len(got) != len(want) {
		t.Fatalf("dir %s entries = %v, want %v", dir, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("dir %s entries = %v, want %v", dir, got, want)
		}
	}
}

// --- m16: installed blocks pass their own --shell ----------------------------

func TestBlocksPassOwnShellFlag(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available for pty tests")
	}
	f := newCLIFixture(t, "<cmd>ls -la</cmd><safe>true</safe><explain>list files</explain>")

	t.Run("zsh block sends Shell: zsh even when SHELL is bash", func(t *testing.T) {
		zsh, err := exec.LookPath("zsh")
		if err != nil {
			t.Skip("zsh not available on this machine")
		}
		logPath := filepath.Join(t.TempDir(), "prompts.log")
		steps := []ptyStep{
			{Sleep: 0.8},
			{Send: "echo R''EADY\r", Expect: "READY", Timeout: 8},
			{Sleep: 0.8},
			{Send: "list files"},
			{Send: "\x00"},
			{Sleep: 1.2},
			{Send: "\x15"},
			{Sleep: 0.4},
			{Send: "? list files\r"},
			{Sleep: 1.5},
			{Send: "\x03"},
			{Sleep: 0.4},
			{Send: "echo R''EADY2\r", Expect: "READY2", Timeout: 8},
			{Send: "exit\r"},
		}
		res := runPTY(t, ptyConfig{
			Argv: []string{zsh, "-d", "-i"},
			Cwd:  t.TempDir(),
			Env: f.ptyEnv(map[string]string{
				"SHELL":             "/bin/bash",
				"SH1LLWRT_TEST_LOG": logPath,
			}),
			EnvUnset: []string{"ZDOTDIR", "SH1LLWRT_MOCK", "SH1LLWRT_MODEL_SHA256"},
			Steps:    steps,
		})
		requireReady(t, res)
		calls := readPromptLog(t, logPath)
		if len(calls) != 2 {
			t.Fatalf("expected both zsh block paths (widget + ?) to call ask, got %d call(s):\n%s", len(calls), res.Output)
		}
		for i, call := range calls {
			if !strings.Contains(call, "Shell: zsh") || !strings.Contains(call, "in zsh") {
				t.Fatalf("zsh call %d did not carry zsh context despite SHELL=/bin/bash:\n%s", i+1, call)
			}
			if strings.Contains(call, "Shell: bash") {
				t.Fatalf("zsh call %d inherited bash from $SHELL:\n%s", i+1, call)
			}
		}
	})

	bash := findBash(t, 0)
	t.Run("bash ? path sends Shell: bash even when SHELL is zsh", func(t *testing.T) {
		logPath := filepath.Join(t.TempDir(), "prompts.log")
		script := FunctionBlock("bash") + `
sh1llwrt_ask list files
`
		cmd := exec.Command(bash, "-c", script)
		cmd.Env = f.env(map[string]string{
			"SHELL":             "/bin/zsh",
			"SH1LLWRT_TEST_LOG": logPath,
		})
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash ? path: %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "ls -la") {
			t.Fatalf("bash ? path did not print the command for copy:\n%s", out)
		}
		calls := readPromptLog(t, logPath)
		if len(calls) != 1 {
			t.Fatalf("expected one ask call, got %d", len(calls))
		}
		if !strings.Contains(calls[0], "Shell: bash") || !strings.Contains(calls[0], "in bash") {
			t.Fatalf("bash ? path did not send bash context despite SHELL=/bin/zsh:\n%s", calls[0])
		}
	})

	t.Run("bash widget path sends Shell: bash even when SHELL is zsh", func(t *testing.T) {
		bash4 := findBash(t, 4)
		logPath := filepath.Join(t.TempDir(), "prompts.log")
		script := FunctionBlock("bash") + `
READLINE_LINE="list files"
_sh1llwrt_widget
printf 'RL=%s\n' "$READLINE_LINE"
`
		cmd := exec.Command(bash4, "-c", script)
		cmd.Env = f.env(map[string]string{
			"SHELL":             "/bin/zsh",
			"SH1LLWRT_TEST_LOG": logPath,
		})
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("bash widget path: %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "RL=ls -la") {
			t.Fatalf("bash widget did not rewrite READLINE_LINE:\n%s", out)
		}
		calls := readPromptLog(t, logPath)
		if len(calls) != 1 {
			t.Fatalf("expected one ask call, got %d", len(calls))
		}
		if !strings.Contains(calls[0], "Shell: bash") || !strings.Contains(calls[0], "in bash") {
			t.Fatalf("bash widget path did not send bash context despite SHELL=/bin/zsh:\n%s", calls[0])
		}
	})

	t.Run("direct ask without --shell still selects $SHELL", func(t *testing.T) {
		for _, tc := range []struct {
			shellEnv string
			want     string
		}{
			{"/bin/bash", "bash"},
			{"/bin/zsh", "zsh"},
		} {
			logPath := filepath.Join(t.TempDir(), "prompts.log")
			cmd := exec.Command(f.sh1llwrtBin, "ask", "list files")
			cmd.Env = f.env(map[string]string{
				"SHELL":             tc.shellEnv,
				"SH1LLWRT_TEST_LOG": logPath,
			})
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("direct ask (SHELL=%s): %v\n%s", tc.shellEnv, err, out)
			}
			if !strings.Contains(string(out), "ls -la") {
				t.Fatalf("direct ask output missing command:\n%s", out)
			}
			calls := readPromptLog(t, logPath)
			if len(calls) != 1 {
				t.Fatalf("expected one call, got %d", len(calls))
			}
			if !strings.Contains(calls[0], "Shell: "+tc.want) || !strings.Contains(calls[0], "in "+tc.want) {
				t.Fatalf("direct ask with SHELL=%s must use %s:\n%s", tc.shellEnv, tc.want, calls[0])
			}
		}
	})
}

// --- m17: bash Ctrl-Space guard and init messaging ---------------------------

func TestBash3BlockGuardNoticeAndNoBind(t *testing.T) {
	bash3 := findBash3(t)
	script := `bind() { echo "BIND-CALLED $*"; }
` + FunctionBlock("bash") + `
echo SOURCE-OK
declare -F sh1llwrt_ask > /dev/null && echo ASK-OK
alias '?' > /dev/null && echo ALIAS-OK
declare -F _sh1llwrt_widget > /dev/null && echo WIDGET-DEFINED || echo WIDGET-ABSENT
`
	cmd := exec.Command(bash3, "--noprofile", "--norc", "-i", "-c", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash 3 block failed to source: %v\n%s", err, out)
	}
	s := string(out)
	for _, want := range []string{"SOURCE-OK", "ASK-OK", "ALIAS-OK", "WIDGET-ABSENT", "requires bash 4+", "? still prints the command for copy"} {
		if !strings.Contains(s, want) {
			t.Fatalf("bash 3 output missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "WIDGET-DEFINED") || strings.Contains(s, "BIND-CALLED") {
		t.Fatalf("bash 3 must not define or bind the Ctrl-Space widget:\n%s", s)
	}
}

func TestBash3CtrlSpaceSendsNoInsertAndQuestionPrintsForCopy(t *testing.T) {
	bash3 := findBash3(t)
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available for pty tests")
	}
	f := newCLIFixture(t, "<cmd>ls -la</cmd><safe>true</safe><explain>list files</explain>")
	logPath := filepath.Join(t.TempDir(), "prompts.log")
	steps := []ptyStep{
		{Sleep: 0.8},
		{Send: "echo R''EADY\r", Expect: "READY", Timeout: 8},
		{Sleep: 0.8},
		{Send: "\x00"},
		{Sleep: 0.3},
		{Send: "echo R''EADY2\r", Expect: "READY2", Timeout: 8},
		{Sleep: 0.4},
		{Send: "? list files\r"},
		{Sleep: 1.2},
		{Send: "echo R''EADY3\r", Expect: "READY3", Timeout: 8},
		{Send: "exit\r"},
	}
	res := runPTY(t, ptyConfig{
		Argv:     []string{bash3, "--noprofile", "-i"},
		Cwd:      t.TempDir(),
		Env:      f.ptyEnv(map[string]string{"SHELL": "/bin/bash", "SH1LLWRT_TEST_LOG": logPath}),
		EnvUnset: []string{"ZDOTDIR", "SH1LLWRT_MOCK", "SH1LLWRT_MODEL_SHA256"},
		Steps:    steps,
	})
	requireReady(t, res)
	calls := readPromptLog(t, logPath)
	if len(calls) != 1 {
		t.Fatalf("bash 3 Ctrl-Space must not call ask; expected only the ? call, got %d call(s):\n%s", len(calls), res.Output)
	}
	if !strings.Contains(calls[0], "Shell: bash") || !strings.Contains(calls[0], "in bash") {
		t.Fatalf("? path must pass --shell bash:\n%s", calls[0])
	}
	if !strings.Contains(calls[0], "Request: list files") {
		t.Fatalf("? path must send the typed sentence:\n%s", calls[0])
	}
	if !strings.Contains(res.Output, "ls -la") {
		t.Fatalf("? path must print the command for copy:\n%s", res.Output)
	}
}

func TestBash4WidgetDefinesAndRewritesLine(t *testing.T) {
	bash4 := findBash(t, 4)
	f := newCLIFixture(t, "<cmd>ls -la</cmd><safe>true</safe><explain>list files</explain>")
	logPath := filepath.Join(t.TempDir(), "prompts.log")
	script := FunctionBlock("bash") + `
echo SOURCE-OK
READLINE_LINE="list files"
_sh1llwrt_widget
printf 'RL=%s\n' "$READLINE_LINE"
bind -X | grep _sh1llwrt_widget > /dev/null && echo BOUND-OK
`
	cmd := exec.Command(bash4, "--noprofile", "--norc", "-i", "-c", script)
	cmd.Env = f.env(map[string]string{
		"SHELL":             "/bin/zsh",
		"SH1LLWRT_TEST_LOG": logPath,
	})
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("bash 4 block failed: %v\n%s", err, out)
	}
	s := string(out)
	for _, want := range []string{"SOURCE-OK", "RL=ls -la", "BOUND-OK"} {
		if !strings.Contains(s, want) {
			t.Fatalf("bash 4 output missing %q:\n%s", want, s)
		}
	}
	calls := readPromptLog(t, logPath)
	if len(calls) != 1 {
		t.Fatalf("expected one ask call, got %d", len(calls))
	}
	if !strings.Contains(calls[0], "--insert") || !strings.Contains(calls[0], "Shell: bash") {
		t.Fatalf("bash 4 widget call missing --insert/--shell context:\n%s", calls[0])
	}
}

func TestInitSuccessMessageBashIsConditional(t *testing.T) {
	dir := t.TempDir()
	bin := buildSh1llwrt(t, dir)
	run := func(shellOverride string, envShell string) string {
		home := filepath.Join(dir, "home-"+shellOverride)
		if err := os.MkdirAll(home, 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "init", "--shell", shellOverride)
		cmd.Env = []string{"HOME=" + home, "SHELL=" + envShell, "PATH=" + os.Getenv("PATH")}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("init --shell %s: %v\n%s", shellOverride, err, out)
		}
		return string(out)
	}
	bashOut := run("bash", "/bin/bash")
	if !strings.Contains(bashOut, "bash 4+") || !strings.Contains(bashOut, "older bash") {
		t.Fatalf("bash init output must not promise Ctrl-Space rewrite unconditionally:\n%s", bashOut)
	}
	if strings.Contains(bashOut, "sh1llwrt: Ctrl-Space rewrites the current line; destructive commands ask y/N") {
		t.Fatalf("bash init still prints the unconditional Ctrl-Space line:\n%s", bashOut)
	}
	zshOut := run("zsh", "/bin/zsh")
	if !strings.Contains(zshOut, "sh1llwrt: Ctrl-Space rewrites the current line; destructive commands ask y/N") {
		t.Fatalf("zsh init success line must remain unchanged:\n%s", zshOut)
	}
}

// --- bash discovery ---------------------------------------------------------

func bashMajorVersion(t *testing.T, path string) int {
	t.Helper()
	out, err := exec.Command(path, "-c", `printf '%s' "${BASH_VERSINFO[0]}"`).Output()
	if err != nil {
		t.Fatalf("bash version probe %s: %v", path, err)
	}
	n := 0
	for _, c := range strings.TrimSpace(string(out)) {
		if c < '0' || c > '9' {
			t.Fatalf("unexpected bash version %q from %s", out, path)
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func bashCandidates() []string {
	var candidates []string
	if p, err := exec.LookPath("bash"); err == nil {
		candidates = append(candidates, p)
	}
	candidates = append(candidates, "/bin/bash", "/opt/homebrew/bin/bash", "/usr/local/bin/bash", "/usr/bin/bash")
	seen := map[string]bool{}
	out := candidates[:0]
	for _, p := range candidates {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func findBash(t *testing.T, atLeast int) string {
	t.Helper()
	for _, p := range bashCandidates() {
		if atLeast == 0 || bashMajorVersion(t, p) >= atLeast {
			return p
		}
	}
	if atLeast == 0 {
		t.Skip("bash not available on this machine")
	}
	t.Skipf("bash >= %d not available on this machine", atLeast)
	return ""
}

func findBash3(t *testing.T) string {
	t.Helper()
	for _, p := range bashCandidates() {
		if bashMajorVersion(t, p) < 4 {
			return p
		}
	}
	t.Skip("bash < 4 not available on this machine")
	return ""
}
