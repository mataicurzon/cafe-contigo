package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/auth"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

const AdminSessionLifetime = 24 * time.Hour

var ErrUnauthenticated = errors.New("invalid admin credentials or session")

type AdminAuthRepository interface {
	GetAdminCredentials(context.Context, string) (store.AdminCredentials, error)
	CreateAdminSession(context.Context, string, string, time.Time) error
	GetAdminSession(context.Context, string) (store.AdminSession, error)
	DeleteAdminSession(context.Context, string) error
}

type AdminAuthService struct {
	repository AdminAuthRepository
	now        func() time.Time
}

func NewAdminAuthService(repository AdminAuthRepository) *AdminAuthService {
	return &AdminAuthService{repository: repository, now: time.Now}
}

type AdminLoginInput struct {
	TenantSlug string `json:"tenantSlug"`
	Passcode   string `json:"passcode"`
}

// AdminLoginResult contains a browser secret; only Tenant belongs in a JSON response.
type AdminLoginResult struct {
	Tenant    domain.Tenant
	Token     string    `json:"-"`
	ExpiresAt time.Time `json:"-"`
}

func (s *AdminAuthService) Login(ctx context.Context, in AdminLoginInput) (AdminLoginResult, error) {
	credentials, err := s.repository.GetAdminCredentials(ctx, in.TenantSlug)
	if errors.Is(err, store.ErrNotFound) {
		// Match the password-check cost so an unknown slug does not skip bcrypt.
		_ = auth.ComparePasscode("$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy", in.Passcode)
		return AdminLoginResult{}, ErrUnauthenticated
	}
	if err != nil {
		return AdminLoginResult{}, fmt.Errorf("get admin credentials: %w", err)
	}
	if len(in.Passcode) == 0 || len(in.Passcode) > 72 || auth.ComparePasscode(credentials.PasscodeHash, in.Passcode) != nil {
		return AdminLoginResult{}, ErrUnauthenticated
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return AdminLoginResult{}, fmt.Errorf("generate admin token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	expiresAt := s.now().UTC().Truncate(time.Second).Add(AdminSessionLifetime)
	if err := s.repository.CreateAdminSession(ctx, credentials.Tenant.ID, hashAdminToken(token), expiresAt); err != nil {
		return AdminLoginResult{}, fmt.Errorf("create admin session: %w", err)
	}
	return AdminLoginResult{Tenant: credentials.Tenant, Token: token, ExpiresAt: expiresAt}, nil
}

func (s *AdminAuthService) Authenticate(ctx context.Context, token string) (domain.Tenant, error) {
	if !validAdminToken(token) {
		return domain.Tenant{}, ErrUnauthenticated
	}
	session, err := s.repository.GetAdminSession(ctx, hashAdminToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return domain.Tenant{}, ErrUnauthenticated
	}
	if err != nil {
		return domain.Tenant{}, fmt.Errorf("get admin session: %w", err)
	}
	if !session.ExpiresAt.After(s.now()) {
		return domain.Tenant{}, ErrUnauthenticated
	}
	return session.Tenant, nil
}

// Logout is called only after authentication and revokes this browser's session.
func (s *AdminAuthService) Logout(ctx context.Context, token string) error {
	if !validAdminToken(token) {
		return ErrUnauthenticated
	}
	if err := s.repository.DeleteAdminSession(ctx, hashAdminToken(token)); err != nil {
		return fmt.Errorf("delete admin session: %w", err)
	}
	return nil
}

func hashAdminToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func validAdminToken(token string) bool {
	if len(token) != 43 {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
	return err == nil && len(decoded) == 32
}
