package campcli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
	"github.com/denisqq/agent-camp/camp-cli/clients"
	"github.com/denisqq/agent-camp/installer/profiles"
	"github.com/denisqq/agent-camp/installer/setup"
	sp "github.com/denisqq/agent-camp/installer/superpowers"
	"github.com/spf13/cobra"
)

type wizardPage int

const (
	wizardAction wizardPage = iota
	wizardConnection
	wizardURL
	wizardClients
	wizardIntegrations
	wizardBinding
	wizardSummary
)

type setupChoices struct {
	Action, Server, Name, Profile, Repo string
	BindSpace, Database                 string
	StartService                        bool
	UseProfile                          bool
	Clients                             []string
	Superpowers, Bind, Herdr            bool
}
type setupWizard struct {
	page                wizardPage
	cursor              int
	choices             setupChoices
	saved               []profiles.Profile
	detected            map[string]bool
	input, err          string
	approved, cancelled bool
	clientOnly          bool
	preview             func([]string) (sp.Plan, error)
	quickClients        []string
	beforeQuick         *setupChoices
	previewPlan         *sp.Plan
	previewPending      bool
	previewGeneration   int
	width, height       int
}

func newSetupWizard(choices setupChoices, saved []profiles.Profile, detected map[string]bool) setupWizard {
	if choices.Action == "" {
		choices.Action = "setup"
	}
	if choices.Profile == "" {
		choices.Profile = "local"
	}
	return setupWizard{choices: choices, saved: saved, detected: detected, width: 80, height: 24}
}

type wizardPreviewMsg struct {
	generation int
	plan       sp.Plan
	err        error
}

