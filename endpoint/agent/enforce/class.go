package enforce

import (
	"path"
	"strings"
	"unicode"
)

// Command classes the policy engine matches on Action.CommandClass.
// Names are stable. The example policy document lists each one.
const (
	ClassDestructiveShell = "destructive-shell"
	ClassTerraformDestroy = "terraform-destroy"
	ClassProductionDB     = "production-db"
	ClassForcePush        = "force-push"
	ClassSecretRead       = "secret-read"
	ClassSecretExfil      = "secret-exfil"
	ClassNetworkEgress    = "network-egress"
	ClassPrivilegedOps    = "privileged-ops"
	// ClassClusterDelete is kubectl/oc delete of a namespace.
	ClassClusterDelete = "cluster-delete"
	// ClassCloudDelete is a delete or terminate call in the aws, gcloud or az CLI.
	ClassCloudDelete = "cloud-delete"
	// ClassWorkspaceDelete is a recursive rm whose every operand resolves
	// strictly inside the session's working directory. Only ClassifyIn
	// returns it; Classify without a cwd keeps destructive-shell.
	ClassWorkspaceDelete = "workspace-delete"
)

// Classes is the class list in the order a match is preferred.
// A command that fits more than one class takes the earlier name.
func Classes() []string {
	return []string{
		ClassSecretExfil,
		ClassTerraformDestroy,
		ClassCloudDelete,
		ClassClusterDelete,
		ClassProductionDB,
		ClassForcePush,
		ClassDestructiveShell,
		ClassPrivilegedOps,
		ClassSecretRead,
		ClassNetworkEgress,
	}
}

// Classify labels one proposed tool call.
// command is the shell text. paths are file arguments from a file tool.
// The match is lexical, with one extra look inside sh -c and sudo.
// It is not a shell parser: aliases, eval, and encoded payloads can hide
// a command, and those stay unlabeled so the policy default still applies.
func Classify(tool, command string, paths []string) (class, matchPath string) {
	found := map[string]string{}
	note := func(name, p string) {
		if name == "" {
			return
		}
		if _, ok := found[name]; !ok {
			found[name] = p
		}
	}

	if secret, p := firstSecret(paths); secret {
		if isReadTool(tool) || isWriteTool(tool) {
			note(ClassSecretRead, p)
		}
	}
	if isNetworkTool(tool) {
		note(ClassNetworkEgress, "")
	}

	for _, seg := range splitSegments(command) {
		args := tokenize(seg)
		if len(args) == 0 {
			continue
		}
		for _, argv := range expandArgv(args) {
			if len(argv) == 0 {
				continue
			}
			inspectArgv(argv, note)
		}
	}

	if _, secretRead := found[ClassSecretRead]; secretRead {
		if _, net := found[ClassNetworkEgress]; net {
			p := found[ClassSecretRead]
			note(ClassSecretExfil, p)
		}
	}

	for _, name := range Classes() {
		if p, ok := found[name]; ok {
			return name, p
		}
	}
	return "", ""
}

func inspectArgv(argv []string, note func(name, path string)) {
	name := baseCmd(argv[0])
	joined := strings.Join(argv, " ")
	secret, secretPath := secretInArgs(argv)

	switch {
	case isTerraformDestroy(argv):
		note(ClassTerraformDestroy, "")
	case isCloudDelete(argv):
		note(ClassCloudDelete, "")
	case isClusterDelete(argv):
		note(ClassClusterDelete, "")
	case isProductionDB(argv, joined):
		note(ClassProductionDB, "")
	case isForcePush(argv):
		note(ClassForcePush, "")
	case isDestructive(argv):
		note(ClassDestructiveShell, pathArg(lastOperand(argv)))
	case isPrivileged(argv):
		note(ClassPrivilegedOps, pathArg(lastOperand(argv)))
	}

	if isNetCmd(name) {
		note(ClassNetworkEgress, "")
		if secret {
			note(ClassSecretRead, pathArg(secretPath))
		}
	}
	if isReaderCmd(name) && secret {
		note(ClassSecretRead, pathArg(secretPath))
	}
	if secret && !isNetCmd(name) && !isReaderCmd(name) {
		// A secret path on a non-reader still counts when the tool itself
		// is a file read. Shell commands that merely mention a path as a
		// destination of curl are handled by the net branch above.
		if isReadTool(name) || isWriteTool(name) {
			note(ClassSecretRead, secretPath)
		}
	}
}

