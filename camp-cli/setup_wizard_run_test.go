package campcli

import (
	"context"
	"errors"
	sp "github.com/denisqq/agent-camp/installer/superpowers"
	"testing"
)

func TestWizardExecutionHonorsSections(t *testing.T) {
	var calls []string
	ops := wizardOperations{Setup: func(context.Context, setupChoices) error { calls = append(calls, "setup"); return nil }, Connect: func(context.Context, setupChoices) error { calls = append(calls, "connect"); return nil }, Install: func(context.Context, sp.Plan) error { calls = append(calls, "integration"); return nil }, Bind: func(context.Context, setupChoices) error { calls = append(calls, "bind"); return nil }, Check: func(context.Context, string) error { calls = append(calls, "check"); return nil }}
	c := setupChoices{Action: "setup", Superpowers: true, Bind: true}
	if err := executeWizardChoices(context.Background(), c, &sp.Plan{}, ops); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 4 || calls[0] != "integration" || calls[1] != "setup" || calls[2] != "bind" || calls[3] != "check" {
		t.Fatal(calls)
	}
	calls = nil
	c.Action = "integrations"
	c.Bind = false
	if err := executeWizardChoices(context.Background(), c, &sp.Plan{}, ops); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 3 || calls[1] != "connect" {
		t.Fatal(calls)
	}
}
func TestWizardFailureStopsDependentSteps(t *testing.T) {
	called := false
	ops := wizardOperations{Install: func(context.Context, sp.Plan) error { return errors.New("conflict") }, Setup: func(context.Context, setupChoices) error { called = true; return nil }}
	if executeWizardChoices(context.Background(), setupChoices{Action: "setup", Superpowers: true}, &sp.Plan{}, ops) == nil || called {
		t.Fatal("continued after failed integration")
	}
}
