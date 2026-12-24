package prompt

import (
	"strings"
	"testing"
)

func TestBuildPromptIncludesContract(t *testing.T) {
	p := BuildPrompt(AskRequest{
		Shell:  "zsh",
		Cwd:    "/home/yu/proj",
		Glob:   []string{"/home/yu/proj/cat.png", "notes.md"},
		Intent: "resize cat.png to 200x200",
	})
	for _, want := range []string{
		"sh1llwrt", "shell-command generator",
		"<cmd>", "<safe>", "<explain>",
		"tar -xzf foo.tar.gz -C /tmp",
		"magick cat.png -resize 200x200",
		"rsync -a --delete",
		"Request: resize cat.png to 200x200",
		"Shell: zsh",
		"Cwd: /home/yu/proj",
		"cat.png", "notes.md",
		"Answer:",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt missing %q\n--- prompt ---\n%s", want, p)
		}
	}
}

func TestParseReplyTagged(t *testing.T) {
	raw := "some preamble\n<cmd>tar -xzf foo.tar.gz -C /tmp</cmd>\n<safe>false</safe>\n<explain>extract into tmp</explain>"
	r, err := ParseReply(raw)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if r.Command != "tar -xzf foo.tar.gz -C /tmp" {
		t.Errorf("command = %q", r.Command)
	}
	if r.Safe {
		t.Errorf("safe should be false")
	}
	if r.Explain != "extract into tmp" {
		t.Errorf("explain = %q", r.Explain)
	}
}

func TestParseReplyModelFalsePositivesSafeOnDestructive(t *testing.T) {
	// Model wrongly says safe=true on a destructive command; the local
	// heuristic must override toward unsafe (defense in depth).
	raw := "<cmd>rm -rf /tmp/old</cmd><safe>true</safe><explain>cleanup</explain>"
	r, err := ParseReply(raw)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if r.Safe {
		t.Errorf("destructive rm must be unsafe despite model tag")
	}
}

func TestParseReplyBareCommandFallback(t *testing.T) {
	// A small model often emits just the bare command.
	raw := "```\ntar -xzf foo.tar.gz -C /tmp\n```"
	r, err := ParseReply(raw)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if r.Command != "tar -xzf foo.tar.gz -C /tmp" {
		t.Errorf("command = %q", r.Command)
	}
	if r.Safe {
		t.Errorf("tar -xzf writes, should be unsafe")
	}
}

func TestParseReplyFallbackStripsAnswerLabel(t *testing.T) {
	// The prompt ends with a bare "Answer:"; a model continuing on that line
	// must not carry the label into the command (v0.2.0 returned
	// "Answer: tar -xzf ..." as the command).
	r, err := ParseReply("Answer: tar -xzf foo.tar.gz -C /tmp")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if r.Command != "tar -xzf foo.tar.gz -C /tmp" {
		t.Errorf("command = %q, want the label stripped", r.Command)
	}
	// A label echoed before the tags must not break the tagged path either.
	r, err = ParseReply("Answer: <cmd>ls -la</cmd><safe>true</safe><explain>list</explain>")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if r.Command != "ls -la" || !r.Safe {
		t.Errorf("tagged reply behind a label parsed wrong: %+v", r)
	}
}

func TestParseReplyFallbackProseMustNotBeatCommand(t *testing.T) {
	// Prose on line 1 must not win over the real command on line 2
	// (v0.2.0 returned the prose line as the command).
	raw := "Sure! Here is what you want:\ntar -xzf foo.tar.gz -C /tmp\nHope that helps!"
	r, err := ParseReply(raw)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if r.Command != "tar -xzf foo.tar.gz -C /tmp" {
		t.Errorf("command = %q, want the actual command line", r.Command)
	}
}

func TestParseReplyFallbackProseOnlyErrors(t *testing.T) {
	// Prose with no command anywhere must be an error, not a "command"
	// (v0.2.0 returned the prose blob as the command).
	if _, err := ParseReply("Sure! Here is what you want:"); err == nil {
		t.Errorf("expected an error for a prose-only reply")
	}
	if _, err := ParseReply("Sure! Here is what you want:\nWow, that was fast!"); err == nil {
		t.Errorf("expected an error for a multi-line blob with no command")
	}
}

func TestParseReplyReadOnlySafe(t *testing.T) {
	raw := "<cmd>kubectl get pods -n kube-system</cmd><safe>true</safe><explain>list pods</explain>"
	r, err := ParseReply(raw)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !r.Safe {
		t.Errorf("read-only kubectl get should be safe")
	}
}

