package handler

import (
	"bytes"
	"catatan-keuangan/modules/attachments"
	"catatan-keuangan/modules/common"
	userprofile "catatan-keuangan/modules/user_profile"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var testPNGBytes = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
	0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
	0x42, 0x60, 0x82,
}

type stubAttachmentRepo struct {
	items   map[uuid.UUID]attachments.Attachment
	deleted []uuid.UUID
}

func (r *stubAttachmentRepo) Create(a attachments.Attachment) (attachments.Attachment, error) {
	r.items[a.ID] = a
	return a, nil
}
func (r *stubAttachmentRepo) FindByID(id uuid.UUID) (attachments.Attachment, error) {
	a, ok := r.items[id]
	if !ok {
		return attachments.Attachment{}, gorm.ErrRecordNotFound
	}
	return a, nil
}
func (r *stubAttachmentRepo) FindByTransactionID(txID uuid.UUID) ([]attachments.Attachment, error) {
	var out []attachments.Attachment
	for _, a := range r.items {
		if a.TransactionID == txID {
			out = append(out, a)
		}
	}
	return out, nil
}
func (r *stubAttachmentRepo) Delete(id uuid.UUID) error {
	delete(r.items, id)
	r.deleted = append(r.deleted, id)
	return nil
}

type stubAttachmentAuthorizer struct {
	readErr  error
	writeErr error
}

func (a *stubAttachmentAuthorizer) AuthorizeAttachmentRead(uuid.UUID, uuid.UUID) error {
	return a.readErr
}
func (a *stubAttachmentAuthorizer) AuthorizeAttachmentWrite(uuid.UUID, uuid.UUID) error {
	return a.writeErr
}

func TestAttachmentHandlerAuthorizationAndHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	attID := uuid.New()
	txID := uuid.New()
	userID := uuid.New()

	fileName := "3_1765008686008680571_diagram.png"
	fullPath := filepath.Join(dir, fileName)
	if err := os.WriteFile(fullPath, testPNGBytes, 0600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	repo := &stubAttachmentRepo{
		items: map[uuid.UUID]attachments.Attachment{
			attID: {
				ID:            attID,
				TransactionID: txID,
				FilePath:      "uploads/attachments/" + fileName,
				FileName:      "struk-belanja.png",
				UploadedAt:    time.Now(),
			},
		},
	}
	svc := attachments.NewService(repo, dir, "/api/v1/attachments")
	authz := &stubAttachmentAuthorizer{}
	h := NewAttachmentHandler(svc, authz)

	newRouter := func(authenticated bool) *gin.Engine {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			if authenticated {
				c.Set("userID", userID.String())
			}
			c.Next()
		})
		r.GET("/api/v1/attachments/:id", h.GetAttachment)
		r.DELETE("/api/v1/attachments/:id", h.DeleteAttachment)
		return r
	}

	// 1. Unauthenticated -> 401
	rec := httptest.NewRecorder()
	newRouter(false).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/attachments/"+attID.String(), nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET status = %d, want 401", rec.Code)
	}

	// 2. Unauthorized (other user / former group member) -> 403
	authz.readErr = common.ErrForbidden
	rec = httptest.NewRecorder()
	newRouter(true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/attachments/"+attID.String(), nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("forbidden GET status = %d, want 403", rec.Code)
	}

	// 3. Authorized preview -> 200 with private/no-store + nosniff + inline
	authz.readErr = nil
	rec = httptest.NewRecorder()
	newRouter(true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/attachments/"+attID.String(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("authorized GET status = %d, want 200 body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") || !strings.Contains(rec.Header().Get("Cache-Control"), "private") {
		t.Fatalf("expected private, no-store Cache-Control, got %q", rec.Header().Get("Cache-Control"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected nosniff header, got %q", rec.Header().Get("X-Content-Type-Options"))
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("expected inline disposition, got %q", rec.Header().Get("Content-Disposition"))
	}

	// 4. Download mode -> attachment disposition
	rec = httptest.NewRecorder()
	newRouter(true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/attachments/"+attID.String()+"?download=1", nil))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("expected 200 with attachment disposition, got status=%d cd=%q", rec.Code, rec.Header().Get("Content-Disposition"))
	}

	// 5. Delete forbidden -> 403
	authz.writeErr = common.ErrForbidden
	rec = httptest.NewRecorder()
	newRouter(true).ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/attachments/"+attID.String(), nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("forbidden DELETE status = %d, want 403", rec.Code)
	}

	// 6. Delete authorized -> 200 and physical file removed
	authz.writeErr = nil
	rec = httptest.NewRecorder()
	newRouter(true).ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/attachments/"+attID.String(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("authorized DELETE status = %d, want 200 body=%s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(fullPath); !os.IsNotExist(err) {
		t.Fatalf("expected physical attachment file to be removed after delete")
	}
}

