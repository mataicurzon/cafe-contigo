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
	"github.com/mataicurzon/cafe-contigo/internal/app"
	"github.com/mataicurzon/cafe-contigo/internal/auth"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

// TestMilestoneFiveWithPostgres follows real HTTP requests from setup and
// checkout through the barista queue and the guest's polled order history.
func TestMilestoneFiveWithPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set TEST_DATABASE_URL to a migrated Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	suffix := strings.ToLower(rand.Text())
	tenantSlug, foreignSlug := "milestone-five-"+suffix, "milestone-five-foreign-"+suffix
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = ANY($1::text[])", []string{tenantSlug, foreignSlug}); err != nil {
			t.Errorf("clean up milestone five tenants: %v", err)
		}
	})
	const passcode = "disposable-milestone-five-passcode"
	application := &app.App{Config: app.Config{
		AppEnv: "development", HTTPAddr: "127.0.0.1:0", DatabaseURL: databaseURL,
		AdminTenantSlug: tenantSlug, AdminTenantName: "Milestone Five Cafe", AdminPasscode: passcode,
		AssetBackend: "local", AssetLocalDir: t.TempDir(), MaxUploadBytes: app.DefaultMaxUploadBytes,
	}}
	if err := application.Open(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(application.Close)
	router := httpapi.NewRouter(httpapi.RouterDeps{
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		AdminAuth: application.AdminAuth, Sessions: application.Sessions,
		PublicSessions: application.Sessions, ParticipantJoin: application.Participants,
		ParticipantAuth: application.Participants, ParticipantContext: application.Participants,
		AdminParticipants: application.Participants, Challenges: application.Challenges,
		Menu: application.Menu, Orders: application.Orders,
	})
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	expect := func(w *httptest.ResponseRecorder, status int) *httptest.ResponseRecorder {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body)
		}
		return w
	}
	decode := func(w *httptest.ResponseRecorder, value any) {
		t.Helper()
		if err := json.Unmarshal(w.Body.Bytes(), value); err != nil {
			t.Fatal(err)
		}
	}
	login := func(slug string) *http.Cookie {
		t.Helper()
		w := expect(request("POST", "/api/admin/login", fmt.Sprintf(`{"tenantSlug":%q,"passcode":%q}`, slug, passcode), nil), 200)
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == admin.CookieName {
				return cookie
			}
		}
		t.Fatal("admin login returned no cookie")
		return nil
	}
	adminCookie := login(tenantSlug)
	hash, err := auth.HashPasscode(passcode)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
		VALUES ($1, 'Foreign Cafe', $2)`, foreignSlug, hash); err != nil {
		t.Fatal(err)
	}
	foreignCookie := login(foreignSlug)

	var session domain.Session
	decode(expect(request("POST", "/api/admin/sessions", fmt.Sprintf(`{"name":"Sunday Cafe","publicSlug":%q}`, "milestone-five-session-"+suffix), adminCookie), 201), &session)
	var otherSession domain.Session
	decode(expect(request("POST", "/api/admin/sessions", fmt.Sprintf(`{"name":"Other Cafe","publicSlug":%q}`, "milestone-five-other-"+suffix), adminCookie), 201), &otherSession)
	var latte domain.MenuItem
	decode(expect(request("POST", "/api/admin/sessions/"+session.ID+"/menu", `{"name":"Latte","priceAmount":6,"optionSchema":{"milk":["whole","oat"]}}`, adminCookie), 201), &latte)
	var challenge domain.Challenge
	decode(expect(request("POST", "/api/admin/sessions/"+session.ID+"/challenges", `{"title":"Meet a guest","rewardAmount":30,"evidenceType":"NONE","repeatPolicy":"ONCE_PER_PARTICIPANT"}`, adminCookie), 201), &challenge)
	expect(request("POST", "/api/admin/sessions/"+session.ID+"/open", "", adminCookie), 200)
	joined := expect(request("POST", "/api/public/sessions/"+session.PublicSlug+"/participants", `{"displayName":"Alex"}`, nil), 201)
	guestCookies := joined.Result().Cookies()
	if len(guestCookies) != 1 {
		t.Fatalf("guest join cookies=%v", guestCookies)
	}
	guestCookie := guestCookies[0]
	guestPath := "/api/sessions/" + session.ID
	expect(request("POST", guestPath+"/challenges/"+challenge.ID+"/completions", `{}`, guestCookie), 201)
	orderBody := fmt.Sprintf(`{"items":[{"menuItemID":%q,"quantity":1,"customizations":{"milk":"oat"}}],"note":"hot"}`, latte.ID)
	place := func() service.PlaceOrderResult {
		t.Helper()
		var placed service.PlaceOrderResult
		decode(expect(request("POST", guestPath+"/orders", orderBody, guestCookie), 201), &placed)
		if placed.Order.Status != domain.OrderStatusPlaced || placed.Order.TotalAmount != 6 {
			t.Fatalf("placed order=%+v", placed)
		}
		return placed
	}
	readyOrder, cancelledPlaced, cancelledInProgress := place(), place(), place()
	queuePath := "/api/admin/sessions/" + session.ID + "/orders"
	getQueue := func() []service.AdminOrder {
		t.Helper()
		var orders []service.AdminOrder
		decode(expect(request("GET", queuePath, "", adminCookie), 200), &orders)
		return orders
	}
	getHistory := func() map[string]domain.OrderStatus {
		t.Helper()
		var orders []service.MyOrder
		decode(expect(request("GET", guestPath+"/orders/mine", "", guestCookie), 200), &orders)
		statuses := make(map[string]domain.OrderStatus, len(orders))
		for _, order := range orders {
			statuses[order.ID] = order.Status
			if len(order.Items) != 1 || order.Items[0].MenuItemName != "Latte" ||
				order.Items[0].UnitPriceAmount != 6 || string(order.Items[0].Customizations) != `{"milk":"oat"}` {
				t.Fatalf("guest order snapshot=%+v", order)
			}
		}
		return statuses
	}
	if queue := getQueue(); len(queue) != 3 || queue[0].ID != readyOrder.Order.ID ||
		queue[1].ID != cancelledPlaced.Order.ID || queue[2].ID != cancelledInProgress.Order.ID ||
		queue[0].Participant.DisplayName != "Alex" || queue[0].Note != "hot" ||
		len(queue[0].Items) != 1 || queue[0].Items[0].MenuItemName != "Latte" {
		t.Fatalf("initial admin queue=%+v", queue)
	}
	if history := getHistory(); len(history) != 3 || history[readyOrder.Order.ID] != domain.OrderStatusPlaced {
		t.Fatalf("initial guest history=%v", history)
	}
	statusPath := func(orderID string) string { return queuePath + "/" + orderID + "/status" }
	transition := func(orderID string, status domain.OrderStatus) domain.Order {
		t.Helper()
		var updated domain.Order
		decode(expect(request("PATCH", statusPath(orderID), fmt.Sprintf(`{"status":%q}`, status), adminCookie), 200), &updated)
		if updated.ID != orderID || updated.Status != status || updated.UpdatedAt.IsZero() {
			t.Fatalf("updated order=%+v", updated)
		}
		return updated
	}
	if w := request("PATCH", statusPath(readyOrder.Order.ID), `{"status":"IN_PROGRESS"}`, nil); w.Code != 401 {
		t.Fatalf("unauthenticated transition status=%d", w.Code)
	}
	if w := request("GET", queuePath, "", foreignCookie); w.Code != 404 {
		t.Fatalf("foreign tenant queue status=%d", w.Code)
	}
	if w := request("PATCH", statusPath(readyOrder.Order.ID), `{"status":"IN_PROGRESS"}`, foreignCookie); w.Code != 404 {
		t.Fatalf("foreign tenant transition status=%d", w.Code)
	}
	if w := request("PATCH", "/api/admin/sessions/"+otherSession.ID+"/orders/"+readyOrder.Order.ID+"/status", `{"status":"IN_PROGRESS"}`, adminCookie); w.Code != 404 {
		t.Fatalf("cross session transition status=%d", w.Code)
	}
	if w := request("PATCH", statusPath(readyOrder.Order.ID), `{"status":"READY"}`, adminCookie); w.Code != 409 {
		t.Fatalf("skipped transition status=%d", w.Code)
	}
	if w := request("PATCH", statusPath(readyOrder.Order.ID), `{"status":"CANCELLED","refund":true}`, adminCookie); w.Code != 400 {
		t.Fatalf("refund request status=%d", w.Code)
	}
	inProgress := transition(readyOrder.Order.ID, domain.OrderStatusInProgress)
	if inProgress.InProgressAt == nil || inProgress.ReadyAt != nil || getHistory()[readyOrder.Order.ID] != domain.OrderStatusInProgress {
		t.Fatalf("in progress state=%+v", inProgress)
	}
	ready := transition(readyOrder.Order.ID, domain.OrderStatusReady)
	if ready.InProgressAt == nil || ready.ReadyAt == nil || ready.CancelledAt != nil || getHistory()[readyOrder.Order.ID] != domain.OrderStatusReady {
		t.Fatalf("ready state=%+v", ready)
	}
	if w := request("PATCH", statusPath(readyOrder.Order.ID), `{"status":"CANCELLED"}`, adminCookie); w.Code != 409 {
		t.Fatalf("terminal ready transition status=%d", w.Code)
	}
	if queue := getQueue(); len(queue) != 2 || queue[0].ID != cancelledPlaced.Order.ID || queue[1].ID != cancelledInProgress.Order.ID {
		t.Fatalf("queue after ready=%+v", queue)
	}
	cancelled := transition(cancelledPlaced.Order.ID, domain.OrderStatusCancelled)
	if cancelled.CancelledAt == nil || cancelled.InProgressAt != nil || getHistory()[cancelledPlaced.Order.ID] != domain.OrderStatusCancelled {
		t.Fatalf("cancelled placed state=%+v", cancelled)
	}
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- request("PATCH", statusPath(cancelledInProgress.Order.ID), `{"status":"IN_PROGRESS"}`, adminCookie).Code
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
	if history := getHistory(); history[cancelledInProgress.Order.ID] != domain.OrderStatusInProgress {
		t.Fatalf("guest history after concurrent transition=%v", history)
	}
	cancelled = transition(cancelledInProgress.Order.ID, domain.OrderStatusCancelled)
	if cancelled.InProgressAt == nil || cancelled.CancelledAt == nil || cancelled.ReadyAt != nil {
		t.Fatalf("cancelled in progress state=%+v", cancelled)
	}
	if queue := getQueue(); len(queue) != 0 {
		t.Fatalf("terminal orders remain in active queue=%+v", queue)
	}
	if history := getHistory(); len(history) != 3 || history[readyOrder.Order.ID] != domain.OrderStatusReady ||
		history[cancelledPlaced.Order.ID] != domain.OrderStatusCancelled ||
		history[cancelledInProgress.Order.ID] != domain.OrderStatusCancelled {
		t.Fatalf("terminal guest history=%v", history)
	}
	var guestContext struct {
		Balance          int64 `json:"balance"`
		ActiveOrderCount int64 `json:"activeOrderCount"`
	}
	decode(expect(request("GET", guestPath+"/me", "", guestCookie), 200), &guestContext)
	if guestContext.Balance != 12 || guestContext.ActiveOrderCount != 0 {
		t.Fatalf("terminal guest context=%+v", guestContext)
	}
	var spendCount int
	var spendTotal int64
	if err := pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount), 0) FROM currency_ledger_entries
		WHERE order_id IN ($1, $2, $3) AND reason = 'ORDER_SPEND'`,
		readyOrder.Order.ID, cancelledPlaced.Order.ID, cancelledInProgress.Order.ID).Scan(&spendCount, &spendTotal); err != nil || spendCount != 3 || spendTotal != -18 {
		t.Fatalf("order spends count=%d total=%d err=%v", spendCount, spendTotal, err)
	}
	// Closing freezes guest writes while keeping their earned balance, challenge,
	// menu, and order history available through the same scoped credentials.
	expect(request("POST", "/api/admin/sessions/"+session.ID+"/close", "", adminCookie), 200)
	closedContext := expect(request("GET", guestPath+"/me", "", guestCookie), 200)
	if !strings.Contains(closedContext.Body.String(), `"state":"CLOSED"`) || !strings.Contains(closedContext.Body.String(), `"balance":12`) {
		t.Fatalf("closed guest context=%s", closedContext.Body)
	}
	if challenges := expect(request("GET", guestPath+"/challenges", "", guestCookie), 200); !strings.Contains(challenges.Body.String(), `"completed":true`) {
		t.Fatalf("closed challenge history=%s", challenges.Body)
	}
	if menu := expect(request("GET", guestPath+"/menu", "", guestCookie), 200); !strings.Contains(menu.Body.String(), `"name":"Latte"`) {
		t.Fatalf("closed menu=%s", menu.Body)
	}
	if history := getHistory(); len(history) != 3 {
		t.Fatalf("closed order history=%v", history)
	}
	if queue := getQueue(); len(queue) != 0 {
		t.Fatalf("closed active queue=%+v", queue)
	}
	if all := expect(request("GET", queuePath+"?status=READY", "", adminCookie), 200); !strings.Contains(all.Body.String(), readyOrder.Order.ID) {
		t.Fatalf("closed admin order history=%s", all.Body)
	}
	if summary := expect(request("GET", "/api/admin/sessions/"+session.ID+"/participants", "", adminCookie), 200); !strings.Contains(summary.Body.String(), `"balance":12`) {
		t.Fatalf("closed admin participant summary=%s", summary.Body)
	}
	if w := request("POST", guestPath+"/challenges/"+challenge.ID+"/completions", `{}`, guestCookie); w.Code != 409 {
		t.Fatalf("closed completion status=%d body=%s", w.Code, w.Body)
	}
	if w := request("POST", guestPath+"/orders", orderBody, guestCookie); w.Code != 409 {
		t.Fatalf("closed order status=%d body=%s", w.Code, w.Body)
	}
	if w := request("POST", "/api/public/sessions/"+session.PublicSlug+"/participants", `{"displayName":"New guest"}`, nil); w.Code != 409 {
		t.Fatalf("closed new join status=%d body=%s", w.Code, w.Body)
	}
	if w := request("GET", "/api/sessions/"+otherSession.ID+"/me", "", guestCookie); w.Code != 401 {
		t.Fatalf("cross-session closed read status=%d", w.Code)
	}
	if w := request("GET", queuePath+"?status=READY", "", foreignCookie); w.Code != 404 {
		t.Fatalf("foreign tenant closed order read status=%d", w.Code)
	}
	resumed := expect(request("POST", "/api/public/sessions/"+session.PublicSlug+"/participants", `{"displayName":"Alex"}`, guestCookie), 200)
	if !strings.Contains(resumed.Body.String(), `"state":"CLOSED"`) {
		t.Fatalf("closed token resume=%s", resumed.Body)
	}
	resumed = expect(request("POST", "/api/public/sessions/"+session.PublicSlug+"/participants", `{"displayName":"Alex"}`, nil), 200)
	guestCookie = resumed.Result().Cookies()[0]
	expect(request("GET", guestPath+"/orders/mine", "", guestCookie), 200)
	expect(request("POST", "/api/admin/sessions/"+session.ID+"/open", "", adminCookie), 200)
	expect(request("POST", guestPath+"/orders", orderBody, guestCookie), 201)
}
