package camp

import (
	"errors"
	"strings"
	"testing"
)

func TestWorkspaceActivityFollowsAcceptedCommitsAndReviewAccess(t *testing.T) {
	b, alice, bob := workspace(t, "commenter")
	ctx := t.Context()
	e, err := b.Begin(ctx, bob, "alice")
	if err != nil {
		t.Fatal(err)
	}
	out, err := b.Call(ctx, e, "comment", map[string]any{
		"path": "/project/plan", "text": "review note", "start_line": 1, "end_line": 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	created := out.(map[string]any)["id"].(string)
	accepted, err := b.Finish(ctx, e, ID(), Receipt{})
	if err != nil {
		t.Fatal(err)
	}

	e, err = b.Begin(ctx, bob, "alice")
	if err != nil {
		t.Fatal(err)
	}
	out, err = b.Call(ctx, e, "activity", map[string]any{"limit": 1})
	if err != nil {
		t.Fatal(err)
	}
	page := out.(map[string]any)
	items := page["items"].([]activityItem)
	doc, err := b.Store.RecordByPath(ctx, accepted, "/project/plan")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || page["truncated"] != true {
		t.Fatalf("unexpected page: %+v", page)
	}
	item := items[0]
	if item.Action != "commented" || item.Actor != "bob" || item.Path != doc.Path ||
		item.DocumentID != doc.ID || item.Commit != accepted.Commit || item.Revision == created || item.Time.IsZero() {
		t.Fatalf("unexpected activity: %+v", item)
	}

	out, err = b.Call(ctx, e, "activity", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range out.(map[string]any)["items"].([]activityItem) {
		if strings.HasPrefix(event.Path, "/project/private") {
			t.Fatalf("private activity disclosed: %+v", event)
		}
	}

	owner, err := b.Begin(ctx, alice, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = b.Call(ctx, owner, "annotate", map[string]any{
		"path": "/project", "metadata": map[string]any{"access": map[string]any{"visibility": "closed"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = b.Finish(ctx, owner, ID(), Receipt{}); err != nil {
		t.Fatal(err)
	}
	if err = b.CheckDependencies(ctx, bob, e.Dependencies); !errors.Is(err, ErrDenied) {
		t.Fatalf("cached activity survived revocation: %v", err)
	}
	out, err = b.Call(ctx, e, "activity", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range out.(map[string]any)["items"].([]activityItem) {
		if strings.HasPrefix(event.Path, "/project") || event.Action == "commented" {
			t.Fatalf("revoked activity disclosed: %+v", event)
		}
	}
}
