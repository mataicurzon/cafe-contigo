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
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/auth"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestAdminOrderQueueWithPostgres(t *testing.T) {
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
	repo := &store.Store{Queries: database.New(pool)}
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		AdminAuth: service.NewAdminAuthService(repo), Orders: service.NewOrderService(repo),
	})
	suffix := strings.ToLower(rand.Text())
	slugs := []string{"admin-orders-a-" + suffix, "admin-orders-b-" + suffix}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = ANY($1::text[])", slugs); err != nil {
			t.Errorf("clean up admin order tenants: %v", err)
		}
	})
	hash, err := auth.HashPasscode("admin-order-test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	var tenants [2]string
	for i, slug := range slugs {
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Admin order test', $2) RETURNING id::text`, slug, hash).Scan(&tenants[i]); err != nil {
			t.Fatal(err)
		}
	}
	newSession := func(tenant, slug string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Admin order test', 'OPEN') RETURNING id::text`, tenant, slug+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	session := newSession(tenants[0], "admin-order-session-a-")
	otherSession := newSession(tenants[0], "admin-order-session-b-")
	_ = newSession(tenants[1], "admin-order-session-c-")
	var participant string
	if err := pool.QueryRow(ctx, `INSERT INTO participants
		(tenant_id, session_id, display_name, normalized_display_name)
		VALUES ($1, $2, 'Alex', 'alex') RETURNING id::text`, tenants[0], session).Scan(&participant); err != nil {
		t.Fatal(err)
	}
	request := func(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil).WithContext(ctx)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	login := func(slug string) *http.Cookie {
		t.Helper()
		body := fmt.Sprintf(`{"tenantSlug":%q,"passcode":"admin-order-test-passcode"}`, slug)
		req := httptest.NewRequest("POST", "/api/admin/login", strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("admin login status=%d body=%s", w.Code, w.Body)
		}
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == admin.CookieName {
				return cookie
			}
		}
		t.Fatal("admin login returned no cookie")
		return nil
	}
	cookieA, cookieB := login(slugs[0]), login(slugs[1])
	path := "/api/admin/sessions/" + session + "/orders"
	decode := func(path string, cookie *http.Cookie) []service.AdminOrder {
		t.Helper()
		w := request(path, cookie)
		if w.Code != 200 {
			t.Fatalf("queue %s status=%d body=%s", path, w.Code, w.Body)
		}
		var orders []service.AdminOrder
		if err := json.Unmarshal(w.Body.Bytes(), &orders); err != nil {
			t.Fatal(err)
		}
		if orders == nil {
			t.Fatalf("queue %s returned null", path)
		}
		return orders
	}
	if orders := decode(path, cookieA); len(orders) != 0 {
		t.Fatalf("empty queue=%+v", orders)
	}
	for _, invalid := range []string{"?status=", "?status=active&status=READY", "?status=UNKNOWN", "?status=served", "?status=ready"} {
		if w := request(path+invalid, cookieA); w.Code != 400 {
			t.Fatalf("invalid filter %s status=%d body=%s", invalid, w.Code, w.Body)
		}
	}
	for _, invalid := range []string{"bad", "00000000-0000-0000-0000-000000000001"} {
		want := 400
		if invalid != "bad" {
			want = 404
		}
		if w := request("/api/admin/sessions/"+invalid+"/orders", cookieA); w.Code != want {
			t.Fatalf("session %s status=%d want=%d body=%s", invalid, w.Code, want, w.Body)
		}
	}
	if w := request(path, nil); w.Code != 401 {
		t.Fatalf("missing admin cookie status=%d", w.Code)
	}
	if w := request(path, &http.Cookie{Name: admin.CookieName, Value: "invalid"}); w.Code != 401 {
		t.Fatalf("invalid admin cookie status=%d body=%s", w.Code, w.Body)
	}
	if w := request(path, cookieB); w.Code != 404 {
		t.Fatalf("foreign tenant status=%d body=%s", w.Code, w.Body)
	}
	if orders := decode("/api/admin/sessions/"+otherSession+"/orders", cookieA); len(orders) != 0 {
		t.Fatalf("other session queue=%+v", orders)
	}

	item, err := repo.CreateMenuItem(ctx, tenants[0], session, domain.MenuItem{
		Name: "Latte", PriceAmount: 6, Category: "drinks", IsAvailable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	newOrder := func(position int32) domain.Order {
		t.Helper()
		order, err := repo.InsertOrder(ctx, store.InsertOrderInput{
			TenantID: tenants[0], SessionID: session, ParticipantID: participant,
			TotalAmount: 6, QueuePosition: position, Note: "less sweet",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.InsertOrderItem(ctx, store.InsertOrderItemInput{
			TenantID: tenants[0], SessionID: session, OrderID: order.ID, MenuItemID: item.ID,
			Quantity: 1, MenuItemName: item.Name, UnitPriceAmount: item.PriceAmount,
			Customizations: json.RawMessage(`{"milk":"oat"}`),
		}); err != nil {
			t.Fatal(err)
		}
		return order
	}
	ready := newOrder(3)
	if _, err := repo.TransitionOrderStatus(ctx, tenants[0], session, ready.ID, domain.OrderStatusPlaced, domain.OrderStatusInProgress); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.TransitionOrderStatus(ctx, tenants[0], session, ready.ID, domain.OrderStatusInProgress, domain.OrderStatusReady); err != nil {
		t.Fatal(err)
	}
	placed := newOrder(1)
	cancelled := newOrder(4)
	if _, err := repo.TransitionOrderStatus(ctx, tenants[0], session, cancelled.ID, domain.OrderStatusPlaced, domain.OrderStatusCancelled); err != nil {
		t.Fatal(err)
	}
	inProgress := newOrder(2)
	if _, err := repo.TransitionOrderStatus(ctx, tenants[0], session, inProgress.ID, domain.OrderStatusPlaced, domain.OrderStatusInProgress); err != nil {
		t.Fatal(err)
	}
	placedLater := newOrder(5)
	active := decode(path, cookieA)
	if len(active) != 3 || active[0].ID != placed.ID || active[1].ID != inProgress.ID || active[2].ID != placedLater.ID ||
		active[0].Participant.ID != participant || active[0].Participant.DisplayName != "Alex" ||
		active[0].Note != "less sweet" || active[0].TotalAmount != 6 || active[0].QueuePosition != 1 ||
		len(active[0].Items) != 1 || active[0].Items[0].MenuItemName != "Latte" ||
		active[0].Items[0].UnitPriceAmount != 6 || string(active[0].Items[0].Customizations) != `{"milk":"oat"}` ||
		active[1].InProgressAt == nil || active[1].ReadyAt != nil || active[1].CancelledAt != nil {
		t.Fatalf("active queue=%+v", active)
	}
	if explicit := decode(path+"?status=active", cookieA); len(explicit) != 3 || explicit[0].ID != placed.ID || explicit[1].ID != inProgress.ID || explicit[2].ID != placedLater.ID {
		t.Fatalf("explicit active queue=%+v", explicit)
	}
	for _, check := range []struct {
		status string
		orders []domain.Order
	}{
		{"PLACED", []domain.Order{placed, placedLater}},
		{"IN_PROGRESS", []domain.Order{inProgress}},
		{"READY", []domain.Order{ready}},
		{"CANCELLED", []domain.Order{cancelled}},
	} {
		orders := decode(path+"?status="+check.status, cookieA)
		if len(orders) != len(check.orders) {
			t.Fatalf("status %s queue=%+v", check.status, orders)
		}
		for i, order := range check.orders {
			if orders[i].ID != order.ID || orders[i].Status != domain.OrderStatus(check.status) {
				t.Fatalf("status %s queue=%+v", check.status, orders)
			}
		}
		if check.status == "READY" && orders[0].ReadyAt == nil || check.status == "CANCELLED" && orders[0].CancelledAt == nil {
			t.Fatalf("status %s transition timestamp missing: %+v", check.status, orders[0])
		}
	}

	statusPath := func(orderID string) string { return path + "/" + orderID + "/status" }
	patchStatus := func(target string, authCookie *http.Cookie, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPatch, target, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		if authCookie != nil {
			req.AddCookie(authCookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	assertError := func(name string, w *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		var body struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Error.Code != code {
			t.Fatalf("%s status=%d body=%s; want %d %s", name, w.Code, w.Body, status, code)
		}
	}
	transition := func(orderID string, status domain.OrderStatus) domain.Order {
		t.Helper()
		w := patchStatus(statusPath(orderID), cookieA, fmt.Sprintf(`{"status":%q}`, status))
		if w.Code != http.StatusOK {
			t.Fatalf("transition to %s status=%d body=%s", status, w.Code, w.Body)
		}
		var order domain.Order
		if err := json.Unmarshal(w.Body.Bytes(), &order); err != nil {
			t.Fatal(err)
		}
		if order.ID != orderID || order.Status != status || order.UpdatedAt.IsZero() {
			t.Fatalf("transition response=%+v", order)
		}
		stored, err := repo.GetOrder(ctx, tenants[0], session, orderID)
		if err != nil || stored.Status != order.Status || stored.UpdatedAt != order.UpdatedAt ||
			(stored.InProgressAt == nil) != (order.InProgressAt == nil) ||
			(stored.ReadyAt == nil) != (order.ReadyAt == nil) ||
			(stored.CancelledAt == nil) != (order.CancelledAt == nil) {
			t.Fatalf("transition response does not match persisted order: response=%+v stored=%+v err=%v", order, stored, err)
		}
		return order
	}
	if order := transition(placedLater.ID, domain.OrderStatusInProgress); order.InProgressAt == nil || order.ReadyAt != nil || order.CancelledAt != nil {
		t.Fatalf("in progress timestamps=%+v", order)
	}
	if order := transition(placedLater.ID, domain.OrderStatusReady); order.InProgressAt == nil || order.ReadyAt == nil || order.CancelledAt != nil {
		t.Fatalf("ready timestamps=%+v", order)
	}
	assertError("repeated ready", patchStatus(statusPath(placedLater.ID), cookieA, `{"status":"READY"}`), 409, "CONFLICT")
	assertError("terminal ready", patchStatus(statusPath(placedLater.ID), cookieA, `{"status":"CANCELLED"}`), 409, "CONFLICT")
	assertError("skipped ready", patchStatus(statusPath(placed.ID), cookieA, `{"status":"READY"}`), 409, "CONFLICT")
	assertError("repeated placed", patchStatus(statusPath(placed.ID), cookieA, `{"status":"PLACED"}`), 409, "CONFLICT")
	if order := transition(placed.ID, domain.OrderStatusCancelled); order.CancelledAt == nil || order.InProgressAt != nil || order.ReadyAt != nil {
		t.Fatalf("cancelled placed timestamps=%+v", order)
	}
	if order := transition(inProgress.ID, domain.OrderStatusCancelled); order.CancelledAt == nil || order.InProgressAt == nil || order.ReadyAt != nil {
		t.Fatalf("cancelled in progress timestamps=%+v", order)
	}
	assertError("terminal cancelled", patchStatus(statusPath(placed.ID), cookieA, `{"status":"IN_PROGRESS"}`), 409, "CONFLICT")
	for _, check := range []struct {
		name, target, body string
		cookie             *http.Cookie
		status             int
		code               string
	}{
		{"unauthenticated", statusPath(ready.ID), `{"status":"CANCELLED"}`, nil, 401, "UNAUTHENTICATED"},
		{"foreign tenant", statusPath(ready.ID), `{"status":"CANCELLED"}`, cookieB, 404, "NOT_FOUND"},
		{"cross session", "/api/admin/sessions/" + otherSession + "/orders/" + ready.ID + "/status", `{"status":"CANCELLED"}`, cookieA, 404, "NOT_FOUND"},
		{"missing session", "/api/admin/sessions/00000000-0000-0000-0000-000000000001/orders/" + ready.ID + "/status", `{"status":"CANCELLED"}`, cookieA, 404, "NOT_FOUND"},
		{"missing order", statusPath("00000000-0000-0000-0000-000000000001"), `{"status":"CANCELLED"}`, cookieA, 404, "NOT_FOUND"},
		{"invalid session ID", "/api/admin/sessions/bad/orders/" + ready.ID + "/status", `{"status":"CANCELLED"}`, cookieA, 400, "INVALID_REQUEST"},
		{"invalid order ID", statusPath("bad"), `{"status":"CANCELLED"}`, cookieA, 400, "INVALID_REQUEST"},
		{"missing status", statusPath(ready.ID), `{}`, cookieA, 400, "INVALID_REQUEST"},
		{"unknown status", statusPath(ready.ID), `{"status":"SERVED"}`, cookieA, 400, "INVALID_REQUEST"},
		{"lowercase status", statusPath(ready.ID), `{"status":"ready"}`, cookieA, 400, "INVALID_REQUEST"},
		{"refund", statusPath(ready.ID), `{"status":"CANCELLED","refund":true}`, cookieA, 400, "INVALID_REQUEST"},
		{"malformed JSON", statusPath(ready.ID), `{"status":`, cookieA, 400, "INVALID_REQUEST"},
		{"unknown field", statusPath(ready.ID), `{"status":"CANCELLED","reason":"x"}`, cookieA, 400, "INVALID_REQUEST"},
	} {
		assertError(check.name, patchStatus(check.target, check.cookie, check.body), check.status, check.code)
	}
	storedReady, err := repo.GetOrder(ctx, tenants[0], session, ready.ID)
	if err != nil || storedReady.Status != domain.OrderStatusReady || storedReady.CancelledAt != nil {
		t.Fatalf("rejected requests changed ready order: %+v, %v", storedReady, err)
	}
	if orders := decode(path, cookieA); len(orders) != 0 {
		t.Fatalf("completed and cancelled orders remain active: %+v", orders)
	}

	contended := newOrder(6)
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- patchStatus(statusPath(contended.ID), cookieA, `{"status":"IN_PROGRESS"}`).Code
		}()
	}
	wg.Wait()
	close(results)
	counts := map[int]int{}
	for status := range results {
		counts[status]++
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatalf("concurrent transition statuses=%v", counts)
	}
	if stored, err := repo.GetOrder(ctx, tenants[0], session, contended.ID); err != nil || stored.Status != domain.OrderStatusInProgress {
		t.Fatalf("concurrent transition persisted %+v, %v", stored, err)
	}
}