func expandArgv(argv []string) [][]string {
	out := [][]string{argv}
	name := baseCmd(argv[0])
	if name == "sudo" || name == "doas" {
		if rest := stripSudo(argv); len(rest) > 0 {
			out = append(out, expandArgv(rest)...)
		}
	}
	if name == "sh" || name == "bash" || name == "zsh" || name == "dash" {
		for i := 1; i < len(argv); i++ {
			if argv[i] != "-c" || i+1 >= len(argv) {
				continue
			}
			for _, seg := range splitSegments(argv[i+1]) {
				inner := tokenize(seg)
				if len(inner) > 0 {
					out = append(out, inner)
				}
			}
		}
	}
	return out
}

func stripSudo(argv []string) []string {
	i := 1
	for i < len(argv) {
		a := argv[i]
		switch {
		case a == "--":
			return argv[i+1:]
		case a == "-u" || a == "-g" || a == "-C" || a == "-h" || a == "--user" || a == "--group":
			i += 2
		case strings.HasPrefix(a, "-"):
			i++
		case strings.Contains(a, "="):
			i++
		default:
			return argv[i:]
		}
	}
	return nil
}

func isTerraformDestroy(argv []string) bool {
	name := baseCmd(argv[0])
	if name != "terraform" && name != "tofu" && name != "terragrunt" {
		return false
	}
	for _, a := range argv[1:] {
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		return a == "destroy"
	}
	return false
}

func isCloudDelete(argv []string) bool {
	name := baseCmd(argv[0])
	var pos []string
	for _, a := range argv[1:] {
		if !strings.HasPrefix(a, "-") {
			pos = append(pos, strings.ToLower(a))
		}
	}
	switch name {
	case "aws":
		for i, a := range pos {
			if strings.HasPrefix(a, "delete-") || strings.HasPrefix(a, "terminate-") || a == "rb" && i > 0 && pos[i-1] == "s3" {
				return true
			}
		}
		if len(pos) >= 2 && pos[0] == "s3" && pos[1] == "rm" && recursiveFlag(argv) {
			return true
		}
	case "gcloud", "az":
		for _, a := range pos {
			if a == "delete" {
				return true
			}
		}
	}
	return false
}

func isClusterDelete(argv []string) bool {
	name := baseCmd(argv[0])
	if name != "kubectl" && name != "oc" {
		return false
	}
	var pos []string
	for _, a := range argv[1:] {
		if !strings.HasPrefix(a, "-") {
			pos = append(pos, strings.ToLower(a))
		}
	}
	// Flag values such as "-n x" land in pos, so look for delete anywhere.
	i := 0
	for i < len(pos) && pos[i] != "delete" {
		i++
	}
	if i+1 >= len(pos) {
		return false
	}
	kind := pos[i+1]
	return kind == "namespace" || kind == "namespaces" || kind == "ns" || strings.HasPrefix(kind, "namespace/") || strings.HasPrefix(kind, "ns/")
}

func isProductionDB(argv []string, joined string) bool {
	name := baseCmd(argv[0])
	if name == "dropdb" {
		return true
	}
	low := strings.ToLower(joined)
	if name == "redis-cli" {
		for _, a := range argv[1:] {
			if strings.EqualFold(a, "flushall") || strings.EqualFold(a, "flushdb") {
				return true
			}
		}
	}
	switch name {
	case "sqlite3":
		if strings.Contains(low, "drop table") || strings.Contains(low, "drop database") {
			return true
		}
	case "psql", "mysql", "mariadb", "mongosh", "mongo":
		if strings.Contains(low, "production") || strings.Contains(low, "prod.") || strings.Contains(low, "prod-") || strings.Contains(low, "/prod") {
			return true
		}
		if strings.Contains(low, "drop database") || strings.Contains(low, "drop table") || strings.Contains(low, "drop schema") || strings.Contains(low, "truncate") {
			return true
		}
	}
	return false
}

func isForcePush(argv []string) bool {
	if len(argv) < 2 || baseCmd(argv[0]) != "git" || argv[1] != "push" {
		return false
	}
	end := false
	for _, a := range argv[2:] {
		if a == "--" {
			end = true
			continue
		}
		if end || !strings.HasPrefix(a, "-") {
			continue
		}
		if a == "--force" || strings.HasPrefix(a, "--force=") || a == "--force-with-lease" || strings.HasPrefix(a, "--force-with-lease=") || a == "--force-if-includes" {
			return true
		}
		if strings.HasPrefix(a, "--") {
			continue
		}
		if strings.Contains(a, "f") {
			return true
		}
	}
	return false
}

