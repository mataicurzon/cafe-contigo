package menu_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/mataicurzon/cafe-contigo/internal/domain"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/admin"
	"github.com/mataicurzon/cafe-contigo/internal/httpapi/menu"
	"github.com/mataicurzon/cafe-contigo/internal/service"
)

const testSessionID = "00000000-0000-0000-0000-000000000001"
const testItemID = "00000000-0000-0000-0000-000000000002"

type menuAuthStub struct{}

func (menuAuthStub) Login(context.Context, service.AdminLoginInput) (service.AdminLoginResult, error) {
	return service.AdminLoginResult{}, nil
}
func (menuAuthStub) Authenticate(_ context.Context, token string) (domain.Tenant, error) {
	if token != "admin-token" {
		return domain.Tenant{}, service.ErrUnauthenticated
	}
	return domain.Tenant{ID: "tenant-a"}, nil
}
func (menuAuthStub) Logout(context.Context, string) error { return nil }

type menuServiceStub struct {
	calls  []string
	create service.CreateAdminMenuItemInput
	patch  domain.MenuItemChanges
}

func (s *menuServiceStub) ListSessionMenu(context.Context, service.AuthenticatedParticipant) ([]domain.MenuItem, error) {
	return []domain.MenuItem{}, nil
}

func (s *menuServiceStub) ListAdminMenu(_ context.Context, tenant, session string) ([]domain.MenuItem, error) {
	s.calls = append(s.calls, "list:"+tenant+":"+session)
	return []domain.MenuItem{}, nil
}
func (s *menuServiceStub) CreateAdminMenuItem(_ context.Context, tenant, session string, input service.CreateAdminMenuItemInput) (domain.MenuItem, error) {
	s.calls = append(s.calls, "create:"+tenant+":"+session)
	s.create = input
	return domain.MenuItem{ID: testItemID, Name: input.Name}, nil
}
func (s *menuServiceStub) UpdateAdminMenuItem(_ context.Context, tenant, session, item string, changes domain.MenuItemChanges) (domain.MenuItem, error) {
	s.calls = append(s.calls, "patch:"+tenant+":"+session+":"+item)
	s.patch = changes
	return domain.MenuItem{ID: item, IsAvailable: *changes.IsAvailable}, nil
}
func (s *menuServiceStub) DeleteAdminMenuItem(_ context.Context, tenant, session, item string) (*domain.MenuItem, error) {
	s.calls = append(s.calls, "delete:"+tenant+":"+session+":"+item)
	return nil, nil
}
func (s *menuServiceStub) PreparePhoto(context.Context, service.PhotoInput) (*service.PreparedPhoto, error) {
	return nil, service.ErrPhotoInvalid
}
func (s *menuServiceStub) UploadMenuPhoto(context.Context, string, string, string, *service.PreparedPhoto) (service.MenuPhotoResult, error) {
	return service.MenuPhotoResult{}, nil
}
func (s *menuServiceStub) RemoveMenuPhoto(context.Context, string, string, string) (domain.MenuItem, error) {
	return domain.MenuItem{}, nil
}

func TestAdminMenuHandlerAuthAndRequestShapes(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := &menuServiceStub{}
	r := chi.NewRouter()
	auth := admin.NewHandler(menuAuthStub{}, false, logger)
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAdmin)
		menu.NewHandler(svc, logger).RegisterAdminRoutes(r)
	})
	path := "/sessions/" + testSessionID + "/menu"
	request := func(method, url, body string, cookie bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie {
			req.AddCookie(&http.Cookie{Name: admin.CookieName, Value: "admin-token"})
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	check := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		if w.Code != status {
			t.Fatalf("status=%d want=%d body=%s", w.Code, status, w.Body)
		}
		if status >= 400 {
			var value struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &value); err != nil || value.Error.Code == "" {
				t.Fatalf("invalid error envelope: %s, %v", w.Body, err)
			}
		}
	}
	check(request("GET", path, "", false), 401)
	if len(svc.calls) != 0 {
		t.Fatalf("unauthenticated request reached service: %v", svc.calls)
	}
	check(request("GET", path, "", true), 200)
	if len(svc.calls) != 1 || svc.calls[0] != "list:tenant-a:"+testSessionID {
		t.Fatalf("tenant context not passed to service: %v", svc.calls)
	}
	for _, body := range []string{
		`null`, `[]`, `{"name":"Tea","priceAmount":1,"unknown":true}`,
		`{"name":"Tea","priceAmount":"1"}`, `{"name":"Tea","priceAmount":1} {}`,
	} {
		check(request("POST", path, body, true), 400)
	}
	if len(svc.calls) != 1 {
		t.Fatalf("invalid create reached service: %v", svc.calls)
	}
	w := request("POST", path, `{"name":"Tea","priceAmount":1,"optionSchema":{"milk":["oat"]}}`, true)
	check(w, 201)
	if w.Header().Get("Location") != "/api/admin"+path+"/"+testItemID || len(svc.calls) != 2 ||
		svc.create.PriceAmount == nil || *svc.create.PriceAmount != 1 {
		t.Fatalf("created response/call: location=%s calls=%v input=%+v", w.Header().Get("Location"), svc.calls, svc.create)
	}
	itemPath := path + "/" + testItemID
	for _, body := range []string{`null`, `{"name":null}`, `{"optionSchema":null}`, `{"sortOrder":null}`, `{"unknown":true}`} {
		check(request("PATCH", itemPath, body, true), 400)
	}
	if len(svc.calls) != 2 {
		t.Fatalf("invalid patch reached service: %v", svc.calls)
	}
	check(request("PATCH", itemPath, `{"isAvailable":false}`, true), 200)
	if len(svc.calls) != 3 || svc.patch.IsAvailable == nil || *svc.patch.IsAvailable {
		t.Fatalf("patch call: calls=%v patch=%+v", svc.calls, svc.patch)
	}
	check(request("DELETE", itemPath, "", true), 204)
	if len(svc.calls) != 4 || svc.calls[3] != "delete:tenant-a:"+testSessionID+":"+testItemID {
		t.Fatalf("delete call: %v", svc.calls)
	}
}