func TestServePublicAvatarHardensSVGAndBlocksTraversal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "avatar.png"), testPNGBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "legacy.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), 0600); err != nil {
		t.Fatal(err)
	}

	r := gin.New()
	r.GET("/uploads/avatars/:filename", ServePublicAvatar(dir))

	// Valid PNG
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/uploads/avatars/avatar.png", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("png avatar failed: status=%d nosniff=%q", rec.Code, rec.Header().Get("X-Content-Type-Options"))
	}

	// Legacy SVG must carry sandbox CSP
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/uploads/avatars/legacy.svg", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("legacy svg must be sandboxed: status=%d csp=%q", rec.Code, rec.Header().Get("Content-Security-Policy"))
	}

	// Private attachments path must NOT be served
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/uploads/attachments/anything.png", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for /uploads/attachments/*, got %d", rec.Code)
	}
}

type stubAvatarProfileService struct {
	updatedURL string
}

func (s *stubAvatarProfileService) GetProfileByUserID(uuid.UUID) (userprofile.UserProfile, error) {
	return userprofile.UserProfile{}, nil
}
func (s *stubAvatarProfileService) Create(p userprofile.UserProfile) (userprofile.UserProfile, error) {
	return p, nil
}
func (s *stubAvatarProfileService) Update(uuid.UUID, userprofile.UpdateProfileRequest) (userprofile.UserProfile, error) {
	return userprofile.UserProfile{}, nil
}
func (s *stubAvatarProfileService) EnsureDefaultProfile(uuid.UUID, string, string) (userprofile.UserProfile, error) {
	return userprofile.UserProfile{}, nil
}
func (s *stubAvatarProfileService) UpdateAvatar(uid uuid.UUID, path string) (userprofile.UserProfile, error) {
	s.updatedURL = path
	return userprofile.UserProfile{UserID: uid, AvatarURL: &path}, nil
}
func (s *stubAvatarProfileService) DeleteAvatar(uuid.UUID) (userprofile.UserProfile, string, error) {
	return userprofile.UserProfile{}, "", nil
}

func TestUploadAvatarRejectsSVGAndSpoofedFiles(t *testing.T) {
	gin.SetMode(gin.TestMode)
	userID := uuid.New()
	svc := &stubAvatarProfileService{}
	h := NewUserProfileHandler(svc)

	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userID", userID.String())
		c.Next()
	})
	r.POST("/profile/avatar", h.UploadAvatar)

	makeUploadReq := func(fileName string, content []byte) *http.Request {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		part, _ := w.CreateFormFile("avatar", fileName)
		_, _ = part.Write(content)
		_ = w.Close()
		req := httptest.NewRequest(http.MethodPost, "/profile/avatar", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		return req
	}

	// Reject SVG upload
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, makeUploadReq("xss.svg", []byte(`<svg><script>alert(1)</script></svg>`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for svg avatar upload, got %d", rec.Code)
	}

	// Reject HTML renamed as .png
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, makeUploadReq("spoof.png", []byte("<html><body>hi</body></html>")))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for spoofed png upload, got %d", rec.Code)
	}
}

func TestCreateTransactionRejectsBSONContentType(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewTransactionHandler(&stubTxService{})
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("userID", uuid.NewString())
		c.Next()
	})
	r.POST("/transactions", h.CreateTransaction)

	req := httptest.NewRequest(http.MethodPost, "/transactions", bytes.NewBufferString("not-bson"))
	req.Header.Set("Content-Type", "application/bson")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for application/bson, got %d body=%s", rec.Code, rec.Body.String())
	}
}
