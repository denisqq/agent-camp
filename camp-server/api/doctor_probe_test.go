package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/denisqq/agent-camp/camp-server/camp"
	"github.com/denisqq/agent-camp/camp-server/runner"
	"github.com/denisqq/agent-camp/camp-server/teststore"
)

func TestMontyDoctorProbe(t *testing.T) {
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("set CAMP_TEST_PYTHON for real Monty")
	}
	script, err := filepath.Abs("../../runner/camp_runner.py")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("current", func(t *testing.T) { checkMontyDoctorProbe(t, python, script, true) })
	// A shallow checkout may not include release sources. Pass extracted scripts
	// explicitly to exercise mixed versions without requiring Git in the test.
	for _, old := range filepath.SplitList(os.Getenv("CAMP_TEST_OLD_RUNNERS")) {
		t.Run(filepath.Base(old), func(t *testing.T) { checkMontyDoctorProbe(t, python, old, false) })
	}
}

func checkMontyDoctorProbe(t *testing.T, python, script string, current bool) {
	ctx := t.Context()
	store := camp.NewStore(teststore.New())
	a := camp.NewAuth(camp.NewMemState())
	adminToken := "test-" + camp.ID()
	if err := a.Bootstrap(ctx, adminToken); err != nil {
		t.Fatal(err)
	}
	admin, err := a.Authenticate(ctx, adminToken)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := store.CreateSpace(ctx, camp.Space{ID: "alice", Kind: "personal", Owner: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := a.Issue(ctx, admin, camp.Principal{Subject: "alice", Role: "author", Spaces: []string{"alice"}, Scopes: []string{"read", "write"}, Expires: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	pool := runner.New(runner.Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 1})
	defer pool.Close()
	server := httptest.NewServer(New(camp.NewSessions(camp.NewBroker(store, a), pool)))
	defer server.Close()
	request := func(path string, in, out any) {
		t.Helper()
		data, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		resp := post(t, server.URL+"/v1/sessions/"+path, string(data), token)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatal(resp.Status)
		}
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	var session camp.SessionView
	request("start", camp.StartRequest{Space: "alice"}, &session)
	if session.Help["doctor_probe_v1"] != true || session.Help["primary_space"] != "alice" {
		t.Error("missing server capability or space")
	}
	run := func(code string) camp.Receipt {
		t.Helper()
		var r camp.Receipt
		request(session.ID+"/run", camp.RunRequest{OperationID: camp.ID(), Code: "from camp_sdk import camp\n" + code}, &r)
		return r
	}
	// Establish that the selected runner can execute a normal callback.
	help := run("camp.help('write')")
	if help.Status != "no_changes" || help.Result == nil {
		t.Fatalf("runner unavailable: %+v", help)
	}
	ops := help.Result.(map[string]any)["operations"].(map[string]any)
	if ops["doctor_probe(probe_id)"] == nil {
		t.Error("missing SDK help")
	}
	const id = "0123456789abcdef0123456789abcdef"
	const path = "/doctor/installation-check-" + id
	const probe = "camp.doctor_probe('" + id + "')"
	const write = "camp.write('/ordinary', 'unexpected')"
	if current {
		for _, malformed := range []string{"camp.doctor_probe('bad', space='wrong')", "camp.doctor_probe(b'bad')", "camp.write('/ordinary', b'bad')", "camp.write('/missing')", "camp.files.attach('/missing')"} {
			t.Run(malformed, func(t *testing.T) {
				caught := "try:\n    " + malformed + "\nexcept Exception:\n    pass\n"
				for _, program := range []string{caught + probe, "v = " + probe + "\n" + caught + "v"} {
					r := run(program)
					if r.Status != "failed" || r.ChangeID != "" || r.Result != nil {
						t.Errorf("caught invalid call accepted: %+v", r)
					}
				}
			})
		}
		for _, code := range []string{
			"try:\n    camp.doctor_probe('bad')\nexcept Exception:\n    pass\nTrue",
			probe + "\ntry:\n    " + write + "\nexcept Exception:\n    pass\nTrue",
			write + "\ntry:\n    " + probe + "\nexcept Exception:\n    pass\nTrue",
		} {
			r := run(code)
			head, err := store.Load(ctx, "alice")
			if err != nil || head.Commit != initial.Commit || r.Status != "failed" || r.ChangeID != "" || r.Result != nil {
				t.Fatalf("caught error accepted: %+v %v", r, err)
			}
		}
	}
	r := run(probe)
	head, err := store.Load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !current {
		if r.Status != "failed" || r.Result != nil || r.ChangeID != "" || head.Commit != initial.Commit {
			t.Fatalf("old runner accepted probe: %+v", r)
		}
		return
	}
	want := map[string]any{"checked": true, "space": "alice", "path": path, "probe_id": id}
	if r.Status != "completed" || !reflect.DeepEqual(r.Result, want) || r.ChangeID != head.Commit || head.Parent != initial.Commit || len(head.Changes) != 1 {
		t.Fatalf("receipt: %+v", r)
	}
	rev, err := store.ReadRevision(ctx, "alice", head.Changes[0])
	if err != nil || rev.Path != path || !rev.Deleted || rev.Parent != "" || rev.Kind != "doctor-probe" || rev.Content != "camp doctor "+id {
		t.Fatalf("wrong revision: %+v %v", rev, err)
	}
}
