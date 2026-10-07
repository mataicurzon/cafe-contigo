package store_test

import (
	"context"
	"crypto/rand"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

func TestSessionOrderMetricsWithPostgres(t *testing.T) {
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
	placedAt := time.Date(2026, time.September, 30, 12, 0, 0, 0, time.UTC)

	createTenant := func(label string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Order metrics test', 'hash') RETURNING id::text`,
			"order-metrics-"+label+"-"+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cleanupCancel()
			if _, err := pool.Exec(cleanupCtx, "DELETE FROM tenants WHERE id = $1", id); err != nil {
				t.Errorf("clean up order metrics tenant: %v", err)
			}
		})
		return id
	}
	createSession := func(tenant, label string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Order metrics test', 'OPEN') RETURNING id::text`,
			tenant, "order-metrics-"+label+"-"+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	createParticipant := func(tenant, session, name string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO participants
			(tenant_id, session_id, display_name, normalized_display_name, joined_at)
			VALUES ($1, $2, $3, lower($3), $4) RETURNING id::text`,
			tenant, session, name, placedAt).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	createMenuItem := func(tenant, session, name, category string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO menu_items
			(tenant_id, session_id, name, price_amount, category)
			VALUES ($1, $2, $3, 0, $4) RETURNING id::text`,
			tenant, session, name, category).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	createOrder := func(tenant, session, participant string, queue int, note string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO orders
			(tenant_id, session_id, participant_id, total_amount, queue_position, note, placed_at)
			VALUES ($1, $2, $3, 0, $4, $5, $6) RETURNING id::text`,
			tenant, session, participant, queue, note, placedAt).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	addItem := func(tenant, session, order, menuItem, name string, quantity int, choices string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO order_items
			(tenant_id, session_id, order_id, menu_item_id, quantity, customizations, menu_item_name, unit_price_amount)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, 0)`,
			tenant, session, order, menuItem, quantity, choices, name); err != nil {
			t.Fatal(err)
		}
	}
	transition := func(tenant, session, order string, expected, next domain.OrderStatus) {
		t.Helper()
		if _, err := repo.TransitionOrderStatus(ctx, tenant, session, order, expected, next); err != nil {
			t.Fatalf("transition %s -> %s: %v", expected, next, err)
		}
	}
	setTiming := func(order string, seconds float64) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE orders SET ready_at = placed_at + ($2::double precision * interval '1 second')
			WHERE id = $1`, order, seconds); err != nil {
			t.Fatal(err)
		}
	}
	read := func(tenant, session string) store.SessionOrderMetrics {
		t.Helper()
		metrics, err := repo.GetSessionOrderMetrics(ctx, tenant, session)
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
	if got := read(tenantA, sessionA); got.DrinksMade != 0 || got.AverageDrinkMakeSeconds != nil || got.BiggestDrinker != nil || got.MostComplicatedOrder != nil {
		t.Fatalf("empty session order metrics = %+v", got)
	}

	alex := createParticipant(tenantA, sessionA, "Alex")
	blair := createParticipant(tenantA, sessionA, "Blair")
	latte := createMenuItem(tenantA, sessionA, "Latte", "coffee")
	cookie := createMenuItem(tenantA, sessionA, "Cookie", "food")
	tea := createMenuItem(tenantA, sessionA, "Tea", "tea")
	alexOrder := createOrder(tenantA, sessionA, alex, 1, "private allergy detail")
	addItem(tenantA, sessionA, alexOrder, latte, "Latte", 2, `{"milk":"oat-secret","shot":"extra-secret"}`)
	addItem(tenantA, sessionA, alexOrder, cookie, "Cookie", 1, `{}`)
	cancelled := createOrder(tenantA, sessionA, blair, 2, "")
	addItem(tenantA, sessionA, cancelled, tea, "Tea", 1000, `{}`)
	transition(tenantA, sessionA, alexOrder, domain.OrderStatusPlaced, domain.OrderStatusInProgress)
	transition(tenantA, sessionA, cancelled, domain.OrderStatusPlaced, domain.OrderStatusCancelled)
	if got := read(tenantA, sessionA); got.DrinksMade != 0 || got.AverageDrinkMakeSeconds != nil || got.BiggestDrinker != nil || got.MostComplicatedOrder != nil {
		t.Fatalf("placed/in-progress/cancelled orders counted = %+v", got)
	}
	transition(tenantA, sessionA, alexOrder, domain.OrderStatusInProgress, domain.OrderStatusReady)
	setTiming(alexOrder, 60.5)
	got := read(tenantA, sessionA)
	if got.AverageDrinkMakeSeconds == nil || *got.AverageDrinkMakeSeconds != 60.5 || got.DrinksMade != 3 || got.BiggestDrinker == nil || got.BiggestDrinker.ParticipantID != alex || got.BiggestDrinker.DrinkCount != 3 ||
		got.MostComplicatedOrder == nil || got.MostComplicatedOrder.OrderID != alexOrder || got.MostComplicatedOrder.Score != 5 ||
		got.MostComplicatedOrder.Summary != "2× Latte, 1× Cookie · 2 choices · special note" {
		t.Fatalf("ready order metrics = %+v", got)
	}
	if strings.Contains(got.MostComplicatedOrder.Summary, "private") || strings.Contains(got.MostComplicatedOrder.Summary, "secret") {
		t.Fatalf("private order data leaked into summary: %q", got.MostComplicatedOrder.Summary)
	}
	if _, err := pool.Exec(ctx, `UPDATE menu_items SET name = 'Renamed', category = 'other' WHERE id = ANY($1::uuid[])`,
		[]string{latte, cookie}); err != nil {
		t.Fatal(err)
	}
	got = read(tenantA, sessionA)
	if got.DrinksMade != 3 || got.MostComplicatedOrder.Summary != "2× Latte, 1× Cookie · 2 choices · special note" {
		t.Fatalf("menu edit changed order snapshots or drink count = %+v", got)
	}

	blairOrder := createOrder(tenantA, sessionA, blair, 3, "secret note")
	addItem(tenantA, sessionA, blairOrder, tea, "Tea", 99, `{"a":"private","b":"private","c":"private"}`)
	transition(tenantA, sessionA, blairOrder, domain.OrderStatusPlaced, domain.OrderStatusInProgress)
	transition(tenantA, sessionA, blairOrder, domain.OrderStatusInProgress, domain.OrderStatusReady)
	setTiming(blairOrder, 180.25)
	winningOrder := alexOrder
	winningSummary := "2× Latte, 1× Cookie · 2 choices · special note"
	if blairOrder < alexOrder {
		winningOrder = blairOrder
		winningSummary = "99× Tea · 3 choices · special note"
	}
	got = read(tenantA, sessionA)
	wantAverage := (3*60.5 + 99*180.25) / 102
	if got.AverageDrinkMakeSeconds == nil || math.Abs(*got.AverageDrinkMakeSeconds-wantAverage) > 1e-9 {
		t.Fatalf("quantity-weighted average = %v, want %v", got.AverageDrinkMakeSeconds, wantAverage)
	}
	if got.DrinksMade != 102 || got.BiggestDrinker.ParticipantID != blair || got.BiggestDrinker.DrinkCount != 99 ||
		got.MostComplicatedOrder.OrderID != winningOrder || got.MostComplicatedOrder.Score != 5 ||
		got.MostComplicatedOrder.Summary != winningSummary {
		t.Fatalf("quantity, complexity score, or order UUID tie = %+v", got)
	}

	alexMore := createOrder(tenantA, sessionA, alex, 4, "")
	addItem(tenantA, sessionA, alexMore, latte, "Latte", 96, `{}`)
	transition(tenantA, sessionA, alexMore, domain.OrderStatusPlaced, domain.OrderStatusInProgress)
	transition(tenantA, sessionA, alexMore, domain.OrderStatusInProgress, domain.OrderStatusReady)
	setTiming(alexMore, 0)
	firstParticipant := alex
	if blair < alex {
		firstParticipant = blair
	}
	got = read(tenantA, sessionA)
	if got.DrinksMade != 198 || got.BiggestDrinker.ParticipantID != firstParticipant || got.BiggestDrinker.DrinkCount != 99 ||
		got.MostComplicatedOrder.OrderID != winningOrder {
		t.Fatalf("participant UUID tie or lower complexity order = %+v", got)
	}

	for _, scope := range []struct{ tenant, session, name string }{
		{tenantA, sessionB, "Same tenant"}, {tenantB, sessionC, "Other tenant"},
	} {
		person := createParticipant(scope.tenant, scope.session, scope.name)
		item := createMenuItem(scope.tenant, scope.session, "Foreign drink", "drinks")
		order := createOrder(scope.tenant, scope.session, person, 1, "foreign note")
		addItem(scope.tenant, scope.session, order, item, "Foreign drink", 1000, `{"a":"1","b":"2","c":"3","d":"4"}`)
		transition(scope.tenant, scope.session, order, domain.OrderStatusPlaced, domain.OrderStatusInProgress)
		transition(scope.tenant, scope.session, order, domain.OrderStatusInProgress, domain.OrderStatusReady)
		setTiming(order, 99999)
	}
	got = read(tenantA, sessionA)
	wantAverage = (3*60.5 + 99*180.25) / 198
	if got.AverageDrinkMakeSeconds == nil || math.Abs(*got.AverageDrinkMakeSeconds-wantAverage) > 1e-9 {
		t.Fatalf("zero duration or scope filtering changed average = %v, want %v", got.AverageDrinkMakeSeconds, wantAverage)
	}
	if got.DrinksMade != 198 || got.BiggestDrinker.ParticipantID != firstParticipant || got.MostComplicatedOrder.OrderID != winningOrder {
		t.Fatalf("cross-session or cross-tenant contamination = %+v", got)
	}
	if got := read(tenantB, sessionA); got.DrinksMade != 0 || got.AverageDrinkMakeSeconds != nil || got.BiggestDrinker != nil || got.MostComplicatedOrder != nil {
		t.Fatalf("mismatched tenant/session order metrics = %+v", got)
	}

	// Legacy completed orders may have no timing; invalid negative timing must
	// not dilute the average, even though their units still count as made.
	legacy := createOrder(tenantA, sessionA, alex, 5, "")
	invalid := createOrder(tenantA, sessionA, alex, 6, "")
	for _, order := range []string{legacy, invalid} {
		addItem(tenantA, sessionA, order, latte, "Latte", 1000, `{}`)
		transition(tenantA, sessionA, order, domain.OrderStatusPlaced, domain.OrderStatusInProgress)
		transition(tenantA, sessionA, order, domain.OrderStatusInProgress, domain.OrderStatusReady)
	}
	if _, err := pool.Exec(ctx, `UPDATE orders SET ready_at = NULL WHERE id = $1`, legacy); err != nil {
		t.Fatal(err)
	}
	setTiming(invalid, -1)
	got = read(tenantA, sessionA)
	if got.DrinksMade != 2198 || got.AverageDrinkMakeSeconds == nil || math.Abs(*got.AverageDrinkMakeSeconds-wantAverage) > 1e-9 {
		t.Fatalf("missing/negative timestamps affected timed average = %+v", got)
	}
	if _, err := pool.Exec(ctx, `UPDATE orders SET ready_at = NULL WHERE tenant_id = $1 AND session_id = $2`, tenantA, sessionA); err != nil {
		t.Fatal(err)
	}
	if got := read(tenantA, sessionA); got.DrinksMade != 2198 || got.AverageDrinkMakeSeconds != nil {
		t.Fatalf("all legacy timings should produce a null average = %+v", got)
	}
}
