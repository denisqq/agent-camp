package campcli

import (
	"github.com/denisqq/agent-camp/installer/workspace"
	"github.com/spf13/cobra"
)

func workspaceRecordCommands(root *cobra.Command) {
	for _, name := range []string{"record", "resume", "cleanup-check", "refs"} {
		var repo, ledger, plan, kind, task, base, actor, artifact, approvedBy, scope, taskKey, executionID, inheritLedger, verificationLog, verificationCommandFile string
		var exit int
		var asJSON bool
		c := &cobra.Command{Use: name, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
			if !asJSON {
				return workspaceOutput(cmd, nil, workspace.ErrInvalid)
			}
			b, err := workspace.LoadBinding(repo)
			if err != nil {
				return workspaceOutput(cmd, nil, err)
			}
			if !b.Enabled {
				return workspaceOutput(cmd, workspace.Result{SchemaVersion: 1, Status: "disabled"}, nil)
			}
			if (cmd.Name() == "resume" || cmd.Name() == "cleanup-check") && plan == "" {
				return workspaceOutput(cmd, nil, workspace.ErrInvalid)
			}
			if ledger == "" {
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
			l, err := workspace.LoadLocal(b)
			if err != nil {
				return workspaceOutput(cmd, nil, err)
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
			client, err := workspace.Open(cmd.Context(), l.Profile)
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
			if cmd.Name() == "resume" {
				if err := workspace.ValidateResume(ledger, plan); err != nil {
					return workspaceOutput(cmd, nil, err)
				}
			}
			return workspaceOutput(cmd, map[string]any{"schema_version": 1, "status": "accepted", "results": results}, nil)
		}}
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
