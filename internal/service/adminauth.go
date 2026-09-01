package service

import "context"

type AdminAuthService struct{}

func NewAdminAuthService() *AdminAuthService { return &AdminAuthService{} }

type AdminLoginInput struct {
	TenantSlug string
	Passcode   string
}

func (s *AdminAuthService) Login(ctx context.Context, in AdminLoginInput) error {
	return ErrNotImplemented
}

func (s *AdminAuthService) Logout(ctx context.Context, sessionToken string) error {
	return ErrNotImplemented
}
