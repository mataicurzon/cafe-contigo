package store_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

// Run against a migrated disposable Postgres database via TEST_DATABASE_URL.
func TestParticipantStoreWithPostgres(t *testing.T) {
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

	suffix := strings.ToLower(rand.Text())
	newTenant := func(slug string) string {
		t.Helper()
		var id string
		err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Participant test', 'test-hash') RETURNING id::text`, slug).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cleanupCancel()
			if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE id = $1", id); err != nil {
				t.Errorf("clean up tenant: %v", err)
			}
		})
		return id
	}
	newSession := func(tenantID, slug string) string {
		t.Helper()
		var id string
		err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Participant test session', 'OPEN') RETURNING id::text`, tenantID, slug).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}

	tenantA := newTenant("participant-test-a-" + suffix)
	tenantB := newTenant("participant-test-b-" + suffix)
	sessionA := newSession(tenantA, "participant-test-session-a-"+suffix)
	sessionB := newSession(tenantA, "participant-test-session-b-"+suffix)
	sessionC := newSession(tenantB, "participant-test-session-c-"+suffix)
	repository := store.Store{Queries: database.New(pool)}

	rawToken := "private-browser-token"
	hashBytes := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(hashBytes[:])
	person, err := repository.CreateParticipant(ctx, tenantA, sessionA, store.CreateParticipantInput{
		DisplayName: "Alex", NormalizedDisplayName: "alex", TokenHash: tokenHash,
	})
	if err != nil {
		t.Fatal(err)
	}
	if person.ID == "" || person.TenantID != tenantA || person.SessionID != sessionA || person.DisplayName != "Alex" {
		t.Fatalf("unexpected participant: %+v", person)
	}

	var persistedHash string
	if err := pool.QueryRow(ctx, "SELECT browser_token_hash FROM participants WHERE id = $1", person.ID).Scan(&persistedHash); err != nil {
		t.Fatal(err)
	}
	if persistedHash != tokenHash || persistedHash == rawToken {
		t.Fatalf("persisted token value does not match the supplied hash")
	}

	byName, err := repository.GetParticipantByName(ctx, tenantA, sessionA, "alex")
	if err != nil || byName.ID != person.ID {
		t.Fatalf("GetParticipantByName = %+v, %v", byName, err)
	}
	byToken, err := repository.GetParticipantByTokenHash(ctx, tenantA, sessionA, tokenHash)
	if err != nil || byToken.ID != person.ID {
		t.Fatalf("GetParticipantByTokenHash = %+v, %v", byToken, err)
	}
	for _, scope := range [][2]string{{tenantA, sessionB}, {tenantB, sessionA}} {
		if _, err := repository.GetParticipantByName(ctx, scope[0], scope[1], "alex"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("name lookup outside session = %v, want not found", err)
		}
		if _, err := repository.GetParticipantByTokenHash(ctx, scope[0], scope[1], tokenHash); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("token lookup outside session = %v, want not found", err)
		}
	}

	if _, err := repository.CreateParticipant(ctx, tenantA, sessionA, store.CreateParticipantInput{
		DisplayName: "ALEX", NormalizedDisplayName: "alex",
	}); !errors.Is(err, store.ErrParticipantNameConflict) {
		t.Fatalf("duplicate normalized name = %v, want conflict", err)
	}
	if _, err := repository.CreateParticipant(ctx, tenantB, sessionC, store.CreateParticipantInput{
		DisplayName: "Alex", NormalizedDisplayName: "alex",
	}); err != nil {
		t.Fatalf("same name in another session: %v", err)
	}
	if _, err := repository.CreateParticipant(ctx, tenantB, sessionA, store.CreateParticipantInput{
		DisplayName: "Foreign", NormalizedDisplayName: "foreign",
	}); err == nil {
		t.Fatal("mismatched tenant/session insert succeeded")
	}

	const contenders = 8
	results := make(chan error, contenders)
	var workers sync.WaitGroup
	for range contenders {
		workers.Add(1)
		go func() {
			defer workers.Done()
			_, err := repository.CreateParticipant(ctx, tenantA, sessionB, store.CreateParticipantInput{
				DisplayName: "Racer", NormalizedDisplayName: "racer",
			})
			results <- err
		}()
	}
	workers.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, store.ErrParticipantNameConflict) {
			t.Fatalf("concurrent insert = %v, want name conflict", err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent insert successes = %d, want 1", successes)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM participants
		WHERE session_id = $1 AND normalized_display_name = 'racer'`, sessionB).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("concurrent insert rows = %d, want 1", count)
	}

	newHashBytes := sha256.Sum256([]byte("replacement"))
	newHash := hex.EncodeToString(newHashBytes[:])
	rotated, err := repository.RotateParticipantToken(ctx, tenantA, sessionA, person.ID, "alex", newHash)
	if err != nil || rotated.ID != person.ID {
		t.Fatalf("RotateParticipantToken = %+v, %v", rotated, err)
	}
	if _, err := repository.GetParticipantByTokenHash(ctx, tenantA, sessionA, tokenHash); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old token lookup = %v, want not found", err)
	}
	if _, err := repository.GetParticipantByTokenHash(ctx, tenantA, sessionA, newHash); err != nil {
		t.Fatalf("new token lookup: %v", err)
	}
	if _, err := repository.RotateParticipantToken(ctx, tenantA, sessionB, person.ID, "alex", tokenHash); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-session token rotation = %v, want not found", err)
	}

	balance, err := repository.GetParticipantBalance(ctx, tenantA, sessionA, person.ID)
	if err != nil || balance != 0 {
		t.Fatalf("empty ledger balance = %d, %v; want 0", balance, err)
	}
	for _, amount := range []int{5, -2} {
		if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
			(tenant_id, session_id, participant_id, amount, reason)
			VALUES ($1, $2, $3, $4, 'ADMIN_ADJUSTMENT')`, tenantA, sessionA, person.ID, amount); err != nil {
			t.Fatal(err)
		}
	}
	balance, err = repository.GetParticipantBalance(ctx, tenantA, sessionA, person.ID)
	if err != nil || balance != 3 {
		t.Fatalf("signed ledger balance = %d, %v; want 3", balance, err)
	}
	balance, err = repository.GetParticipantBalance(ctx, tenantA, sessionB, person.ID)
	if err != nil || balance != 0 {
		t.Fatalf("cross-session ledger balance = %d, %v; want 0", balance, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason)
		VALUES ($1, $2, $3, 1, 'ADMIN_ADJUSTMENT')`, tenantA, sessionB, person.ID); err == nil {
		t.Fatal("ledger entry with mismatched participant/session succeeded")
	}
	second, err := repository.CreateParticipant(ctx, tenantA, sessionA, store.CreateParticipantInput{
		DisplayName: "Blair", NormalizedDisplayName: "blair",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.RenameParticipant(ctx, tenantA, sessionA, second.ID, "Alex", "alex"); !errors.Is(err, store.ErrParticipantNameConflict) {
		t.Fatalf("rename to duplicate name = %v", err)
	}
	renamed, err := repository.RenameParticipant(ctx, tenantA, sessionA, person.ID, "Alex Doe", "alex doe")
	if err != nil || renamed.ID != person.ID || renamed.NormalizedDisplayName != "alex doe" {
		t.Fatalf("rename participant = %+v, %v", renamed, err)
	}
	if _, err := repository.RotateParticipantToken(ctx, tenantA, sessionA, person.ID, "alex", tokenHash); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("stale old-name resume = %v", err)
	}
	deactivated, err := repository.SetParticipantActive(ctx, tenantA, sessionA, person.ID, false)
	if err != nil || deactivated.IsActive {
		t.Fatalf("deactivate participant = %+v, %v", deactivated, err)
	}
	if _, err := repository.GetParticipantByTokenHash(ctx, tenantA, sessionA, newHash); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("revoked token lookup = %v", err)
	}
	if _, err := repository.RotateParticipantToken(ctx, tenantA, sessionA, person.ID, "alex doe", tokenHash); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("inactive token rotation = %v", err)
	}
	if _, err := repository.SetParticipantActive(ctx, tenantA, sessionA, person.ID, false); !errors.Is(err, store.ErrParticipantStateConflict) {
		t.Fatalf("repeated deactivation = %v", err)
	}
	if restored, err := repository.SetParticipantActive(ctx, tenantA, sessionA, person.ID, true); err != nil || !restored.IsActive {
		t.Fatalf("restore participant = %+v, %v", restored, err)
	}
	if balance, err := repository.GetParticipantBalance(ctx, tenantA, sessionA, person.ID); err != nil || balance != 3 {
		t.Fatalf("balance after rename/status changes = %d, %v", balance, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE sessions SET state = 'CLOSED' WHERE id = $1", sessionB); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.CreateParticipant(ctx, tenantA, sessionB, store.CreateParticipantInput{
		DisplayName: "Late guest", NormalizedDisplayName: "late guest",
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("create participant after close = %v, want no row", err)
	}
}
