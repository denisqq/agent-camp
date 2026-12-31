package campcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/installer/connection"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/installer/setup"
	"github.com/spf13/cobra"
)

type connectOptions struct {
	Server, Profile, Name, AgentName                    string
	PrintOnly, Project, InviteStdin, ResetPending, JSON bool
}

const maxInvitationLine = 202 // 200 bytes plus CRLF.

func readInvitation(input io.Reader) (string, error) {
	if f, ok := input.(*os.File); ok {
		info, err := f.Stat()
		if err != nil {
			return "", fmt.Errorf("could not inspect invitation input")
		}
		if term.IsTerminal(f.Fd()) || info.Mode()&os.ModeCharDevice != 0 {
			return readInvitationTerminal(f)
		}
	}
	return readInvitationStream(input)
}

func readInvitationTerminal(input io.Reader) (string, error) {
	// Read a canonical terminal line in one call. A second read after Ctrl+D
	// could consume the next command. The acceptance limit remains 202 bytes.
	var buf [4096]byte
	n, err := input.Read(buf[:])
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("could not read invitation code")
	}
	return validateInvitationLine(buf[:n], true)
}

func readInvitationStream(input io.Reader) (string, error) {
	var buf [maxInvitationLine]byte
	used := 0
	for used < len(buf) {
		n, err := input.Read(buf[used:])
		if (err != nil && err != io.EOF) || (n == 0 && err == nil) {
			return "", fmt.Errorf("could not read invitation code")
		}
		if i := bytes.IndexByte(buf[used:used+n], '\n'); i >= 0 {
			used += i + 1
			break
		}
		used += n
		if err == io.EOF {
			break
		}
	}
	return validateInvitationLine(buf[:used], false)
}

func validateInvitationLine(raw []byte, terminal bool) (string, error) {
	// Reaching the limit without LF is not evidence that the sender finished.
	if len(raw) > maxInvitationLine || (len(raw) == maxInvitationLine && raw[len(raw)-1] != '\n') {
		return "", fmt.Errorf("invitation line is too long")
	}
	if terminal && len(raw) > 0 && bytes.IndexByte(raw, '\n') != len(raw)-1 {
		return "", fmt.Errorf("invitation line is incomplete or ambiguous (expected one newline)")
	}
	code := strings.TrimSpace(string(raw))
	if code == "" || len(code) > 200 || len(strings.Fields(code)) != 1 {
		return "", fmt.Errorf("a single invitation code is required")
	}
	return code, nil
}
func establishConnection(ctx context.Context, in io.Reader, out io.Writer, o connection.Options, readStdin, noPrompt bool) (profiles.Profile, error) {
	if readStdin {
		code, err := readInvitation(in)
		if err != nil {
			return profiles.Profile{}, err
		}
		o.Invitation = code
	}
	p, err := connection.Connect(ctx, o)
	if !errors.Is(err, connection.ErrInvitationRequired) {
		return p, err
	}
	if readStdin {
		return p, fmt.Errorf("invitation was rejected; request a valid code")
	}
	input, ok := in.(*os.File)
	if noPrompt || !ok {
		return p, fmt.Errorf("this Camp requires an invitation; use --invite-stdin")
	}
	info, statErr := input.Stat()
	if statErr != nil || info.Mode()&os.ModeCharDevice == 0 {
		return p, fmt.Errorf("this Camp requires an invitation; use --invite-stdin")
	}
	fmt.Fprint(out, "Invitation code: ")
	code, err := readInvitation(in)
	if err != nil {
		return p, err
	}
	o.Invitation = code
	return connection.Connect(ctx, o)
}
func connectConfigured(cmd *cobra.Command, args []string, o connectOptions) error {
	if o.PrintOnly && (o.InviteStdin || o.ResetPending) {
		return fmt.Errorf("--print cannot be combined with invitation or pending-state changes")
	}
	keys, err := parseConnectClients(args)
	if err != nil {
		return err
	}
	launcher, err := absoluteLauncher()
	if err != nil {
		return err
	}
	scope := clients.Scope{Project: o.Project}
	if o.Project {
		scope.Root, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	name := o.Name
	if name == "" {
		name = "agent-camp"
	}
	p, err := connection.Resolve(o.Server, o.Profile, "", false)
	if err != nil {
		if !o.PrintOnly || !errors.Is(err, os.ErrNotExist) || o.Server != "" {
			return err
		}
		// Offline preview may render a not-yet-established default connection.
		server := o.Server
		if server == "" {
			server = "http://127.0.0.1:8090"
		}
		profile := o.Profile
		if profile == "" {
			profile = "local"
		}
		p = profiles.Profile{Name: profile, ServerURL: server}
	}
	if p.Launcher != "" && p.Launcher != launcher && len(keys) > 0 {
		if err := scope.RememberLauncher(p.Name); err != nil {
			return err
		}
	}
	p.Launcher = launcher
	if err = preflightConnections(keys, p, scope, name); err != nil {
		return err
	}
	if o.PrintOnly {
		_, err = installConnections(cmd.OutOrStdout(), keys, p, scope, name, true)
		return err
	}
	// Only the two setup commands define this flag. Plain connect may prompt.
	noPrompt := false
	if cmd.Flags().Lookup("non-interactive") != nil {
		noPrompt, err = cmd.Flags().GetBool("non-interactive")
		if err != nil {
			return err
		}
	}
	p, err = establishConnection(cmd.Context(), cmd.InOrStdin(), cmd.ErrOrStderr(), connection.Options{Server: o.Server, Profile: o.Profile, AgentName: o.AgentName, Launcher: launcher, Client: connectionClientType(keys), ResetPending: o.ResetPending}, o.InviteStdin, noPrompt)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if o.JSON {
		out = cmd.ErrOrStderr()
	}
	completed, err := installConnections(out, keys, p, scope, name, false)
	if o.JSON {
		result := setup.Result{Server: p.ServerURL, Profile: p.Name, Workspace: p.Workspace, UserID: p.UserID, AgentID: p.AgentID, Clients: completed}
		if err != nil {
			result.Pending = keys[len(completed):]
		}
		if encodeErr := json.NewEncoder(cmd.OutOrStdout()).Encode(result); encodeErr != nil {
			return encodeErr
		}
	}
	if err == nil && !o.JSON {
		fmt.Fprintf(out, "Camp profile %q connected to %s; server access verified.\n", p.Name, p.ServerURL)
		fmt.Fprintln(out, "Client integration is pending reload: start a new session in each configured client to load Camp.")
		fmt.Fprintf(out, "Check connectivity with camp doctor --profile %q. In the new client session, call map() to verify Camp tools.\n", p.Name)
	}
	return err
}

// connectionClientType reports the client type recorded with the device
// identity: the first client the operator asked to connect. Later clients
// on the same device do not change the recorded type, and a connection
// without clients records nothing.
func connectionClientType(keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}
