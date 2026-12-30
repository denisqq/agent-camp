package clients

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/denisqq/agent-camp/camp-cli/guide"
	"github.com/denisqq/agent-camp/installer/profiles"
	"go.yaml.in/yaml/v3"
)

// maxLauncherBytes bounds the bytes read from a launcher for the content
// proof; a larger file, or one that grows past the cap while being read,
// simply fails the proof.
const maxLauncherBytes = 64 << 20

// entryShape states what Camp may have written into a client's MCP entry.
type entryShape struct {
	allowed       []string // keys Camp writes
	typeValue     string   // the "type" value Camp writes, or "" when Camp writes none
	commandArray  bool     // command is [launcher, "bridge", "--profile", name]
	disabledKey   string   // documented flag that disables the server, "" when none is documented
	disabledValue any      // the flag value that means disabled
	enableHint    string   // how the user enables the server again
}

func clineEntryShape() entryShape {
	return entryShape{allowed: []string{"command", "args", "disabled"}, disabledKey: "disabled", disabledValue: true, enableHint: "remove the disabled key from this entry, then reconnect"}
}

func genericEntryShape() entryShape {
	return entryShape{allowed: []string{"type", "command", "args"}, typeValue: "stdio"}
}

func codexEntryShape() entryShape {
	return entryShape{
		allowed:    []string{"command", "args", "env_vars"},
		enableHint: "remove `enabled = false` from the table in config.toml, then reconnect",
	}
}

func hermesEntryShape() entryShape {
	return entryShape{allowed: []string{"command", "args"}}
}

func nativeEntryShape(client Client) entryShape {
	switch client.Key {
	case "zcode":
		return entryShape{allowed: []string{"command", "args", "enabled"}, disabledKey: "enabled", disabledValue: false, enableHint: "remove the enabled key from the Camp entry in ~/.zcode/cli/config.json, then reconnect"}
	case "gemini", "windsurf":
		return entryShape{allowed: []string{"command", "args"}}
	case "opencode":
		// Upstream v1 docs (anomalyco/opencode, tag v1, mcp-servers.mdx):
		// "You can also disable a server by setting `enabled` to `false`."
		return entryShape{allowed: []string{"type", "command", "enabled"}, typeValue: "local", commandArray: true, disabledKey: "enabled", disabledValue: false, enableHint: "remove the enabled key from the entry in opencode.jsonc, then reconnect"}
	case "opencode-v2":
		// opencode.ai/docs/mcp-servers: "Use `disabled`, not an `enabled`
		// field, to keep one configured without connecting it."
		return entryShape{allowed: []string{"type", "command", "disabled"}, typeValue: "local", commandArray: true, disabledKey: "disabled", disabledValue: true, enableHint: "remove the disabled key from the entry in opencode.jsonc, then reconnect"}
	}
	return entryShape{}
}

// ownership records why an existing entry under Camp's name was accepted as
// Camp's own.
type ownership struct {
	Proof    string // "same launcher", "registered launcher" or "same program"
	Profile  string // the profile named by the existing arguments
	Disabled bool
	// DisabledComment is the user's inline comment on a preserved disabled line.
	DisabledComment string
}

func foreignServerError(name string) error {
	return fmt.Errorf("MCP server %q already exists with a different definition; remove or rename it before connecting Camp (existing entry left untouched)", name)
}

// campOwnedEntry decides whether an existing entry under Camp's name is
// Camp's own (R9): Camp's key shape, Camp's bridge arguments, and a command
// proven to be a Camp launcher. The proof is always about the existing
// entry's command; anything unprovable is foreign.
func campOwnedEntry(name string, entry any, shape entryShape, profile profiles.Profile, launchers []string) (ownership, error) {
	var info ownership
	obj, ok := entry.(map[string]any)
	if !ok {
		return info, foreignServerError(name)
	}
	command, haveCommand := "", false
	haveArgs := false
	for key, value := range obj {
		switch key {
		case "type":
			if shape.typeValue == "" || value != shape.typeValue {
				return info, foreignServerError(name)
			}
		case "command":
			if shape.commandArray {
				items, ok := value.([]any)
				if !ok || len(items) != 4 {
					return info, foreignServerError(name)
				}
				cmd, _ := items[0].(string)
				profileName, _ := items[3].(string)
				if cmd == "" || items[1] != "bridge" || items[2] != "--profile" || profileName == "" {
					return info, foreignServerError(name)
				}
				command, haveCommand, haveArgs, info.Profile = cmd, true, true, profileName
				continue
			}
			cmd, ok := value.(string)
			if !ok || cmd == "" {
				return info, foreignServerError(name)
			}
			command, haveCommand = cmd, true
		case "args":
			if shape.commandArray || !bridgeArgsList(value) {
				return info, foreignServerError(name)
			}
			haveArgs = true
			info.Profile, _ = value.([]any)[2].(string)
		case shape.disabledKey:
			// Only the documented disabled value is Camp's to keep; any other
			// value of the flag is a setting Camp never wrote.
			if shape.disabledKey == "" || value != shape.disabledValue {
				return info, foreignServerError(name)
			}
			info.Disabled = true
		default:
			return info, foreignServerError(name)
		}
	}
	if !haveCommand || !haveArgs {
		return info, foreignServerError(name)
	}
	proof, ok := commandProof(command, profile, launchers)
	if !ok {
		return info, unprovenCampEntryError("", name, command)
	}
	info.Proof = proof
	return info, nil
}

