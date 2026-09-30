package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type MenuRepository interface {
	GetSession(context.Context, string, string) (domain.Session, error)
	ListAdminMenuItems(context.Context, string, string) ([]domain.MenuItem, error)
	ListAvailableMenuItems(context.Context, string, string) ([]domain.MenuItem, error)
	CreateMenuItem(context.Context, string, string, domain.MenuItem) (domain.MenuItem, error)
	GetMenuItem(context.Context, string, string, string) (domain.MenuItem, error)
	UpdateMenuItem(context.Context, string, string, string, domain.MenuItemChanges) (domain.MenuItem, error)
	DeleteMenuItem(context.Context, string, string, string) (*domain.MenuItem, error)
}

type MenuService struct {
	repository MenuRepository
	photos     *MenuPhotoSupport
}

func NewMenuService(repository MenuRepository, photos ...MenuPhotoSupport) *MenuService {
	s := &MenuService{repository: repository}
	if len(photos) > 0 {
		s.photos = &photos[0]
	}
	return s
}

func (s *MenuService) ListSessionMenu(ctx context.Context, identity AuthenticatedParticipant) ([]domain.MenuItem, error) {
	items, err := s.repository.ListAvailableMenuItems(ctx, identity.TenantID, identity.SessionID)
	if items == nil {
		items = []domain.MenuItem{}
	}
	return items, err
}

type CreateAdminMenuItemInput struct {
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	PriceAmount  *int32          `json:"priceAmount"`
	Category     string          `json:"category"`
	SortOrder    int32           `json:"sortOrder"`
	IsAvailable  *bool           `json:"isAvailable"`
	OptionSchema json.RawMessage `json:"optionSchema"`
}

func (s *MenuService) ListAdminMenu(ctx context.Context, tenantID, sessionID string) ([]domain.MenuItem, error) {
	if err := validateSessionID(sessionID); err != nil {
		return nil, err
	}
	if _, err := s.repository.GetSession(ctx, tenantID, sessionID); err != nil {
		return nil, menuError(err)
	}
	items, err := s.repository.ListAdminMenuItems(ctx, tenantID, sessionID)
	if items == nil {
		items = []domain.MenuItem{}
	}
	return items, menuError(err)
}

func (s *MenuService) CreateAdminMenuItem(ctx context.Context, tenantID, sessionID string, in CreateAdminMenuItemInput) (domain.MenuItem, error) {
	if err := validateSessionID(sessionID); err != nil {
		return domain.MenuItem{}, err
	}
	if err := validateMenuName(in.Name); err != nil {
		return domain.MenuItem{}, err
	}
	if err := validateMenuDescription(in.Description); err != nil {
		return domain.MenuItem{}, err
	}
	if in.PriceAmount == nil || *in.PriceAmount < 0 {
		return domain.MenuItem{}, invalidInput("priceAmount must be a non-negative integer")
	}
	if in.Category == "" {
		in.Category = "drinks"
	}
	if err := validateMenuCategory(in.Category); err != nil {
		return domain.MenuItem{}, err
	}
	if len(in.OptionSchema) == 0 {
		in.OptionSchema = json.RawMessage(`{}`)
	}
	if err := validateOptionSchema(in.OptionSchema); err != nil {
		return domain.MenuItem{}, err
	}
	available := true
	if in.IsAvailable != nil {
		available = *in.IsAvailable
	}
	item, err := s.repository.CreateMenuItem(ctx, tenantID, sessionID, domain.MenuItem{
		Name: strings.TrimSpace(in.Name), Description: in.Description,
		PriceAmount: *in.PriceAmount, Category: strings.TrimSpace(in.Category),
		SortOrder: in.SortOrder, IsAvailable: available, OptionSchema: in.OptionSchema,
	})
	return item, menuError(err)
}

