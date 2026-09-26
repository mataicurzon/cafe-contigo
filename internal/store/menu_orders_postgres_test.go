package store_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mataicurzon/cafe-contigo/internal/database"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

// Run against a migrated disposable Postgres database via TEST_DATABASE_URL.
func TestMenuOrderPersistenceWithPostgres(t *testing.T) {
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
	newTenant := func(slug string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (slug, name, admin_passcode_hash)
			VALUES ($1, 'Menu test', 'hash') RETURNING id::text`, slug+suffix).Scan(&id); err != nil {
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
	newSession := func(tenant, slug string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO sessions (tenant_id, public_slug, name, state)
			VALUES ($1, $2, 'Menu test', 'OPEN') RETURNING id::text`, tenant, slug+suffix).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	newParticipant := func(tenant, session, name string) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, `INSERT INTO participants
			(tenant_id, session_id, display_name, normalized_display_name)
			VALUES ($1, $2, $3, lower($3)) RETURNING id::text`, tenant, session, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	tenantA := newTenant("menu-order-a-")
	tenantB := newTenant("menu-order-b-")
	sessionA := newSession(tenantA, "menu-order-session-a-")
	sessionB := newSession(tenantA, "menu-order-session-b-")
	sessionC := newSession(tenantB, "menu-order-session-c-")
	participantA := newParticipant(tenantA, sessionA, "Alex")
	participantB := newParticipant(tenantA, sessionB, "Blair")
	participantC := newParticipant(tenantB, sessionC, "Casey")

	item, err := repository.CreateMenuItem(ctx, tenantA, sessionA, domain.MenuItem{
		Name: "Latte", Description: "Espresso and milk", PriceAmount: 6,
		Category: "drinks", SortOrder: 10, IsAvailable: true,
		OptionSchema: json.RawMessage(`{"milk":["whole","oat"]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string][]string
	if err := json.Unmarshal(item.OptionSchema, &schema); item.ID == "" || item.PriceAmount != 6 || err != nil || len(schema["milk"]) != 2 {
		t.Fatalf("created menu item: %+v; schema error: %v", item, err)
	}
	if _, err := repository.CreateMenuItem(ctx, tenantB, sessionA, domain.MenuItem{
		Name: "Foreign", PriceAmount: 1, Category: "drinks", IsAvailable: true,
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-tenant menu creation: %v", err)
	}
	for _, bad := range []struct {
		name, category, schema string
		price                  int
	}{
		{" ", "drinks", `{}`, 1}, {"Bad price", "drinks", `{}`, -1},
		{"Bad category", " ", `{}`, 1}, {"Bad schema", "drinks", `[]`, 1},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO menu_items
			(tenant_id, session_id, name, price_amount, category, option_schema)
			VALUES ($1, $2, $3, $4, $5, $6::jsonb)`,
			tenantA, sessionA, bad.name, bad.price, bad.category, bad.schema); err == nil {
			t.Fatalf("invalid menu item inserted: %+v", bad)
		}
	}
	if _, err := repository.CreateMenuItem(ctx, tenantA, sessionA, domain.MenuItem{
		Name: "Bad options", Category: "drinks", OptionSchema: json.RawMessage(`[]`),
	}); !errors.Is(err, store.ErrInvalidJSONObject) {
		t.Fatalf("invalid option schema: %v", err)
	}
	if rows, err := repository.ListAvailableMenuItems(ctx, tenantA, sessionB); err != nil || len(rows) != 0 {
		t.Fatalf("cross-session menu list = %v, %v", rows, err)
	}
	if _, err := repository.GetMenuItem(ctx, tenantB, sessionC, item.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-tenant menu lookup: %v", err)
	}

	order, err := repository.InsertOrder(ctx, store.InsertOrderInput{
		TenantID: tenantA, SessionID: sessionA, ParticipantID: participantA,
		TotalAmount: 12, QueuePosition: 1, Note: "extra hot",
	})
	if err != nil || order.Status != domain.OrderStatusPlaced {
		t.Fatalf("insert order = %+v, %v", order, err)
	}
	orderItem, err := repository.InsertOrderItem(ctx, store.InsertOrderItemInput{
		TenantID: tenantA, SessionID: sessionA, OrderID: order.ID, MenuItemID: item.ID,
		Quantity: 2, Customizations: json.RawMessage(`{"milk":"oat"}`),
		MenuItemName: item.Name, UnitPriceAmount: item.PriceAmount,
	})
	if err != nil || orderItem.MenuItemName != "Latte" || orderItem.UnitPriceAmount != 6 {
		t.Fatalf("insert order item = %+v, %v", orderItem, err)
	}
	spend, err := repository.InsertOrderSpend(ctx, tenantA, sessionA, participantA, order.ID)
	if err != nil || spend.Amount != -12 {
		t.Fatalf("insert spend = %+v, %v", spend, err)
	}
	if _, err := repository.InsertOrderSpend(ctx, tenantA, sessionA, participantA, order.ID); err == nil {
		t.Fatal("duplicate spend inserted")
	}
	if _, err := repository.InsertOrderSpend(ctx, tenantA, sessionA, participantB, order.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign participant spend: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason, order_id)
		VALUES ($1, $2, $3, 12, 'ORDER_SPEND', $4)`, tenantA, sessionA, participantA, order.ID); err == nil {
		t.Fatal("positive order spend inserted")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason, order_id)
		VALUES ($1, $2, $3, -12, 'ORDER_SPEND', $4)`, tenantA, sessionB, participantB, order.ID); err == nil {
		t.Fatal("foreign order spend inserted")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO currency_ledger_entries
		(tenant_id, session_id, participant_id, amount, reason)
		VALUES ($1, $2, $3, -12, 'ORDER_SPEND')`, tenantA, sessionA, participantA); err == nil {
		t.Fatal("unlinked spend inserted")
	}

	newName := "Oat latte"
	newPrice := int32(9)
	if _, err := repository.UpdateMenuItem(ctx, tenantA, sessionA, item.ID, domain.MenuItemChanges{
		Name: &newName, PriceAmount: &newPrice,
	}); err != nil {
		t.Fatal(err)
	}
	deactivated, err := repository.DeleteMenuItem(ctx, tenantA, sessionA, item.ID)
	if err != nil || deactivated == nil || deactivated.IsAvailable {
		t.Fatalf("delete referenced menu item = %+v, %v", deactivated, err)
	}
	items, err := repository.ListOrderItems(ctx, tenantA, sessionA, order.ID)
	if err != nil || len(items) != 1 || items[0].MenuItemName != "Latte" || items[0].UnitPriceAmount != 6 {
		t.Fatalf("order snapshot after menu edit = %+v, %v", items, err)
	}
	if available, err := repository.ListAvailableMenuItems(ctx, tenantA, sessionA); err != nil || len(available) != 0 {
		t.Fatalf("deactivated item in participant menu = %+v, %v", available, err)
	}
	if all, err := repository.ListAdminMenuItems(ctx, tenantA, sessionA); err != nil || len(all) != 1 {
		t.Fatalf("admin menu list = %+v, %v", all, err)
	}

	free, err := repository.CreateMenuItem(ctx, tenantA, sessionA, domain.MenuItem{
		Name: "Water", Category: "drinks", IsAvailable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	freeOrder, err := repository.InsertOrder(ctx, store.InsertOrderInput{
		TenantID: tenantA, SessionID: sessionA, ParticipantID: participantA, QueuePosition: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.InsertOrderItem(ctx, store.InsertOrderItemInput{
		TenantID: tenantA, SessionID: sessionA, OrderID: freeOrder.ID,
		MenuItemID: free.ID, Quantity: 1, MenuItemName: free.Name,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.InsertOrderSpend(ctx, tenantA, sessionA, participantA, freeOrder.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("zero-price order spend: %v", err)
	}
	if _, err := repository.InsertOrder(ctx, store.InsertOrderInput{
		TenantID: tenantA, SessionID: sessionA, ParticipantID: participantA,
		TotalAmount: 1, QueuePosition: 2,
	}); err == nil {
		t.Fatal("duplicate queue position inserted")
	}
	for _, invalid := range []store.InsertOrderInput{
		{TenantID: tenantA, SessionID: sessionA, ParticipantID: participantA, TotalAmount: -1, QueuePosition: 3},
		{TenantID: tenantA, SessionID: sessionA, ParticipantID: participantA, QueuePosition: 0},
		{TenantID: tenantA, SessionID: sessionA, ParticipantID: participantB, QueuePosition: 3},
		{TenantID: tenantA, SessionID: sessionA, ParticipantID: participantC, QueuePosition: 3},
	} {
		if _, err := repository.InsertOrder(ctx, invalid); err == nil {
			t.Fatalf("invalid order inserted: %+v", invalid)
		}
	}
	for _, invalid := range []store.InsertOrderItemInput{
		{TenantID: tenantA, SessionID: sessionA, OrderID: order.ID, MenuItemID: free.ID, Quantity: 0, MenuItemName: "Water"},
		{TenantID: tenantA, SessionID: sessionA, OrderID: order.ID, MenuItemID: free.ID, Quantity: 1, Customizations: json.RawMessage(`[]`), MenuItemName: "Water"},
		{TenantID: tenantA, SessionID: sessionA, OrderID: order.ID, MenuItemID: free.ID, Quantity: 1, MenuItemName: " ", UnitPriceAmount: 0},
		{TenantID: tenantA, SessionID: sessionA, OrderID: order.ID, MenuItemID: free.ID, Quantity: 1, MenuItemName: "Water", UnitPriceAmount: -1},
		{TenantID: tenantA, SessionID: sessionB, OrderID: order.ID, MenuItemID: free.ID, Quantity: 1, MenuItemName: "Water"},
	} {
		if _, err := repository.InsertOrderItem(ctx, invalid); err == nil {
			t.Fatalf("invalid order item inserted: %+v", invalid)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO order_items
		(tenant_id, session_id, order_id, menu_item_id, quantity, customizations, menu_item_name, unit_price_amount)
		VALUES ($1, $2, $3, $4, 1, '[]'::jsonb, 'Water', 0)`,
		tenantA, sessionA, order.ID, free.ID); err == nil {
		t.Fatal("non-object customizations inserted")
	}
	for _, invalidStatus := range []string{"UNKNOWN", "SERVED"} {
		if _, err := pool.Exec(ctx, `UPDATE orders SET status = $1 WHERE id = $2`, invalidStatus, order.ID); err == nil {
			t.Fatalf("invalid order status %q accepted", invalidStatus)
		}
	}
	if own, err := repository.ListParticipantOrders(ctx, tenantA, sessionA, participantA, true); err != nil || len(own) != 2 {
		t.Fatalf("active participant orders = %+v, %v", own, err)
	}
	if foreign, err := repository.ListParticipantOrders(ctx, tenantA, sessionA, participantB, false); err != nil || len(foreign) != 0 {
		t.Fatalf("foreign participant orders = %+v, %v", foreign, err)
	}
	if queue, err := repository.ListActiveSessionOrders(ctx, tenantA, sessionA); err != nil || len(queue) != 2 || queue[0].QueuePosition != 1 {
		t.Fatalf("active queue = %+v, %v", queue, err)
	}
	if _, err := repository.TransitionOrderStatus(ctx, tenantA, sessionA, order.ID, domain.OrderStatusPlaced, domain.OrderStatusInProgress); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.TransitionOrderStatus(ctx, tenantA, sessionA, order.ID, domain.OrderStatusInProgress, domain.OrderStatusReady); err != nil {
		t.Fatal(err)
	}
	if active, err := repository.ListParticipantOrders(ctx, tenantA, sessionA, participantA, true); err != nil || len(active) != 1 {
		t.Fatalf("active participant orders after serve = %+v, %v", active, err)
	}
	if queue, err := repository.ListActiveSessionOrders(ctx, tenantA, sessionA); err != nil || len(queue) != 1 || queue[0].ID != freeOrder.ID {
		t.Fatalf("active queue after serve = %+v, %v", queue, err)
	}
}
