package campcli

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"github.com/denisqq/agent-camp/installer/profiles"
	sp "github.com/denisqq/agent-camp/installer/superpowers"
	"testing"
)

func wizardKey(m setupWizard, key string) setupWizard {
	code := rune(0)
	switch key {
	case "enter":
		code = tea.KeyEnter
	case "esc":
		code = tea.KeyEscape
	case "space":
		code = ' '
	case "down":
		code = tea.KeyDown
	case "ctrl+c":
		code = 'c'
	}
	msg := tea.KeyPressMsg{Code: code}
	if key == "ctrl+c" {
		msg.Mod = tea.ModCtrl
	}
	next, _ := m.Update(msg)
	return next.(setupWizard)
}
func TestWizardCancelNeverApplies(t *testing.T) {
	m := newSetupWizard(setupChoices{}, nil, nil)
	m = wizardKey(m, "ctrl+c")
	if !m.cancelled || m.approved {
		t.Fatal("cancel applied changes")
	}
}
func TestWizardSelectsClientsAndSummary(t *testing.T) {
	m := newSetupWizard(setupChoices{}, nil, nil)
	m = wizardKey(m, "enter")
	m = wizardKey(m, "enter")
	if m.page != wizardClients {
		t.Fatal(m.page)
	}
	m = wizardKey(m, "space")
	m = wizardKey(m, "enter")
	m = wizardKey(m, "enter")
	m = wizardKey(m, "enter")
	if m.page != wizardSummary || len(m.choices.Clients) != 1 {
		t.Fatalf("page %v choices %+v", m.page, m.choices)
	}
	m = wizardKey(m, "enter")
	if !m.approved {
		t.Fatal("summary not approved")
	}
}
func TestWizardBackPreservesChoices(t *testing.T) {
	m := newSetupWizard(setupChoices{}, nil, nil)
	m.page = wizardClients
	m = wizardKey(m, "space")
	m = wizardKey(m, "enter")
	m = wizardKey(m, "esc")
	if m.page != wizardClients || len(m.choices.Clients) != 1 {
		t.Fatal("back lost selection")
	}
}
func TestWizardRejectsInvalidURL(t *testing.T) {
	m := newSetupWizard(setupChoices{}, nil, nil)
	m.page = wizardURL
	m.input = "not a URL"
	m = wizardKey(m, "enter")
	if m.page != wizardURL || m.err == "" {
		t.Fatal("invalid URL accepted")
	}
}
func TestWizardRoutingPreservesAutomation(t *testing.T) {
	for _, args := range [][]string{{"--json"}, {"--non-interactive"}, {"--clients", "codex"}, {"--server", "https://camp.example"}} {
		c := setupCmd()
		if err := c.ParseFlags(args); err != nil {
			t.Fatal(err)
		}
		if setupWantsWizard(c, true) {
			t.Fatalf("automation prompted %v", args)
		}
	}
	if setupWantsWizard(setupCmd(), false) {
		t.Fatal("non TTY prompted")
	}
	if !setupWantsWizard(setupCmd(), true) {
		t.Fatal("bare TTY omitted wizard")
	}
}
func TestWizardCannotConsumeDatabaseCredentialStdin(t *testing.T) {
	c := setupCmd()
	if err := c.ParseFlags([]string{"--interactive", "--database-url-stdin"}); err != nil {
		t.Fatal(err)
	}
	if setupWantsWizard(c, true) {
		t.Fatal("wizard consumed credential stdin")
	}
}
func TestWizardCannotApplyFailedIntegrationPreview(t *testing.T) {
	m := newSetupWizard(setupChoices{Superpowers: true}, nil, nil)
	m.page = wizardSummary
	m.preview = func([]string) (sp.Plan, error) { return sp.Plan{}, errors.New("conflict") }
	m = wizardKey(m, "enter")
	if m.approved || m.err == "" {
		t.Fatal("applied missing preview")
	}
}
func TestWizardRemembersRemoteConnection(t *testing.T) {
	m := newSetupWizard(setupChoices{Server: "https://camp.example"}, []profiles.Profile{{Name: "remote", ServerURL: "https://camp.example"}}, nil)
	m = wizardKey(m, "enter")
	if m.page != wizardConnection || m.cursor != 2 {
		t.Fatal("remote default lost")
	}
}
func TestSpacePickerRequiresExplicitConfirmation(t *testing.T) {
	m := spacePicker{items: []setupSpace{{ID: "marketing", Writable: true}}, height: 24}
	next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(spacePicker)
	if !m.confirm || m.approved {
		t.Fatal("selected without confirmation")
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(spacePicker)
	if m.approved || m.confirm {
		t.Fatal("back applied binding")
	}
}
func TestReadOnlyWizardCheckDoesNotRequireIntegrationPreview(t *testing.T) {
	m := newSetupWizard(setupChoices{Superpowers: true}, []profiles.Profile{{Name: "local", ServerURL: "http://localhost:8090"}}, nil)
	m.preview = func([]string) (sp.Plan, error) {
		t.Fatal("read-only action previewed installation")
		return sp.Plan{}, nil
	}
	m.cursor = 3
	m = wizardKey(m, "enter")
	m = wizardKey(m, "enter")
	m = wizardKey(m, "enter")
	if !m.approved || m.choices.Action != "doctor" {
		t.Fatal("read-only check blocked", m.err)
	}
}
func TestWizardBackDuringPreviewCanDeselectAndApply(t *testing.T) {
	m := newSetupWizard(setupChoices{Superpowers: true, Clients: []string{"codex"}}, nil, nil)
	m.page = wizardSummary
	m.previewPending = true
	m.previewGeneration = 1
	m.preview = func([]string) (sp.Plan, error) { return sp.Plan{}, nil }
	m = wizardKey(m, "esc")
	next, _ := m.Update(wizardPreviewMsg{generation: 1, plan: sp.Plan{}})
	m = next.(setupWizard)
	m = wizardKey(m, "esc")
	m = wizardKey(m, "space")
	m = wizardKey(m, "enter")
	m = wizardKey(m, "enter")
	m = wizardKey(m, "enter")
	if !m.approved {
		t.Fatalf("confirmation stuck: pending=%v error=%s", m.previewPending, m.err)
	}
}
func TestWizardPrefersExactSavedProfileAtSameEndpoint(t *testing.T) {
	m := newSetupWizard(setupChoices{Server: "https://camp.example", Profile: "work"}, []profiles.Profile{{Name: "personal", ServerURL: "https://camp.example"}, {Name: "work", ServerURL: "https://camp.example"}}, nil)
	m = wizardKey(m, "enter")
	if m.cursor != 3 {
		t.Fatal("wrong account is the default", m.cursor)
	}
}

func TestQuickSuperpowersUsesSavedConnectionAndRestoresOnBack(t *testing.T) {
	m := newSetupWizard(setupChoices{Clients: []string{"hermes"}}, []profiles.Profile{{Name: "work", ServerURL: "https://camp.example"}}, nil)
	m.quickClients = []string{"codex"}
	m.preview = func([]string) (sp.Plan, error) { return sp.Plan{}, nil }
	next, preview := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = next.(setupWizard)
	if preview == nil || m.page != wizardSummary || m.choices.Profile != "work" || m.choices.Bind || !m.choices.Superpowers || !m.choices.UseProfile || m.choices.Clients[0] != "codex" {
		t.Fatal(m)
	}
	if wizardKey(m, "enter").approved {
		t.Fatal("approved before preview")
	}
	next, _ = m.Update(preview())
	m = next.(setupWizard)
	if !wizardKey(m, "enter").approved {
		t.Fatal("failed to confirm")
	}
	m = wizardKey(m, "esc")
	if m.page != wizardAction || m.choices.Superpowers || m.choices.Clients[0] != "hermes" {
		t.Fatal("back lost original choices")
	}
}