// unprovenCampEntryError names an entry that carries Camp's shape and bridge
// arguments but a command Camp cannot vouch for — typically Camp's own
// earlier launcher after an upgrade moved it to a new path. where names the
// file for clients whose users look for it (Codex: " in config.toml").
func unprovenCampEntryError(where, name, command string) error {
	return fmt.Errorf("MCP server %q already exists%s and looks like Camp's earlier entry (command %q is not a known Camp launcher); if it is Camp's, remove it and connect again, otherwise rename it (existing entry left untouched)", name, where, command)
}

// carryDisabled puts the documented disabled flag back onto the rewritten
// entry when the existing own entry carried it (R13).
func carryDisabled(entry map[string]any, shape entryShape, info ownership) map[string]any {
	if info.Disabled && shape.disabledKey != "" {
		entry[shape.disabledKey] = shape.disabledValue
	}
	return entry
}

// ownershipNote reports what a reconnect changed (R12).
func ownershipNote(info ownership, shape entryShape, profile profiles.Profile) string {
	var parts []string
	if info.Profile != "" && info.Profile != profile.Name {
		parts = append(parts, fmt.Sprintf("Replaced the Camp entry that pointed at profile %q.", info.Profile))
	}
	if info.Proof != "" && info.Proof != "same launcher" {
		parts = append(parts, "Updated the launcher path.")
	}
	if info.Disabled && shape.enableHint != "" {
		parts = append(parts, "Kept the Camp server disabled; "+shape.enableHint+".")
	}
	return strings.Join(parts, " ")
}

// registeredLaunchers lists the launcher paths of the saved Camp profiles.
// Only profile metadata is read; a profile whose credential reference points
// at nothing still proves its launcher, and an unreadable profile proves
// nothing and is skipped.
func registeredLaunchers() ([]string, error) {
	store := profiles.Store{Dir: profiles.DefaultDir()}
	names, err := store.List()
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range names {
		saved, err := store.Load(name)
		if err != nil || !filepath.IsAbs(saved.Launcher) {
			continue
		}
		out = append(out, saved.Launcher)
	}
	return out, nil
}

// commandProof proves that an existing entry's command is a Camp launcher:
// the launcher of the profile being installed (P1), the launcher of any saved
// profile (P2), or a regular file with the same contents as the current
// launcher (P3). Nothing is executed; relative paths prove nothing.
func commandProof(command string, profile profiles.Profile, launchers []string) (string, bool) {
	if !filepath.IsAbs(command) || !plainComponents(command) {
		return "", false
	}
	if samePath(command, profile.Launcher) {
		return "same launcher", true
	}
	for _, launcher := range launchers {
		if samePath(command, launcher) {
			return "registered launcher", true
		}
	}
	if sameProgram(command, profile.Launcher) {
		return "same program", true
	}
	return "", false
}