func TestParseReplyEmpty(t *testing.T) {
	if _, err := ParseReply("   \n  "); err == nil {
		t.Errorf("expected error on empty reply")
	}
}

func TestIsDestructive(t *testing.T) {
	cases := map[string]bool{
		"ls -la":                        false,
		"cat notes.md":                  false,
		"kubectl get pods":              false,
		"git status":                    false,
		"git log --oneline":             false,
		"git diff HEAD~1":               false,
		"git add -A && git commit -m x": false,
		"tar -xzf foo.tar.gz -C /tmp":   false, // writes but not destructive per heuristic
		"rm -rf /tmp/old":               true,
		"sudo apt update":               true,
		"doas rc-service restart nginx": true,
		"echo hi > /etc/hosts":          true,
		"chmod -R 755 .":                true,
		"dd if=img.iso of=/dev/sda":     true,
		"mkfs.ext4 /dev/sda1":           true,
		// mv/truncate overwrite silently and git push/reset/clean destroy
		// state — all declared unsafe by the prompt's own system instruction,
		// so the local gate must agree (v0.2.0 missed every one of these).
		"git push --force":         true,
		"git push":                 true,
		"git reset --hard HEAD~1":  true,
		"git clean -fd":            true,
		"mv new.config old.config": true,
		"truncate -s 0 huge.log":   true,
	}
	for cmd, want := range cases {
		if got := IsDestructive(cmd); got != want {
			t.Errorf("IsDestructive(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestParseReplyHeuristicOverridesModelSafeTag(t *testing.T) {
	// The model mis-tags git reset --hard as safe; the local heuristic must
	// flip it so the insert path prompts (v0.2.0 let it through).
	r, err := ParseReply("<cmd>git reset --hard</cmd><safe>true</safe><explain>undo</explain>")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if r.Safe {
		t.Errorf("git reset --hard must be unsafe despite the model tag")
	}
}

func TestParseReplyUnclosedCmdTag(t *testing.T) {
	// A reply cut off before </cmd> — what the 96-token cap produces — still
	// carries a complete command and must not be thrown away.
	cases := map[string]string{
		"<cmd>kubectl get pods -n kube-system":  "kubectl get pods -n kube-system",
		"<cmd>tar -xzf foo.tar.gz -C /tmp\n<sa": "tar -xzf foo.tar.gz -C /tmp",
		"Answer: <cmd>git status --short --bra": "git status --short --bra",
	}
	for raw, want := range cases {
		r, err := ParseReply(raw)
		if err != nil {
			t.Errorf("ParseReply(%q): %v", raw, err)
			continue
		}
		if r.Command != want {
			t.Errorf("ParseReply(%q) command = %q, want %q", raw, r.Command, want)
		}
		if r.Safe {
			t.Errorf("ParseReply(%q) must stay unsafe: no <safe> tag was received", raw)
		}
	}
	// A reply that only mentions <cmd> with nothing after it is still not a
	// command; keep the honest error.
	if _, err := ParseReply("<cmd>"); err == nil {
		t.Error("a bare <cmd> tag must not become a command")
	}
}

func TestIsDestructiveRedirectStructure(t *testing.T) {
	cases := map[string]bool{
		// Harmless: descriptor dup, stderr discard, quoted ">", append only.
		"find . -name '*.go' 2>/dev/null": false,
		"cmd 2>&1":                        false,
		"echo hi 2>&1":                    false,
		"echo hi >&2":                     false,
		"echo hi >&-":                     false,
		"echo hi >&/dev/null":             false,
		"echo 'a > b'":                    false,
		`echo "1 > 2"`:                    false,
		"echo x >> log":                   false,
		// Truncation: a single ">" is destructive even when ">>" appears too.
		"echo hi >> log && echo x > cfg": true,
		"cmd > file":                     true,
		"cmd 2>err.log":                  true,
		"echo hi > /etc/hosts":           true,
		// ">& filename" redirects both streams and truncates the file in bash
		// and zsh; only >&N, >&-, >&/dev/null are descriptor operations.
		"echo hi >& notes.md":     true,
		"echo hi &> notes.md":     true,
		"echo hi > notes.md 2>&1": true,
		"echo hi > notes.md":      true,
	}
	for cmd, want := range cases {
		if got := IsDestructive(cmd); got != want {
			t.Errorf("IsDestructive(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestParseReplyAmpersandRedirectGate(t *testing.T) {
	// A truncating >& file must flip Safe to false even when the model's tag
	// says true (v0.4.0 classified every >& as descriptor duplication).
	r, err := ParseReply("<cmd>echo hi >& notes.md</cmd><safe>true</safe><explain>write</explain>")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if r.Command != "echo hi >& notes.md" {
		t.Errorf("command = %q", r.Command)
	}
	if r.Safe {
		t.Errorf("echo hi >& notes.md must be unsafe")
	}
	// Descriptor-dup controls stay safe at the reply level too.
	r, err = ParseReply("<cmd>echo hi 2>&1</cmd><safe>true</safe><explain>dup</explain>")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if !r.Safe {
		t.Errorf("2>&1 descriptor duplication must stay safe")
	}
}

func TestIsDestructiveGitGlobalOptions(t *testing.T) {
	cases := map[string]bool{
		"git -C /tmp/repo clean -fd":   true,
		"git --no-pager reset --hard":  true,
		"git -c core.pager=cat reset":  true,
		"git --git-dir=/r/.git push":   true,
		"git -c core.pager=cat branch": false,
		"git log --grep=clean":         false,
		"git status":                   false,
		"git push":                     true,
	}
	for cmd, want := range cases {
		if got := IsDestructive(cmd); got != want {
			t.Errorf("IsDestructive(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestParseReplyUnclosedCmdTagPreservesInputRedirects(t *testing.T) {
	// Only a tag-shaped tail ("<sa", "</cm") is a cut tag; a literal "<" from
	// shell input redirection or a quoted comparison must survive (v0.4.0
	// trimmed everything from any trailing "<", turning "sort < input.txt"
	// into "sort").
	cases := map[string]string{
		"<cmd>sort < input.txt":           "sort < input.txt",
		"<cmd>wc -l < data.txt":           "wc -l < data.txt",
		"<cmd>echo 'a < b'":               "echo 'a < b'",
		"<cmd>tar -xzf f.tgz -C /tmp <sa": "tar -xzf f.tgz -C /tmp",
		"<cmd>sort < input.txt</cmd><safe>true</safe><explain>read</explain>": "sort < input.txt",
	}
	for raw, want := range cases {
		r, err := ParseReply(raw)
		if err != nil {
			t.Errorf("ParseReply(%q): %v", raw, err)
			continue
		}
		if r.Command != want {
			t.Errorf("ParseReply(%q) command = %q, want %q", raw, r.Command, want)
		}
	}
}

func TestParseReplyFallbackSkipsProseLabels(t *testing.T) {
	// A prose label/preamble line must not be returned as the command; the
	// real command on the next line wins, and prose-only input errors
	// (v0.4.0 returned "Here is the command:" with exit 0 and discarded a
	// following "rm -rf").
	cases := map[string]string{
		"Here is the command:\nls -la":              "ls -la",
		"Run the following command:\nrm -rf /tmp/x": "rm -rf /tmp/x",
		"Here is the command\nls -la":               "ls -la",
	}
	for raw, want := range cases {
		r, err := ParseReply(raw)
		if err != nil {
			t.Errorf("ParseReply(%q): %v", raw, err)
			continue
		}
		if r.Command != want {
			t.Errorf("ParseReply(%q) command = %q, want %q", raw, r.Command, want)
		}
	}
	// The real command behind a prose label still reaches the destructive gate.
	r, err := ParseReply("Run the following command:\nrm -rf /tmp/x")
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if r.Safe {
		t.Errorf("rm -rf behind a prose label must stay unsafe")
	}
	// Prose-only replies are the honest parse error, not a command.
	for _, raw := range []string{
		"Here is the command you asked for:",
		"Run the following command",
	} {
		if _, err := ParseReply(raw); err == nil {
			t.Errorf("ParseReply(%q) must error on prose-only input", raw)
		}
	}
}

func TestParseReplyFallbackRejectsProseWithShellSyntax(t *testing.T) {
	// A first word that is not a command or path cannot vouch for a line just
	// because the arguments contain shell syntax (flags, backticks, paths).
	for _, raw := range []string{
		"Here is the command: ls -la",
		"Use `ls -la`",
		"Run `rm -rf /tmp/x`",
	} {
		if r, err := ParseReply(raw); err == nil {
			t.Errorf("ParseReply(%q) = %+v, want prose rejection error", raw, r)
		}
	}
	// An unknown executable followed by a flag is still a credible command.
	r, err := ParseReply("my-tool --dry-run")
	if err != nil {
		t.Fatalf("ParseReply unknown tool: %v", err)
	}
	if r.Command != "my-tool --dry-run" {
		t.Errorf("command = %q, want my-tool --dry-run", r.Command)
	}
}
