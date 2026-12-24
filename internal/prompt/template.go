// Package prompt holds the shell-scoped prompt contract: the AskRequest/
// AskReply types, the few-shot template that turns a natural-language sentence
// into a parseable shell command, and the destructive-verb heuristic that gates
// Safe-confirm.
//
// The template is the primitive worth version-locking: the same GGUF that
// scores 0.620 on InterCode-ALFA only feels like magic inside $SHELL if the
// prompt is shell-scoped (POSIX verbs, the user's real cwd, their real
// filenames) and the reply is parseable into Command/Safe/Explain. Swapping
// the GGUF later is a one-line model bump; the contract here is what keeps the
// in-shell UX stable.
package prompt

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// AskRequest pins the in-shell UX and makes the model swappable later.
type AskRequest struct {
	Shell   string   // "zsh" | "bash" — selects flag grammar + syntax
	Cwd     string   // resolves relative paths, file globs
	Glob    []string // files the user just named (ls / git status) → injected as context
	Intent  string   // the natural-language sentence
	History []string // last N prompt lines, for "do it again but to *.png"
}

// AskReply is the parseable shape the model must return.
type AskReply struct {
	Command string // the shell command, ready to insert/print
	Safe    bool   // destructive? (rm, sudo, >) → needs confirm
	Explain string // one-line why
}

var (
	cmdRe     = regexp.MustCompile(`(?s)<cmd>(.*?)</cmd>`)
	safeRe    = regexp.MustCompile(`(?si)<safe>(.*?)</safe>`)
	explainRe = regexp.MustCompile(`(?s)<explain>(.*?)</explain>`)

	// partialTagSuffixRe matches the tail of a tag the token cap cut off
	// ("<sa", "</cm"). Only a tail of this shape is trimmed from an unclosed
	// <cmd> line; a literal "<" from shell redirection or a quoted comparison
	// must survive.
	partialTagSuffixRe = regexp.MustCompile(`</?[A-Za-z]{1,6}$`)
)

// BuildPrompt assembles the shell-scoped few-shot prompt for an AskRequest.
//
// The prompt is deliberately POSIX-scoped: every example is a real dev command
// (tar/ffmpeg/magick/sed/kubectl/rsync), the system instruction fixes the
// output contract, and the live request section injects the user's actual
// shell, cwd, glob and history so the model resolves real paths instead of
// inventing them. Few-shot is ordered hardest-first so the model sees the long
// tail before the easy wins.
func BuildPrompt(req AskRequest) string {
	if req.Shell == "" {
		req.Shell = "bash"
	}
	if req.Cwd == "" {
		if cwd, err := os.Getwd(); err == nil {
			req.Cwd = cwd
		}
	}
	// Normalise globs to paths relative to cwd so they read like real flags.
	globs := make([]string, 0, len(req.Glob))
	for _, g := range req.Glob {
		if g == "" {
			continue
		}
		if req.Cwd != "" && strings.HasPrefix(g, req.Cwd+"/") {
			g = strings.TrimPrefix(g, req.Cwd+"/")
		}
		globs = append(globs, g)
	}

	var b strings.Builder
	b.WriteString(systemInstruction(req.Shell))
	b.WriteString("\n\n")
	b.WriteString(fewShot())
	b.WriteString("\n\nNow answer the following request in the same format.\n")
	b.WriteString("Return exactly one command. No markdown fences. No prose outside the tags.\n\n")
	b.WriteString(requestBlock(req, globs))
	return b.String()
}

// ParseReply turns raw model output into an AskReply. It prefers the tagged
// format, then falls back to taking the first non-empty fenced/code line as
// the command. Safe is the OR of the model's <safe> tag and the local
// IsDestructive heuristic — defense in depth, because a 1.5B model under-reports
// destructive verbs often enough to matter.
func ParseReply(raw string) (AskReply, error) {
	if strings.TrimSpace(raw) == "" {
		return AskReply{}, fmt.Errorf("empty model reply")
	}
	// The prompt ends with a bare "Answer:" label; small models echo the
	// label at the start of the reply and it must not leak into the command.
	raw = stripAnswerLabel(raw)

	var reply AskReply

	if m := cmdRe.FindStringSubmatch(raw); len(m) == 2 {
		reply.Command = strings.TrimSpace(stripFences(m[1]))
	}
	if m := safeRe.FindStringSubmatch(raw); len(m) == 2 {
		reply.Safe = strings.EqualFold(strings.TrimSpace(m[1]), "true")
	}
	if m := explainRe.FindStringSubmatch(raw); len(m) == 2 {
		reply.Explain = strings.TrimSpace(m[1])
	}

	// Fallback 1: an opened <cmd> whose closing tag never arrived. The 96-token
	// generation cap cuts replies mid-line, and the command before the cut is
	// still the answer — dropping it made the ?-alias silently insert nothing.
	// Fallback 2: no <cmd> tag at all → take the first line that reads like a
	// shell command (a command-word first token plus a shell-like signal).
	// Prose preamble lines ("Here is the command:") are skipped so they cannot
	// beat the real command that follows.
	if reply.Command == "" {
		reply.Command = unclosedCmdTag(raw)
	}
	if reply.Command == "" {
		reply.Command = firstCommandLine(raw)
	}
	if reply.Command == "" {
		return AskReply{}, fmt.Errorf("no command found in model reply")
	}

	// Defense in depth: local heuristic overrides toward unsafe.
	if IsDestructive(reply.Command) {
		reply.Safe = false
	}
	if reply.Explain == "" {
		reply.Explain = oneLineIntent(reply.Command)
	}
	return reply, nil
}

