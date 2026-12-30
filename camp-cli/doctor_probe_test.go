package campcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/denisqq/agent-camp/installer/profiles"
)

const testDoctorID = "000102030405060708090a0b0c0d0e0f"
const doctorIdentity = `{"agent":{"id":"a","owner_user_id":"u","extra":true},"user_id":"u","spaces":["other"]}`
const doctorSession = `{"session_id":"sess-1","snapshot":"head","sdk_version":"v1","help":{"primary_space":"team","doctor_probe_v1":true,"extra":1}}`

func completedDoctorReceipt(id, space string) string {
	return fmt.Sprintf(`{"status":"completed","change_id":"commit","result":{"probe_id":%q,"space":%q,"path":"/doctor/installation-check-%s","checked":true}}`, id, space, id)
}

func TestDoctorProbeOutcome(t *testing.T) {
	ok := completedDoctorReceipt(testDoctorID, "team")
	cases := map[string]string{
		ok: "passed",
		strings.Replace(ok, "{", `{"error":"",`, 1): "passed",
		`{"status":"conflict"}`:                     "failed",
		`{"status":"conflict","error":"conflict: another change was accepted first; call camp.refresh(), use camp.read() to review the current text, then re-apply with a new operation id"}`: "failed",
		`{"status":"no_changes"}`:                                    "failed",
		`{"status":"failed","error":"commit not accepted"}`:          "unconfirmed",
		`{"status":"conflict","error":"unknown"}`:                    "unconfirmed",
		`{"status":"failed","error":"unknown"}`:                      "unconfirmed",
		`{"status":"failed","error":"access denied","change_id":""}`: "unconfirmed",
		`{"status":"no_changes","result":null}`:                      "unconfirmed",
		`{"status":"pending"}`:                                       "unconfirmed",
		`{"status":"timeout"}`:                                       "unconfirmed",
		`{"status":"failed"}`:                                        "unconfirmed",
		`{"status":"completed"}`:                                     "unconfirmed",
	}
	for _, reason := range []string{"access denied", "invalid request", "conflict", "not found"} {
		cases[fmt.Sprintf(`{"status":"failed","error":%q}`, reason)] = "failed"
	}
	for _, change := range [][2]string{
		{"completed", "no_changes"}, {"completed", "conflict"}, {"true", "false"}, {"true", `"true"`}, {"true", "null"}, {"team", "other"}, {"installation-check", "wrong"}, {"commit", ""}, {"commit", " "}, {"commit", `private-marker\\nmore`}, {"commit", "a/b"}, {testDoctorID, "other"},
		{"{", `{"stdout":"unexpected",`}, {"{", `{"error":null,`}, {"{", `{"error":"unknown",`}, {"{", `{"STATUS":"failed",`},
		{`"checked"`, `"extra":1,"checked"`}, {`"checked"`, `"CHECKED":false,"checked"`}, {`"checked"`, `"\u0063hecked":false,"checked"`},
	} {
		cases[strings.Replace(ok, change[0], change[1], 1)] = "unconfirmed"
	}
	for raw, want := range cases {
		status, change := classifyProbe([]byte(raw), testDoctorID, "team")
		if status != want || want == "passed" && change != "commit" || want != "passed" && change != "" {
			t.Errorf("%s got %s %q want %s", raw, status, change, want)
		}
	}
}