func (m setupWizard) Init() tea.Cmd { return nil }
func (m setupWizard) options() []string {
	switch m.page {
	case wizardAction:
		opts := []string{"Set up Camp", "Connect agents", "Configure integrations", "Check installation"}
		if len(m.quickClients) != 0 {
			return append([]string{"Connect Superpowers to Camp"}, opts...)
		}
		return opts
	case wizardConnection:
		if m.choices.Action == "integrations" || m.choices.Action == "doctor" {
			var opts []string
			for _, p := range m.saved {
				opts = append(opts, "Use saved connection: "+p.Name+" — "+p.ServerURL)
			}
			if len(opts) == 0 {
				return []string{"No saved connection — run full setup first"}
			}
			return opts
		}
		opts := []string{"Connect to an existing server"}
		if !m.clientOnly {
			opts = append([]string{"Start a local Camp"}, opts...)
		}
		for _, p := range m.saved {
			opts = append(opts, "Use saved connection: "+p.Name+" — "+p.ServerURL)
		}
		return opts
	case wizardClients:
		var opts []string
		for _, k := range clients.ClientKeys() {
			label := k
			if m.detected[k] {
				label += "  (detected)"
			}
			opts = append(opts, label)
		}
		return opts
	case wizardIntegrations:
		return []string{fmt.Sprintf("Superpowers — install/update managed %s with Camp", sp.Version), "Herdr Desktop — install the Camp workspace browser"}
	case wizardBinding:
		return []string{"Skip for now", "Choose a Camp space for this folder after setup"}
	}
	return nil
}
func (m setupWizard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case wizardPreviewMsg:
		if m.page != wizardSummary || msg.generation != m.previewGeneration {
			return m, nil
		}
		m.previewPending = false
		if msg.err != nil {
			m.err = msg.err.Error()
			m.previewPlan = nil
		} else {
			m.previewPlan = &msg.plan
		}
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.PasteMsg:
		if m.page == wizardURL {
			m.input += strings.TrimSpace(msg.Content)
		}
	case tea.KeyPressMsg:
		key := msg.String()
		m.err = ""
		if key == "ctrl+c" {
			m.cancelled = true
			return m, tea.Quit
		}
		if key == "esc" {
			m.previewPending = false
			m.previewPlan = nil
			m.previewGeneration++
			switch m.page {
			case wizardAction:
				m.cancelled = true
				return m, tea.Quit
			case wizardConnection:
				if m.clientOnly {
					m.cancelled = true
					return m, tea.Quit
				}
				m.page = wizardAction
			case wizardURL:
				m.page = wizardConnection
			case wizardClients:
				m.page = wizardConnection
			case wizardIntegrations:
				if m.choices.Action == "integrations" || m.choices.Action == "doctor" {
					m.page = wizardAction
				} else {
					m.page = wizardClients
				}
			case wizardBinding:
				m.page = wizardIntegrations
			case wizardSummary:
				if m.beforeQuick != nil {
					m.choices = *m.beforeQuick
					m.beforeQuick = nil
					m.page = wizardAction
				} else if m.choices.Action == "doctor" {
					m.page = wizardAction
				} else {
					m.page = wizardBinding
				}
			}
			m.cursor = 0
			return m, nil
		}
		if m.page == wizardURL {
			switch key {
			case "enter":
				server, err := setup.NormalizeServer(strings.TrimSpace(m.input))
				if err != nil {
					m.err = "Enter an http:// or https:// server URL"
					return m, nil
				}
				m.choices.Server = server
				m.choices.Profile = "local"
				m.choices.UseProfile = false
				m.page = wizardClients
				m.cursor = 0
			case "backspace":
				if len(m.input) > 0 {
					_, n := utf8.DecodeLastRuneInString(m.input)
					m.input = m.input[:len(m.input)-n]
				}
			default:
				if msg.Text != "" {
					m.input += msg.Text
				}
			}
			return m, nil
		}
		opts := m.options()
		switch key {
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor+1 < len(opts) {
				m.cursor++
			}
		case "space":
			if m.page == wizardClients {
				k := clients.ClientKeys()[m.cursor]
				found := -1
				for i, v := range m.choices.Clients {
					if v == k {
						found = i
					}
				}
				if found >= 0 {
					m.choices.Clients = append(m.choices.Clients[:found], m.choices.Clients[found+1:]...)
				} else {
					m.choices.Clients = append(m.choices.Clients, k)
				}
			} else if m.page == wizardIntegrations {
				if m.cursor == 0 {
					m.choices.Superpowers = !m.choices.Superpowers
				} else {
					m.choices.Herdr = !m.choices.Herdr
				}
			}
		case "enter":
			switch m.page {
			case wizardAction:
				index := m.cursor
				if len(m.quickClients) != 0 {
					if index == 0 {
						old := m.choices
						m.beforeQuick = &old
						p := m.saved[0]
						m.choices.Action, m.choices.Profile, m.choices.Server = "integrations", p.Name, p.ServerURL
						m.choices.Clients = m.quickClients
						m.choices.UseProfile, m.choices.Superpowers, m.choices.Bind = true, true, false
						return m.reviewChoices()
					}
					index--
				}
				m.choices.Action = []string{"setup", "agents", "integrations", "doctor"}[index]
				m.cursor = 0
				m.page = wizardConnection
				m.cursor = m.defaultConnectionCursor()
			case wizardConnection:
				if m.choices.Action == "integrations" || m.choices.Action == "doctor" {
					if len(m.saved) == 0 {
						m.err = "Run full setup to create a connection first."
						return m, nil
					}
					p := m.saved[m.cursor]
					m.choices.Server = p.ServerURL
					m.choices.Profile = p.Name
					m.choices.UseProfile = true
					if m.choices.Action == "doctor" {
						m.page = wizardSummary
					} else {
						m.page = wizardClients
					}
					m.cursor = 0
					return m, nil
				}
				choice := m.cursor
				if m.clientOnly {
					choice++
				}
				switch choice {
				case 0:
					m.choices.Server = ""
					m.choices.Profile = "local"
					m.choices.UseProfile = false
				case 1:
					m.page = wizardURL
					m.input = m.choices.Server
					m.cursor = 0
					return m, nil
				default:
					p := m.saved[choice-2]
					m.choices.Server = p.ServerURL
					m.choices.Profile = p.Name
					m.choices.UseProfile = true
				}
				m.page = wizardClients
				m.cursor = 0
			case wizardClients:
				openCode, openCodeV2 := false, false
				for _, key := range m.choices.Clients {
					openCode = openCode || key == "opencode"
					openCodeV2 = openCodeV2 || key == "opencode-v2"
				}
				if openCode && openCodeV2 {
					m.err = "Choose either OpenCode or OpenCode v2, matching your installed version."
					return m, nil
				}
				m.page = wizardIntegrations
				m.cursor = 0
			case wizardIntegrations:
				if m.choices.Superpowers && !hasNativeSuperpowersClient(m.choices.Clients) {
					m.err = "Select Claude Code or Codex for Superpowers"
					if m.choices.Action == "integrations" || m.choices.Action == "doctor" {
						m.page = wizardClients
					}
					return m, nil
				}
				m.page = wizardBinding
				m.cursor = 0
				if m.choices.Bind {
					m.cursor = 1
				}
			case wizardBinding:
				m.choices.Bind = m.cursor == 1
				return m.reviewChoices()
			case wizardSummary:
				if m.previewPending {
					return m, nil
				}
				if m.choices.Action != "doctor" && m.choices.Superpowers && m.preview != nil && m.previewPlan == nil {
					m.err = "Integration preview failed. Go back or skip Superpowers."
					return m, nil
				}
				m.approved = true
				return m, tea.Quit
			}
		}
	}
	return m, nil
}
func (m setupWizard) reviewChoices() (tea.Model, tea.Cmd) {
	m.page = wizardSummary
	m.cursor = 0
	m.previewPlan = nil
	m.previewPending = false
	m.previewGeneration++
	if m.choices.Superpowers && m.preview != nil {
		m.previewPending = true
		generation := m.previewGeneration
		keys := append([]string(nil), m.choices.Clients...)
		preview := m.preview
		return m, func() tea.Msg { p, err := preview(keys); return wizardPreviewMsg{generation, p, err} }
	}
	return m, nil
}
func (m setupWizard) defaultConnectionCursor() int {
	savedOnly := m.choices.Action == "integrations" || m.choices.Action == "doctor"
	if !savedOnly && m.choices.Server == "" {
		return 0
	}
	offset := 2
	if savedOnly {
		offset = 0
	} else if m.clientOnly {
		offset = 1
	}
	for i, p := range m.saved {
		if p.Name == m.choices.Profile && (m.choices.Server == "" || p.ServerURL == m.choices.Server) {
			return i + offset
		}
	}
	for i, p := range m.saved {
		if p.ServerURL == m.choices.Server {
			return i + offset
		}
	}
	if savedOnly {
		return 0
	}
	return offset - 1
}

