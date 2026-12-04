package campcli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/installer/workspace"
	"github.com/spf13/cobra"
)

type setupSpace struct {
	ID, Kind string
	Writable bool
}
type spacesMsg struct {
	Items  []setupSpace
	Cursor string
	Err    error
}
type spacePicker struct {
	ctx                                   context.Context
	previous                              string
	profile, repo                         string
	items                                 []setupSpace
	cursor                                int
	next                                  string
	loading, confirm, approved, cancelled bool
	selected, err                         string
	height                                int
}

func loadSetupSpaces(ctx context.Context, profile, cursor string) tea.Cmd {
	return func() tea.Msg {
		c, err := workspace.Open(ctx, profile)
		if err != nil {
			return spacesMsg{Err: err}
		}
		defer c.Close()
		page, err := c.Map(ctx, workspace.MapRequest{Cursor: cursor})
		if err != nil {
			return spacesMsg{Err: err}
		}
		raw, ok := page["spaces"].([]any)
		if !ok {
			return spacesMsg{Err: fmt.Errorf("invalid workspace discovery response")}
		}
		next, _ := page["cursor"].(string)
		if page["coverage"] == "truncated" && next == "" {
			return spacesMsg{Err: fmt.Errorf("workspace discovery is incomplete without continuation")}
		}
		var items []setupSpace
		for _, value := range raw {
			m, ok := value.(map[string]any)
			if !ok {
				return spacesMsg{Err: workspace.ErrInvalid}
			}
			id, _ := m["id"].(string)
			kind, _ := m["kind"].(string)
			if id == "" {
				return spacesMsg{Err: workspace.ErrInvalid}
			}
			writable := false
			if actions, ok := m["actions"].([]any); ok {
				for _, a := range actions {
					if a == "write" {
						writable = true
					}
				}
			}
			items = append(items, setupSpace{id, kind, writable})
		}
		return spacesMsg{Items: items, Cursor: next}
	}
}
func (m spacePicker) Init() tea.Cmd { return loadSetupSpaces(m.ctx, m.profile, "") }
func (m spacePicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.height = msg.Height
	case spacesMsg:
		m.loading = false
		if msg.Err != nil {
			m.err = msg.Err.Error()
			return m, nil
		}
		m.items = append(m.items, msg.Items...)
		m.next = msg.Cursor
		m.err = ""
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			m.cancelled = true
			return m, tea.Quit
		case "esc":
			if m.confirm {
				m.confirm = false
			} else {
				m.cancelled = true
				return m, tea.Quit
			}
		case "up", "k":
			if !m.confirm && m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			n := len(m.items)
			if m.next != "" {
				n++
			}
			if !m.confirm && m.cursor+1 < n {
				m.cursor++
			}
		case "r":
			if !m.loading && m.err != "" {
				m.loading = true
				m.err = ""
				return m, loadSetupSpaces(m.ctx, m.profile, m.next)
			}
		case "enter":
			if m.loading {
				return m, nil
			}
			if m.confirm {
				m.approved = true
				return m, tea.Quit
			}
			if m.cursor == len(m.items) && m.next != "" {
				m.loading = true
				return m, loadSetupSpaces(m.ctx, m.profile, m.next)
			}
			if m.cursor < len(m.items) {
				item := m.items[m.cursor]
				if !item.Writable {
					m.err = "This space is read-only; choose a writable space for checkpoints."
					return m, nil
				}
				m.selected = item.ID
				m.confirm = true
				m.err = ""
			}
		}
	}
	return m, nil
}
func (m spacePicker) View() tea.View {
	if m.approved {
		return tea.NewView("Workspace binding confirmed.\n")
	}
	if m.cancelled {
		return tea.NewView("Folder binding skipped. Existing binding preserved.\n")
	}
	var b strings.Builder
	b.WriteString("Camp setup · Workspace for this folder\n\n")
	if m.confirm {
		fmt.Fprintf(&b, "Folder: %s\nCamp space: %s\nScope: entire space\n\nEnter saves this binding. Esc returns to the list.\n", m.repo, m.selected)
		if m.previous != "" {
			fmt.Fprintf(&b, "Previous binding: %s\n", m.previous)
		}
	} else {
		if m.loading {
			b.WriteString("Loading accessible spaces…\n")
		}
		if len(m.items) == 0 && !m.loading && m.next == "" && m.err == "" {
			b.WriteString("No accessible spaces. Esc skips folder binding.\n")
		}
		start := 0
		visible := max(3, m.height-10)
		if m.cursor >= visible {
			start = m.cursor - visible + 1
		}
		for i := start; i < len(m.items) && i < start+visible; i++ {
			mark := " "
			if i == m.cursor {
				mark = ">"
			}
			access := ""
			if !m.items[i].Writable {
				access = " · read-only"
			}
			fmt.Fprintf(&b, "%s %s (%s%s)\n", mark, m.items[i].ID, m.items[i].Kind, access)
		}
		if m.next != "" {
			mark := " "
			if m.cursor == len(m.items) {
				mark = ">"
			}
			fmt.Fprintf(&b, "%s Load more spaces… (partial list)\n", mark)
		}
	}
	if m.err != "" {
		fmt.Fprintf(&b, "\n%s\nPress r to retry.\n", m.err)
	}
	b.WriteString("\n↑/↓ move · Enter select · Esc back/skip · Ctrl-C skip\n")
	return tea.NewView(b.String())
}
func interactiveBind(cmd *cobra.Command, profile, repo string) error {
	ctx, cancel := context.WithCancel(cmd.Context())
	defer cancel()
	old, err := workspace.LoadBinding(repo)
	if err != nil {
		return err
	}
	previous := ""
	if old.SpaceID != "" {
		previous = old.SpaceID + old.RootPath
	}
	m := spacePicker{ctx: ctx, profile: profile, repo: repo, previous: previous, loading: true, height: 24}
	final, err := tea.NewProgram(m, tea.WithContext(ctx), tea.WithInput(cmd.InOrStdin()), tea.WithOutput(cmd.OutOrStdout())).Run()
	if err != nil {
		return err
	}
	result := final.(spacePicker)
	if !result.approved {
		return nil
	}
	return bindWorkspace(ctx, profile, repo, result.selected)
}
func bindWorkspace(ctx context.Context, profile, repo, space string) error {
	p, err := (profiles.Store{Dir: profiles.DefaultDir()}).Load(profile)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(repo)
	if err != nil {
		return err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	server := sha256.Sum256([]byte(p.ServerURL))
	identity := sha256.Sum256([]byte(root))
	b := workspace.Binding{Version: 1, ServerID: hex.EncodeToString(server[:8]), RepoID: hex.EncodeToString(identity[:8]), SpaceID: space, RootPath: "/", Enabled: true}
	old, err := workspace.LoadBinding(root)
	if err != nil {
		return err
	}
	if old.RepoID != "" {
		b.RepoID = old.RepoID
	}
	c, err := workspace.Open(ctx, profile)
	if err != nil {
		return err
	}
	defer c.Close()
	if err = c.CheckBinding(ctx, b); err != nil {
		return err
	}
	return workspace.SaveBinding(root, b, workspace.LocalBinding{Profile: profile, Launcher: p.Launcher})
}