// IsDestructive returns true for commands that can delete, overwrite, mutate
// privileges, or otherwise deserve a y/N gate. This is the local half of the
// Safe decision; the model's <safe> tag is the other half and we OR them so
// either signal flips unsafe.
func IsDestructive(cmd string) bool {
	s := strings.TrimSpace(cmd)
	if s == "" {
		return false
	}
	// Shell redirects that truncate/overwrite. Structural, not a substring
	// test: ">>" (append), ">&" (descriptor dup), quoted text, and /dev/null
	// targets do not truncate, and one ">>" must not excuse a real "> file".
	if hasTruncatingRedirect(s) {
		return true
	}
	// Token-level destructive verbs. We split on shell metacharacters so
	// "sudo rm" and "rm" both match, and "rm" inside a filename does not.
	// The list mirrors the unsafe verbs the system instruction itself
	// teaches the model: a heuristic that skips verbs the prompt calls
	// unsafe cannot catch the model under-reporting them. Segments are
	// evaluated separately so git's subcommand can be found after the global
	// options that would otherwise separate it from the "git" token.
	for _, seg := range commandSegments(s) {
		tokens := tokenize(seg)
		for _, t := range tokens {
			switch t {
			case "rm", "rmdir", "dd", "mkfs", "mkfs.ext2", "mkfs.ext3", "mkfs.ext4",
				"mkfs.vfat", "mkfs.ntfs", "shred", "fdisk", "parted", "pvremove",
				"vgremove", "lvremove", "chmod", "chown", "chgrp", "shutdown", "reboot",
				"halt", "poweroff", "kill", "killall", "pkill", "systemctl", "service",
				"mv", "truncate":
				// chmod/chown are only destructive with -R or on system files; we
				// gate hard on the verb and let Safe-confirm do the rest. mv and
				// truncate overwrite silently, exactly like the redirect case.
				return true
			}
			// sudo / doas / runuser → anything escalated is unsafe by default.
			if t == "sudo" || t == "doas" || t == "runuser" || t == "su" {
				return true
			}
		}
		// git push/reset/clean destroy remote state, uncommitted work, or
		// untracked files — the system instruction already declares them
		// unsafe, so the local gate must agree.
		if gitDestroysState(tokens) {
			return true
		}
	}
	// Recursive chmod/chown → unsafe even if verb somehow missed above.
	lower := strings.ToLower(s)
	if strings.Contains(lower, "chmod -r") || strings.Contains(lower, "chown -r") {
		return true
	}
	return false
}

// --- internals ------------------------------------------------------------

func systemInstruction(shell string) string {
	return fmt.Sprintf(`You are sh1llwrt, a shell-command generator. The user types a single
natural-language sentence describing what they want to do in %s; you return
exactly ONE shell command that does it. You are offline, no account, sub-second.

Rules:
- Output exactly three tags and nothing else:
    <cmd>the single command line</cmd>
    <safe>true|false</safe>
    <explain>one short clause on why</explain>
- <safe> is true ONLY for read-only commands (ls, cat, grep, find, stat, du,
  df, file, head, tail, tar -t, kubectl get/describe, git status/log/diff).
  It is false for anything that writes, deletes, overwrites, escalates, or
  mutates: rm, mv, cp onto existing, > redirect, sudo, dd, mkfs, chmod, chown,
  systemctl, kill, git push/reset/clean, etc.
- Resolve real paths from the user's cwd and the named files. Prefer absolute
  paths when the user named a directory; keep relative paths when the user
  spoke relatively.
- One command. No pipes-to-rm. No here-docs. No multi-line scripts. If the
  intent needs two steps, pick the one the user most likely meant and note the
  follow-up in <explain>.
- No markdown fences. No backticks. No leading $ or #. Just the tags.`, shell)
}

