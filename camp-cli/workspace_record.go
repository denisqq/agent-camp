package campcli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"

	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/installer/workspace"
	"github.com/spf13/cobra"
)

func workspaceRecordCommands(root *cobra.Command) {
	for _, name := range []string{"record", "resume", "cleanup-check", "refs"} {
		var repo, ledger, plan, kind, task, base, actor, artifact, approvedBy, scope, taskKey, executionID, inheritLedger, verificationLog, verificationCommandFile string
		var profile, space, rootID, rootPath, destinationLedger string
		var exit int
		var asJSON, rememberFolder bool
		c := &cobra.Command{Use: name, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
			selectedProfile := profile
			if rememberFolder && space == "" {
				return workspaceOutput(cmd, nil, workspace.ErrInvalid)
			}
			if !asJSON {
				return workspaceOutput(cmd, nil, workspace.ErrInvalid)
			}
			b, err := workspace.LoadBinding(repo)
			if err != nil {
				return workspaceOutput(cmd, nil, err)
			}
			if ledger == "" {
				return workspaceOutput(cmd, nil, workspace.ErrInvalid)
			}
			var dest workspace.Destination
			var found, pin bool
			if b.Version != 0 && !b.Enabled {
				if exists, err := workspace.HasCheckpointLedger(ledger); err != nil || exists {
					return workspaceOutput(cmd, nil, workspace.ErrDenied)
				}
			} else {
				dest, found, err = workspace.WorkflowDestination(ledger, repo, plan)
				if err != nil && !(space != "" && errors.Is(err, workspace.ErrUnavailable)) {
					return workspaceOutput(cmd, nil, err)
				}
				parent := inheritLedger
				if destinationLedger != "" {
					if inheritLedger != "" || space != "" {
						return workspaceOutput(cmd, nil, workspace.ErrInvalid)
					}
					parent = destinationLedger
				}
				if !found && parent != "" && space == "" {
					dest, found, err = workspace.WorkflowDestination(parent, repo, "")
					if err != nil {
						return workspaceOutput(cmd, nil, err)
					}
					if found {
						dest.Plan = plan
						pin = true
					}
				}
				if space != "" {
					if selectedProfile == "" && found {
						selectedProfile = dest.Profile
					}
					if selectedProfile == "" {
						names, err := (profiles.Store{Dir: profiles.DefaultDir()}).List()
						if err != nil || len(names) != 1 {
							return workspaceOutput(cmd, map[string]any{"status": "profile_required", "profiles": names}, workspace.ErrInvalid)
						}
						selectedProfile = names[0]
					}
					if !workspace.ValidProfile(selectedProfile) || plan == "" {
						return workspaceOutput(cmd, nil, workspace.ErrInvalid)
					}
					p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(selectedProfile)
					if err != nil {
						return workspaceOutput(cmd, nil, workspace.ErrInvalid)
					}
					root, err := filepath.Abs(repo)
					if err != nil {
						return workspaceOutput(cmd, nil, err)
					}
					root, err = filepath.EvalSymlinks(root)
					if err != nil {
						return workspaceOutput(cmd, nil, err)
					}
					server := sha256.Sum256([]byte(p.ServerURL))
					identity := sha256.Sum256([]byte(root))
					binding := workspace.Binding{Version: 1, Enabled: true, ServerID: hex.EncodeToString(server[:8]), RepoID: hex.EncodeToString(identity[:8]), SpaceID: space, RootDocumentID: rootID, RootPath: rootPath}
					if found {
						if dest.Binding != binding || dest.Profile != selectedProfile {
							return workspaceOutput(cmd, nil, workspace.ErrConflict)
						}
					} else {
						dest = workspace.Destination{Repo: repo, Plan: plan, Profile: selectedProfile, ServerURL: p.ServerURL, Binding: binding}
						pin = true
					}
					found = true
				} else if profile != "" || rootID != "" || rootPath != "/" {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				if found {
					b = dest.Binding
					selectedProfile = dest.Profile
				} else if destinationLedger != "" && !b.Enabled {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
			}
			if !b.Enabled {
				return workspaceOutput(cmd, workspace.Result{SchemaVersion: 1, Status: "disabled"}, nil)
			}
			if (cmd.Name() == "resume" || cmd.Name() == "cleanup-check") && plan == "" {
				return workspaceOutput(cmd, nil, workspace.ErrInvalid)
			}
			if cmd.Name() == "refs" || cmd.Name() == "cleanup-check" || cmd.Name() == "resume" {
				if err := workspace.ValidateLedgerOwner(ledger, repo, plan, b); err != nil {
					return workspaceOutput(cmd, nil, err)
				}
			}
			if cmd.Name() == "refs" {
				v, err := workspace.LedgerRefs(ledger)
				return workspaceOutput(cmd, v, err)
			}
			if cmd.Name() == "cleanup-check" {
				err := workspace.CheckCleanup(ledger)
				return workspaceOutput(cmd, map[string]any{"schema_version": 1, "safe": err == nil}, err)
			}
			var cps []workspace.Checkpoint
			if cmd.Name() == "record" {
				req := workspace.RecordRequest{Ledger: ledger, Plan: plan, Type: kind, Task: task, Base: base, Actor: actor, Artifact: artifact, ApprovedBy: approvedBy, Scope: scope, TestExit: exit, RepoID: b.RepoID, TaskKey: taskKey, ExecutionID: executionID, Binding: b, Repo: repo, InheritLedger: inheritLedger, VerificationLog: verificationLog, VerificationCommandFile: verificationCommandFile}
				if !found && b.Enabled {
					if local, err := workspace.LoadLocal(b); err == nil {
						if p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(local.Profile); err == nil && p.Launcher != "" {
							dest = workspace.Destination{Repo: repo, Plan: plan, Profile: local.Profile, Binding: b}
							selectedProfile = local.Profile
							pin = true
						}
					}
				}
				if pin {
					req.Preview = true
					if _, err := workspace.PrepareRecord(req); err != nil {
						return workspaceOutput(cmd, nil, err)
					}
					if space != "" {
						err := verifyWorkflowChoice(cmd, dest, ledger)
						if err != nil && !errors.Is(err, workspace.ErrUnavailable) {
							return workspaceOutput(cmd, nil, err)
						}
					}
					if err := persistWorkflowChoice(dest, ledger); err != nil {
						return workspaceOutput(cmd, nil, err)
					}
					req.Preview = false
				}
				cp, err := workspace.PrepareRecord(req)
				if err != nil {
					return workspaceOutput(cmd, nil, err)
				}
				cps = []workspace.Checkpoint{cp}
			} else {
				cps, err = workspace.Unsaved(ledger)
				if err != nil {
					return workspaceOutput(cmd, nil, err)
				}
			}
			if selectedProfile == "" {
				l, err := workspace.LoadLocal(b)
				if err != nil {
					return workspaceOutput(cmd, nil, err)
				}
				selectedProfile = l.Profile
			} else {
				p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(selectedProfile)
				if err != nil {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				hash := sha256.Sum256([]byte(p.ServerURL))
				if (dest.ServerURL != "" && dest.ServerURL != p.ServerURL) || (found && dest.ServerURL == "" && space != "" && hex.EncodeToString(hash[:8]) != b.ServerID) {
					return workspaceOutput(cmd, nil, workspace.ErrConflict)
				}
			}
			client, err := workspace.Open(cmd.Context(), selectedProfile)
			if err != nil {
				return workspaceOutput(cmd, nil, err)
			}
			defer client.Close()
			var results []workspace.Result
			if found && len(cps) > 0 {
				if err := client.CheckWritableBinding(cmd.Context(), b); err != nil {
					return workspaceOutput(cmd, nil, err)
				}
			}
			for _, cp := range cps {
				r, err := client.SaveCheckpoint(cmd.Context(), b, cp)
				if err != nil {
					return workspaceOutput(cmd, r, err)
				}
				if workspace.MarkSaved(ledger, cp.Event.EventID) != nil {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				results = append(results, r)
			}
			if rememberFolder {
				p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(selectedProfile)
				if err != nil {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				if err := workspace.SaveBinding(repo, b, workspace.LocalBinding{Profile: selectedProfile, Launcher: p.Launcher}); err != nil {
					return workspaceOutput(cmd, nil, err)
				}
			}
			if cmd.Name() == "resume" {
				if err := workspace.ValidateResume(ledger, plan); err != nil {
					return workspaceOutput(cmd, nil, err)
				}
			}
			return workspaceOutput(cmd, map[string]any{"schema_version": 1, "status": "accepted", "results": results}, nil)
		}}
		if name == "record" {
			c.Flags().StringVar(&destinationLedger, "destination-ledger", "", "coordinator ledger for a worker destination")
			c.Flags().BoolVar(&rememberFolder, "remember-folder", false, "also use this destination as the folder default")
			c.Flags().StringVar(&profile, "profile", "", "profile for confirmed workflow destination")
			c.Flags().StringVar(&space, "space", "", "confirmed space for this workflow")
			c.Flags().StringVar(&rootID, "root-id", "", "selected branch document ID")
			c.Flags().StringVar(&rootPath, "root-path", "/", "selected branch path")
		} else {
			rootPath = "/"
		}
		c.Flags().StringVar(&repo, "repo", ".", "configured worktree")
		c.Flags().StringVar(&ledger, "ledger", "", "existing Superpowers progress ledger")
		c.Flags().StringVar(&plan, "plan", "", "source plan/design path")
		c.Flags().StringVar(&kind, "type", "", "checkpoint type")
		c.Flags().StringVar(&task, "task", "", "upstream task number")
		c.Flags().StringVar(&base, "base", "", "upstream base commit")
		c.Flags().StringVar(&actor, "actor", "coordinator", "coordinator or worker identity")
		c.Flags().StringVar(&artifact, "artifact", "", "source artifact to snapshot")
		c.Flags().StringVar(&approvedBy, "approved-by", "", "explicit approving user")
		c.Flags().StringVar(&scope, "scope", "", "explicit approval scope")
		c.Flags().IntVar(&exit, "test-exit", 0, "original test exit code")
		c.Flags().StringVar(&taskKey, "task-key", "", "explicit inherited workflow identity")
		c.Flags().StringVar(&executionID, "execution-id", "", "explicit inherited execution identity")
		c.Flags().StringVar(&inheritLedger, "inherit-ledger", "", "approved design ledger to inherit into a new plan ledger")
		c.Flags().StringVar(&verificationLog, "verification-log", "", "local verification output (digest only is saved)")
		c.Flags().StringVar(&verificationCommandFile, "verification-command-file", "", "private file containing the actual test command")
		c.Flags().BoolVar(&asJSON, "json", false, "structured JSON output")
		root.AddCommand(c)
	}
}

func verifyWorkflowChoice(cmd *cobra.Command, d workspace.Destination, ledger string) error {
	if d.Binding.Validate() != nil {
		return workspace.ErrInvalid
	}
	if _, err := workspace.LedgerRefs(ledger); err == nil {
		if err := workspace.ValidateLedgerOwner(ledger, d.Repo, d.Plan, d.Binding); err != nil {
			return err
		}
	}
	client, err := workspace.Open(cmd.Context(), d.Profile)
	if err != nil {
		return err
	}
	defer client.Close()
	return client.CheckWritableBinding(cmd.Context(), d.Binding)
}
func persistWorkflowChoice(d workspace.Destination, ledger string) error {
	p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(d.Profile)
	if err != nil {
		return workspace.ErrInvalid
	}
	return workspace.SaveWorkflowDestination(ledger, d, p.Launcher)
}
