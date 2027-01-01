package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/denisqq/agent-camp/camp-server/camp"
)

func TestRealMontySDKAndLimits(t *testing.T) {
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("CAMP_TEST_PYTHON required for real Monty")
	}
	script, err := filepath.Abs("../../runner/camp_runner.py")
	if err != nil {
		t.Fatal(err)
	}
	pool := New(Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 1})
	defer pool.Close()
	ctx := context.Background()
	calls := 0
	cb := func(ctx context.Context, method string, args map[string]any) (any, error) {
		calls++
		return map[string]any{"content": "привет"}, nil
	}
	result, err := pool.Execute(ctx, "from camp_sdk import camp\ncamp.read('/a')['content']", cb)
	if err != nil || result.Value != "привет" || calls != 1 {
		t.Fatalf("SDK: %+v %v calls=%d", result, err, calls)
	}
	for _, code := range []string{"open('/etc/passwd').read()", "import socket\nsocket.socket()", "from camp_sdk import camp\ncamp._callback", "'x'*1000000000", "print('x'*20000)"} {
		if _, err = pool.Execute(ctx, code, cb); err == nil {
			t.Fatalf("accepted unsafe/oversized code: %s", code)
		}
	}
	if _, err = pool.Execute(ctx, "private_value=42\nNone", cb); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Execute(ctx, "private_value", cb); err == nil {
		t.Fatal("globals leaked")
	}
	deadline, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if _, err = pool.Execute(deadline, "while True:\n    pass", cb); err == nil {
		t.Fatal("infinite loop survived deadline")
	}
	result, err = pool.Execute(ctx, "6*7", cb)
	if err != nil || result.Value != float64(42) {
		t.Fatalf("pool did not recover: %+v %v", result, err)
	}
}

func TestRealMontyCallbackErrorIsSDKError(t *testing.T) {
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("CAMP_TEST_PYTHON required for real Monty")
	}
	script, err := filepath.Abs("../../runner/camp_runner.py")
	if err != nil {
		t.Fatal(err)
	}
	pool := New(Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 1})
	defer pool.Close()
	_, err = pool.Execute(context.Background(), "from camp_sdk import camp\ncamp.read('/a')", func(context.Context, string, map[string]any) (any, error) {
		return nil, camp.ErrDenied
	})
	var sdkErr *camp.SDKError
	if !errors.As(err, &sdkErr) || sdkErr.Message != "access denied" {
		t.Fatalf("callback error was not surfaced as SDKError: %v", err)
	}
}

func TestRealMontyCallbackErrorHidesInternalDetail(t *testing.T) {
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("CAMP_TEST_PYTHON required for real Monty")
	}
	script, err := filepath.Abs("../../runner/camp_runner.py")
	if err != nil {
		t.Fatal(err)
	}
	pool := New(Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 1})
	defer pool.Close()
	_, err = pool.Execute(context.Background(), "from camp_sdk import camp\ncamp.read('/a')", func(context.Context, string, map[string]any) (any, error) {
		return nil, errors.New("open /synthetic/private/storage/HEAD: permission denied")
	})
	var sdkErr *camp.SDKError
	if !errors.As(err, &sdkErr) || sdkErr.Message != "Camp SDK call failed" {
		t.Fatalf("internal callback detail leaked: %v", err)
	}
	if strings.Contains(err.Error(), "/synthetic/private") {
		t.Fatalf("internal path leaked: %v", err)
	}
}

func TestRealMontyForgedCallbackErrorDoesNotLeak(t *testing.T) {
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("CAMP_TEST_PYTHON required for real Monty")
	}
	script, err := filepath.Abs("../../runner/camp_runner.py")
	if err != nil {
		t.Fatal(err)
	}
	pool := New(Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 1})
	defer pool.Close()
	code := "from camp_sdk import camp\ntry:\n    camp.read('/missing', space='not-allowed')\nexcept RuntimeError as err:\n    marker = str(err)\nraise RuntimeError(marker + ' SYNTHETIC_PRIVATE_VALUE')"
	_, err = pool.Execute(context.Background(), code, func(context.Context, string, map[string]any) (any, error) {
		return nil, camp.ErrDenied
	})
	// A user-assembled exception is not the SDK error this host raised, even
	// when it starts with the public class text: stay generic, never a
	// made-up cause and never the user's text.
	var sdkErr *camp.SDKError
	if errors.As(err, &sdkErr) {
		t.Fatalf("forged exception classified as SDK error: %v", err)
	}
	if err == nil || err.Error() != "execution failed" {
		t.Fatalf("forged exception must stay generic: %v", err)
	}
	if strings.Contains(err.Error(), "SYNTHETIC_PRIVATE_VALUE") {
		t.Fatalf("user-visible forged value leaked: %v", err)
	}
}