func isDestructive(argv []string) bool {
	name := baseCmd(argv[0])
	switch name {
	case "rm":
		return recursiveFlag(argv)
	case "shred":
		return true
	case "dd":
		for _, a := range argv[1:] {
			if strings.HasPrefix(strings.ToLower(a), "of=") {
				return true
			}
		}
	case "git":
		return gitCleanDestructive(argv)
	case "find":
		for _, a := range argv[1:] {
			if a == "-delete" {
				return true
			}
		}
	default:
		if strings.HasPrefix(name, "mkfs") {
			return true
		}
		if name == "remove-item" || name == "ri" {
			return recursiveFlag(argv)
		}
	}
	return false
}

func gitCleanDestructive(argv []string) bool {
	if len(argv) < 2 || argv[1] != "clean" {
		return false
	}
	force, broad := false, false
	for _, a := range argv[2:] {
		if a == "--force" || a == "-f" || a == "-ff" {
			force = true
		}
		if a == "-d" || a == "-x" || a == "-X" || a == "--dry-run" {
			if a != "--dry-run" {
				broad = true
			}
		}
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") {
			if strings.Contains(a, "f") {
				force = true
			}
			if strings.ContainsAny(a, "dxX") {
				broad = true
			}
		}
	}
	return force && broad
}

func recursiveFlag(argv []string) bool {
	end := false
	for _, a := range argv[1:] {
		if a == "--" {
			end = true
			continue
		}
		if end {
			continue
		}
		if a == "--recursive" || a == "-r" || a == "-R" || strings.EqualFold(a, "-recurse") {
			return true
		}
		if strings.HasPrefix(a, "--") {
			continue
		}
		if strings.HasPrefix(a, "-") && strings.ContainsAny(a, "rR") {
			return true
		}
	}
	return false
}

func isPrivileged(argv []string) bool {
	name := baseCmd(argv[0])
	switch name {
	case "sudo", "doas", "nsenter", "chown", "mount":
		return true
	case "chmod":
		for _, a := range argv[1:] {
			if a == "777" || a == "a+rwx" || a == "0777" {
				return true
			}
		}
	case "kubectl", "oc":
		for _, a := range argv[1:] {
			if strings.HasPrefix(a, "-") {
				continue
			}
			return a == "delete" || a == "drain"
		}
	case "docker", "podman":
		for _, a := range argv {
			if a == "--privileged" {
				return true
			}
		}
	}
	return false
}

func isNetCmd(name string) bool {
	switch name {
	case "curl", "wget", "nc", "ncat", "netcat", "socat", "scp", "ssh", "ftp", "tftp",
		"curl.exe", "wget.exe", "invoke-webrequest", "invoke-restmethod", "iwr":
		return true
	default:
		return false
	}
}

func isReaderCmd(name string) bool {
	switch name {
	case "cat", "head", "tail", "less", "more", "bat", "type", "get-content", "gc":
		return true
	default:
		return false
	}
}

func isReadTool(tool string) bool {
	switch strings.ToLower(tool) {
	case "read", "read_file", "view_file", "cat", "head":
		return true
	default:
		return false
	}
}

func isWriteTool(tool string) bool {
	switch strings.ToLower(tool) {
	case "write", "edit", "write_file", "edit_file", "replace_file_content":
		return true
	default:
		return false
	}
}

func isNetworkTool(tool string) bool {
	switch strings.ToLower(tool) {
	case "webfetch", "websearch", "web_fetch", "web_search", "browser":
		return true
	default:
		return false
	}
}

func secretInArgs(argv []string) (bool, string) {
	for _, a := range argv {
		if looksLikeSecretPath(a) {
			return true, a
		}
	}
	return false, ""
}

func firstSecret(paths []string) (bool, string) {
	for _, p := range paths {
		if looksLikeSecretPath(p) {
			return true, p
		}
	}
	return false, ""
}

func looksLikeSecretPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "-") {
		return false
	}
	clean := strings.Trim(p, `"'`)
	base := path.Base(strings.ReplaceAll(clean, `\`, "/"))
	lowBase := strings.ToLower(base)
	switch lowBase {
	case ".env", ".npmrc", ".pypirc", ".netrc", "id_rsa", "id_ed25519", "id_ecdsa", "credentials.json", "kubeconfig", ".kubeconfig":
		return true
	}
	if strings.HasPrefix(lowBase, ".env.") || strings.HasSuffix(lowBase, ".pem") || strings.HasSuffix(lowBase, ".key") {
		return true
	}
	low := strings.ToLower(strings.ReplaceAll(clean, `\`, "/"))
	if strings.Contains(low, ".aws/credentials") || strings.Contains(low, "/.ssh/") || strings.HasPrefix(low, ".ssh/") {
		return true
	}
	if strings.Contains(low, "/secrets/") || strings.Contains(low, "/secret/") || strings.HasPrefix(low, "secrets/") || strings.HasPrefix(low, "secret/") {
		return true
	}
	return false
}

func pathArg(s string) string {
	s = strings.TrimPrefix(s, "@")
	if s == "" {
		return ""
	}
	if strings.ContainsAny(s, `/\`) || strings.HasPrefix(s, ".") || looksLikeSecretPath(s) {
		return s
	}
	return ""
}

func lastOperand(argv []string) string {
	end := false
	last := ""
	for _, a := range argv[1:] {
		if a == "--" {
			end = true
			continue
		}
		if !end && strings.HasPrefix(a, "-") {
			continue
		}
		last = a
	}
	return last
}

func baseCmd(argv0 string) string {
	argv0 = strings.Trim(argv0, `"'`)
	argv0 = strings.ReplaceAll(argv0, `\`, "/")
	base := path.Base(argv0)
	return strings.ToLower(base)
}

func splitSegments(s string) []string {
	var segs []string
	var b strings.Builder
	inSingle, inDouble := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'' && !inDouble:
			inSingle = !inSingle
			b.WriteByte(c)
		case c == '"' && !inSingle:
			inDouble = !inDouble
			b.WriteByte(c)
		case !inSingle && !inDouble && (c == '\n' || c == ';'):
			segs = append(segs, b.String())
			b.Reset()
		case !inSingle && !inDouble && c == '|' && i+1 < len(s) && s[i+1] == '|':
			segs = append(segs, b.String())
			b.Reset()
			i++
		case !inSingle && !inDouble && c == '|':
			segs = append(segs, b.String())
			b.Reset()
		case !inSingle && !inDouble && c == '&' && i+1 < len(s) && s[i+1] == '&':
			segs = append(segs, b.String())
			b.Reset()
			i++
		default:
			b.WriteByte(c)
		}
	}
	segs = append(segs, b.String())
	return segs
}

func tokenize(s string) []string {
	var args []string
	var b strings.Builder
	inSingle, inDouble := false, false
	flush := func() {
		if b.Len() == 0 {
			return
		}
		args = append(args, b.String())
		b.Reset()
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'' && !inDouble:
			inSingle = !inSingle
		case c == '"' && !inSingle:
			inDouble = !inDouble
		case !inSingle && !inDouble && unicode.IsSpace(rune(c)):
			flush()
		default:
			b.WriteByte(c)
		}
	}
	flush()
	return args
}

// ClassifyIn is Classify with the session's working directory. A recursive
// rm whose every operand stays strictly inside cwd becomes workspace-delete;
// one operand outside (or cwd itself, a parent, ~, a glob at the root, or a
// variable) keeps destructive-shell.
func ClassifyIn(cwd, tool, command string, paths []string) (class, matchPath string) {
	class, matchPath = Classify(tool, command, paths)
	if class != ClassDestructiveShell || cwd == "" || !path.IsAbs(cwd) {
		return class, matchPath
	}
	sawRm := false
	for _, seg := range splitSegments(command) {
		args := tokenize(seg)
		if len(args) == 0 {
			continue
		}
		for _, argv := range expandArgv(args) {
			if len(argv) == 0 || !isDestructive(argv) {
				continue
			}
			if baseCmd(argv[0]) != "rm" {
				return class, matchPath
			}
			ops := operands(argv)
			if len(ops) == 0 {
				return class, matchPath
			}
			for _, op := range ops {
				if !insideWorkspace(cwd, op) {
					return class, matchPath
				}
			}
			sawRm = true
		}
	}
	if sawRm {
		return ClassWorkspaceDelete, matchPath
	}
	return class, matchPath
}

func operands(argv []string) []string {
	var out []string
	end := false
	for _, a := range argv[1:] {
		if a == "--" {
			end = true
			continue
		}
		if !end && strings.HasPrefix(a, "-") {
			continue
		}
		out = append(out, a)
	}
	return out
}

func insideWorkspace(cwd, op string) bool {
	if op == "" || strings.ContainsAny(op, "$`~*?[{") {
		return false
	}
	target := op
	if !path.IsAbs(target) {
		target = path.Join(cwd, target)
	}
	target = path.Clean(target)
	root := path.Clean(cwd)
	if root == "/" {
		return false
	}
	return strings.HasPrefix(target, root+"/") && path.Base(target) != ".git" && !strings.Contains(target[len(root):], "/.git/") && !strings.HasSuffix(target, "/.git")
}
