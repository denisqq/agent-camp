package campcli

import (
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/installer/workspace"
	"github.com/spf13/cobra"
)

type workspaceExit struct{ code int }

func (e workspaceExit) Error() string { return "workspace request failed" }
func workspaceOutput(cmd *cobra.Command, v any, err error) error {
	if err == nil {
		return json.NewEncoder(cmd.OutOrStdout()).Encode(v)
	}
	code := 2
	status := "failed"
	kind := "invalid"
	msg := workspace.ErrInvalid.Error()
	switch {
	case errors.Is(err, workspace.ErrReviewRejected):
		kind = "review_rejected"
		msg = err.Error()
	case errors.Is(err, workspace.ErrDenied):
		code = 3
		status = "denied"
		kind = "denied"
		msg = workspace.ErrDenied.Error()
	case errors.Is(err, workspace.ErrUnavailable):
		code = 4
		status = "unsaved"
		kind = "unavailable"
		msg = workspace.ErrUnavailable.Error()
	case errors.Is(err, workspace.ErrConflict):
		code = 5
		kind = "conflict"
		msg = workspace.ErrConflict.Error()
	}
	if v == nil {
		v = workspace.Result{SchemaVersion: 1, Status: status, ErrorCode: kind, Message: msg}
	}
	if e := json.NewEncoder(cmd.OutOrStdout()).Encode(v); e != nil {
		return e
	}
	return workspaceExit{code}
}

// Check for a nil page before converting it to any. A typed nil map would
// otherwise bypass the error result in workspaceOutput and encode as null.
func workspacePageOutput(cmd *cobra.Command, page map[string]any, err error) error {
	if err != nil && page == nil {
		return workspaceOutput(cmd, nil, err)
	}
	return workspaceOutput(cmd, page, err)
}