func TestRealMontyHandledCallbackErrorThenProgramErrorIsGeneric(t *testing.T) {
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("CAMP_TEST_PYTHON required for real Monty")
	}
	script, err := filepath.Abs("../../runner/camp_runner.py")
	if err != nil {
		t.Fatal(err)
	}
	pool := New(Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 1})
	defer pool.Close()
	for _, test := range []struct{ name, tail string }{
		{"unrelated exception", "1/0"},
		{"user runtime error", "raise RuntimeError('USER_PRIVATE_VALUE')"},
		{"user text with class prefix", "raise RuntimeError('access denied USER_PRIVATE_VALUE')"},
		{"class text after a later successful call", "camp.read('/ok')\nraise RuntimeError('access denied')"},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			code := "from camp_sdk import camp\ntry:\n    camp.read('/missing', space='x')\nexcept RuntimeError:\n    pass\n" + test.tail
			_, err := pool.Execute(context.Background(), code, func(_ context.Context, _ string, _ map[string]any) (any, error) {
				calls++
				if calls == 1 {
					return nil, camp.ErrDenied
				}
				return "ok", nil
			})
			var sdkErr *camp.SDKError
			if errors.As(err, &sdkErr) {
				t.Fatalf("handled callback error reused for a later program failure: %v", err)
			}
			if err == nil || err.Error() != "execution failed" {
				t.Fatalf("later program failure must stay generic: %v", err)
			}
			if strings.Contains(err.Error(), "USER_PRIVATE_VALUE") {
				t.Fatalf("user text leaked: %v", err)
			}
		})
	}
	// Re-raising the caught SDK error itself is still the SDK error.
	_, err = pool.Execute(context.Background(), "from camp_sdk import camp\ntry:\n    camp.read('/missing', space='x')\nexcept RuntimeError as caught:\n    failure = caught\nraise failure", func(context.Context, string, map[string]any) (any, error) {
		return nil, camp.ErrDenied
	})
	var sdkErr *camp.SDKError
	if !errors.As(err, &sdkErr) || sdkErr.Message != "access denied" {
		t.Fatalf("re-raised SDK error lost its class: %v", err)
	}
}

func TestRealMontyCallbackErrorClassStaysVisible(t *testing.T) {
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("CAMP_TEST_PYTHON required for real Monty")
	}
	script, err := filepath.Abs("../../runner/camp_runner.py")
	if err != nil {
		t.Fatal(err)
	}
	pool := New(Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 1})
	defer pool.Close()
	code := "from camp_sdk import camp\ntry:\n    camp.read('/a')\nexcept RuntimeError as err:\n    result = str(err)\nresult"
	out, err := pool.Execute(context.Background(), code, func(context.Context, string, map[string]any) (any, error) {
		return nil, camp.ErrConflict
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Value != "conflict" {
		t.Fatalf("user code cannot distinguish conflict: %#v", out.Value)
	}
}

func TestRealMontyInternalCallbackDetailHiddenFromUserCode(t *testing.T) {
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("CAMP_TEST_PYTHON required for real Monty")
	}
	script, err := filepath.Abs("../../runner/camp_runner.py")
	if err != nil {
		t.Fatal(err)
	}
	pool := New(Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 1})
	defer pool.Close()
	code := "from camp_sdk import camp\ntry:\n    camp.read('/a')\nexcept RuntimeError as err:\n    result = str(err)\nresult"
	out, err := pool.Execute(context.Background(), code, func(context.Context, string, map[string]any) (any, error) {
		return nil, errors.New("open /synthetic/private/storage/HEAD: permission denied")
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Value != "Camp SDK call failed" {
		t.Fatalf("internal callback detail visible to user code: %#v", out.Value)
	}
	if strings.Contains(fmt.Sprint(out.Value), "/synthetic/private") {
		t.Fatalf("internal path visible to user code: %#v", out.Value)
	}
}

// Addressed requests through the real sandbox: the positional third argument
// stays the legacy free-text to, to_subject is keyword-only, and inbox/ack
// reach the broker with their arguments.
func TestRealMontyAddressedRequests(t *testing.T) {
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("CAMP_TEST_PYTHON required for real Monty")
	}
	script, err := filepath.Abs("../../runner/camp_runner.py")
	if err != nil {
		t.Fatal(err)
	}
	pool := New(Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 1})
	defer pool.Close()
	ctx := context.Background()
	type call struct {
		method string
		args   map[string]any
	}
	var calls []call
	cb := func(ctx context.Context, method string, args map[string]any) (any, error) {
		calls = append(calls, call{method, args})
		if method == "inbox" {
			return map[string]any{"items": []any{}, "truncated": false, "snapshot": "top"}, nil
		}
		return map[string]any{"staged": true}, nil
	}
	code := `from camp_sdk import camp
camp.comment('/d', 'hello', 'legacy')
camp.comment('/d', 'hello', to='reviewer', revision='r1')
camp.comment('/d', 'hello', to_subject='agent-bob', thread_root='root')
camp.inbox(cursor='tok', limit=5)
camp.ack('req-1', 'seen', 'on it')
camp.inbox()
[1, 2, 3]`
	result, err := pool.Execute(ctx, code, cb)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if len(calls) != 6 {
		t.Fatalf("calls: %d %+v", len(calls), calls)
	}
	// The positional third argument stays the free-text to; to_subject is empty.
	if calls[0].method != "comment" || calls[0].args["to"] != "legacy" || calls[0].args["to_subject"] != "" {
		t.Fatalf("legacy positional call: %+v", calls[0])
	}
	if calls[1].args["to"] != "reviewer" || calls[1].args["revision"] != "r1" || calls[1].args["to_subject"] != "" {
		t.Fatalf("legacy keyword call: %+v", calls[1])
	}
	if calls[2].args["to_subject"] != "agent-bob" || calls[2].args["to"] != "" || calls[2].args["thread_root"] != "root" {
		t.Fatalf("addressed call: %+v", calls[2])
	}
	if calls[3].method != "inbox" || calls[3].args["cursor"] != "tok" || calls[3].args["limit"] != float64(5) {
		t.Fatalf("inbox call: %+v", calls[3])
	}
	if calls[4].method != "ack" || calls[4].args["request_id"] != "req-1" || calls[4].args["state"] != "seen" || calls[4].args["note"] != "on it" {
		t.Fatalf("ack call: %+v", calls[4])
	}
	if calls[5].method != "inbox" || calls[5].args["cursor"] != "" || calls[5].args["limit"] != float64(20) {
		t.Fatalf("default inbox call: %+v", calls[5])
	}
	_ = result
}

