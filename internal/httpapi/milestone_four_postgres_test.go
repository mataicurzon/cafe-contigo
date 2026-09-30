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
	"github.com/mataicurzon/cafe-contigo/internal/app"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

// TestMilestoneFourWithPostgres follows one order from the admin menu and a
// guest's earned credits through checkout, history, and the admin queue read.
func TestMilestoneFourWithPostgres(t *testing.T) {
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
	tenantSlug := "milestone-four-" + suffix
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = $1", tenantSlug); err != nil {
			t.Errorf("clean up milestone four tenant: %v", err)
		}
	})
	const passcode = "disposable-milestone-four-passcode"
	application := &app.App{Config: app.Config{
		AppEnv: "development", HTTPAddr: "127.0.0.1:0", DatabaseURL: databaseURL,
		AdminTenantSlug: tenantSlug, AdminTenantName: "Milestone Four Cafe", AdminPasscode: passcode,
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
		t.Helper()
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

	login := expect(request("POST", "/api/admin/login", fmt.Sprintf(`{"tenantSlug":%q,"passcode":%q}`, tenantSlug, passcode), nil), 200)
	var adminCookie *http.Cookie
	for _, cookie := range login.Result().Cookies() {
		if cookie.Name == admin.CookieName {
			adminCookie = cookie
		}
	}
	if adminCookie == nil {
		t.Fatal("admin login returned no cookie")
	}
	publicSlug := "milestone-four-session-" + suffix
	created := expect(request("POST", "/api/admin/sessions", fmt.Sprintf(`{"name":"Sunday Cafe","publicSlug":%q}`, publicSlug), adminCookie), 201)
	var session domain.Session
	decode(created, &session)
	menuPath := "/api/admin/sessions/" + session.ID + "/menu"
	created = expect(request("POST", menuPath, `{"name":"Latte","priceAmount":6,"optionSchema":{"milk":["whole","oat"]}}`, adminCookie), 201)
	var latte domain.MenuItem
	decode(created, &latte)
	if latte.Name != "Latte" || latte.PriceAmount != 6 || !latte.IsAvailable {
		t.Fatalf("created menu item=%+v", latte)
	}
	challengePath := "/api/admin/sessions/" + session.ID + "/challenges"
	created = expect(request("POST", challengePath, `{"title":"Meet a guest","rewardAmount":10,"evidenceType":"NONE","repeatPolicy":"ONCE_PER_PARTICIPANT"}`, adminCookie), 201)
	var challenge domain.Challenge
	decode(created, &challenge)
	expect(request("POST", "/api/admin/sessions/"+session.ID+"/open", "", adminCookie), 200)
	join := func(slug, name string) (string, *http.Cookie) {
		t.Helper()
		w := expect(request("POST", "/api/public/sessions/"+slug+"/participants", fmt.Sprintf(`{"displayName":%q}`, name), nil), 201)
		var result struct {
			Participant struct {
				ID string `json:"id"`
			} `json:"participant"`
		}
		decode(w, &result)
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || result.Participant.ID == "" {
			t.Fatalf("join result=%s", w.Body)
		}
		return result.Participant.ID, cookies[0]
	}
	guestID, guestCookie := join(publicSlug, "Alex")
	_, otherGuestCookie := join(publicSlug, "Blair")
	otherSlug := "milestone-four-other-" + suffix
	var otherSession domain.Session
	decode(expect(request("POST", "/api/admin/sessions", fmt.Sprintf(`{"name":"Other Cafe","publicSlug":%q}`, otherSlug), adminCookie), 201), &otherSession)
	expect(request("POST", "/api/admin/sessions/"+otherSession.ID+"/open", "", adminCookie), 200)
	_, otherSessionCookie := join(otherSlug, "Casey")

	guestPath := "/api/sessions/" + session.ID
	var menuItems []domain.MenuItem
	decode(expect(request("GET", guestPath+"/menu", "", guestCookie), 200), &menuItems)
	if len(menuItems) != 1 || menuItems[0].ID != latte.ID {
		t.Fatalf("participant menu=%+v", menuItems)
	}
	expect(request("POST", guestPath+"/challenges/"+challenge.ID+"/completions", `{}`, guestCookie), 201)
	var before struct {
		Balance          int64 `json:"balance"`
		ActiveOrderCount int64 `json:"activeOrderCount"`
	}
	decode(expect(request("GET", guestPath+"/me", "", guestCookie), 200), &before)
	if before.Balance != 10 || before.ActiveOrderCount != 0 {
		t.Fatalf("before order=%+v", before)
	}
	orderBody := fmt.Sprintf(`{"items":[{"menuItemID":%q,"quantity":1,"customizations":{"milk":"oat"}}],"note":"hot"}`, latte.ID)
	var placed service.PlaceOrderResult
	decode(expect(request("POST", guestPath+"/orders", orderBody, guestCookie), 201), &placed)
	if placed.Order.ID == "" || placed.Order.Status != domain.OrderStatusPlaced || placed.Order.TotalAmount != 6 || placed.Balance != 4 {
		t.Fatalf("checkout=%+v", placed)
	}
	var after struct {
		Balance          int64 `json:"balance"`
		ActiveOrderCount int64 `json:"activeOrderCount"`
	}
	decode(expect(request("GET", guestPath+"/me", "", guestCookie), 200), &after)
	if after.Balance != 4 || after.ActiveOrderCount != 1 {
		t.Fatalf("after order=%+v", after)
	}
	var summaries []domain.ParticipantSummary
	decode(expect(request("GET", "/api/admin/sessions/"+session.ID+"/participants", "", adminCookie), 200), &summaries)
	if len(summaries) != 2 {
		t.Fatalf("admin participants=%+v", summaries)
	}
	for _, summary := range summaries {
		if summary.ID == guestID && (summary.Balance != 4 || summary.ChallengeCompletionCount != 1 || summary.OrderCount != 1) ||
			summary.ID != guestID && (summary.Balance != 0 || summary.OrderCount != 0) {
			t.Fatalf("admin participant totals=%+v", summaries)
		}
	}

	itemPath := menuPath + "/" + latte.ID
	expect(request("PATCH", itemPath, `{"name":"New latte","priceAmount":9}`, adminCookie), 200)
	deleted := expect(request("DELETE", itemPath, "", adminCookie), 200)
	var unavailable domain.MenuItem
	decode(deleted, &unavailable)
	if unavailable.IsAvailable {
		t.Fatalf("ordered menu item still available=%+v", unavailable)
	}
	decode(expect(request("GET", guestPath+"/menu", "", guestCookie), 200), &menuItems)
	if len(menuItems) != 0 {
		t.Fatalf("deleted item in guest menu=%+v", menuItems)
	}
	var history []service.MyOrder
	decode(expect(request("GET", guestPath+"/orders/mine", "", guestCookie), 200), &history)
	if len(history) != 1 || history[0].ID != placed.Order.ID || history[0].Status != domain.OrderStatusPlaced ||
		len(history[0].Items) != 1 || history[0].Items[0].MenuItemName != "Latte" ||
		history[0].Items[0].UnitPriceAmount != 6 || string(history[0].Items[0].Customizations) != `{"milk":"oat"}` {
		t.Fatalf("historical order snapshot=%+v", history)
	}
	decode(expect(request("GET", guestPath+"/orders/mine?active=true", "", otherGuestCookie), 200), &history)
	if len(history) != 0 {
		t.Fatalf("other guest saw order=%+v", history)
	}
	expect(request("GET", guestPath+"/orders/mine", "", otherSessionCookie), 401)
	expect(request("GET", "/api/sessions/"+otherSession.ID+"/orders/mine", "", guestCookie), 401)

	var tenantID string
	if err := pool.QueryRow(ctx, "SELECT id::text FROM tenants WHERE slug = $1", tenantSlug).Scan(&tenantID); err != nil {
		t.Fatal(err)
	}
	queue, err := application.Store.ListActiveSessionOrders(ctx, tenantID, session.ID)
	if err != nil || len(queue) != 1 || queue[0].ID != placed.Order.ID ||
		queue[0].Status != domain.OrderStatusPlaced || queue[0].ParticipantDisplayName != "Alex" {
		t.Fatalf("queue-ready order=%+v, err=%v", queue, err)
	}
	items, err := application.Store.ListOrderItems(ctx, tenantID, session.ID, queue[0].ID)
	if err != nil || len(items) != 1 || items[0].MenuItemName != "Latte" || items[0].UnitPriceAmount != 6 {
		t.Fatalf("queue-ready item snapshot=%+v, err=%v", items, err)
	}
	otherQueue, err := application.Store.ListActiveSessionOrders(ctx, tenantID, otherSession.ID)
	if err != nil || len(otherQueue) != 0 {
		t.Fatalf("other session queue=%+v, err=%v", otherQueue, err)
	}
	adminOrdersPath := "/api/admin/sessions/" + session.ID + "/orders"
	var adminOrders []service.AdminOrder
	decode(expect(request("GET", adminOrdersPath, "", adminCookie), 200), &adminOrders)
	if len(adminOrders) != 1 || adminOrders[0].ID != placed.Order.ID ||
		adminOrders[0].Participant.ID != guestID || adminOrders[0].Participant.DisplayName != "Alex" ||
		adminOrders[0].Status != domain.OrderStatusPlaced || adminOrders[0].QueuePosition != placed.Order.QueuePosition ||
		adminOrders[0].TotalAmount != 6 || adminOrders[0].Note != "hot" || adminOrders[0].PlacedAt.IsZero() ||
		len(adminOrders[0].Items) != 1 || adminOrders[0].Items[0].MenuItemName != "Latte" ||
		adminOrders[0].Items[0].UnitPriceAmount != 6 || adminOrders[0].Items[0].Quantity != 1 ||
		string(adminOrders[0].Items[0].Customizations) != `{"milk":"oat"}` {
		t.Fatalf("admin queue order snapshot=%+v", adminOrders)
	}
	decode(expect(request("GET", "/api/admin/sessions/"+otherSession.ID+"/orders", "", adminCookie), 200), &adminOrders)
	if len(adminOrders) != 0 {
		t.Fatalf("other session admin queue=%+v", adminOrders)
	}
	var spendCount int
	var spendAmount int64
	if err := pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount),0) FROM currency_ledger_entries
		WHERE order_id = $1 AND reason = 'ORDER_SPEND'`, placed.Order.ID).Scan(&spendCount, &spendAmount); err != nil || spendCount != 1 || spendAmount != -6 {
		t.Fatalf("saved spend count=%d amount=%d, err=%v", spendCount, spendAmount, err)
	}
}
