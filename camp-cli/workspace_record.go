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
		var profile, space, rootID, rootPath string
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
			// A folder-level opt-out also applies to previously selected workflows.
			if b.Version == 0 || b.Enabled {
				dest, found, err := workspace.WorkflowDestination(ledger, repo, plan)
				if err != nil && !(space != "" && errors.Is(err, workspace.ErrUnavailable)) {
					return workspaceOutput(cmd, nil, err)
				}
				if inheritLedger != "" && cmd.Name() == "record" && !found && space == "" {
					dest, found, err = workspace.WorkflowDestination(inheritLedger, repo, "")
					if err != nil {
						return workspaceOutput(cmd, nil, err)
					}
					if found {
						dest.Plan = plan
					}
				}
				if space != "" {
					if profile == "" {
						names, err := (profiles.Store{Dir: profiles.DefaultDir()}).List()
						if err != nil || len(names) != 1 {
							return workspaceOutput(cmd, map[string]any{"status": "profile_required", "profiles": names}, workspace.ErrInvalid)
						}
						selectedProfile = names[0]
					}
					if cmd.Name() != "record" || !workspace.ValidProfile(selectedProfile) || plan == "" {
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
					dest = workspace.Destination{Repo: repo, Plan: plan, Profile: selectedProfile, Binding: workspace.Binding{Version: 1, Enabled: true, ServerID: hex.EncodeToString(server[:8]), RepoID: hex.EncodeToString(identity[:8]), SpaceID: space, RootDocumentID: rootID, RootPath: rootPath}}
					if err := verifyWorkflowChoice(cmd, dest, ledger); err != nil {
						return workspaceOutput(cmd, nil, err)
					}
					found = true
				} else if profile != "" || rootID != "" || rootPath != "/" {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				if found {
					if inheritLedger != "" && space == "" {
						if err := persistWorkflowChoice(dest, ledger); err != nil {
							return workspaceOutput(cmd, nil, err)
						}
					}
					b = dest.Binding
					selectedProfile = dest.Profile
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
				cp, err := workspace.PrepareRecord(workspace.RecordRequest{Ledger: ledger, Plan: plan, Type: kind, Task: task, Base: base, Actor: actor, Artifact: artifact, ApprovedBy: approvedBy, Scope: scope, TestExit: exit, RepoID: b.RepoID, TaskKey: taskKey, ExecutionID: executionID, Binding: b, Repo: repo, InheritLedger: inheritLedger, VerificationLog: verificationLog, VerificationCommandFile: verificationCommandFile})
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
				if hex.EncodeToString(hash[:8]) != b.ServerID {
					return workspaceOutput(cmd, nil, workspace.ErrConflict)
				}
			}
			client, err := workspace.Open(cmd.Context(), selectedProfile)
			if err != nil {
				return workspaceOutput(cmd, nil, err)
			}
			defer client.Close()
			var results []workspace.Result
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
	if err = client.CheckBinding(cmd.Context(), d.Binding); err != nil {
		return err
	}
	return persistWorkflowChoice(d, ledger)
}
func persistWorkflowChoice(d workspace.Destination, ledger string) error {
	p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(d.Profile)
	if err != nil {
		return workspace.ErrInvalid
	}
	return workspace.SaveWorkflowDestination(ledger, d, p.Launcher)
}