func TestDoctorProbeJSON(t *testing.T) {
	for _, raw := range []string{"null", "[1]", "{}{}", `{"space":"a","SPACE":"b"}`, `{"x":"\ud800"}`, `{"space":true,"\u0073pace":false}`, `{"x":{"x":1,"x":2}}`, "{\"x\":\"\xff\"}"} {
		if _, err := doctorObject([]byte(raw), "space"); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	if _, err := doctorObject([]byte(`{"space":"a","future":1}`), "space"); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorProbeHTTP(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Add(1) }))
	defer target.Close()
	for _, tc := range []struct{ name, phase, replace, with string }{
		{"ok", "", "", ""}, {"one byte space", "", "", ""}, {"128 bytes", "", "", ""}, {"missing workspace", "", "", ""}, {"long workspace", "", "", ""}, {"unmanaged", "", "", ""}, {"invalid URL", "", "", ""}, {"user info", "", "", ""}, {"missing user", "", "", ""}, {"entropy", "", "", ""},
		{"agent", "identity", `"a"`, `"b"`}, {"agent missing", "identity", `"id"`, `"other"`}, {"user", "identity", `"user_id":"u"`, `"user_id":"other"`}, {"owner", "identity", `"owner_user_id":"u"`, `"owner_user_id":"x"`}, {"user missing", "identity", `"user_id"`, `"unknown"`}, {"owner missing", "identity", `"owner_user_id"`, `"other"`}, {"nested duplicate", "identity", `"id"`, `"ID":"b","id"`},
		{"other space", "start", "team", "default"}, {"empty snapshot", "start", "head", ""}, {"sdk", "start", "v1\"", "v2\""}, {"bad session", "start", "sess-1", "a/b"}, {"no flag", "start", "doctor_probe_v1", "other"}, {"false flag", "start", "true", "false"}, {"duplicate flag", "start", `"extra":1`, `"Doctor_Probe_v1":false`},
		{"HTTP 401", "identity", "", ""}, {"HTTP 403", "start", "", ""}, {"HTTP 409", "run", "", ""}, {"HTTP 500", "run", "", ""}, {"timeout", "run", "", ""}, {"drop", "run", "", ""},
		{"redirect", "identity", "", ""}, {"redirect", "start", "", ""}, {"redirect", "run", "", ""},
		{"small", "identity", "", ""}, {"small", "start", "", ""}, {"small", "run", "", ""},
		{"overflow", "identity", "", ""}, {"overflow", "start", "", ""}, {"overflow", "run", "", ""},
		{"truncated", "identity", "", ""}, {"truncated", "start", "", ""}, {"truncated", "run", "", ""},
		{"double", "identity", "", ""}, {"double", "start", "", ""}, {"double", "run", "", ""},
		{"unicode", "identity", "", ""}, {"unicode", "start", "", ""}, {"unicode", "run", "", ""},
	} {
		t.Run(tc.phase+"/"+tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var calls, starts, runs atomic.Int32
			space := "team"
			switch tc.name {
			case "one byte space":
				space = "x"
			case "128 bytes":
				space = strings.Repeat("x", 128)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("Authorization") != "Bearer test-secret" {
					t.Error("wrong credential")
				}
				var phase, raw string
				switch r.URL.Path {
				case "/v1/identity":
					phase = "identity"
					raw = doctorIdentity
					if r.Method != "GET" {
						t.Error(r.Method)
					}
				case "/v1/sessions/start":
					phase = "start"
					starts.Add(1)
					body, _ := io.ReadAll(r.Body)
					if r.Method != "POST" || string(body) != fmt.Sprintf(`{"primary_space":%q}`, space) {
						t.Errorf("unexpected start: %s", body)
					}
					raw = strings.Replace(doctorSession, "team", space, 1)
				case "/v1/sessions/sess-1/run":
					phase = "run"
					n := runs.Add(1)
					var arg map[string]string
					id := testDoctorID
					if n == 2 {
						id = strings.Repeat("11", 16)
					}
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&arg) != nil || len(arg) != 2 || arg["operation_id"] != "doctor-"+id || arg["code"] != "from camp_sdk import camp\ncamp.doctor_probe(\""+id+"\")" {
						t.Errorf("unexpected run: %v", arg)
					}
					raw = completedDoctorReceipt(id, space)
				default:
					t.Error(r.URL.Path)
					w.WriteHeader(404)
					return
				}
				if phase == tc.phase {
					switch tc.name {
					case "redirect":
						http.Redirect(w, r, target.URL, 307)
						return
					case "HTTP 401", "HTTP 403", "HTTP 409", "HTTP 500":
						code := map[string]int{"HTTP 401": 401, "HTTP 403": 403, "HTTP 409": 409, "HTTP 500": 500}[tc.name]
						w.WriteHeader(code)
						io.WriteString(w, "private-marker")
						return
					case "timeout":
						cancel()
						<-r.Context().Done()
						return
					case "drop":
						conn, _, err := w.(http.Hijacker).Hijack()
						if err != nil {
							t.Error(err)
							return
						}
						conn.Close()
						return
					case "small", "overflow":
						raw += strings.Repeat(" ", (1<<20)-len(raw))
						if tc.name == "overflow" {
							raw += " "
						}
					case "truncated":
						w.Header().Set("Content-Length", fmt.Sprint(len(raw)+1))
					case "double":
						raw += "{}"
					case "unicode":
						raw = strings.Replace(raw, "{", "{\"x\":\"\xff\",", 1)
					default:
						raw = strings.Replace(raw, tc.replace, tc.with, 1)
					}
				}
				io.WriteString(w, raw)
			}))
			defer server.Close()
			p := profiles.Profile{Name: "local", ServerURL: server.URL, AgentID: "a", UserID: "u", Workspace: space, CredentialRef: "local"}
			entropy := bytes.NewReader(append([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}, bytes.Repeat([]byte{17}, 16)...))
			switch tc.name {
			case "missing workspace":
				p.Workspace = ""
			case "long workspace":
				p.Workspace = strings.Repeat("a", 129)
			case "unmanaged":
				p.AgentID = ""
			case "missing user":
				p.UserID = ""
			case "invalid URL":
				p.ServerURL += "?other"
			case "user info":
				p.ServerURL = strings.Replace(p.ServerURL, "//", "//name:private-marker@", 1)
			case "entropy":
				entropy = bytes.NewReader(nil)
			}
			got := probeProfile(ctx, p, "test-secret", entropy)
			if strings.Contains(fmt.Sprint(got), "private-marker") || strings.Contains(fmt.Sprint(got), "test-secret") {
				t.Fatal("sensitive output")
			}
			switch {
			case tc.name == "ok" || tc.name == "one byte space" || tc.name == "128 bytes" || tc.name == "small":
				if got.Status != "passed" || got.Workspace != space || got.ChangeID != "commit" || !got.IdentityOK || got.Path != "/doctor/installation-check-"+testDoctorID || runs.Load() != 1 {
					t.Errorf("success: %+v", got)
				}
				if tc.name == "ok" {
					other := probeProfile(ctx, p, "test-secret", entropy)
					if other.Status != "passed" || other.Path == got.Path || runs.Load() != 2 {
						t.Error("reused ID")
					}
				}
			case tc.phase == "run":
				if got.Status != "unconfirmed" || runs.Load() != 1 || !strings.Contains(got.Detail, testDoctorID) || got.ChangeID != "" || got.Path != "" {
					t.Errorf("ambiguous response: %+v", got)
				}
			default:
				if got.Status != "not_attempted" || runs.Load() != 0 || tc.phase == "identity" && (starts.Load() != 0 || got.IdentityOK) || tc.phase == "" && tc.name != "entropy" && calls.Load() != 0 {
					t.Errorf("unsafe attempt: %+v calls %d start %d run %d", got, calls.Load(), starts.Load(), runs.Load())
				}
			}
		})
	}
	if redirected.Load() != 0 {
		t.Fatal("followed redirect")
	}
}
