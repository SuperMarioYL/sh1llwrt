package shell

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestInstallerWgetOnlyPath exercises the shipped curl|sh entry point on a host
// that has wget but no curl. v0.3.0 resolved the release URL through wget and
// then downloaded with curl anyway, exiting 127 with "curl: command not found".
func TestInstallerWgetOnlyPath(t *testing.T) {
	bin, home, archive := newInstallerSandbox(t)

	writeFakeExecutable(t, filepath.Join(bin, "wget"), "#!/bin/sh\n"+
		"case \"$*\" in\n"+
		"*api.github.com*)\n"+
		"  printf '%s\\n' '{\"assets\":[' \\\n"+
		"    '{\"browser_download_url\":\"https://example.invalid/sh1llwrt_0.4.0_darwin_amd64.tar.gz\"},' \\\n"+
		"    '{\"browser_download_url\":\"https://example.invalid/sh1llwrt_0.4.0_darwin_arm64.tar.gz\"},' \\\n"+
		"    '{\"browser_download_url\":\"https://example.invalid/sh1llwrt_0.4.0_linux_amd64.tar.gz\"}]}'\n"+
		"  exit 0 ;;\n"+
		"esac\n"+
		"out=\"\"\n"+
		"while [ $# -gt 0 ]; do\n"+
		"  if [ \"$1\" = \"-O\" ]; then out=\"$2\"; shift 2; continue; fi\n"+
		"  shift\n"+
		"done\n"+
		"[ -n \"$out\" ] || { echo 'fake wget: no -O target' >&2; exit 2; }\n"+
		"cp "+archive+" \"$out\"\n")

	out, err := runInstaller(t, bin, home)
	if err != nil {
		t.Fatalf("installer must work with wget and no curl, got %v:\n%s", err, out)
	}
	if !strings.Contains(string(out), "installed") {
		t.Fatalf("installer did not report an install:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".local", "bin", "sh1llwrt")); err != nil {
		t.Fatalf("binary not installed into ~/.local/bin: %v\n%s", err, out)
	}
}

// TestInstallerCurlMatchingReleaseInstalls keeps the ordinary curl host green
// after the probe-status split: a successful probe with a matching asset still
// downloads the tarball and installs it without Go.
func TestInstallerCurlMatchingReleaseInstalls(t *testing.T) {
	bin, home, archive := newInstallerSandbox(t)
	writeFakeExecutable(t, filepath.Join(bin, "curl"), "#!/bin/sh\n"+
		"url=\"\"\n"+
		"out=\"\"\n"+
		"while [ $# -gt 0 ]; do\n"+
		"  case \"$1\" in\n"+
		"    -o) out=\"$2\"; shift 2; continue ;;\n"+
		"    -*) shift; continue ;;\n"+
		"    *) url=\"$1\"; shift ;;\n"+
		"  esac\n"+
		"done\n"+
		"case \"$url\" in\n"+
		"*api.github.com*)\n"+
		"  printf '%s\\n' '{\"assets\":[{\"browser_download_url\":\"https://example.invalid/sh1llwrt_0.4.0_darwin_amd64.tar.gz\"},{\"browser_download_url\":\"https://example.invalid/sh1llwrt_0.4.0_darwin_arm64.tar.gz\"},{\"browser_download_url\":\"https://example.invalid/sh1llwrt_0.4.0_linux_amd64.tar.gz\"}]}'\n"+
		"  exit 0 ;;\n"+
		"esac\n"+
		"[ -n \"$out\" ] || { echo 'fake curl: no -o target' >&2; exit 2; }\n"+
		"cp "+archive+" \"$out\"\n")

	out, err := runInstaller(t, bin, home)
	if err != nil {
		t.Fatalf("installer must install a matching release with curl, got %v:\n%s", err, out)
	}
	if !strings.Contains(string(out), "installed") {
		t.Fatalf("installer did not report an install:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(home, ".local", "bin", "sh1llwrt")); err != nil {
		t.Fatalf("binary not installed into ~/.local/bin: %v\n%s", err, out)
	}
}

// TestInstallerProbeFailureIsUpstreamError checks that a failed GitHub API
// probe (403/rate limit/network) is reported as a probe failure naming the URL
// and downloader error, not as "no release binary for <os>/<arch>".
func TestInstallerProbeFailureIsUpstreamError(t *testing.T) {
	bin, home, _ := newInstallerSandbox(t)
	writeFakeExecutable(t, filepath.Join(bin, "curl"), "#!/bin/sh\n"+
		"echo 'curl: (22) The requested URL returned error: 403' >&2\n"+
		"exit 22\n")

	out, err := runInstaller(t, bin, home)
	if err == nil {
		t.Fatalf("installer must exit non-zero on a failed probe:\n%s", out)
	}
	s := string(out)
	if !strings.Contains(s, "https://api.github.com/repos/SuperMarioYL/sh1llwrt/releases/latest") {
		t.Fatalf("probe failure must name the probe URL:\n%s", s)
	}
	if !strings.Contains(s, "403") {
		t.Fatalf("probe failure must include the downloader stderr:\n%s", s)
	}
	if strings.Contains(s, "no release binary") {
		t.Fatalf("probe failure must not be reported as a missing release asset:\n%s", s)
	}
}

// TestInstallerProbeFailureSkipsGoInstall checks that a Go-enabled host still
// does not fall back to `go install` when the probe itself failed.
func TestInstallerProbeFailureSkipsGoInstall(t *testing.T) {
	bin, home, _ := newInstallerSandbox(t)
	goLog := filepath.Join(home, "go.log")
	writeFakeExecutable(t, filepath.Join(bin, "curl"), "#!/bin/sh\n"+
		"echo 'curl: (7) Failed to connect: proxy unreachable' >&2\n"+
		"exit 7\n")
	writeFakeExecutable(t, filepath.Join(bin, "go"), "#!/bin/sh\n"+
		"echo \"GO_INVOKED $*\" >> \"$GO_LOG\"\n"+
		"exit 0\n")

	out, err := runInstaller(t, bin, home, "GO_LOG="+goLog)
	if err == nil {
		t.Fatalf("installer must exit non-zero on a failed probe even when Go exists:\n%s", out)
	}
	s := string(out)
	if !strings.Contains(s, "https://api.github.com/repos/SuperMarioYL/sh1llwrt/releases/latest") {
		t.Fatalf("probe failure must name the probe URL:\n%s", s)
	}
	if !strings.Contains(s, "proxy unreachable") {
		t.Fatalf("probe failure must include the downloader stderr:\n%s", s)
	}
	if b, err := os.ReadFile(goLog); err == nil && strings.TrimSpace(string(b)) != "" {
		t.Fatalf("a failed probe must never invoke go install:\n%s", b)
	}
}

// TestInstallerNoMatchingAssetFallsBackToGoInstall checks the only path that
// may use the go-install fallback: a successful probe whose assets do not
// match this OS/arch.
func TestInstallerNoMatchingAssetFallsBackToGoInstall(t *testing.T) {
	bin, home, _ := newInstallerSandbox(t)
	goLog := filepath.Join(home, "go.log")
	writeFakeExecutable(t, filepath.Join(bin, "curl"), "#!/bin/sh\n"+
		"case \"$*\" in\n"+
		"*api.github.com*)\n"+
		"  printf '%s\\n' '{\"assets\":[{\"browser_download_url\":\"https://example.invalid/sh1llwrt_0.4.0_windows_amd64.zip\"}]}'\n"+
		"  exit 0 ;;\n"+
		"esac\n"+
		"echo 'unexpected download' >&2\n"+
		"exit 1\n")
	writeFakeExecutable(t, filepath.Join(bin, "go"), "#!/bin/sh\n"+
		"echo \"GO_INVOKED $*\" >> \"$GO_LOG\"\n"+
		"exit 0\n")

	out, err := runInstaller(t, bin, home, "GO_LOG="+goLog)
	if err != nil {
		t.Fatalf("no matching asset with Go on PATH must use go install, got %v:\n%s", err, out)
	}
	if !strings.Contains(string(out), "no release binary yet; building from source via go install") {
		t.Fatalf("expected the no-release go-install notice:\n%s", out)
	}
	if b, err := os.ReadFile(goLog); err != nil {
		t.Fatalf("go install was not invoked: %v", err)
	} else if !strings.Contains(string(b), "GO_INVOKED") {
		t.Fatalf("go log missing invocation: %s", b)
	}
}

// newInstallerSandbox creates a restricted PATH (no curl/wget/go unless the
// test adds a fake) plus a fake release tarball. gzip is required because GNU
// tar shells out to decompress -z archives.
func newInstallerSandbox(t *testing.T) (bin, home, archive string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("install.sh targets darwin/linux")
	}
	root := t.TempDir()
	bin = filepath.Join(root, "bin")
	home = filepath.Join(root, "home")
	archive = filepath.Join(root, "release.tar.gz")
	for _, dir := range []string{bin, home} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"uname", "mkdir", "mktemp", "head", "sed", "grep", "tar", "mv", "chmod", "rm", "cat", "cp", "gzip"} {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("%s not available: %v", name, err)
		}
		if err := os.Symlink(p, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	writeFakeRelease(t, archive)
	return bin, home, archive
}

func writeFakeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func installerScriptPath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("../../scripts/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func runInstaller(t *testing.T, bin, home string, extraEnv ...string) ([]byte, error) {
	t.Helper()
	cmd := exec.Command("/bin/sh", installerScriptPath(t))
	cmd.Env = append([]string{"PATH=" + bin, "HOME=" + home}, extraEnv...)
	return cmd.CombinedOutput()
}

// writeFakeRelease writes a goreleaser-shaped tarball whose root holds a
// runnable stand-in for the binary.
func writeFakeRelease(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	body := []byte("#!/bin/sh\necho fake sh1llwrt\n")
	if err := tw.WriteHeader(&tar.Header{
		Name: "sh1llwrt", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}