func hasNativeSuperpowersClient(keys []string) bool {
	for _, k := range keys {
		if k == "codex" || k == "claude-code" {
			return true
		}
	}
	return false
}
func (m setupWizard) View() tea.View {
	if m.cancelled {
		return tea.NewView("Camp setup cancelled. No installation changes applied.\n")
	}
	if m.approved {
		return tea.NewView("Camp setup choices confirmed.\n")
	}
	titles := []string{"What would you like to do?", "Where should Camp run?", "Camp server URL", "Which agents should use Camp?", "Optional integrations", "Workspace binding", "Review installation"}
	var b strings.Builder
	fmt.Fprintf(&b, "Camp setup\n\n%s\n\n", titles[m.page])
	if m.page == wizardURL {
		fmt.Fprintf(&b, "> %s_\n", m.input)
	} else if m.page == wizardSummary {
		server := m.choices.Server
		if server == "" {
			server = "Local Camp"
		}
		fmt.Fprintf(&b, "Action: %s\nConnection: %s\nAgents: %s\n", m.choices.Action, server, strings.Join(m.choices.Clients, ", "))
		if m.choices.Name != "" {
			fmt.Fprintf(&b, "Agent name: %s\n", m.choices.Name)
		}
		if m.choices.Server == "" {
			fmt.Fprintf(&b, "Start local service: %t\n", m.choices.StartService)
		}
		if m.choices.Database != "" && !m.choices.UseProfile && m.choices.Action != "doctor" {
			fmt.Fprintf(&b, "Database: %s\n", m.choices.Database)
		}
		if m.choices.Action != "doctor" && m.choices.Superpowers {
			fmt.Fprintf(&b, "Superpowers: managed v%s with Camp patches\n", sp.Version)
			if m.previewPending {
				b.WriteString("Checking current client settings…\n")
			}
			if m.previewPlan != nil {
				for _, change := range m.previewPlan.Changes {
					fmt.Fprintf(&b, "  Configure: %s\n", change.Path)
				}
				for _, source := range m.previewPlan.Switches {
					fmt.Fprintf(&b, "  Switch from: %s\n", source)
				}
			}
		}
		if m.choices.Action != "doctor" && m.choices.Herdr {
			b.WriteString("Herdr Desktop: install the Camp workspace browser\n")
		}
		if m.choices.Action != "doctor" && m.choices.Bind {
			if m.choices.BindSpace != "" {
				fmt.Fprintf(&b, "Folder: %s → space %s\n", m.choices.Repo, m.choices.BindSpace)
			} else {
				fmt.Fprintf(&b, "Folder: %s (choose space after connecting)\n", m.choices.Repo)
			}
		}
		if m.choices.Action == "doctor" {
			b.WriteString("\nRead-only connection check. Enter checks; Esc goes back.\n")
		} else {
			b.WriteString("\nEnter applies these choices. Esc goes back.\n")
		}
	} else {
		opts := m.options()
		start := 0
		visible := max(3, m.height-11)
		if m.cursor >= visible {
			start = m.cursor - visible + 1
		}
		for i := start; i < len(opts) && i < start+visible; i++ {
			pointer := " "
			if i == m.cursor {
				pointer = ">"
			}
			mark := ""
			if m.page == wizardClients {
				mark = "[ ] "
				for _, k := range m.choices.Clients {
					if k == clients.ClientKeys()[i] {
						mark = "[x] "
					}
				}
			}
			if m.page == wizardIntegrations {
				mark = "[ ] "
				if (i == 0 && m.choices.Superpowers) || (i == 1 && m.choices.Herdr) {
					mark = "[x] "
				}
			}
			fmt.Fprintf(&b, "%s %s%s\n", pointer, mark, opts[i])
		}
	}
	if m.err != "" {
		fmt.Fprintf(&b, "\n%s\n", m.err)
	}
	b.WriteString("\n↑/↓ move · Space select · Enter continue · Esc back · Ctrl-C cancel\n")
	return tea.NewView(b.String())
}
func setupWantsWizard(cmd *cobra.Command, tty bool) bool {
	jsonOut, _ := cmd.Flags().GetBool("json")
	nonInteractive, _ := cmd.Flags().GetBool("non-interactive")
	interactive, _ := cmd.Flags().GetBool("interactive")
	stdinSecret, _ := cmd.Flags().GetBool("database-url-stdin")
	invite, _ := cmd.Flags().GetBool("invite-stdin")
	profile, _ := cmd.Flags().GetString("profile")
	if !tty || jsonOut || nonInteractive || stdinSecret || invite || profile != "" {
		return false
	}
	if interactive {
		return true
	}
	for _, name := range []string{"server", "name", "clients", "service", "database", "database-url-stdin", "integrations", "bind", "superpowers-source"} {
		if cmd.Flags().Changed(name) {
			return false
		}
	}
	return true
}
func setupTerminal(in io.Reader, out io.Writer) bool {
	i, ok := in.(*os.File)
	if !ok {
		return false
	}
	o, ok := out.(*os.File)
	return ok && term.IsTerminal(i.Fd()) && term.IsTerminal(o.Fd())
}
func runSetupWizard(cmd *cobra.Command, initial setupChoices, saved []profiles.Profile, detected map[string]bool, clientOnly bool) (setupChoices, *sp.Plan, bool, error) {
	m := newSetupWizard(initial, saved, detected)
	m.clientOnly = clientOnly
	if clientOnly {
		m.page = wizardConnection
		m.cursor = m.defaultConnectionCursor()
	}
	if !clientOnly && cmd.Flags().NFlag() == 0 && len(saved) == 1 {
		for _, k := range []string{"codex", "claude-code"} {
			if detected[k] {
				m.quickClients = append(m.quickClients, k)
			}
		}
	}
	m.preview = sp.Preview
	final, err := tea.NewProgram(m, tea.WithInput(cmd.InOrStdin()), tea.WithOutput(cmd.OutOrStdout()), tea.WithContext(cmd.Context())).Run()
	if err != nil {
		return setupChoices{}, nil, false, err
	}
	result := final.(setupWizard)
	return result.choices, result.previewPlan, result.approved, nil
}
