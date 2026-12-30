package campcli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/denisqq/agent-camp/camp-cli/clients"
)

func TestDoctorReportHint(t *testing.T) {
	reports := []report{{Profile: "local", Server: "http://127.0.0.1:8090", State: "reachable+authorized"}}
	var with, without bytes.Buffer
	writeDoctorReport(&with, reports, clients.CodexDoctorHint)
	writeDoctorReport(&without, reports, "")
	if !strings.HasPrefix(with.String(), "profile local → ") || !strings.HasSuffix(with.String(), clients.CodexDoctorHint+"\n") {
		t.Fatalf("hint not printed as its own last line:\n%q", with.String())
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
