package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

const menuTestID = "00000000-0000-0000-0000-000000000001"

type menuRepositoryStub struct {
	calls []string
	item  domain.MenuItem
	err   error
}

func (r *menuRepositoryStub) GetSession(_ context.Context, tenantID, sessionID string) (domain.Session, error) {
	r.calls = append(r.calls, "get-session:"+tenantID+":"+sessionID)
	if r.err != nil {
		return domain.Session{}, r.err
	}
	return domain.Session{}, nil
}
func (r *menuRepositoryStub) ListAdminMenuItems(_ context.Context, tenantID, sessionID string) ([]domain.MenuItem, error) {
	r.calls = append(r.calls, "list:"+tenantID+":"+sessionID)
	return nil, r.err
}
func (r *menuRepositoryStub) ListAvailableMenuItems(_ context.Context, tenantID, sessionID string) ([]domain.MenuItem, error) {
	r.calls = append(r.calls, "list-available:"+tenantID+":"+sessionID)
	return nil, r.err
}
func (r *menuRepositoryStub) CreateMenuItem(_ context.Context, tenantID, sessionID string, item domain.MenuItem) (domain.MenuItem, error) {
	r.calls = append(r.calls, "create:"+tenantID+":"+sessionID)
	r.item = item
	return item, r.err
}
func (r *menuRepositoryStub) GetMenuItem(_ context.Context, tenantID, sessionID, itemID string) (domain.MenuItem, error) {
	r.calls = append(r.calls, "get-item:"+tenantID+":"+sessionID+":"+itemID)
	return r.item, r.err
}
func (r *menuRepositoryStub) UpdateMenuItem(_ context.Context, tenantID, sessionID, itemID string, changes domain.MenuItemChanges) (domain.MenuItem, error) {
	r.calls = append(r.calls, "update:"+tenantID+":"+sessionID+":"+itemID)
	if changes.Name != nil {
		r.item.Name = *changes.Name
	}
	return r.item, r.err
}
func (r *menuRepositoryStub) DeleteMenuItem(_ context.Context, tenantID, sessionID, itemID string) (*domain.MenuItem, error) {
	r.calls = append(r.calls, "delete:"+tenantID+":"+sessionID+":"+itemID)
	return &r.item, r.err
}

func TestAdminMenuServiceDefaultsAndScopedCalls(t *testing.T) {
	repo := &menuRepositoryStub{}
	svc := NewMenuService(repo)
	price := int32(6)
	item, err := svc.CreateAdminMenuItem(context.Background(), "tenant", menuTestID, CreateAdminMenuItemInput{
		Name: " Latte ", PriceAmount: &price,
	})
	if err != nil || item.Name != "Latte" || item.Category != "drinks" || !item.IsAvailable ||
		string(item.OptionSchema) != "{}" || len(repo.calls) != 1 || repo.calls[0] != "create:tenant:"+menuTestID {
		t.Fatalf("create defaults = %+v, calls=%v, err=%v", item, repo.calls, err)
	}
	items, err := svc.ListAdminMenu(context.Background(), "tenant", menuTestID)
	if err != nil || items == nil || len(items) != 0 || repo.calls[1] != "get-session:tenant:"+menuTestID || repo.calls[2] != "list:tenant:"+menuTestID {
		t.Fatalf("list = %v, calls=%v, err=%v", items, repo.calls, err)
	}
	name := " Cappuccino "
	updated, err := svc.UpdateAdminMenuItem(context.Background(), "tenant", menuTestID, menuTestID, domain.MenuItemChanges{Name: &name})
	if err != nil || updated.Name != "Cappuccino" || repo.calls[3] != "update:tenant:"+menuTestID+":"+menuTestID {
		t.Fatalf("update = %+v, calls=%v, err=%v", updated, repo.calls, err)
	}
	_, err = svc.DeleteAdminMenuItem(context.Background(), "tenant", menuTestID, menuTestID)
	if err != nil || repo.calls[4] != "delete:tenant:"+menuTestID+":"+menuTestID {
		t.Fatalf("delete calls=%v, err=%v", repo.calls, err)
	}
}