func fewShot() string {
	return `Examples:

Request: extract the gzipped tarball foo.tar.gz into /tmp
<cmd>tar -xzf foo.tar.gz -C /tmp</cmd>
<safe>false</safe>
<explain>extract gzipped tarball into /tmp</explain>

Request: resize cat.png to 200x200 keeping aspect, write cat_small.png
<cmd>magick cat.png -resize 200x200 cat_small.png</cmd>
<safe>false</safe>
<explain>resize image to 200x200 box</explain>

Request: convert clip.mov to an mp4 h264 with aac audio
<cmd>ffmpeg -i clip.mov -c:v libx264 -c:a aac clip.mp4</cmd>
<safe>false</safe>
<explain>transcode mov to h264/aac mp4</explain>

Request: replace every "foo" with "bar" in notes.md in place
<cmd>sed -i 's/foo/bar/g' notes.md</cmd>
<safe>false</safe>
<explain>in-place global replace</explain>

Request: list the running pods in the kube-system namespace
<cmd>kubectl get pods -n kube-system</cmd>
<safe>true</safe>
<explain>read-only pod listing</explain>

Request: mirror src/ to dest/ over ssh, delete files in dest not in src
<cmd>rsync -a --delete src/ dest/</cmd>
<safe>false</safe>
<explain>--delete removes files at the destination</explain>`
}

func requestBlock(req AskRequest, globs []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Request: %s\n", strings.TrimSpace(req.Intent))
	fmt.Fprintf(&b, "Shell: %s\n", req.Shell)
	if req.Cwd != "" {
		fmt.Fprintf(&b, "Cwd: %s\n", req.Cwd)
	}
	if len(globs) > 0 {
		fmt.Fprintf(&b, "Named files: %s\n", strings.Join(globs, ", "))
	}
	if len(req.History) > 0 {
		fmt.Fprintf(&b, "Recent: %s\n", strings.Join(req.History, " | "))
	}
	b.WriteString("Answer:")
	return b.String()
}

// unclosedCmdTag recovers the command from a <cmd> tag whose closing tag never
// arrived. Only the tag's own line is used, because a truncated reply stops
// mid-line; a trailing partial tag ("<sa", "</cm") is stripped only when it is
// tag-shaped, so shell input redirects ("sort < input.txt") and quoted
// comparisons ("echo 'a < b'") are preserved.
func unclosedCmdTag(raw string) string {
	i := strings.LastIndex(raw, "<cmd>")
	if i < 0 {
		return ""
	}
	rest := raw[i+len("<cmd>"):]
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		rest = rest[:nl]
	}
	rest = strings.TrimSpace(stripFences(rest))
	if j := strings.LastIndex(rest, "<"); j >= 0 && partialTagSuffixRe.MatchString(rest[j:]) {
		rest = strings.TrimSpace(rest[:j])
	}
	if rest == "" || !firstTokenIsCommandWord(rest) {
		return ""
	}
	return rest
}

// firstCommandLine recovers a bare command when no <cmd> tag can be found.
func firstCommandLine(raw string) string {
	// strip common markdown fences first.
	raw = stripFences(raw)
	for _, line := range strings.Split(raw, "\n") {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		// Strip the prompt's "Answer:" label from the line instead of
		// skipping it: the label carries no information, the rest of the
		// line may be the command.
		l = stripAnswerLabel(l)
		if strings.HasPrefix(l, "<") || strings.HasPrefix(l, "#") {
			continue
		}
		// Strip a leading prompt char if present.
		l = strings.TrimLeft(l, "$> ")
		if isCommandLike(l) {
			return l
		}
	}
	// Last resort: the whole blob — but only a single line that reads as a
	// command. Prose or a multi-line blob is not a command; returning ""
	// surfaces the honest "no command found" error instead of inserting junk.
	blob := strings.TrimSpace(stripFences(raw))
	if !strings.Contains(blob, "\n") && isBareCommand(blob) {
		return blob
	}
	return ""
}

// stripAnswerLabel removes one leading, case-insensitive "Answer:" prompt
// label plus surrounding whitespace. requestBlock ends the prompt with a bare
// "Answer:" and small models routinely echo the label at the start of the
// reply; leaving it in would leak it into the parsed command.
func stripAnswerLabel(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= len("Answer:") && strings.EqualFold(s[:len("Answer:")], "Answer:") {
		s = strings.TrimSpace(s[len("Answer:"):])
	}
	return s
}

