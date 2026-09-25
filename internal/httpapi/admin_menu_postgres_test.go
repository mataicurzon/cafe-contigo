package httpapi_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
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

// Run against a migrated disposable Postgres database via TEST_DATABASE_URL.
func TestAdminMenuAPIWithPostgres(t *testing.T) {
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
		AdminAuth: service.NewAdminAuthService(repo), Menu: service.NewMenuService(repo),
	})
	suffix := strings.ToLower(rand.Text())
	slugs := []string{"admin-menu-a-" + suffix, "admin-menu-b-" + suffix}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE slug = ANY($1::text[])", slugs); err != nil {
			t.Errorf("clean up menu API tenants: %v", err)
		}
	})
	hash, err := auth.HashPasscode("menu-test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range slugs {
		if err := repo.BootstrapTenant(ctx, store.BootstrapTenantInput{Slug: slug, Name: "Test cafe", AdminPasscodeHash: hash}); err != nil {
			t.Fatal(err)
		}
	}
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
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
		if status >= 400 {
			var apiError struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &apiError); err != nil || apiError.Error.Code == "" || apiError.Error.Message == "" {
				t.Fatalf("bad error envelope: %s, %v", w.Body, err)
			}
		}
	}
	login := func(slug string) *http.Cookie {
		t.Helper()
		w := request("POST", "/api/admin/login", `{"tenantSlug":"`+slug+`","passcode":"menu-test-passcode"}`, nil)
		expect(w, 200)
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == admin.CookieName {
				return cookie
			}
		}
		t.Fatal("admin login returned no session cookie")
		return nil
	}
	cookieA, cookieB := login(slugs[0]), login(slugs[1])
	var tenantA, tenantB string
	for i, tenant := range []*string{&tenantA, &tenantB} {
		if err := pool.QueryRow(ctx, "SELECT id::text FROM tenants WHERE slug = $1", slugs[i]).Scan(tenant); err != nil {
			t.Fatal(err)
		}
	}
	newSession := func(tenant, slug string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Menu API test', 'OPEN') RETURNING id::text`, tenant, slug+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	sessionA := newSession(tenantA, "admin-menu-session-a-")
	sessionB := newSession(tenantA, "admin-menu-session-b-")
	sessionC := newSession(tenantB, "admin-menu-session-c-")
	path := "/api/admin/sessions/" + sessionA + "/menu"
	decodeItem := func(w *httptest.ResponseRecorder) domain.MenuItem {
		t.Helper()
		var item domain.MenuItem
		if err := json.Unmarshal(w.Body.Bytes(), &item); err != nil {
			t.Fatal(err)
		}
		return item
	}
	decodeList := func(w *httptest.ResponseRecorder) []domain.MenuItem {
		t.Helper()
		var items []domain.MenuItem
		if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil {
			t.Fatal(err)
		}
		return items
	}
	expect(request("GET", path, "", nil), 401)
	expect(request("GET", path, "", cookieB), 404)
	expect(request("POST", path, `{"name":"Tea","priceAmount":1}`, cookieB), 404)
	w := request("GET", path, "", cookieA)
	expect(w, 200)
	if string(strings.TrimSpace(w.Body.String())) != "[]" {
		t.Fatalf("empty menu = %s", w.Body)
	}
	for _, body := range []string{
		`{"name":" ","priceAmount":1}`, `{"name":"Tea"}`,
		`{"name":"Tea","priceAmount":-1}`, `{"name":"Tea","priceAmount":1,"category":" "}`,
		`{"name":"Tea","priceAmount":1,"optionSchema":[]}`,
		`{"name":"Tea","priceAmount":1,"optionSchema":{"milk":null}}`,
		`{"name":"Tea","priceAmount":1,"optionSchema":{"milk":[1]}}`,
		`{"name":"Tea","priceAmount":1,"unknown":true}`, `null`,
	} {
		expect(request("POST", path, body, cookieA), 400)
	}
	w = request("POST", path, `{"name":" Latte ","description":"Espresso","priceAmount":6,"sortOrder":10,"optionSchema":{ "milk": ["whole","oat"] }} `, cookieA)
	expect(w, 201)
	latte := decodeItem(w)
	if latte.ID == "" || latte.Name != "Latte" || latte.Category != "drinks" || !latte.IsAvailable ||
		w.Header().Get("Location") != path+"/"+latte.ID || string(latte.OptionSchema) == "{}" {
		t.Fatalf("created item = %+v, location=%s", latte, w.Header().Get("Location"))
	}
	w = request("POST", path, `{"name":"Water","priceAmount":0,"sortOrder":-1,"isAvailable":false}`, cookieA)
	expect(w, 201)
	water := decodeItem(w)
	w = request("GET", path, "", cookieA)
	expect(w, 200)
	items := decodeList(w)
	if len(items) != 2 || items[0].ID != water.ID || items[1].ID != latte.ID || items[0].IsAvailable {
		t.Fatalf("admin list/order = %+v", items)
	}
	itemPath := path + "/" + latte.ID
	for _, body := range []string{
		`{"name":null}`, `{"optionSchema":null}`, `{"priceAmount":-1}`,
		`{"optionSchema":{"milk":{"nested":true}}}`, `{"unknown":1}`,
	} {
		expect(request("PATCH", itemPath, body, cookieA), 400)
	}
	expect(request("PATCH", itemPath, `{"name":"Foreign"}`, cookieB), 404)
	expect(request("PATCH", "/api/admin/sessions/"+sessionB+"/menu/"+latte.ID, `{"name":"Foreign"}`, cookieA), 404)
	expect(request("PATCH", "/api/admin/sessions/"+sessionC+"/menu/"+latte.ID, `{"name":"Foreign"}`, cookieB), 404)
	expect(request("PATCH", path+"/00000000-0000-0000-0000-000000000099", `{"name":"Missing"}`, cookieA), 404)
	if current := decodeList(request("GET", path, "", cookieA)); len(current) != 2 || current[1].Name != "Latte" {
		t.Fatalf("invalid or foreign updates changed data: %+v", current)
	}
	w = request("PATCH", itemPath, `{"name":"Oat latte","description":"New details","priceAmount":9,"category":"coffee","sortOrder":2,"isAvailable":false,"optionSchema":{"size":["small","large"]}}`, cookieA)
	expect(w, 200)
	changed := decodeItem(w)
	var updatedOptions map[string][]string
	if err := json.Unmarshal(changed.OptionSchema, &updatedOptions); err != nil {
		t.Fatal(err)
	}
	if changed.Name != "Oat latte" || changed.Description != "New details" || changed.PriceAmount != 9 ||
		changed.Category != "coffee" || changed.SortOrder != 2 || changed.IsAvailable ||
		len(updatedOptions["size"]) != 2 || updatedOptions["size"][0] != "small" {
		t.Fatalf("updated item = %+v", changed)
	}
	w = request("PATCH", itemPath, `{"isAvailable":true}`, cookieA)
	expect(w, 200)
	if !decodeItem(w).IsAvailable {
		t.Fatal("item was not made available")
	}
	expect(request("DELETE", path+"/"+water.ID, "", cookieA), 204)
	expect(request("DELETE", path+"/"+water.ID, "", cookieA), 404)

	var participant string
	if err := pool.QueryRow(ctx, `INSERT INTO participants (tenant_id, session_id, display_name, normalized_display_name)
		VALUES ($1, $2, 'Alex', 'alex') RETURNING id::text`, tenantA, sessionA).Scan(&participant); err != nil {
		t.Fatal(err)
	}
	order, err := repo.InsertOrder(ctx, store.InsertOrderInput{
		TenantID: tenantA, SessionID: sessionA, ParticipantID: participant,
		TotalAmount: 9, QueuePosition: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.InsertOrderItem(ctx, store.InsertOrderItemInput{
		TenantID: tenantA, SessionID: sessionA, OrderID: order.ID, MenuItemID: latte.ID,
		Quantity: 1, MenuItemName: changed.Name, UnitPriceAmount: changed.PriceAmount,
	}); err != nil {
		t.Fatal(err)
	}
	expect(request("DELETE", itemPath, "", cookieB), 404)
	expect(request("DELETE", "/api/admin/sessions/"+sessionB+"/menu/"+latte.ID, "", cookieA), 404)
	w = request("DELETE", itemPath, "", cookieA)
	expect(w, 200)
	if decodeItem(w).IsAvailable {
		t.Fatal("referenced item stayed available")
	}
	listed := decodeList(request("GET", path, "", cookieA))
	if len(listed) != 1 || listed[0].ID != latte.ID || listed[0].IsAvailable {
		t.Fatalf("referenced item missing or available: %+v", listed)
	}
	orderItems, err := repo.ListOrderItems(ctx, tenantA, sessionA, order.ID)
	if err != nil || len(orderItems) != 1 || orderItems[0].MenuItemName != "Oat latte" || orderItems[0].UnitPriceAmount != 9 {
		t.Fatalf("historical order snapshot = %+v, err=%v", orderItems, err)
	}
}
