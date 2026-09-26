package httpapi_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestParticipantOrderReadsWithPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set TEST_DATABASE_URL to a migrated Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo := &store.Store{Queries: database.New(pool), Beginner: pool}
	participants := service.NewParticipantService(repo)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		PublicSessions: service.NewSessionService(repo), ParticipantJoin: participants,
		ParticipantAuth: participants, ParticipantContext: participants,
		Orders: service.NewOrderService(repo),
	})
	slug := "order-reads-" + strings.ToLower(rand.Text())
	var tenantID, sessionID, otherSessionID string
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
		VALUES ($1, 'Order reads', 'hash') RETURNING id::text`, slug).Scan(&tenantID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE id = $1", tenantID); err != nil {
			t.Errorf("clean up order reads tenant: %v", err)
		}
	})
	for _, row := range []struct {
		slug string
		dest *string
	}{{slug, &sessionID}, {slug + "-other", &otherSessionID}} {
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Order reads', 'OPEN') RETURNING id::text`, tenantID, row.slug).Scan(row.dest); err != nil {
			t.Fatal(err)
		}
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
	join := func(sessionSlug, name string) (string, *http.Cookie) {
		t.Helper()
		w := request("POST", "/api/public/sessions/"+sessionSlug+"/participants", fmt.Sprintf(`{"displayName":%q}`, name), nil)
		if w.Code != 201 {
			t.Fatalf("join status=%d body=%s", w.Code, w.Body)
		}
		var joined struct {
			Participant struct {
				ID string `json:"id"`
			} `json:"participant"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &joined); err != nil {
			t.Fatal(err)
		}
		return joined.Participant.ID, w.Result().Cookies()[0]
	}
	alexID, alexCookie := join(slug, "Alex")
	blairID, blairCookie := join(slug, "Blair")
	_, otherSessionCookie := join(slug+"-other", "Alex")
	var itemID string
	if err := pool.QueryRow(ctx, `INSERT INTO menu_items (tenant_id, session_id, name, price_amount, option_schema)
		VALUES ($1, $2, 'Latte', 6, '{"milk":["oat"]}'::jsonb) RETURNING id::text`, tenantID, sessionID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason, admin_note)
		VALUES ($1, $2, $3, 18, 'ADMIN_ADJUSTMENT', 'test funding'),
		       ($1, $2, $4, 6, 'ADMIN_ADJUSTMENT', 'test funding')`, tenantID, sessionID, alexID, blairID); err != nil {
		t.Fatal(err)
	}
	path := "/api/sessions/" + sessionID + "/orders"
	read := path + "/mine"
	decode := func(w *httptest.ResponseRecorder) []service.MyOrder {
		t.Helper()
		if w.Code != 200 {
			t.Fatalf("read status=%d body=%s", w.Code, w.Body)
		}
		var result []service.MyOrder
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	if got := decode(request("GET", read, "", alexCookie)); len(got) != 0 || got == nil {
		t.Fatalf("empty history = %+v", got)
	}
	if w := request("GET", read, "", nil); w.Code != 401 {
		t.Fatalf("missing cookie status=%d", w.Code)
	}
	if w := request("GET", read, "", blairCookie); w.Code != 200 {
		t.Fatalf("other participant read status=%d", w.Code)
	}
	if w := request("GET", "/api/sessions/"+otherSessionID+"/orders/mine", "", alexCookie); w.Code != 401 {
		t.Fatalf("cross-session cookie status=%d", w.Code)
	}
	if w := request("GET", read, "", otherSessionCookie); w.Code != 401 {
		t.Fatalf("reverse cross-session cookie status=%d", w.Code)
	}
	for _, query := range []string{"?active=", "?active=1", "?active=yes", "?active=true&active=false"} {
		if w := request("GET", read+query, "", alexCookie); w.Code != 400 {
			t.Fatalf("invalid active %q status=%d", query, w.Code)
		}
	}
	place := func(cookie *http.Cookie) string {
		t.Helper()
		body := fmt.Sprintf(`{"items":[{"menuItemID":%q,"quantity":1,"customizations":{"milk":"oat"}}]}`, itemID)
		w := request("POST", path, body, cookie)
		if w.Code != 201 {
			t.Fatalf("place status=%d body=%s", w.Code, w.Body)
		}
		var result service.PlaceOrderResult
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Order.ID
	}
	firstID := place(alexCookie)
	if _, err := pool.Exec(ctx, `UPDATE orders SET placed_at = placed_at - interval '1 hour' WHERE id = $1`, firstID); err != nil {
		t.Fatal(err)
	}
	secondID := place(alexCookie)
	_ = place(blairCookie)
	if _, err := pool.Exec(ctx, `UPDATE menu_items SET name = 'New latte', price_amount = 9, is_available = false WHERE id = $1`, itemID); err != nil {
		t.Fatal(err)
	}
	orders := decode(request("GET", read, "", alexCookie))
	if len(orders) != 2 || orders[0].ID != secondID || orders[1].ID != firstID ||
		orders[0].Status != "PLACED" || orders[0].TotalAmount != 6 || orders[0].QueuePosition != 2 ||
		len(orders[0].Items) != 1 || orders[0].Items[0].MenuItemName != "Latte" ||
		orders[0].Items[0].UnitPriceAmount != 6 || orders[0].Items[0].Quantity != 1 ||
		string(orders[0].Items[0].Customizations) != `{"milk":"oat"}` || orders[0].PlacedAt.IsZero() {
		t.Fatalf("snapshot/history = %+v", orders)
	}
	if got := decode(request("GET", read, "", blairCookie)); len(got) != 1 || got[0].ID == firstID || got[0].ID == secondID {
		t.Fatalf("other participant history = %+v", got)
	}
	if got := decode(request("GET", read+"?active=true", "", alexCookie)); len(got) != 2 {
		t.Fatalf("active orders = %+v", got)
	}
	if w := request("GET", "/api/sessions/"+sessionID+"/me", "", alexCookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"activeOrderCount":2`) {
		t.Fatalf("context before terminal status=%d body=%s", w.Code, w.Body)
	}
	if _, err := repo.TransitionOrderStatus(ctx, tenantID, sessionID, firstID, domain.OrderStatusPlaced, domain.OrderStatusInProgress); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.TransitionOrderStatus(ctx, tenantID, sessionID, firstID, domain.OrderStatusInProgress, domain.OrderStatusReady); err != nil {
		t.Fatal(err)
	}
	if got := decode(request("GET", read+"?active=true", "", alexCookie)); len(got) != 1 || got[0].ID != secondID {
		t.Fatalf("filtered history = %+v", got)
	}
	if got := decode(request("GET", read+"?active=false", "", alexCookie)); len(got) != 2 {
		t.Fatalf("unfiltered history = %+v", got)
	}
	if w := request("GET", "/api/sessions/"+sessionID+"/me", "", alexCookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"activeOrderCount":1`) {
		t.Fatalf("context after terminal status=%d body=%s", w.Code, w.Body)
	}
	if count, err := repo.CountActiveParticipantOrders(ctx, tenantID, sessionID, blairID); err != nil || count != 1 {
		t.Fatalf("other participant active count=%d, %v", count, err)
	}
}
