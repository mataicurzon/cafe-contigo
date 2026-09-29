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
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi"
	"github.com/mataicurzon/cafe-contigo/internal/service"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestPlaceOrderWithPostgres(t *testing.T) {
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
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		PublicSessions: sessions, ParticipantJoin: participants, ParticipantAuth: participants,
		Orders: service.NewOrderService(repo), Challenges: service.NewChallengeService(repo),
	})
	suffix := strings.ToLower(rand.Text())
	slug := "place-order-" + suffix
	var tenantID, sessionID, otherSessionID string
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
		VALUES ($1, 'Order test', 'hash') RETURNING id::text`, slug).Scan(&tenantID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE id = $1", tenantID); err != nil {
			t.Errorf("clean up order tenant: %v", err)
		}
	})
	for _, row := range []struct {
		slug string
		dest *string
	}{{slug, &sessionID}, {slug + "-other", &otherSessionID}} {
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Order test', 'OPEN') RETURNING id::text`, tenantID, row.slug).Scan(row.dest); err != nil {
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
	join := func(name string) (string, *http.Cookie) {
		t.Helper()
		w := request("POST", "/api/public/sessions/"+slug+"/participants", fmt.Sprintf(`{"displayName":%q}`, name), nil)
		if w.Code != 201 {
			t.Fatalf("join status=%d body=%s", w.Code, w.Body)
		}
		var result struct {
			Participant struct {
				ID string `json:"id"`
			} `json:"participant"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Participant.ID, w.Result().Cookies()[0]
	}
	participantID, cookie := join("Alex")
	otherParticipantID, otherCookie := join("Blair")
	item := func(session, name string, price int, available bool, schema string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO menu_items
			(tenant_id, session_id, name, price_amount, is_available, option_schema)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb) RETURNING id::text`,
			tenantID, session, name, price, available, schema).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	latte := item(sessionID, "Latte", 6, true, `{"milk":["whole","oat"]}`)
	water := item(sessionID, "Water", 0, true, `{}`)
	unavailable := item(sessionID, "Hidden", 1, false, `{}`)
	foreign := item(otherSessionID, "Other", 1, true, `{}`)
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason, admin_note)
		VALUES ($1, $2, $3, 18, 'ADMIN_ADJUSTMENT', 'test funding'),
		       ($1, $2, $4, 6, 'ADMIN_ADJUSTMENT', 'test funding')`,
		tenantID, sessionID, participantID, otherParticipantID); err != nil {
		t.Fatal(err)
	}
	path := "/api/sessions/" + sessionID + "/orders"
	body := func(id string, quantity int, customizations string) string {
		return fmt.Sprintf(`{"items":[{"menuItemID":%q,"quantity":%d,"customizations":%s}]}`, id, quantity, customizations)
	}
	expect := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body)
		}
	}
	count := func() (int, int, int) {
		t.Helper()
		var orders, orderItems, spends int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM orders WHERE session_id = $1`, sessionID).Scan(&orders); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM order_items WHERE session_id = $1`, sessionID).Scan(&orderItems); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM currency_ledger_entries WHERE session_id = $1 AND reason = 'ORDER_SPEND'`, sessionID).Scan(&spends); err != nil {
			t.Fatal(err)
		}
		return orders, orderItems, spends
	}

	expect(request("POST", path, body(latte, 1, `{}`), nil), 401)
	expect(request("POST", "/api/sessions/"+otherSessionID+"/orders", body(foreign, 1, `{}`), cookie), 401)
	expect(request("POST", path, "  \n"+body(water, 1, `{}`), cookie), 201)
	expect(request("POST", path, body(latte, 1, `{}`), otherCookie), 201)
	paid := request("POST", path, fmt.Sprintf(`{"items":[{"menuItemID":%q,"quantity":2,"customizations":{"milk":"oat"}},{"menuItemID":%q,"quantity":1}],"note":"hot"}`, latte, water), cookie)
	expect(paid, 201)
	var result service.PlaceOrderResult
	if err := json.Unmarshal(paid.Body.Bytes(), &result); err != nil || result.Order.Status != "PLACED" || result.Order.TotalAmount != 12 || result.Order.QueuePosition != 3 || result.Balance != 6 {
		t.Fatalf("paid order = %+v, %v", result, err)
	}
	var savedName, savedChoices, savedNote string
	var savedPrice, savedQuantity int
	if err := pool.QueryRow(ctx, `SELECT i.menu_item_name, i.unit_price_amount, i.quantity, i.customizations::text, o.note
		FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE o.id = $1 AND i.menu_item_id = $2`, result.Order.ID, latte).Scan(&savedName, &savedPrice, &savedQuantity, &savedChoices, &savedNote); err != nil || savedName != "Latte" || savedPrice != 6 || savedQuantity != 2 || savedChoices != `{"milk": "oat"}` || savedNote != "hot" {
		t.Fatalf("saved snapshot = %q %d %d %s %q, %v", savedName, savedPrice, savedQuantity, savedChoices, savedNote, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE menu_items SET name = 'New latte', price_amount = 9 WHERE id = $1`, latte); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT menu_item_name, unit_price_amount FROM order_items WHERE order_id = $1 AND menu_item_id = $2`, result.Order.ID, latte).Scan(&savedName, &savedPrice); err != nil || savedName != "Latte" || savedPrice != 6 {
		t.Fatalf("snapshot changed after menu edit = %q %d, %v", savedName, savedPrice, err)
	}
	free := request("POST", path, body(water, 1, `{}`), cookie)
	expect(free, 201)
	var freeResult service.PlaceOrderResult
	if err := json.Unmarshal(free.Body.Bytes(), &freeResult); err != nil || freeResult.Order.TotalAmount != 0 || freeResult.Balance != 6 || freeResult.Order.QueuePosition != 4 {
		t.Fatalf("free order = %+v, %v", freeResult, err)
	}
	if orders, items, spends := count(); orders != 4 || items != 5 || spends != 2 {
		t.Fatalf("after paid and free: orders=%d items=%d spends=%d", orders, items, spends)
	}

	for _, test := range []struct {
		name, body, code string
		status           int
	}{
		{"empty", `{}`, "INVALID_REQUEST", 400},
		{"bad quantity", body(water, 0, `{}`), "INVALID_REQUEST", 400},
		{"bad id", body("bad", 1, `{}`), "INVALID_REQUEST", 400},
		{"array choices", body(water, 1, `[]`), "INVALID_REQUEST", 400},
		{"null choice", body(latte, 1, `{"milk":null}`), "INVALID_REQUEST", 400},
		{"unknown choice", body(latte, 1, `{"milk":"soy"}`), "INVALID_REQUEST", 400},
		{"unknown option", body(latte, 1, `{"size":"large"}`), "INVALID_REQUEST", 400},
		{"foreign item", body(foreign, 1, `{}`), "NOT_FOUND", 404},
		{"unavailable item", body(unavailable, 1, `{}`), "RULE_VIOLATION", 422},
		{"insufficient", body(latte, 1, `{}`), "INSUFFICIENT_BALANCE", 422},
		{"total overflow", body(latte, 2147483647, `{}`), "RULE_VIOLATION", 422},
		{"null note", fmt.Sprintf(`{"items":[{"menuItemID":%q,"quantity":1}],"note":null}`, water), "INVALID_REQUEST", 400},
		{"unknown field", `{"items":[],"participantID":"fake"}`, "INVALID_REQUEST", 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := request("POST", path, test.body, cookie)
			expect(w, test.status)
			var failure struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &failure); err != nil || failure.Error.Code != test.code || failure.Error.Message == "" {
				t.Fatalf("error = %+v, %v", failure, err)
			}
			if orders, items, spends := count(); orders != 4 || items != 5 || spends != 2 {
				t.Fatalf("failed request wrote rows: orders=%d items=%d spends=%d", orders, items, spends)
			}
		})
	}
	// Two requests for Blair's remaining 0 balance cannot both buy an item.
	// Add exactly one item price to test a true simultaneous spend race.
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries (tenant_id, session_id, participant_id, amount, reason, admin_note)
		VALUES ($1, $2, $3, 9, 'ADMIN_ADJUSTMENT', 'race funding')`, tenantID, sessionID, otherParticipantID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- request("POST", path, body(latte, 1, `{}`), otherCookie).Code
		}()
	}
	wg.Wait()
	close(results)
	statuses := map[int]int{}
	for status := range results {
		statuses[status]++
	}
	if statuses[201] != 1 || statuses[422] != 1 {
		t.Fatalf("concurrent spends = %v", statuses)
	}
	if orders, items, spends := count(); orders != 5 || items != 6 || spends != 3 {
		t.Fatalf("concurrent spend rows: orders=%d items=%d spends=%d", orders, items, spends)
	}
	var minBalance int64
	if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM currency_ledger_entries WHERE participant_id = $1`, otherParticipantID).Scan(&minBalance); err != nil || minBalance != 0 {
		t.Fatalf("balance after concurrent spend = %d, %v", minBalance, err)
	}
	// Challenge rewards lock the same session row. Depending on lock order, the
	// order either sees the new balance or fails without spending it.
	var challengeID string
	if err := pool.QueryRow(ctx, `INSERT INTO challenges
		(tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy)
		VALUES ($1, $2, 'Earn for order', 3, 'NONE', 'REPEATABLE') RETURNING id::text`,
		tenantID, sessionID).Scan(&challengeID); err != nil {
		t.Fatal(err)
	}
	var rewardStatus, orderStatus int
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		rewardStatus = request("POST", "/api/sessions/"+sessionID+"/challenges/"+challengeID+"/completions", `{}`, cookie).Code
	}()
	go func() {
		defer wg.Done()
		<-start
		orderStatus = request("POST", path, body(latte, 1, `{}`), cookie).Code
	}()
	close(start)
	wg.Wait()
	if rewardStatus != 201 || orderStatus != 201 && orderStatus != 422 {
		t.Fatalf("reward/order race statuses = %d, %d", rewardStatus, orderStatus)
	}
	var alexBalance int64
	if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM currency_ledger_entries WHERE participant_id = $1`, participantID).Scan(&alexBalance); err != nil {
		t.Fatal(err)
	}
	if orderStatus == 201 && alexBalance != 0 || orderStatus == 422 && alexBalance != 9 {
		t.Fatalf("reward/order race balance = %d with order status %d", alexBalance, orderStatus)
	}
	// Separate participants ordering at the same time receive unique positions.
	type freeOrderResult struct {
		status int
		result service.PlaceOrderResult
	}
	freeResults := make(chan freeOrderResult, 2)
	for _, orderCookie := range []*http.Cookie{cookie, otherCookie} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := request("POST", path, body(water, 1, `{}`), orderCookie)
			var result service.PlaceOrderResult
			_ = json.Unmarshal(w.Body.Bytes(), &result)
			freeResults <- freeOrderResult{status: w.Code, result: result}
		}()
	}
	wg.Wait()
	close(freeResults)
	positions := map[int32]bool{}
	for placed := range freeResults {
		if placed.status != 201 || placed.result.Order.TotalAmount != 0 || placed.result.Order.QueuePosition <= 4 || positions[placed.result.Order.QueuePosition] {
			t.Fatalf("concurrent free order = %+v", placed)
		}
		positions[placed.result.Order.QueuePosition] = true
	}
	// Force a failure on the second item after the order and first item were
	// inserted. The transaction must remove both rows and preserve the balance.
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries (tenant_id, session_id, participant_id, amount, reason, admin_note)
		VALUES ($1, $2, $3, 9, 'ADMIN_ADJUSTMENT', 'rollback funding')`, tenantID, sessionID, otherParticipantID); err != nil {
		t.Fatal(err)
	}
	functionName := "m477_order_fail_" + suffix
	triggerName := functionName + "_trigger"
	if _, err := pool.Exec(ctx, fmt.Sprintf(`CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'forced order item failure'; END $$`, functionName)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if _, err := pool.Exec(cleanupCtx, fmt.Sprintf(`DROP TRIGGER IF EXISTS %s ON order_items`, triggerName)); err != nil {
			t.Errorf("drop order test trigger: %v", err)
		}
		if _, err := pool.Exec(cleanupCtx, fmt.Sprintf(`DROP FUNCTION IF EXISTS %s()`, functionName)); err != nil {
			t.Errorf("drop order test function: %v", err)
		}
	})
	if _, err := pool.Exec(ctx, fmt.Sprintf(`CREATE TRIGGER %s BEFORE INSERT ON order_items
		FOR EACH ROW WHEN (NEW.menu_item_id = '%s'::uuid) EXECUTE FUNCTION %s()`, triggerName, water, functionName)); err != nil {
		t.Fatal(err)
	}
	beforeOrders, beforeItems, beforeSpends := count()
	failed := request("POST", path, fmt.Sprintf(`{"items":[{"menuItemID":%q,"quantity":1},{"menuItemID":%q,"quantity":1}]}`, latte, water), otherCookie)
	expect(failed, 500)
	if orders, items, spends := count(); orders != beforeOrders || items != beforeItems || spends != beforeSpends {
		t.Fatalf("failed insert left rows: orders=%d items=%d spends=%d", orders, items, spends)
	}
	if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0) FROM currency_ledger_entries WHERE participant_id = $1`, otherParticipantID).Scan(&minBalance); err != nil || minBalance != 9 {
		t.Fatalf("balance after rolled-back order = %d, %v", minBalance, err)
	}
	if _, err := pool.Exec(ctx, fmt.Sprintf(`DROP TRIGGER %s ON order_items`, triggerName)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'CLOSED' WHERE id = $1`, sessionID); err != nil {
		t.Fatal(err)
	}
	closedOrder := request("POST", path, body(water, 1, `{}`), cookie)
	expect(closedOrder, 409)
	if !strings.Contains(closedOrder.Body.String(), `"code":"CONFLICT"`) {
		t.Fatalf("closed-session order = %s", closedOrder.Body)
	}
	wantOrders, wantItems, wantSpends := 7, 8, 3
	if orderStatus == 201 {
		wantOrders, wantItems, wantSpends = 8, 9, 4
	}
	if orders, items, spends := count(); orders != wantOrders || items != wantItems || spends != wantSpends {
		t.Fatalf("closed-session request wrote rows: orders=%d items=%d spends=%d", orders, items, spends)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'OPEN' WHERE id = $1`, sessionID); err != nil {
		t.Fatal(err)
	}
	beforeOrders, beforeItems, beforeSpends = count()
	start = make(chan struct{})
	ordered := make(chan *httptest.ResponseRecorder, 1)
	closed := make(chan error, 1)
	go func() {
		<-start
		ordered <- request("POST", path, body(latte, 1, `{}`), otherCookie)
	}()
	go func() {
		<-start
		_, closeErr := pool.Exec(ctx, `UPDATE sessions SET state = 'CLOSED' WHERE id = $1 AND state = 'OPEN'`, sessionID)
		closed <- closeErr
	}()
	close(start)
	raceOrder := <-ordered
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if raceOrder.Code != 201 && raceOrder.Code != 409 {
		t.Fatalf("order/close race status=%d body=%s", raceOrder.Code, raceOrder.Body)
	}
	orders, items, spends := count()
	wantDelta := map[bool]int{true: 1, false: 0}[raceOrder.Code == 201]
	if orders != beforeOrders+wantDelta || items != beforeItems+wantDelta || spends != beforeSpends+wantDelta {
		t.Fatalf("order/close race rows: orders=%d items=%d spends=%d status=%d", orders, items, spends, raceOrder.Code)
	}
	expect(request("POST", path, body(water, 1, `{}`), cookie), 409)
	if orders, items, spends := count(); orders != beforeOrders+wantDelta || items != beforeItems+wantDelta || spends != beforeSpends+wantDelta {
		t.Fatalf("post-close order wrote rows: orders=%d items=%d spends=%d", orders, items, spends)
	}
	if _, err := pool.Exec(ctx, `UPDATE sessions SET state = 'OPEN' WHERE id = $1`, sessionID); err != nil {
		t.Fatal(err)
	}
	expect(request("POST", path, body(water, 1, `{}`), cookie), 201)
	deleteRaceItem := item(sessionID, "Delete race", 0, true, `{}`)
	start = make(chan struct{})
	ordered = make(chan *httptest.ResponseRecorder, 1)
	type deletion struct {
		retained bool
		err      error
	}
	deleted := make(chan deletion, 1)
	go func() {
		<-start
		ordered <- request("POST", path, body(deleteRaceItem, 1, `{}`), cookie)
	}()
	go func() {
		<-start
		resource, deleteErr := repo.DeleteMenuItem(ctx, tenantID, sessionID, deleteRaceItem)
		deleted <- deletion{retained: resource != nil && !resource.IsAvailable, err: deleteErr}
	}()
	close(start)
	placed := <-ordered
	deletionResult := <-deleted
	if deletionResult.err != nil {
		t.Fatalf("concurrent menu delete leaked error: %v", deletionResult.err)
	}
	if placed.Code != 201 && placed.Code != 404 {
		t.Fatalf("order/delete race status=%d body=%s", placed.Code, placed.Body)
	}
	if deletionResult.retained != (placed.Code == 201) {
		t.Fatalf("order/delete race retained=%t order status=%d", deletionResult.retained, placed.Code)
	}
	if placed.Code == 201 {
		history := request("GET", path+"/mine", "", cookie)
		if history.Code != 200 || !strings.Contains(history.Body.String(), `"menuItemName":"Delete race"`) {
			t.Fatalf("order/delete race history status=%d body=%s", history.Code, history.Body)
		}
		expect(request("POST", path, body(deleteRaceItem, 1, `{}`), cookie), 422)
	}
}