func (s *MenuService) UpdateAdminMenuItem(ctx context.Context, tenantID, sessionID, itemID string, changes domain.MenuItemChanges) (domain.MenuItem, error) {
	if err := validateMenuIDs(sessionID, itemID); err != nil {
		return domain.MenuItem{}, err
	}
	if changes.Name != nil {
		if err := validateMenuName(*changes.Name); err != nil {
			return domain.MenuItem{}, err
		}
		trimmed := strings.TrimSpace(*changes.Name)
		changes.Name = &trimmed
	}
	if changes.Description != nil {
		if err := validateMenuDescription(*changes.Description); err != nil {
			return domain.MenuItem{}, err
		}
	}
	if changes.PriceAmount != nil && *changes.PriceAmount < 0 {
		return domain.MenuItem{}, invalidInput("priceAmount must be non-negative")
	}
	if changes.Category != nil {
		if err := validateMenuCategory(*changes.Category); err != nil {
			return domain.MenuItem{}, err
		}
		trimmed := strings.TrimSpace(*changes.Category)
		changes.Category = &trimmed
	}
	if changes.OptionSchema != nil {
		if err := validateOptionSchema(changes.OptionSchema); err != nil {
			return domain.MenuItem{}, err
		}
	}
	if changes.Name == nil && changes.Description == nil && changes.PriceAmount == nil && changes.Category == nil &&
		changes.SortOrder == nil && changes.IsAvailable == nil && changes.OptionSchema == nil {
		item, err := s.repository.GetMenuItem(ctx, tenantID, sessionID, itemID)
		return item, menuError(err)
	}
	item, err := s.repository.UpdateMenuItem(ctx, tenantID, sessionID, itemID, changes)
	return item, menuError(err)
}

func (s *MenuService) DeleteAdminMenuItem(ctx context.Context, tenantID, sessionID, itemID string) (*domain.MenuItem, error) {
	if err := validateMenuIDs(sessionID, itemID); err != nil {
		return nil, err
	}
	item, err := s.repository.DeleteMenuItem(ctx, tenantID, sessionID, itemID)
	return item, menuError(err)
}

func validateMenuIDs(sessionID, itemID string) error {
	if err := validateSessionID(sessionID); err != nil {
		return err
	}
	if err := validateSessionID(itemID); err != nil {
		return invalidInput("menuItemID must be a UUID")
	}
	return nil
}

func validateMenuName(name string) error {
	if strings.TrimSpace(name) == "" || strings.ContainsRune(name, 0) {
		return invalidInput("name must not be blank or contain null characters")
	}
	return nil
}

func validateMenuDescription(description string) error {
	if strings.ContainsRune(description, 0) {
		return invalidInput("description must not contain null characters")
	}
	return nil
}

func validateMenuCategory(category string) error {
	if strings.TrimSpace(category) == "" || strings.ContainsRune(category, 0) {
		return invalidInput("category must not be blank or contain null characters")
	}
	return nil
}

// Option schemas are simple maps from option names to allowed string choices.
func validateOptionSchema(raw json.RawMessage) error {
	var options map[string]json.RawMessage
	if err := json.Unmarshal(raw, &options); err != nil || options == nil {
		return invalidInput("optionSchema must be an object of string choice arrays")
	}
	for name, choicesJSON := range options {
		if strings.TrimSpace(name) == "" || strings.ContainsRune(name, 0) {
			return invalidInput("optionSchema option names must not be blank or contain null characters")
		}
		choicesJSON = bytes.TrimSpace(choicesJSON)
		if len(choicesJSON) == 0 || choicesJSON[0] != '[' {
			return invalidInput("optionSchema values must be arrays of strings")
		}
		var choices []string
		if err := json.Unmarshal(choicesJSON, &choices); err != nil {
			return invalidInput("optionSchema values must be arrays of strings")
		}
		for _, choice := range choices {
			if strings.TrimSpace(choice) == "" || strings.ContainsRune(choice, 0) {
				return invalidInput("optionSchema choices must not be blank or contain null characters")
			}
		}
	}
	return nil
}

func menuError(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	return err
}
