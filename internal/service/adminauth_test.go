package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mataicurzon/cafe-contigo/internal/auth"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/store"
)

type authRepository struct {
	credentials                                            store.AdminCredentials
	sessions                                               map[string]store.AdminSession
	getCredentialsErr, createErr, getSessionErr, deleteErr error
}

func (r *authRepository) GetAdminCredentials(_ context.Context, slug string) (store.AdminCredentials, error) {
	if r.getCredentialsErr != nil {
		return store.AdminCredentials{}, r.getCredentialsErr
	}
	if slug != r.credentials.Tenant.Slug {
		return store.AdminCredentials{}, store.ErrNotFound
	}
	return r.credentials, nil
}
func (r *authRepository) CreateAdminSession(_ context.Context, tenantID, hash string, expiry time.Time) error {
	if r.createErr != nil {
		return r.createErr
	}
	if tenantID != r.credentials.Tenant.ID {
		return errors.New("wrong tenant")
	}
	r.sessions[hash] = store.AdminSession{Tenant: r.credentials.Tenant, ExpiresAt: expiry}
	return nil
}
func (r *authRepository) GetAdminSession(_ context.Context, hash string) (store.AdminSession, error) {
	if r.getSessionErr != nil {
		return store.AdminSession{}, r.getSessionErr
	}
	session, ok := r.sessions[hash]
	if !ok {
		return store.AdminSession{}, store.ErrNotFound
	}
	return session, nil
}
func (r *authRepository) DeleteAdminSession(_ context.Context, hash string) error {
	if r.deleteErr != nil {
		return r.deleteErr
	}
	delete(r.sessions, hash)
	return nil
}
func newAuthTestService(t *testing.T) (*AdminAuthService, *authRepository) {
	t.Helper()
	hash, err := auth.HashPasscode("coffee-with-friends")
	if err != nil {
		t.Fatal(err)
	}
	repo := &authRepository{
		credentials: store.AdminCredentials{Tenant: domain.Tenant{ID: "00000000-0000-0000-0000-000000000001", Slug: "home", Name: "Home Cafe"}, PasscodeHash: hash},
		sessions:    make(map[string]store.AdminSession),
	}
	svc := NewAdminAuthService(repo)
	svc.now = func() time.Time { return time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC) }
	return svc, repo
}
func loginForTest(t *testing.T, svc *AdminAuthService) AdminLoginResult {
	t.Helper()
	result, err := svc.Login(context.Background(), AdminLoginInput{TenantSlug: "home", Passcode: "coffee-with-friends"})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func TestAdminAuthLifecycle(t *testing.T) {
	svc, repo := newAuthTestService(t)
	ctx := context.Background()
	first := loginForTest(t, svc)
	second := loginForTest(t, svc)
	if first.Token == second.Token || !validAdminToken(first.Token) {
		t.Fatal("logins must get distinct random tokens")
	}
	if first.Tenant != repo.credentials.Tenant {
		t.Fatalf("tenant = %+v", first.Tenant)
	}
	if !first.ExpiresAt.Equal(svc.now().Add(24 * time.Hour)) {
		t.Fatalf("expiry = %s", first.ExpiresAt)
	}
	if _, ok := repo.sessions[first.Token]; ok {
		t.Fatal("stored raw token")
	}
	stored, ok := repo.sessions[hashAdminToken(first.Token)]
	if !ok || stored.Tenant != first.Tenant || !stored.ExpiresAt.Equal(first.ExpiresAt) {
		t.Fatal("stored session does not match login")
	}
	for _, token := range []string{"", "garbage", hashAdminToken(first.Token)} {
		if _, err := svc.Authenticate(ctx, token); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("token %q: %v", token, err)
		}
	}
	if tenant, err := svc.Authenticate(ctx, first.Token); err != nil || tenant != first.Tenant {
		t.Fatalf("authenticate = %+v, %v", tenant, err)
	}
	if err := svc.Logout(ctx, first.Token); err != nil {
		t.Fatal(err)
	}
	if len(repo.sessions) != 1 {
		t.Fatal("logout did not remove exactly its session")
	}
	if _, err := svc.Authenticate(ctx, first.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("logged out token: %v", err)
	}
	if _, err := svc.Authenticate(ctx, second.Token); err != nil {
		t.Fatalf("logout affected another browser: %v", err)
	}
	svc.now = func() time.Time { return second.ExpiresAt.Add(-time.Nanosecond) }
	if _, err := svc.Authenticate(ctx, second.Token); err != nil {
		t.Fatalf("before expiry: %v", err)
	}
	svc.now = func() time.Time { return second.ExpiresAt }
	if _, err := svc.Authenticate(ctx, second.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("at expiry: %v", err)
	}
	svc.now = func() time.Time { return second.ExpiresAt.Add(time.Hour) }
	if _, err := svc.Authenticate(ctx, second.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("after expiry: %v", err)
	}
}
func TestAdminLoginInvalidCredentials(t *testing.T) {
	svc, repo := newAuthTestService(t)
	for _, input := range []AdminLoginInput{
		{TenantSlug: "unknown", Passcode: "coffee-with-friends"},
		{TenantSlug: "home", Passcode: "wrong"},
		{TenantSlug: "home", Passcode: ""},
	} {
		result, err := svc.Login(context.Background(), input)
		if !errors.Is(err, ErrUnauthenticated) || result != (AdminLoginResult{}) {
			t.Fatalf("login = %+v, %v", result, err)
		}
	}
	if len(repo.sessions) != 0 {
		t.Fatal("invalid credentials created a session")
	}
}
func TestAdminAuthRepositoryFailures(t *testing.T) {
	svc, repo := newAuthTestService(t)
	ctx := context.Background()
	result := loginForTest(t, svc)
	failure := errors.New("database unavailable")
	repo.getCredentialsErr = failure
	if _, err := svc.Login(ctx, AdminLoginInput{TenantSlug: "home"}); !errors.Is(err, failure) {
		t.Fatalf("credentials failure: %v", err)
	}
	repo.getCredentialsErr = nil
	repo.createErr = failure
	if _, err := svc.Login(ctx, AdminLoginInput{TenantSlug: "home", Passcode: "coffee-with-friends"}); !errors.Is(err, failure) {
		t.Fatalf("create failure: %v", err)
	}
	repo.getSessionErr = failure
	if _, err := svc.Authenticate(ctx, result.Token); !errors.Is(err, failure) {
		t.Fatalf("lookup failure: %v", err)
	}
	repo.getSessionErr = nil
	repo.deleteErr = failure
	if err := svc.Logout(ctx, result.Token); !errors.Is(err, failure) {
		t.Fatalf("delete failure: %v", err)
	}
	if _, err := svc.Authenticate(ctx, result.Token); err != nil {
		t.Fatalf("failed logout revoked token: %v", err)
	}
}
