package store_test

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/database"
)

// Run against a migrated disposable Postgres database via TEST_DATABASE_URL.
func TestChallengePersistenceWithPostgres(t *testing.T) {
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
	queries := database.New(pool)
	suffix := strings.ToLower(rand.Text())
	newTenant := func(name string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Challenge test', 'hash') RETURNING id::text`, name+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	newSession := func(tenant, name string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Challenge test', 'OPEN') RETURNING id::text`, tenant, name+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	uuid := func(value string) pgtype.UUID {
		t.Helper()
		var id pgtype.UUID
		if err := id.Scan(value); err != nil {
			t.Fatal(err)
		}
		return id
	}
	tenantA := newTenant("challenge-a-")
	tenantB := newTenant("challenge-b-")
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE id = ANY($1::uuid[])", []string{tenantA, tenantB}); err != nil {
			t.Errorf("clean up challenge tenants: %v", err)
		}
	})
	sessionA := newSession(tenantA, "challenge-session-a-")
	sessionB := newSession(tenantB, "challenge-session-b-")
	var participantA, participantB string
	for _, row := range []struct {
		tenant, session, name string
		dest                  *string
	}{
		{tenantA, sessionA, "Alex", &participantA},
		{tenantB, sessionB, "Blair", &participantB},
	} {
		if err := pool.QueryRow(ctx, `INSERT INTO participants
			(tenant_id, session_id, display_name, normalized_display_name)
			VALUES ($1, $2, $3, lower($3)) RETURNING id::text`, row.tenant, row.session, row.name).Scan(row.dest); err != nil {
			t.Fatal(err)
		}
	}
	challenge, err := queries.CreateChallenge(ctx, database.CreateChallengeParams{
		TenantID: uuid(tenantA), SessionID: uuid(sessionA), Title: "Meet a guest",
		Description: "Say hello", RewardAmount: 5, EvidenceType: "TEXT",
		RepeatPolicy: "ONCE_PER_PARTICIPANT", IsActive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if challenge.ID.String() == "" || challenge.RewardAmount != 5 {
		t.Fatalf("created challenge: %+v", challenge)
	}
	for _, bad := range []struct {
		title            string
		reward           int
		evidence, repeat string
	}{
		{" ", 1, "NONE", "ONCE_PER_PARTICIPANT"},
		{"Bad reward", -1, "NONE", "ONCE_PER_PARTICIPANT"},
		{"Bad evidence", 1, "BAD", "ONCE_PER_PARTICIPANT"},
		{"Bad repeat", 1, "NONE", "BAD"},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO challenges
			(tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy)
			VALUES ($1, $2, $3, $4, $5, $6)`, tenantA, sessionA,
			bad.title, bad.reward, bad.evidence, bad.repeat); err == nil {
			t.Fatalf("invalid challenge inserted: %+v", bad)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO challenges
		(tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy)
		VALUES ($1, $2, 'Foreign', 1, 'NONE', 'ONCE_PER_PARTICIPANT')`, tenantB, sessionA); err == nil {
		t.Fatal("challenge with mismatched tenant/session inserted")
	}
	if rows, err := queries.ListAdminChallenges(ctx, database.ListAdminChallengesParams{
		TenantID: uuid(tenantB), SessionID: uuid(sessionA),
	}); err != nil || len(rows) != 0 {
		t.Fatalf("foreign admin list = %v, %v", rows, err)
	}
	if rows, err := queries.ListParticipantChallenges(ctx, database.ListParticipantChallengesParams{
		TenantID: uuid(tenantA), SessionID: uuid(sessionA), ParticipantID: uuid(participantA),
	}); err != nil || len(rows) != 1 || rows[0].Completed {
		t.Fatalf("initial participant list = %v, %v", rows, err)
	}
	var completion string
	if err := pool.QueryRow(ctx, `INSERT INTO challenge_completions
		(tenant_id, session_id, challenge_id, participant_id, response)
		VALUES ($1, $2, $3, $4, '{"text":"hello"}') RETURNING id::text`,
		tenantA, sessionA, challenge.ID.String(), participantA).Scan(&completion); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO challenge_completions
		(tenant_id, session_id, challenge_id, participant_id)
		VALUES ($1, $2, $3, $4)`, tenantA, sessionA, challenge.ID.String(), participantB); err == nil {
		t.Fatal("completion with foreign participant inserted")
	}
	if rows, err := queries.ListParticipantChallenges(ctx, database.ListParticipantChallengesParams{
		TenantID: uuid(tenantA), SessionID: uuid(sessionA), ParticipantID: uuid(participantA),
	}); err != nil || len(rows) != 1 || !rows[0].Completed {
		t.Fatalf("completed participant list = %v, %v", rows, err)
	}
	if count, err := queries.CountAcceptedChallengesByParticipant(ctx, database.CountAcceptedChallengesByParticipantParams{
		TenantID: uuid(tenantA), SessionID: uuid(sessionA), ParticipantID: uuid(participantA),
	}); err != nil || count != 1 {
		t.Fatalf("completion count = %d, %v", count, err)
	}
	insertReward := func(participant string) error {
		_, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
			(tenant_id, session_id, participant_id, amount, reason, challenge_completion_id)
			VALUES ($1, $2, $3, 5, 'CHALLENGE_REWARD', $4)`, tenantA, sessionA, participant, completion)
		return err
	}
	if err := insertReward(participantA); err != nil {
		t.Fatal(err)
	}
	if err := insertReward(participantA); err == nil {
		t.Fatal("duplicate reward inserted")
	}
	if err := insertReward(participantB); err == nil {
		t.Fatal("reward linked to foreign participant inserted")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason)
		VALUES ($1, $2, $3, 5, 'CHALLENGE_REWARD')`, tenantA, sessionA, participantA); err == nil {
		t.Fatal("unlinked challenge reward inserted")
	}
}
