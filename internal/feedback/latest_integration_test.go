package feedback

import (
	"context"
	"errors"
	"testing"
)

func TestLatestRequestsIntegration(t *testing.T) {
	store, pool := integrationStore(t)
	ctx := context.Background()
	// The two most recent invitations on "desk" have identical timestamps.
	// A historical answer stays answered even after its original deadline.
	_, err := pool.Exec(ctx, `
		INSERT INTO rating_requests (id, device_id, status, created_at, expires_at, answered_at) VALUES
		('old', 'desk', 'expired', now()-interval '2 days', now()-interval '1 day', NULL),
		('a', 'desk', 'expired', now()-interval '5 minutes', now()-interval '4 minutes', NULL),
		('b', 'desk', 'answered', now()-interval '5 minutes', now()-interval '4 minutes', now()-interval '270 seconds'),
		('shown', 'left', 'displayed', now()-interval '1 minute', now()-interval '30 seconds', NULL),
		('new', 'right', 'pending', now(), now()+interval '1 hour', NULL);
		INSERT INTO ratings (request_id, score) VALUES ('b', 4)`)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := store.GetLatestRequests(ctx, []string{"left", "missing", "right", "desk"})
	if err != nil {
		t.Fatal(err)
	}
	if len(latest) != 3 || latest["missing"] != nil {
		t.Fatalf("unexpected devices: %+v", latest)
	}
	if got := latest["desk"]; got == nil || got.ID != "b" || got.Status != StatusAnswered || got.Score == nil || *got.Score != 4 {
		t.Fatalf("latest answer: %+v", got)
	}
	if got := latest["right"]; got == nil || got.ID != "new" || got.Status != StatusPending {
		t.Fatalf("pending: %+v", got)
	}
	if got := latest["left"]; got == nil || got.ID != "shown" || got.Status != StatusExpired {
		t.Fatalf("expired: %+v", got)
	}
	var status string
	if err := pool.QueryRow(ctx, "SELECT status FROM rating_requests WHERE id='shown'").Scan(&status); err != nil || status != StatusDisplayed {
		t.Fatalf("admin read changed stored status: %q, %v", status, err)
	}
	if rows, err := store.GetLatestRequests(ctx, nil); err != nil || len(rows) != 0 {
		t.Fatalf("empty batch: %+v, %v", rows, err)
	}
	if _, err := store.GetLatestRequests(ctx, []string{"desk", " "}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("invalid device: %v", err)
	}
}
