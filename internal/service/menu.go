package service

import "context"

type MenuService struct{}

func NewMenuService() *MenuService { return &MenuService{} }

type ListMenuInput struct {
	SessionID string
}

type CreateMenuItemInput struct {
	SessionID    string
	Name         string
	Description  string
	PriceAmount  int
	Category     string
	OptionSchema []byte
}

func (s *MenuService) ListMenu(ctx context.Context, in ListMenuInput) error {
	return ErrNotImplemented
}

func (s *MenuService) CreateMenuItem(ctx context.Context, in CreateMenuItemInput) error {
	return ErrNotImplemented
}
