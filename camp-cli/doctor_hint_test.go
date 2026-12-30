package campcli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/camp-cli/clients"
)

func TestDoctorReportHint(t *testing.T) {
	base := report{Profile: "local", Server: "http://127.0.0.1:8090", State: "reachable+authorized", Detail: "ok"}
	var with, twice, without bytes.Buffer
	writeDoctorReport(&with, []report{base, {Profile: "codex-work", Server: "s", State: "configured", hint: true}, base})
	writeDoctorReport(&twice, []report{{Profile: "a", Server: "s", State: "configured", hint: true}, {Profile: "b", Server: "s", State: "configured", hint: true}})
	writeDoctorReport(&without, []report{base})
	if strings.Count(with.String(), clients.CodexDoctorHint) != 1 {
		t.Fatalf("hint not printed exactly once:\n%s", with.String())
	}
	if !strings.Contains(with.String(), "profile codex-work → s\n  server: s\n  state: configured\n"+clients.CodexDoctorHint+"\n") {
		t.Fatalf("hint not printed right after the matching profile:\n%q", with.String())
	}
	if strings.Count(twice.String(), clients.CodexDoctorHint) != 1 {
		t.Fatalf("hint repeated for several matching profiles:\n%s", twice.String())
	}
	if strings.Contains(without.String(), "Codex") {
		t.Fatalf("hint printed without a configured Codex client:\n%s", without.String())
	}
	for _, banned := range []string{"approval_mode", "остановится", "откажет"} {
		if strings.Contains(clients.CodexDoctorHint, banned) {
			t.Errorf("doctor hint predicts or configures: %q", banned)
		}
	}
}