func workspaceCmd() *cobra.Command {
	var repo, profile, space, p, document, revision, cursor, file, rootID, rootPath, serverID, repoID, expectedServer string
	var line, offset, limit int
	var asJSON, apply bool
	root := &cobra.Command{Use: "workspace", Short: "Opt-in workspace access for native integrations"}
	for _, name := range []string{"bootstrap", "check", "configure", "map", "read", "activity", "checkpoint"} {
		c := &cobra.Command{Use: name, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
			if !asJSON {
				return workspaceOutput(cmd, nil, workspace.ErrInvalid)
			}
			if cmd.Name() == "bootstrap" {
				b, err := workspace.LoadBinding(repo)
				if err != nil {
					return workspaceOutput(cmd, nil, err)
				}
				if !b.Enabled {
					return workspaceOutput(cmd, workspace.Result{SchemaVersion: 1, Status: "disabled"}, nil)
				}
				l, err := workspace.LoadLocal(b)
				if err != nil {
					return workspaceOutput(cmd, nil, err)
				}
				return workspaceOutput(cmd, map[string]any{"schema_version": 1, "status": "configured", "binding": b, "profile": l.Profile, "launcher": l.Launcher, "capabilities": []string{"map", "read", "checkpoint-v1"}}, nil)
			}
			if cmd.Name() == "checkpoint" {
				b, err := workspace.LoadBinding(repo)
				if err != nil {
					return workspaceOutput(cmd, nil, err)
				}
				if !b.Enabled {
					return workspaceOutput(cmd, workspace.Result{SchemaVersion: 1, Status: "disabled"}, nil)
				}
				l, err := workspace.LoadLocal(b)
				if err != nil {
					return workspaceOutput(cmd, nil, err)
				}
				var reader io.Reader = cmd.InOrStdin()
				var f *os.File
				if file != "-" {
					f, err = os.Open(file)
					if err != nil {
						return workspaceOutput(cmd, nil, workspace.ErrInvalid)
					}
					defer f.Close()
					reader = f
				}
				data, err := io.ReadAll(io.LimitReader(reader, workspace.MaxCheckpointBytes+1))
				var cp workspace.Checkpoint
				if err != nil || len(data) > workspace.MaxCheckpointBytes || workspace.Decode(data, &cp) != nil || cp.Validate() != nil {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				client, err := workspace.Open(cmd.Context(), l.Profile)
				if err != nil {
					return workspaceOutput(cmd, nil, err)
				}
				defer client.Close()
				r, err := client.SaveCheckpoint(cmd.Context(), b, cp)
				return workspaceOutput(cmd, r, err)
			}
			if cmd.Name() == "check" && profile == "" {
				b, err := workspace.LoadBinding(repo)
				if err != nil || !b.Enabled {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				l, err := workspace.LoadLocal(b)
				if err != nil {
					return workspaceOutput(cmd, nil, err)
				}
				profile = l.Profile
			}
			client, err := workspace.OpenForServer(cmd.Context(), profile, expectedServer)
			if err != nil {
				return workspaceOutput(cmd, nil, err)
			}
			defer client.Close()
			switch cmd.Name() {
			case "map":
				v, err := client.Map(cmd.Context(), workspace.MapRequest{Space: space, Path: p, Cursor: cursor})
				return workspacePageOutput(cmd, v, err)
			case "activity":
				v, err := client.Activity(cmd.Context(), space)
				return workspacePageOutput(cmd, v, err)
			case "read":
				v, err := client.Read(cmd.Context(), workspace.ReadRequest{Space: space, DocumentID: document, Path: p, Revision: revision, Line: line, Offset: offset, Limit: limit})
				return workspacePageOutput(cmd, v, err)
			case "check":
				b, err := workspace.LoadBinding(repo)
				if err != nil || !b.Enabled {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				if err := client.CheckBinding(cmd.Context(), b); err != nil {
					return workspaceOutput(cmd, nil, err)
				}
				return workspaceOutput(cmd, map[string]any{"schema_version": 1, "status": "ready", "capabilities": []string{"map", "read", "checkpoint-v1"}}, nil)
			case "configure":
				b := workspace.Binding{Version: 1, ServerID: serverID, RepoID: repoID, SpaceID: space, RootDocumentID: rootID, RootPath: rootPath, Enabled: true}
				if err := client.CheckBinding(cmd.Context(), b); err != nil {
					return workspaceOutput(cmd, nil, err)
				}
				saved, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(profile)
				if err != nil || saved.Launcher == "" {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				status := "preview"
				if apply {
					if err := workspace.SaveBinding(repo, b, workspace.LocalBinding{Profile: profile, Launcher: saved.Launcher}); err != nil {
						return workspaceOutput(cmd, nil, err)
					}
					status = "configured"
				}
				return workspaceOutput(cmd, map[string]any{"schema_version": 1, "status": status, "binding": b, "profile": profile}, nil)
			}
			return workspaceOutput(cmd, nil, workspace.ErrInvalid)
		}}
		c.Flags().BoolVar(&asJSON, "json", false, "emit structured JSON")
		c.Flags().StringVar(&repo, "repo", ".", "repository/worktree directory")
		c.Flags().StringVar(&profile, "profile", "", "explicit private profile")
		c.Flags().StringVar(&expectedServer, "expect-server", "", "reject a profile bound to a different server URL")
		c.Flags().StringVar(&space, "space", "", "space from discovery")
		c.Flags().StringVar(&p, "path", "", "current path hint")
		c.Flags().StringVar(&document, "document", "", "stable document ID")
		c.Flags().StringVar(&revision, "revision", "", "pinned read revision")
		c.Flags().StringVar(&cursor, "cursor", "", "map continuation")
		c.Flags().StringVar(&file, "file", "-", "checkpoint JSON file or - for stdin")
		c.Flags().IntVar(&line, "line", 1, "first line")
		c.Flags().IntVar(&offset, "offset", 0, "byte offset in first line")
		c.Flags().IntVar(&limit, "limit", 100, "maximum lines")
		c.Flags().StringVar(&rootID, "root-id", "", "configured root ID")
		c.Flags().StringVar(&rootPath, "root-path", "", "configured root path")
		c.Flags().StringVar(&serverID, "server-id", "", "local opaque server identity")
		c.Flags().StringVar(&repoID, "repo-id", "", "local opaque repository identity")
		c.Flags().BoolVar(&apply, "apply", false, "apply the previewed binding")
		root.AddCommand(c)
	}
	workspaceRecordCommands(root)
	root.AddCommand(workspaceReviewCmd())
	return root
}
