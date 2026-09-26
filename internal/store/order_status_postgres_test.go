package store_test

import (
	"context"
	"crypto/rand"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

// Run against a migrated disposable Postgres database via TEST_DATABASE_URL.
func TestOrderStatusTransitionsWithPostgres(t *testing.T) {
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
	repository := store.Store{Queries: database.New(pool)}
	suffix := strings.ToLower(rand.Text())

	newTenant := func(name string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Order status test', 'hash') RETURNING id::text`, name+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cleanupCancel()
			if _, err := pool.Exec(cleanupCtx, `DELETE FROM tenants WHERE id = $1`, id); err != nil {
				t.Errorf("clean up tenant: %v", err)
			}
		})
		return id
	}
	newSession := func(tenant, name string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Order status test', 'OPEN') RETURNING id::text`, tenant, name+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	tenant := newTenant("order-status-a-")
	otherTenant := newTenant("order-status-b-")
	session := newSession(tenant, "order-status-session-a-")
	otherSession := newSession(tenant, "order-status-session-b-")
	foreignSession := newSession(otherTenant, "order-status-session-c-")
	var participant string
	if err := pool.QueryRow(ctx, `INSERT INTO participants
		(tenant_id, session_id, display_name, normalized_display_name)
		VALUES ($1, $2, 'Alex', 'alex') RETURNING id::text`, tenant, session).Scan(&participant); err != nil {
		t.Fatal(err)
	}
	menuItem, err := repository.CreateMenuItem(ctx, tenant, session, domain.MenuItem{
		Name: "Latte", PriceAmount: 6, Category: "drinks", IsAvailable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	newOrder := func(position int32) domain.Order {
		t.Helper()
		order, err := repository.InsertOrder(ctx, store.InsertOrderInput{
			TenantID: tenant, SessionID: session, ParticipantID: participant,
			TotalAmount: 6, QueuePosition: position, Note: "less sweet",
		})
		if err != nil {
			t.Fatal(err)
		}
		if order.Status != domain.OrderStatusPlaced || order.InProgressAt != nil || order.ReadyAt != nil || order.CancelledAt != nil {
			t.Fatalf("new order has unexpected state: %+v", order)
		}
		return order
	}

	completedOrder := newOrder(1)
	if _, err := repository.InsertOrderItem(ctx, store.InsertOrderItemInput{
		TenantID: tenant, SessionID: session, OrderID: completedOrder.ID, MenuItemID: menuItem.ID,
		Quantity: 1, MenuItemName: menuItem.Name, UnitPriceAmount: menuItem.PriceAmount,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.InsertOrderSpend(ctx, tenant, session, participant, completedOrder.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.TransitionOrderStatus(ctx, otherTenant, foreignSession, completedOrder.ID, domain.OrderStatusPlaced, domain.OrderStatusInProgress); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign tenant transition: %v", err)
	}
	if _, err := repository.TransitionOrderStatus(ctx, tenant, otherSession, completedOrder.ID, domain.OrderStatusPlaced, domain.OrderStatusInProgress); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign session transition: %v", err)
	}
	if _, err := repository.TransitionOrderStatus(ctx, tenant, session, "00000000-0000-0000-0000-000000000001", domain.OrderStatusPlaced, domain.OrderStatusInProgress); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing order transition: %v", err)
	}
	for _, next := range []domain.OrderStatus{domain.OrderStatusReady, domain.OrderStatusPlaced, "SERVED"} {
		if _, err := repository.TransitionOrderStatus(ctx, tenant, session, completedOrder.ID, domain.OrderStatusPlaced, next); !errors.Is(err, store.ErrOrderStatusConflict) {
			t.Fatalf("illegal PLACED -> %s transition: %v", next, err)
		}
	}
	unchanged, err := repository.GetOrder(ctx, tenant, session, completedOrder.ID)
	if err != nil || unchanged.Status != domain.OrderStatusPlaced || unchanged.UpdatedAt != completedOrder.UpdatedAt || unchanged.InProgressAt != nil || unchanged.ReadyAt != nil {
		t.Fatalf("illegal transitions changed order: %+v, %v", unchanged, err)
	}
	inProgress, err := repository.TransitionOrderStatus(ctx, tenant, session, completedOrder.ID, domain.OrderStatusPlaced, domain.OrderStatusInProgress)
	if err != nil || inProgress.InProgressAt == nil || inProgress.ReadyAt != nil || inProgress.CancelledAt != nil || !inProgress.UpdatedAt.Equal(*inProgress.InProgressAt) {
		t.Fatalf("PLACED -> IN_PROGRESS: %+v, %v", inProgress, err)
	}
	if _, err := repository.TransitionOrderStatus(ctx, tenant, session, completedOrder.ID, domain.OrderStatusPlaced, domain.OrderStatusCancelled); !errors.Is(err, store.ErrOrderStatusConflict) {
		t.Fatalf("stale PLACED transition: %v", err)
	}
	ready, err := repository.TransitionOrderStatus(ctx, tenant, session, completedOrder.ID, domain.OrderStatusInProgress, domain.OrderStatusReady)
	if err != nil || ready.ReadyAt == nil || ready.InProgressAt == nil || ready.CancelledAt != nil || !ready.UpdatedAt.Equal(*ready.ReadyAt) || ready.QueuePosition != completedOrder.QueuePosition || ready.TotalAmount != completedOrder.TotalAmount || ready.Note != completedOrder.Note {
		t.Fatalf("IN_PROGRESS -> READY: %+v, %v", ready, err)
	}
	for _, next := range []domain.OrderStatus{"SERVED", domain.OrderStatusCancelled, domain.OrderStatusReady} {
		if _, err := repository.TransitionOrderStatus(ctx, tenant, session, completedOrder.ID, domain.OrderStatusReady, next); !errors.Is(err, store.ErrOrderStatusConflict) {
			t.Fatalf("terminal READY -> %s transition: %v", next, err)
		}
	}
	terminal, err := repository.GetOrder(ctx, tenant, session, completedOrder.ID)
	if err != nil || terminal.Status != domain.OrderStatusReady || !terminal.UpdatedAt.Equal(ready.UpdatedAt) || !terminal.ReadyAt.Equal(*ready.ReadyAt) {
		t.Fatalf("terminal order changed: %+v, %v", terminal, err)
	}
	if items, err := repository.ListOrderItems(ctx, tenant, session, completedOrder.ID); err != nil || len(items) != 1 || items[0].MenuItemName != "Latte" || items[0].UnitPriceAmount != 6 {
		t.Fatalf("order item changed during transitions: %+v, %v", items, err)
	}

	cancelledFromPlaced := newOrder(2)
	if _, err := repository.InsertOrderSpend(ctx, tenant, session, participant, cancelledFromPlaced.ID); err != nil {
		t.Fatal(err)
	}
	cancelled, err := repository.TransitionOrderStatus(ctx, tenant, session, cancelledFromPlaced.ID, domain.OrderStatusPlaced, domain.OrderStatusCancelled)
	if err != nil || cancelled.CancelledAt == nil || cancelled.InProgressAt != nil || cancelled.ReadyAt != nil || !cancelled.UpdatedAt.Equal(*cancelled.CancelledAt) {
		t.Fatalf("PLACED -> CANCELLED: %+v, %v", cancelled, err)
	}
	if _, err := repository.TransitionOrderStatus(ctx, tenant, session, cancelled.ID, domain.OrderStatusCancelled, domain.OrderStatusInProgress); !errors.Is(err, store.ErrOrderStatusConflict) {
		t.Fatalf("terminal CANCELLED transition: %v", err)
	}
	var spendCount, refundCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE reason = 'ORDER_SPEND'),
		count(*) FILTER (WHERE reason = 'ORDER_REFUND')
		FROM currency_ledger_entries WHERE order_id = $1`, cancelled.ID).Scan(&spendCount, &refundCount); err != nil || spendCount != 1 || refundCount != 0 {
		t.Fatalf("cancellation changed the ledger: spend=%d refund=%d err=%v", spendCount, refundCount, err)
	}
	cancelledFromProgress := newOrder(3)
	if _, err := repository.TransitionOrderStatus(ctx, tenant, session, cancelledFromProgress.ID, domain.OrderStatusPlaced, domain.OrderStatusInProgress); err != nil {
		t.Fatal(err)
	}
	cancelled, err = repository.TransitionOrderStatus(ctx, tenant, session, cancelledFromProgress.ID, domain.OrderStatusInProgress, domain.OrderStatusCancelled)
	if err != nil || cancelled.CancelledAt == nil || cancelled.InProgressAt == nil || cancelled.ReadyAt != nil {
		t.Fatalf("IN_PROGRESS -> CANCELLED: %+v, %v", cancelled, err)
	}
	if active, err := repository.ListActiveSessionOrders(ctx, tenant, session); err != nil || len(active) != 0 {
		t.Fatalf("terminal orders remain in active queue: %+v, %v", active, err)
	}
	if count, err := repository.CountActiveParticipantOrders(ctx, tenant, session, participant); err != nil || count != 0 {
		t.Fatalf("terminal orders remain in active count: %d, %v", count, err)
	}

	concurrent := newOrder(4)
	start := make(chan struct{})
	results := make([]error, 2)
	var wg sync.WaitGroup
	for i, next := range []domain.OrderStatus{domain.OrderStatusInProgress, domain.OrderStatusCancelled} {
		wg.Add(1)
		go func(i int, next domain.OrderStatus) {
			defer wg.Done()
			<-start
			_, results[i] = repository.TransitionOrderStatus(ctx, tenant, session, concurrent.ID, domain.OrderStatusPlaced, next)
		}(i, next)
	}
	close(start)
	wg.Wait()
	successes, conflicts := 0, 0
	for _, result := range results {
		switch {
		case result == nil:
			successes++
		case errors.Is(result, store.ErrOrderStatusConflict):
			conflicts++
		default:
			t.Fatalf("concurrent transition error: %v", result)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent transitions: successes=%d conflicts=%d", successes, conflicts)
	}
	final, err := repository.GetOrder(ctx, tenant, session, concurrent.ID)
	if err != nil || final.Status != domain.OrderStatusInProgress && final.Status != domain.OrderStatusCancelled {
		t.Fatalf("concurrent final order: %+v, %v", final, err)
	}
	if final.Status == domain.OrderStatusInProgress && (final.InProgressAt == nil || final.CancelledAt != nil) ||
		final.Status == domain.OrderStatusCancelled && (final.CancelledAt == nil || final.InProgressAt != nil) {
		t.Fatalf("concurrent timestamps: %+v", final)
	}
}