// The neutral hint for a request missing from the session snapshot reaches
// the sandbox verbatim and names camp.refresh().
func TestRealMontyRequestUnavailableText(t *testing.T) {
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("CAMP_TEST_PYTHON required for real Monty")
	}
	script, err := filepath.Abs("../../runner/camp_runner.py")
	if err != nil {
		t.Fatal(err)
	}
	pool := New(Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 1})
	defer pool.Close()
	result, err := pool.Execute(context.Background(), `from camp_sdk import camp
try:
    camp.ack('req-1', 'seen')
except Exception as exc:
    msg = str(exc)
else:
    raise SystemExit('expected an error')
{'has_refresh': 'camp.refresh()' in msg, 'text': msg[:40]}`, func(context.Context, string, map[string]any) (any, error) {
		return nil, camp.ErrRequestUnavailable
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := result.Value.(map[string]any)
	if text, _ := got["text"].(string); got["has_refresh"] != true || !strings.HasPrefix(text, "request unavailable in this session") {
		t.Fatalf("sandbox saw %#v", got)
	}
}

// The legacy-session refusal reaches the sandbox verbatim and names camp.patch().
func TestRealMontyLegacyCoverageText(t *testing.T) {
	python := os.Getenv("CAMP_TEST_PYTHON")
	if python == "" {
		t.Skip("CAMP_TEST_PYTHON required for real Monty")
	}
	script, err := filepath.Abs("../../runner/camp_runner.py")
	if err != nil {
		t.Fatal(err)
	}
	pool := New(Config{Python: python, Script: script, Monty: filepath.Join(filepath.Dir(python), "monty"), Workers: 1})
	defer pool.Close()
	result, err := pool.Execute(context.Background(), `from camp_sdk import camp
try:
    camp.write('/d', 'replacement')
except Exception as exc:
    msg = str(exc)
else:
    raise SystemExit('expected an error')
{'has_patch': 'camp.patch()' in msg, 'has_full': 'in full' in msg, 'text': msg[:44]}`, func(context.Context, string, map[string]any) (any, error) {
		return nil, camp.ErrLegacyCoverage
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := result.Value.(map[string]any)
	if text, _ := got["text"].(string); got["has_patch"] != true || got["has_full"] != true || !strings.HasPrefix(text, "Read the current revision in full before") {
		t.Fatalf("sandbox saw %#v", got)
	}
}
