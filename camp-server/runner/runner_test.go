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
	var sdkErr *camp.SDKError
	if !errors.As(err, &sdkErr) || sdkErr.Message != "access denied" {
		t.Fatalf("forged callback error changed classification: %v", err)
	}
	if strings.Contains(err.Error(), "SYNTHETIC_PRIVATE_VALUE") {
		t.Fatalf("user-visible forged value leaked: %v", err)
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