func TestAdminMenuServiceAcceptsWhitespaceAroundOptionArrays(t *testing.T) {
	repo := &menuRepositoryStub{}
	price := int32(1)
	_, err := NewMenuService(repo).CreateAdminMenuItem(context.Background(), "tenant", menuTestID, CreateAdminMenuItemInput{
		Name: "Tea", PriceAmount: &price, OptionSchema: json.RawMessage(`{ "milk":  ["oat"] }`),
	})
	if err != nil || len(repo.calls) != 1 {
		t.Fatalf("valid spaced option schema: err=%v calls=%v", err, repo.calls)
	}
}

func TestAdminMenuServiceRejectsInvalidWritesBeforeStorage(t *testing.T) {
	price, negative := int32(1), int32(-1)
	createCases := []CreateAdminMenuItemInput{
		{Name: " ", PriceAmount: &price},
		{Name: "Tea"},
		{Name: "Tea", PriceAmount: &negative},
		{Name: "Tea", PriceAmount: &price, Category: " "},
		{Name: "Tea", PriceAmount: &price, OptionSchema: json.RawMessage(`[]`)},
		{Name: "Tea", PriceAmount: &price, OptionSchema: json.RawMessage(`{"milk":null}`)},
		{Name: "Tea", PriceAmount: &price, OptionSchema: json.RawMessage(`{"milk":[1]}`)},
		{Name: "Tea", PriceAmount: &price, OptionSchema: json.RawMessage(`{"milk":[""]}`)},
		{Name: "Tea", PriceAmount: &price, OptionSchema: json.RawMessage(`{" ":["oat"]}`)},
	}
	for _, input := range createCases {
		repo := &menuRepositoryStub{}
		if _, err := NewMenuService(repo).CreateAdminMenuItem(context.Background(), "tenant", menuTestID, input); !errors.Is(err, ErrInvalidInput) || len(repo.calls) != 0 {
			t.Errorf("create input %+v: err=%v calls=%v", input, err, repo.calls)
		}
	}
	name, category := " ", " "
	changes := []domain.MenuItemChanges{
		{Name: &name}, {PriceAmount: &negative}, {Category: &category},
		{OptionSchema: json.RawMessage(`{"milk":{"options":["oat"]}}`)},
		{OptionSchema: json.RawMessage(`null`)},
	}
	for _, change := range changes {
		repo := &menuRepositoryStub{}
		if _, err := NewMenuService(repo).UpdateAdminMenuItem(context.Background(), "tenant", menuTestID, menuTestID, change); !errors.Is(err, ErrInvalidInput) || len(repo.calls) != 0 {
			t.Errorf("update change %+v: err=%v calls=%v", change, err, repo.calls)
		}
	}
}

func TestAdminMenuServiceUnknownAndMalformedIDs(t *testing.T) {
	repo := &menuRepositoryStub{err: store.ErrNotFound}
	svc := NewMenuService(repo)
	if _, err := svc.ListAdminMenu(context.Background(), "tenant", menuTestID); !errors.Is(err, ErrNotFound) || len(repo.calls) != 1 {
		t.Fatalf("unknown session: err=%v calls=%v", err, repo.calls)
	}
	if _, err := svc.UpdateAdminMenuItem(context.Background(), "tenant", menuTestID, "invalid", domain.MenuItemChanges{}); !errors.Is(err, ErrInvalidInput) || len(repo.calls) != 1 {
		t.Fatalf("malformed item ID: err=%v calls=%v", err, repo.calls)
	}
	if _, err := svc.DeleteAdminMenuItem(context.Background(), "tenant", "invalid", menuTestID); !errors.Is(err, ErrInvalidInput) || len(repo.calls) != 1 {
		t.Fatalf("malformed session ID: err=%v calls=%v", err, repo.calls)
	}
}
