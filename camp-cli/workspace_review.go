package campcli

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"unicode/utf8"

	"github.com/denisqq/agent-camp/installer/herdr"

	"github.com/denisqq/agent-camp/installer/workspace"
	"github.com/spf13/cobra"
)

var herdrSessionID = regexp.MustCompile(`^[a-f0-9-]{36}$`)

func workspaceReviewCmd() *cobra.Command {
	root := &cobra.Command{Use: "review", Short: "Read and write document review threads"}
	var profile, endpoint string
	root.PersistentFlags().StringVar(&profile, "profile", "", "explicit private profile")
	root.PersistentFlags().StringVar(&endpoint, "expect-server", "", "reject a profile bound to a different server URL")
	root.PersistentFlags().Bool("json", false, "emit structured JSON")
	for _, action := range []string{"start", "list", "comment", "reply"} {
		var r workspace.ReviewRequest
		var input string
		var herdrDraft bool
		c := &cobra.Command{Use: action, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
			file := input
			if herdrDraft {
				if input != "-" || !herdrSessionID.MatchString(r.Session) {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				home, err := herdr.Home()
				if err != nil {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				file = filepath.Join(herdr.DraftDir(home), r.Session+".txt")
			}
			if action == "comment" || action == "reply" {
				reader := cmd.InOrStdin()
				if file != "-" {
					f, err := os.Open(file)
					if err != nil {
						return workspaceOutput(cmd, nil, workspace.ErrInvalid)
					}
					defer f.Close()
					reader = f
				}
				data, err := io.ReadAll(io.LimitReader(reader, 4097))
				if err != nil {
					return workspaceOutput(cmd, nil, workspace.ErrInvalid)
				}
				if len(data) > 4096 || !utf8.Valid(data) {
					return workspaceOutput(cmd, nil, workspace.ErrReviewRejected)
				}
				r.Text = string(data)
			}
			client, err := workspace.OpenForServer(cmd.Context(), profile, endpoint)
			if err != nil {
				return workspaceOutput(cmd, nil, err)
			}
			defer client.Close()
			var result map[string]any
			if action == "start" {
				result, err = client.StartReview(cmd.Context(), r)
			} else {
				result, err = client.Review(cmd.Context(), action, r)
			}
			if err != nil {
				return workspaceOutput(cmd, nil, err)
			}
			return workspaceOutput(cmd, result, nil)
		}}
		c.Flags().StringVar(&r.Space, "space", "", "space identifier")
		c.Flags().StringVar(&r.Document, "document", "", "document identifier")
		if action != "start" {
			c.Flags().StringVar(&r.Session, "session", "", "review session ID")
		}
		switch action {
		case "list":
			c.Flags().StringVar(&r.Cursor, "cursor", "", "discussion continuation")
		case "comment", "reply":
			c.Flags().StringVar(&input, "file", "-", "comment text file or - for stdin")
			c.Flags().BoolVar(&herdrDraft, "herdr-draft", false, "read the private draft file for this Herdr session")
			c.Flags().StringVar(&r.Operation, "operation-id", "", "operation ID for exact retries")
		}
		if action == "comment" {
			c.Flags().StringVar(&r.Revision, "revision", "", "the reviewed document revision")
			c.Flags().IntVar(&r.StartLine, "start-line", 0, "first line of the fragment")
			c.Flags().IntVar(&r.EndLine, "end-line", 0, "last line of the fragment")
		}
		if action == "reply" {
			c.Flags().StringVar(&r.ThreadRoot, "thread-root", "", "identifier of the first comment")
		}
		root.AddCommand(c)
	}
	return root
}
