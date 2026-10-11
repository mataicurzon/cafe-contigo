package store_test

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestSessionPeopleMetricsWithPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set TEST_DATABASE_URL to a migrated Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	repo := store.Store{Queries: database.New(pool)}
	suffix := strings.ToLower(rand.Text())
	joinedEarly := time.Date(2026, time.September, 30, 10, 0, 0, 0, time.UTC)
	joinedLate := joinedEarly.Add(time.Hour)

	createTenant := func(label string) string {
		t.Helper()
		var id string
		err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Metrics test', 'hash') RETURNING id::text`, "metrics-"+label+"-"+suffix).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cleanupCancel()
			if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE id = $1", id); err != nil {
				t.Errorf("clean up metrics tenant: %v", err)
			}
		})
		return id
	}
	createSession := func(tenant, label string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Metrics test', 'OPEN') RETURNING id::text`,
			tenant, "metrics-"+label+"-"+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	createParticipant := func(tenant, session, name string, joined time.Time) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO participants
			(tenant_id, session_id, display_name, normalized_display_name, joined_at)
			VALUES ($1, $2, $3, lower($3), $4) RETURNING id::text`,
			tenant, session, name, joined).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	addAdjustment := func(tenant, session, participant string, amount int) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
			(tenant_id, session_id, participant_id, amount, reason)
			VALUES ($1, $2, $3, $4, 'ADMIN_ADJUSTMENT')`,
			tenant, session, participant, amount); err != nil {
			t.Fatal(err)
		}
	}
	createChallenge := func(tenant, session string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO challenges
			(tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy)
			VALUES ($1, $2, 'Metrics challenge', 1, 'NONE', 'REPEATABLE') RETURNING id::text`,
			tenant, session).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	addCompletion := func(tenant, session, challenge, participant, status string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO challenge_completions
			(tenant_id, session_id, challenge_id, participant_id, status)
			VALUES ($1, $2, $3, $4, $5) RETURNING id::text`,
			tenant, session, challenge, participant, status).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	read := func(tenant, session string) store.SessionPeopleMetrics {
		t.Helper()
		metrics, err := repo.GetSessionPeopleMetrics(ctx, tenant, session)
		if err != nil {
			t.Fatal(err)
		}
		return metrics
	}

	tenantA := createTenant("a")
	tenantB := createTenant("b")
	sessionA := createSession(tenantA, "a")
	sessionB := createSession(tenantA, "b")
	sessionC := createSession(tenantB, "c")
	if got := read(tenantA, sessionA); got.TotalCreditsSpent != 0 || got.Richest != nil || got.Poorest != nil ||
		got.TopChallengeCompleter != nil || got.Earliest != nil || got.Latest != nil {
		t.Fatalf("empty session winners = %+v", got)
	}

	alex := createParticipant(tenantA, sessionA, "Alex", joinedEarly)
	got := read(tenantA, sessionA)
	if got.Richest == nil || got.Richest.ParticipantID != alex || got.Richest.Balance != 0 ||
		got.Poorest == nil || got.Poorest.ParticipantID != alex || got.Poorest.Balance != 0 ||
		got.Earliest == nil || got.Earliest.ParticipantID != alex ||
		got.Latest == nil || got.Latest.ParticipantID != alex || got.TopChallengeCompleter != nil {
		t.Fatalf("one idle participant = %+v", got)
	}
	if !got.Earliest.JoinedAt.Equal(joinedEarly) {
		t.Fatalf("joined time = %s, want %s", got.Earliest.JoinedAt, joinedEarly)
	}

	blair := createParticipant(tenantA, sessionA, "Blair", joinedLate)
	casey := createParticipant(tenantA, sessionA, "Casey", joinedLate)
	firstLate := blair
	if casey < blair {
		firstLate = casey
	}
	got = read(tenantA, sessionA)
	if got.Richest.ParticipantID != alex || got.Poorest.ParticipantID != alex ||
		got.Earliest.ParticipantID != alex || got.Latest.ParticipantID != firstLate {
		t.Fatalf("zero-balance and timestamp ties = %+v", got)
	}

	setActive := func(participant string, active bool) {
		t.Helper()
		if _, err := repo.SetParticipantActive(ctx, tenantA, sessionA, participant, active); err != nil {
			t.Fatal(err)
		}
	}
	setActive(alex, false)
	got = read(tenantA, sessionA)
	if got.Earliest == nil || got.Earliest.ParticipantID != firstLate || !got.Earliest.JoinedAt.Equal(joinedLate) {
		t.Fatalf("earliest active participant and timestamp tie = %+v", got.Earliest)
	}
	setActive(blair, false)
	setActive(casey, false)
	got = read(tenantA, sessionA)
	if got.Earliest != nil || got.Latest == nil || got.Latest.ParticipantID != firstLate {
		t.Fatalf("all inactive participants = %+v", got)
	}
	setActive(alex, true)
	got = read(tenantA, sessionA)
	if got.Earliest == nil || got.Earliest.ParticipantID != alex || !got.Earliest.JoinedAt.Equal(joinedEarly) {
		t.Fatalf("reactivated earliest participant = %+v", got.Earliest)
	}
	setActive(blair, true)
	setActive(casey, true)

	addAdjustment(tenantA, sessionA, blair, 5)
	addAdjustment(tenantA, sessionA, blair, -2)
	addAdjustment(tenantA, sessionA, casey, 3)
	got = read(tenantA, sessionA)
	if got.Richest.ParticipantID != firstLate || got.Richest.Balance != 3 ||
		got.Poorest.ParticipantID != alex || got.Poorest.Balance != 0 {
		t.Fatalf("signed balances and balance tie = %+v", got)
	}
	addAdjustment(tenantA, sessionA, blair, 1)
	got = read(tenantA, sessionA)
	if got.Richest.ParticipantID != blair || got.Richest.Balance != 4 {
		t.Fatalf("committed adjustment did not update richest = %+v", got.Richest)
	}

	challenge := createChallenge(tenantA, sessionA)
	firstBlairCompletion := addCompletion(tenantA, sessionA, challenge, blair, "ACCEPTED")
	addCompletion(tenantA, sessionA, challenge, blair, "ACCEPTED")
	addCompletion(tenantA, sessionA, challenge, casey, "ACCEPTED")
	addCompletion(tenantA, sessionA, challenge, casey, "ACCEPTED")
	got = read(tenantA, sessionA)
	if got.TopChallengeCompleter == nil || got.TopChallengeCompleter.ParticipantID != firstLate || got.TopChallengeCompleter.Count != 2 {
		t.Fatalf("accepted repeatable completion tie = %+v", got.TopChallengeCompleter)
	}
	if _, err := pool.Exec(ctx, `UPDATE challenge_completions SET status = 'REVOKED' WHERE id = $1`, firstBlairCompletion); err != nil {
		t.Fatal(err)
	}
	got = read(tenantA, sessionA)
	if got.TopChallengeCompleter.ParticipantID != casey || got.TopChallengeCompleter.Count != 2 {
		t.Fatalf("revoked completion still counted = %+v", got.TopChallengeCompleter)
	}
	if _, err := pool.Exec(ctx, `UPDATE participants SET is_active = false WHERE id = $1`, casey); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE challenges SET is_active = false WHERE id = $1`, challenge); err != nil {
		t.Fatal(err)
	}
	got = read(tenantA, sessionA)
	if got.TopChallengeCompleter.ParticipantID != casey || got.Latest.ParticipantID != firstLate {
		t.Fatalf("inactive history disappeared = %+v", got)
	}

	revokedAlex := addCompletion(tenantA, sessionA, challenge, alex, "REVOKED")
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason, challenge_completion_id)
		VALUES ($1, $2, $3, 7, 'CHALLENGE_REWARD', $4)`, tenantA, sessionA, alex, revokedAlex); err != nil {
		t.Fatal(err)
	}
	got = read(tenantA, sessionA)
	if got.TotalCreditsSpent != 0 || got.Richest.ParticipantID != alex || got.Richest.Balance != 7 || got.TopChallengeCompleter.ParticipantID != casey {
		t.Fatalf("revoked completion reward and count = %+v", got)
	}
	var orderID string
	if err := pool.QueryRow(ctx, `INSERT INTO orders
		(tenant_id, session_id, participant_id, total_amount, queue_position)
		VALUES ($1, $2, $3, 2, 1) RETURNING id::text`, tenantA, sessionA, alex).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason, order_id)
		VALUES ($1, $2, $3, -2, 'ORDER_SPEND', $4)`, tenantA, sessionA, alex, orderID); err != nil {
		t.Fatal(err)
	}
	got = read(tenantA, sessionA)
	if got.TotalCreditsSpent != 2 || got.Richest.ParticipantID != alex || got.Richest.Balance != 5 {
		t.Fatalf("order spend missing from balance = %+v", got.Richest)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason, order_id)
		VALUES ($1, $2, $3, 2, 'ORDER_REFUND', $4)`, tenantA, sessionA, alex, orderID); err != nil {
		t.Fatal(err)
	}
	got = read(tenantA, sessionA)
	if got.TotalCreditsSpent != 2 || got.Richest.ParticipantID != alex || got.Richest.Balance != 7 {
		t.Fatalf("order refund missing from balance = %+v", got.Richest)
	}

	for _, scope := range []struct{ tenant, session, name string }{
		{tenantA, sessionB, "Same tenant"}, {tenantB, sessionC, "Other tenant"},
	} {
		person := createParticipant(scope.tenant, scope.session, scope.name, joinedEarly.Add(-time.Hour))
		addAdjustment(scope.tenant, scope.session, person, 1000)
		var foreignOrder string
		if err := pool.QueryRow(ctx, `INSERT INTO orders (tenant_id, session_id, participant_id, total_amount, queue_position)
			VALUES ($1, $2, $3, 1000, 1) RETURNING id::text`, scope.tenant, scope.session, person).Scan(&foreignOrder); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.InsertOrderSpend(ctx, scope.tenant, scope.session, person, foreignOrder); err != nil {
			t.Fatal(err)
		}
		foreignChallenge := createChallenge(scope.tenant, scope.session)
		for range 4 {
			addCompletion(scope.tenant, scope.session, foreignChallenge, person, "ACCEPTED")
		}
	}
	got = read(tenantA, sessionA)
	if got.TotalCreditsSpent != 2 || got.Richest.ParticipantID != alex || got.Richest.Balance != 7 ||
		got.TopChallengeCompleter.ParticipantID != casey || got.TopChallengeCompleter.Count != 2 ||
		got.Earliest.ParticipantID != alex {
		t.Fatalf("cross-session or cross-tenant contamination = %+v", got)
	}
	if got := read(tenantB, sessionA); got.TotalCreditsSpent != 0 || got.Richest != nil || got.TopChallengeCompleter != nil || got.Earliest != nil {
		t.Fatalf("mismatched tenant/session returned winners = %+v", got)
	}

	// Historical gross spending includes inactive guests and cancelled orders,
	// and uses a bigint aggregate even when totals exceed a single int32 price.
	for i, amount := range []int{0, 3, 1_500_000_000, 1_500_000_000} {
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO orders
			(tenant_id, session_id, participant_id, total_amount, queue_position, status)
			VALUES ($1, $2, $3, $4, $5, 'CANCELLED') RETURNING id::text`, tenantA, sessionA, casey, amount, i+2).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if amount > 0 {
			if _, err := repo.InsertOrderSpend(ctx, tenantA, sessionA, casey, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := read(tenantA, sessionA); got.TotalCreditsSpent != 3_000_000_005 {
		t.Fatalf("gross spend excluded cancelled/inactive history or overflowed: %d", got.TotalCreditsSpent)
	}
}
