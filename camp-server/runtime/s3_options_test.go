package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/denisqq/agent-camp/camp-server/objectstore"
	"github.com/denisqq/agent-camp/internal/config"
)

func TestS3RuntimePassesSessionTokenAndSDKOptions(t *testing.T) {
	const sessionToken = "temporary-test-token"
	t.Setenv("AWS_ACCESS_KEY_ID", "temporary-test-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "temporary-test-secret")
	t.Setenv("AWS_SESSION_TOKEN", sessionToken)
	t.Setenv("AWS_REGION", "us-west-2")
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	t.Setenv("CAMP_S3_ADDRESSING_STYLE", "")
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead || r.URL.Path != "/camp-bucket" || r.Header.Get("X-Amz-Security-Token") != sessionToken {
			http.Error(w, "unexpected S3 request", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer endpoint.Close()
	cfg := config.Defaults(t.TempDir())
	cfg.Storage.Mode = "s3"
	cfg.Storage.Endpoint = endpoint.URL
	cfg.Storage.Bucket = "camp-bucket"

	for _, tc := range []struct {
		style string
		path  bool
	}{{"", true}, {"path", true}, {"virtual-hosted", false}} {
		t.Run(fmt.Sprintf("style=%s", tc.style), func(t *testing.T) {
			t.Setenv("CAMP_S3_ADDRESSING_STYLE", tc.style)
			store, err := OpenStore(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			s3 := store.(*objectstore.S3)
			options := s3.Client.Options()
			if options.UsePathStyle != tc.path || options.Retryer.MaxAttempts() != 1 || options.Region != "us-west-2" {
				t.Fatalf("unexpected S3 settings: path=%t max attempts=%d region=%s", options.UsePathStyle, options.Retryer.MaxAttempts(), options.Region)
			}
			if tc.path {
				if err := s3.EnsureBucket(context.Background()); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	t.Setenv("CAMP_S3_ADDRESSING_STYLE", "typo")
	if _, err := OpenStore(context.Background(), cfg); err == nil {
		t.Fatal("invalid addressing style was accepted")
	}
}
