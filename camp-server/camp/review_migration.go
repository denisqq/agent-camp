package camp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

const reviewIndexReady = "review-index/v1/ready"

func legacyReviewKey(record Record) string {
	target := str(record.Metadata, "about_record")
	if record.Deleted || record.Kind != "message" || !safeID.MatchString(target) ||
		!pathUnder(record.Path, "/discussions") || strings.HasPrefix(record.Path, reviewPrefix) {
		return ""
	}
	return legacyReviewPrefix(target) + record.Path
}

func legacyReviewPrefix(document string) string { return "review-index/v1/doc/" + document + "/" }

func (s *Store) hasReviewIndex(ctx context.Context, snap Snapshot) (bool, error) {
	var ready bool
	err := s.ControlGet(ctx, snap, reviewIndexReady, &ready)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return ready, err
}

// MigrateReviewIndex backfills pointers without rewriting message revisions.
// Publish only if the scanned HEAD is still current.
func (s *Store) MigrateReviewIndex(ctx context.Context, space string) error {
	snap, err := s.Load(ctx, space)
	if err != nil {
		return err
	}
	ready, err := s.hasReviewIndex(ctx, snap)
	if err != nil || ready {
		return err
	}
	for after := ""; ; {
		records, next, err := s.List(ctx, snap, "/discussions", after, 256)
		if err != nil {
			return err
		}
		for _, record := range records {
			if key := legacyReviewKey(record); key != "" {
				if err := s.ControlSet(ctx, &snap, key, record.ID); err != nil {
					return err
				}
			}
		}
		if next == "" {
			break
		}
		after = next
	}
	if err := s.ControlSet(ctx, &snap, reviewIndexReady, true); err != nil {
		return err
	}
	_, err = s.Commit(ctx, snap, nil, "", Receipt{}, &snap.Space)
	return err
}

func (s *Store) indexedLegacyReviews(ctx context.Context, snap Snapshot, doc, after string, limit int) ([]Record, string, error) {
	prefix := legacyReviewPrefix(doc)
	if after != "" {
		after = prefix + after
	}
	entries, err := s.ControlPage(ctx, snap, prefix, after, limit)
	if err != nil {
		return nil, "", err
	}
	records := make([]Record, 0, len(entries))
	for _, entry := range entries {
		var id string
		if err := json.Unmarshal(entry.Value, &id); err != nil {
			return nil, "", err
		}
		record, err := s.Record(ctx, snap, id)
		if err != nil {
			return nil, "", err
		}
		records = append(records, record)
	}
	if len(entries) == limit {
		return records, strings.TrimPrefix(entries[len(entries)-1].Key, prefix), nil
	}
	return records, "", nil
}
