package httpapi_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/auth"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestAdminLedgerAdjustmentsWithPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set TEST_DATABASE_URL to a migrated Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo := &store.Store{Queries: database.New(pool), Beginner: pool}
	sessions := service.NewSessionService(repo)
	participants := service.NewParticipantService(repo)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		AdminAuth: service.NewAdminAuthService(repo), AdminParticipants: participants,
		PublicSessions: sessions, ParticipantJoin: participants, ParticipantAuth: participants,
		Orders: service.NewOrderService(repo),
	})
	suffix := strings.ToLower(rand.Text())
	slugs := []string{"ledger-adjust-a-" + suffix, "ledger-adjust-b-" + suffix}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = ANY($1::text[])", slugs); err != nil {
			t.Errorf("clean up ledger adjustment tenants: %v", err)
		}
	})
	hash, err := auth.HashPasscode("ledger-adjust-passcode")
	if err != nil {
		t.Fatal(err)
	}
	var tenants, sessionIDs [2]string
	for i, slug := range slugs {
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Ledger adjustment test', $2) RETURNING id::text`, slug, hash).Scan(&tenants[i]); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Ledger adjustment test', 'OPEN') RETURNING id::text`, tenants[i], slug).Scan(&sessionIDs[i]); err != nil {
			t.Fatal(err)
		}
	}
	var otherSessionID string
	if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
		VALUES ($1, $2, 'Other session', 'OPEN') RETURNING id::text`, tenants[0], slugs[0]+"-other").Scan(&otherSessionID); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	expect := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body)
		}
	}
	login := func(slug string) *http.Cookie {
		t.Helper()
		w := request("POST", "/api/admin/login", fmt.Sprintf(`{"tenantSlug":%q,"passcode":"ledger-adjust-passcode"}`, slug), nil)
		expect(w, 200)
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == admin.CookieName {
				return cookie
			}
		}
		t.Fatal("admin login returned no cookie")
		return nil
	}
	adminA, adminB := login(slugs[0]), login(slugs[1])
	createPerson := func(tenant, session, name string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO participants
			(tenant_id, session_id, display_name, normalized_display_name)
			VALUES ($1, $2, $3, lower($3)) RETURNING id::text`, tenant, session, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	person := createPerson(tenants[0], sessionIDs[0], "Alex")
	foreignPerson := createPerson(tenants[1], sessionIDs[1], "Blair")
	path := func(session, participant string) string {
		return "/api/admin/sessions/" + session + "/participants/" + participant + "/ledger-adjustments"
	}
	adjustmentPath := path(sessionIDs[0], person)
	valid := `{"amount":10,"note":"initial balance"}`
	expect(request("POST", adjustmentPath, valid, nil), 401)
	expect(request("POST", adjustmentPath, valid, adminB), 404)
	expect(request("POST", path(sessionIDs[1], foreignPerson), valid, adminA), 404)
	expect(request("POST", path(otherSessionID, person), valid, adminA), 404)
	expect(request("POST", path(sessionIDs[0], foreignPerson), valid, adminA), 404)
	expect(request("POST", path("bad", person), valid, adminA), 400)
	expect(request("POST", path(sessionIDs[0], "bad"), valid, adminA), 400)
	for _, body := range []string{
		`{}`, `{"amount":0,"note":"reason"}`, `{"amount":-1,"note":" "}`,
		`{"amount":1}`, `{"amount":1,"note":null}`, `{"amount":null,"note":"reason"}`,
		`{"amount":1.5,"note":"reason"}`, `{"amount":2147483648,"note":"reason"}`,
		`{"amount":1,"note":"reason","extra":true}`, `{"amount":1,"note":"reason"} {}`,
	} {
		expect(request("POST", adjustmentPath, body, adminA), 400)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM currency_ledger_entries WHERE participant_id = $1`, person).Scan(&count); err != nil || count != 0 {
		t.Fatalf("invalid requests wrote ledger entries: count=%d err=%v", count, err)
	}
	created := request("POST", adjustmentPath, valid, adminA)
	expect(created, 201)
	var result service.LedgerAdjustmentResult
	if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil || result.LedgerEntry.ID == "" ||
		result.LedgerEntry.Amount != 10 || result.LedgerEntry.Reason != "ADMIN_ADJUSTMENT" ||
		result.LedgerEntry.Note != "initial balance" || result.Balance != 10 {
		t.Fatalf("created adjustment = %s, %v", created.Body, err)
	}
	var persistedNote string
	if err := pool.QueryRow(ctx, `SELECT admin_note FROM currency_ledger_entries WHERE id = $1`, result.LedgerEntry.ID).Scan(&persistedNote); err != nil || persistedNote != "initial balance" {
		t.Fatalf("persisted note = %q, %v", persistedNote, err)
	}
	negative := request("POST", adjustmentPath, `{"amount":-4,"note":" correction "}`, adminA)
	expect(negative, 201)
	if err := json.Unmarshal(negative.Body.Bytes(), &result); err != nil || result.Balance != 6 || result.LedgerEntry.Note != "correction" {
		t.Fatalf("negative adjustment = %s, %v", negative.Body, err)
	}
	expect(request("POST", adjustmentPath, `{"amount":-7,"note":"too much"}`, adminA), 422)
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM currency_ledger_entries WHERE participant_id = $1`, person).Scan(&count); err != nil || count != 2 {
		t.Fatalf("rejected debit wrote ledger entry: count=%d err=%v", count, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE participants SET is_active = false WHERE id = $1`, person); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'CLOSED' WHERE id = $1`, sessionIDs[0]); err != nil {
		t.Fatal(err)
	}
	closed := request("POST", adjustmentPath, `{"amount":-2,"note":"after close"}`, adminA)
	expect(closed, 201)
	if err := json.Unmarshal(closed.Body.Bytes(), &result); err != nil || result.Balance != 4 {
		t.Fatalf("closed-session adjustment = %s, %v", closed.Body, err)
	}
	history := request("GET", adjustmentPath, "", adminA)
	expect(history, 200)
	var entries []struct {
		Amount int32  `json:"amount"`
		Reason string `json:"reason"`
		Note   string `json:"note"`
	}
	if err := json.Unmarshal(history.Body.Bytes(), &entries); err != nil || len(entries) != 3 ||
		entries[0].Amount != -2 || entries[0].Note != "after close" ||
		entries[1].Amount != -4 || entries[1].Note != "correction" ||
		entries[2].Amount != 10 || entries[2].Note != "initial balance" ||
		entries[0].Reason != "ADMIN_ADJUSTMENT" {
		t.Fatalf("closed ledger history = %s, %v", history.Body, err)
	}
	expect(request("GET", adjustmentPath, "", nil), 401)
	expect(request("GET", adjustmentPath, "", adminB), 404)
	expect(request("GET", path(otherSessionID, person), "", adminA), 404)
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'OPEN' WHERE id = $1`, sessionIDs[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'ARCHIVED' WHERE id = $1`, sessionIDs[0]); err != nil {
		t.Fatal(err)
	}
	expect(request("POST", adjustmentPath, valid, adminA), 409)
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'OPEN' WHERE id = $1`, sessionIDs[0]); err != nil {
		t.Fatal(err)
	}

	// A debit and checkout each need seven from the same ten-unit balance.
	// Whichever acquires the locks first succeeds; the other must leave no write.
	if _, err := pool.Exec(ctx, `UPDATE participants SET is_active = true WHERE id = $1`, person); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AdjustParticipantCurrency(ctx, store.LedgerAdjustmentInput{
		TenantID: tenants[0], SessionID: sessionIDs[0], ParticipantID: person,
		Amount: 6, Note: "fund race",
	}); err != nil {
		t.Fatal(err)
	}
	var itemID string
	if err := pool.QueryRow(ctx, `INSERT INTO menu_items (tenant_id, session_id, name, price_amount)
		VALUES ($1, $2, 'Coffee', 7) RETURNING id::text`, tenants[0], sessionIDs[0]).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var workers sync.WaitGroup
	var orderErr, adjustmentErr error
	workers.Add(2)
	go func() {
		defer workers.Done()
		<-start
		_, orderErr = repo.PlaceOrder(ctx, store.PlaceOrderInput{
			TenantID: tenants[0], SessionID: sessionIDs[0], ParticipantID: person,
			Items: []store.PlaceOrderItem{{MenuItemID: itemID, Quantity: 1}},
		})
	}()
	go func() {
		defer workers.Done()
		<-start
		_, adjustmentErr = repo.AdjustParticipantCurrency(ctx, store.LedgerAdjustmentInput{
			TenantID: tenants[0], SessionID: sessionIDs[0], ParticipantID: person,
			Amount: -7, Note: "race debit",
		})
	}()
	close(start)
	workers.Wait()
	if (orderErr == nil) == (adjustmentErr == nil) ||
		(orderErr != nil && !errors.Is(orderErr, store.ErrInsufficientBalance)) ||
		(adjustmentErr != nil && !errors.Is(adjustmentErr, store.ErrInsufficientBalance)) {
		t.Fatalf("race results: order=%v adjustment=%v", orderErr, adjustmentErr)
	}
	var balance int64
	if err := pool.QueryRow(ctx, `SELECT coalesce(sum(amount), 0) FROM currency_ledger_entries WHERE participant_id = $1`, person).Scan(&balance); err != nil || balance != 3 {
		t.Fatalf("race balance=%d err=%v", balance, err)
	}
	var spends, raceDebits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE reason = 'ORDER_SPEND'),
		count(*) FILTER (WHERE admin_note = 'race debit') FROM currency_ledger_entries WHERE participant_id = $1`, person).Scan(&spends, &raceDebits); err != nil || spends+raceDebits != 1 {
		t.Fatalf("race entries: spends=%d debits=%d err=%v", spends, raceDebits, err)
	}

	// A credit racing checkout either funds that checkout or becomes available
	// after checkout has rejected the unfunded purchase.
	creditPerson := createPerson(tenants[0], sessionIDs[0], "Credit race")
	start = make(chan struct{})
	var creditErr, creditOrderErr error
	workers.Add(2)
	go func() {
		defer workers.Done()
		<-start
		_, creditOrderErr = repo.PlaceOrder(ctx, store.PlaceOrderInput{
			TenantID: tenants[0], SessionID: sessionIDs[0], ParticipantID: creditPerson,
			Items: []store.PlaceOrderItem{{MenuItemID: itemID, Quantity: 1}},
		})
	}()
	go func() {
		defer workers.Done()
		<-start
		_, creditErr = repo.AdjustParticipantCurrency(ctx, store.LedgerAdjustmentInput{
			TenantID: tenants[0], SessionID: sessionIDs[0], ParticipantID: creditPerson,
			Amount: 7, Note: "race credit",
		})
	}()
	close(start)
	workers.Wait()
	if creditErr != nil || creditOrderErr != nil && !errors.Is(creditOrderErr, store.ErrInsufficientBalance) {
		t.Fatalf("credit race results: order=%v adjustment=%v", creditOrderErr, creditErr)
	}
	if err := pool.QueryRow(ctx, `SELECT coalesce(sum(amount), 0) FROM currency_ledger_entries WHERE participant_id = $1`, creditPerson).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if creditOrderErr == nil && balance != 0 || creditOrderErr != nil && balance != 7 {
		t.Fatalf("credit race balance=%d order=%v", balance, creditOrderErr)
	}
}