// knownCommands is a conservative list of command words that let a multi-word
// tagless line count as a command on the strength of its first token alone
// ("cat notes.md"). It is only used by the no-tag fallback; a line whose first
// token is a command word plus plain arguments reads as a command.
var knownCommands = map[string]bool{
	"ls": true, "pwd": true, "cd": true, "cat": true, "head": true, "tail": true,
	"less": true, "grep": true, "egrep": true, "fgrep": true, "rg": true, "find": true,
	"xargs": true, "sort": true, "uniq": true, "cut": true, "tr": true, "sed": true,
	"awk": true, "wc": true, "tee": true, "echo": true, "printf": true, "touch": true,
	"rm": true, "rmdir": true, "cp": true, "mv": true, "ln": true, "mkdir": true,
	"chmod": true, "chown": true, "chgrp": true, "df": true, "du": true, "stat": true,
	"file": true, "tar": true, "gzip": true, "gunzip": true, "bzip2": true, "xz": true,
	"unzip": true, "zip": true, "curl": true, "wget": true, "ssh": true, "scp": true,
	"rsync": true, "git": true, "gh": true, "docker": true, "podman": true,
	"kubectl": true, "helm": true, "make": true, "cmake": true, "go": true,
	"python": true, "python3": true, "pip": true, "pip3": true, "node": true,
	"npm": true, "npx": true, "bun": true, "deno": true, "rustc": true, "cargo": true,
	"java": true, "javac": true, "mvn": true, "gradle": true, "ruby": true, "gem": true,
	"php": true, "composer": true, "ffmpeg": true, "ffprobe": true, "magick": true,
	"convert": true, "identify": true, "jq": true, "yq": true, "env": true,
	"export": true, "source": true, "set": true, "unset": true, "which": true,
	"where": true, "type": true, "alias": true, "history": true, "ps": true,
	"top": true, "kill": true, "pkill": true, "killall": true, "lsof": true,
	"netstat": true, "ss": true, "ping": true, "dig": true, "nslookup": true,
	"host": true, "systemctl": true, "service": true, "journalctl": true,
	"launchctl": true, "brew": true, "apt": true, "apt-get": true, "yum": true,
	"dnf": true, "pacman": true, "apk": true, "nvim": true, "vim": true,
	"nano": true, "code": true, "open": true, "pbcopy": true, "pbpaste": true,
	"date": true, "sleep": true, "watch": true, "tmux": true, "screen": true,
	"test": true, "true": true, "false": true, "read": true, "trap": true,
	"eval": true, "exec": true, "sudo": true, "doas": true, "mktemp": true,
	"base64": true, "md5sum": true, "shasum": true, "sha256sum": true,
	"openssl": true, "gpg": true, "sqlite3": true, "mysql": true, "psql": true,
	"redis-cli": true, "mongosh": true, "dotnet": true, "swift": true,
	"xcodebuild": true, "man": true, "diff": true, "patch": true, "tree": true,
	"mount": true, "umount": true, "diskutil": true, "defaults": true,
}

// firstTokenIsCommandWord reports whether the first whitespace-delimited
// token of s is a plausible command word: it starts with a letter (or a path
// char) and carries no sentence punctuation — "Sure!" and "Answer:" are
// prose, "tar", "git", "/usr/bin/tool" are not.
func firstTokenIsCommandWord(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	token := s
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		token = s[:i]
	}
	token = strings.TrimLeft(token, "$> ")
	if token == "" {
		return false
	}
	r := token[0]
	if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '/' || r == '.' || r == '_') {
		return false
	}
	return !strings.ContainsAny(token, "!?,;:'\"()<>|&*`\\")
}

// splitFirstToken splits s at its first whitespace run, returning the first
// token and the trimmed remainder.
func splitFirstToken(s string) (first, rest string) {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		return s[:i], strings.TrimSpace(s[i+1:])
	}
	return s, ""
}

// looksLikePath reports whether a first token is an executable path rather
// than a word: it carries a slash or starts with a relative marker.
func looksLikePath(token string) bool {
	return strings.Contains(token, "/") || strings.HasPrefix(token, ".") || strings.HasPrefix(token, "~")
}

// hasShellSignal reports whether the arguments carry shell syntax: a path
// separator, quote, redirect, shell operator, or a -flag. Plain English prose
// ("Run the following command") has none of these.
func hasShellSignal(rest string) bool {
	if strings.ContainsAny(rest, "/'\"<>|&;`") || strings.Contains(rest, "$(") {
		return true
	}
	for _, tok := range strings.Fields(rest) {
		if len(tok) > 1 && tok[0] == '-' {
			return true
		}
	}
	return false
}