// canonicalPath returns the path the OS would interpret for p with every
// existing component resolved and the final component left unresolved, so
// the stat check and the comparison always refer to the same file. Relative
// paths, "." or ".." components (which Clean would collapse differently from
// the OS) and components that cannot be resolved prove nothing; a path whose
// final components do not exist yet keeps its recorded form (the absent
// registered launcher policy).
func canonicalPath(path string) (string, bool) {
	if !filepath.IsAbs(path) {
		return "", false
	}
	// A path that ends in a separator names a directory, not a file; dropping
	// the separator would turn it into a launcher path.
	if os.IsPathSeparator(path[len(path)-1]) {
		return "", false
	}
	if !plainComponents(path) {
		return "", false
	}
	ancestor := filepath.Dir(path)
	var missing []string
	for {
		_, err := os.Lstat(ancestor)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return "", false
		}
		missing = append([]string{filepath.Base(ancestor)}, missing...)
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return "", false
		}
		ancestor = parent
	}
	resolved, err := filepath.EvalSymlinks(ancestor)
	if err != nil {
		return "", false
	}
	parts := append([]string{resolved}, missing...)
	return filepath.Join(append(parts, filepath.Base(path))...), true
}

// plainComponents reports whether path has no "." or ".." components: Camp
// writes plain absolute paths, and Clean would collapse such components
// differently from the OS.
func plainComponents(path string) bool {
	for i, part := range strings.Split(path, string(filepath.Separator)) {
		// The leading empty component of a rooted Unix path is the root.
		if part == "" && i == 0 && strings.HasPrefix(path, string(filepath.Separator)) {
			continue
		}
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// samePath reports whether two paths name the same interpreted path: both
// are canonicalized first, each must be a regular file or absent, and only
// then are they compared (spec 7.2 P1/P2).
func samePath(a, b string) bool {
	ca, ok := canonicalPath(a)
	if !ok {
		return false
	}
	cb, ok := canonicalPath(b)
	if !ok {
		return false
	}
	if !regularOrAbsent(ca) || !regularOrAbsent(cb) {
		return false
	}
	return ca == cb
}

// regularOrAbsent reports whether path is a regular file or does not exist;
// any other existing type (directory, symlink, device) or an unresolved stat
// is false.
func regularOrAbsent(path string) bool {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return true
	}
	return err == nil && info.Mode().IsRegular()
}

// sameProgram reports whether two paths name regular files with equal
// contents (spec 7.2 P3): only opened regular descriptors are hashed with
// SHA-256, at most maxLauncherBytes+1 bytes each, and only after the opened
// descriptor is confirmed to be the file that was checked; nothing is
// executed, and a FIFO, a device, a symlink, a swapped file or a file that
// grows past the cap fails closed instead of being consumed.
func sameProgram(a, b string) bool {
	fa, ok := openBoundedRegular(a)
	if !ok {
		return false
	}
	defer fa.Close()
	fb, ok := openBoundedRegular(b)
	if !ok {
		return false
	}
	defer fb.Close()
	da, ok := digestBounded(fa)
	if !ok {
		return false
	}
	db, ok := digestBounded(fb)
	if !ok {
		return false
	}
	return bytes.Equal(da, db)
}

func openBoundedRegular(path string) (*os.File, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	f, err := openNonBlocking(path)
	if err != nil {
		return nil, false
	}
	opened, err := f.Stat()
	// The descriptor must be the regular file that was checked: a swap
	// between the check and the open leaves no proof.
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) || opened.Size() > maxLauncherBytes {
		f.Close()
		return nil, false
	}
	return f, true
}

// digestBounded streams at most maxLauncherBytes+1 bytes of the opened
// regular descriptor into SHA-256; a file that grows past the cap while it is
// read yields no digest.
func digestBounded(f *os.File) ([]byte, bool) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, false
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, maxLauncherBytes+1))
	if err != nil || n > maxLauncherBytes {
		return nil, false
	}
	return hash.Sum(nil), true
}

// bridgeArgsList accepts ["bridge", "--profile", "<profile>"] as decoded from JSON.
func bridgeArgsList(value any) bool {
	items, ok := value.([]any)
	if !ok || len(items) != 3 {
		return false
	}
	bridge, ok := items[0].(string)
	if !ok || bridge != "bridge" {
		return false
	}
	flag, ok := items[1].(string)
	if !ok || flag != "--profile" {
		return false
	}
	profile, ok := items[2].(string)
	return ok && profile != ""
}

func campOwnedSkill(body []byte) bool {
	// Older Camp skills use the same frontmatter name and opening heading.
	// A user's skill can quote both in an example later in the file.
	text := strings.ReplaceAll(string(body), "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return false
	}
	header, content, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return false
	}
	var meta struct{ Name string }
	if err := yaml.Unmarshal([]byte(header), &meta); err != nil || meta.Name != guide.Name {
		return false
	}
	heading, _, _ := strings.Cut(strings.TrimLeft(content, "\n"), "\n")
	return heading == "# Working with the shared workspace (agent-camp)"
}