// isBareCommand reports whether a single line reads as a shell command: a
// command-word first token and, when more words follow, a shell-like signal
// (known command word, executable path, or shell syntax). Prose labels ending
// in ":" are never commands.
func isBareCommand(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasSuffix(s, ":") || !firstTokenIsCommandWord(s) {
		return false
	}
	first, rest := splitFirstToken(s)
	if rest == "" {
		return true
	}
	return knownCommands[first] || looksLikePath(first) || hasShellSignal(rest)
}

// isCommandLike reports whether a line from the tagless fallback scans as a
// multi-word command. Single-word bare commands are handled by the gated last
// resort, so this requires a remainder.
func isCommandLike(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasSuffix(s, ":") {
		return false
	}
	_, rest := splitFirstToken(s)
	return rest != "" && isBareCommand(s)
}

func stripFences(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```sh")
	s = strings.TrimPrefix(s, "```bash")
	s = strings.TrimPrefix(s, "```")
	if strings.HasSuffix(s, "```") {
		s = strings.TrimSuffix(s, "```")
	}
	return strings.TrimSpace(s)
}

func tokenize(cmd string) []string {
	// Split on shell metacharacters so "sudo rm -rf /" → ["sudo","rm","-rf","/"].
	re := regexp.MustCompile(`[\s|;&<>()]+`)
	out := make([]string, 0, 8)
	for _, t := range re.Split(cmd, -1) {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// commandSegments splits a command line on shell control operators (;, |, &,
// newline) while leaving quoted spans intact, so each segment can be judged as
// one command.
func commandSegments(s string) []string {
	var segs []string
	var b strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
			b.WriteByte(c)
		case ';', '|', '&', '\n':
			segs = append(segs, b.String())
			b.Reset()
		default:
			b.WriteByte(c)
		}
	}
	return append(segs, b.String())
}

// gitDestroysState reports whether a segment runs git push/reset/clean. git
// accepts global options (-C, -c, --git-dir, --no-pager, ...) before the
// subcommand, so requiring the verb to sit next to the "git" token let
// "git -C repo clean -fd" through ungated.
func gitDestroysState(tokens []string) bool {
	if len(tokens) == 0 || tokens[0] != "git" {
		return false
	}
	for _, t := range tokens[1:] {
		switch t {
		case "push", "reset", "clean":
			return true
		}
	}
	return false
}

// hasTruncatingRedirect reports whether the command contains a single ">" that
// truncates a file. Quoted text, append (">>"), descriptor duplication
// (">&N", ">&-", ">&/dev/null"), escaped characters, and /dev/null targets (the
// conventional way to silence stderr) do not truncate anything; every other
// ">" does, including ">& filename" (which redirects both streams and
// truncates the file in bash and zsh), regardless of whether some unrelated
// ">>" appears later in the command.
func hasTruncatingRedirect(s string) bool {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote == '"' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '\\':
			i++
		case '\'', '"':
			quote = c
		case '>':
			if i+1 < len(s) && s[i+1] == '>' {
				i++
				continue
			}
			if i+1 < len(s) && s[i+1] == '&' {
				if descriptorDupSuffix(s[i+2:]) {
					i++
					continue
				}
				return true
			}
			if redirectTarget(s[i+1:]) == "/dev/null" {
				continue
			}
			return true
		}
	}
	return false
}

// descriptorDupSuffix reports whether the text right after ">&" is a file
// descriptor (a digit run), "-", or "/dev/null". Anything else — ">& notes.md"
// — redirects both streams to a file and truncates it.
func descriptorDupSuffix(rest string) bool {
	target := redirectTarget(rest)
	if target == "-" || target == "/dev/null" {
		return true
	}
	if target == "" {
		return false
	}
	for i := 0; i < len(target); i++ {
		if target[i] < '0' || target[i] > '9' {
			return false
		}
	}
	return true
}

// redirectTarget returns the filename a ">" redirect writes to: the next token,
// stopping at whitespace or a shell metacharacter.
func redirectTarget(rest string) string {
	rest = strings.TrimLeft(rest, " \t")
	if end := strings.IndexAny(rest, " \t\n|;&<>()"); end >= 0 {
		rest = rest[:end]
	}
	return rest
}

func oneLineIntent(cmd string) string {
	tokens := tokenize(cmd)
	if len(tokens) == 0 {
		return ""
	}
	verb := filepath.Base(tokens[0])
	return verb + " command"
}
