package handler

import (
	"catatan-keuangan/modules/user_profile"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const maxAvatarSizeBytes int64 = 2 * 1024 * 1024 // 2 MB

var allowedAvatarTypes = map[string]struct {
	canonicalExt string
	mime         string
}{
	".jpg":  {canonicalExt: ".jpg", mime: "image/jpeg"},
	".jpeg": {canonicalExt: ".jpg", mime: "image/jpeg"},
	".png":  {canonicalExt: ".png", mime: "image/png"},
	".webp": {canonicalExt: ".webp", mime: "image/webp"},
}

func validateAvatarFile(file *multipart.FileHeader) (string, error) {
	if file == nil || file.Size <= 0 {
		return "", errors.New("file avatar kosong")
	}
	if file.Size > maxAvatarSizeBytes {
		return "", errors.New("ukuran file avatar maksimal 2MB")
	}
	ext := strings.ToLower(strings.TrimSpace(filepath.Ext(file.Filename)))
	spec, ok := allowedAvatarTypes[ext]
	if !ok {
		return "", errors.New("format avatar tidak didukung, gunakan JPG, PNG, atau WEBP")
	}
	src, err := file.Open()
	if err != nil {
		return "", errors.New("gagal membaca file avatar")
	}
	defer src.Close()

	head := make([]byte, 512)
	n, err := src.Read(head)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", errors.New("gagal membaca file avatar")
	}
	if n == 0 || http.DetectContentType(head[:n]) != spec.mime {
		return "", errors.New("konten file avatar tidak sesuai format gambar yang diizinkan")
	}
	return spec.canonicalExt, nil
}

// ServePublicAvatar menyajikan file avatar publik secara terkontrol tanpa membuka direktori uploads lainnya.
func ServePublicAvatar(avatarDir string) gin.HandlerFunc {
	return func(c *gin.Context) {
		name := strings.TrimSpace(c.Param("filename"))
		if name == "" || name == "." || name == ".." ||
			strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
			c.Status(http.StatusBadRequest)
			return
		}

		absBase, err := filepath.Abs(avatarDir)
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		cleanBase := filepath.Clean(absBase)
		candidate := filepath.Clean(filepath.Join(cleanBase, name))
		if !strings.HasPrefix(candidate, cleanBase+string(os.PathSeparator)) {
			c.Status(http.StatusForbidden)
			return
		}

		info, err := os.Lstat(candidate)
		if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			c.Status(http.StatusNotFound)
			return
		}

		f, err := os.Open(candidate)
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		defer f.Close()

		ext := strings.ToLower(filepath.Ext(name))
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Cache-Control", "public, max-age=86400")
		if ext == ".svg" {
			// Legacy SVG avatars tetap dapat ditampilkan sebagai gambar, namun script diblokir total oleh sandbox CSP.
			c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
			c.Header("Content-Type", "image/svg+xml")
		} else {
			head := make([]byte, 512)
			n, _ := f.Read(head)
			_, _ = f.Seek(0, io.SeekStart)
			if n > 0 {
				c.Header("Content-Type", http.DetectContentType(head[:n]))
			}
		}

		http.ServeContent(c.Writer, c.Request, name, info.ModTime(), f)
	}
}

type userProfileHandler struct {
	profileService userprofile.Service
}

func NewUserProfileHandler(profileService userprofile.Service) *userProfileHandler {
	return &userProfileHandler{profileService}
}

// GetProfile godoc
// @Summary Ambil profil user
// @Tags Profile
// @Security BearerAuth
// @Produce json
// @Success 200 {object} ProfileDataResponse
// @Failure 401 {object} ErrorResponse
// @Router /profile [get]
func (h *userProfileHandler) GetProfile(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	profile, err := h.profileService.GetProfileByUserID(userID)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, gorm.ErrRecordNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data": userprofile.FormatUserProfileResponse(profile),
	})
}

// UpdateProfile godoc
// @Summary Perbarui profil user
// @Tags Profile
// @Security BearerAuth
// @Accept json
// @Produce json
// @Param request body userprofile.UpdateProfileRequest true "Data profil"
// @Success 200 {object} ProfileDataResponse
// @Failure 400 {object} ErrorResponse
// @Router /profile [put]
func (h *userProfileHandler) UpdateProfile(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	var req userprofile.UpdateProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "input tidak valid"})
		return
	}
	profile, err := h.profileService.Update(userID, req)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, gorm.ErrRecordNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data": userprofile.FormatUserProfileResponse(profile),
	})
}

// UploadAvatar godoc
// @Summary Upload avatar
// @Tags Profile
// @Security BearerAuth
// @Accept multipart/form-data
// @Produce json
// @Param avatar formData file true "File avatar"
// @Success 200 {object} ProfileDataResponse
// @Failure 400 {object} ErrorResponse
// @Router /profile/avatar [post]
func (h *userProfileHandler) UploadAvatar(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	file, err := c.FormFile("avatar")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "file avatar diperlukan"})
		return
	}
	canonicalExt, valErr := validateAvatarFile(file)
	if valErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": valErr.Error()})
		return
	}
	filename := fmt.Sprintf("%s_%s%s", userID.String(), uuid.NewString(), canonicalExt)
	saveDir := filepath.Join("uploads", "avatars")
	if err := os.MkdirAll(saveDir, 0750); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal menyiapkan folder upload"})
		return
	}
	dstPath := filepath.Join(saveDir, filename)
	src, err := file.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "gagal membuka file avatar"})
		return
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0640)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal menyimpan file"})
		return
	}
	written, copyErr := io.Copy(dst, io.LimitReader(src, maxAvatarSizeBytes+1))
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil || written <= 0 || written > maxAvatarSizeBytes {
		_ = os.Remove(dstPath)
		if written > maxAvatarSizeBytes {
			c.JSON(http.StatusBadRequest, gin.H{"error": "ukuran file avatar maksimal 2MB"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal menyimpan file"})
		return
	}
	avatarURL := fmt.Sprintf("/%s", filepath.ToSlash(dstPath))
	profile, err := h.profileService.UpdateAvatar(userID, avatarURL)
	if err != nil {
		_ = os.Remove(dstPath)
		status := http.StatusBadRequest
		if errors.Is(err, gorm.ErrRecordNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"data": userprofile.FormatUserProfileResponse(profile),
	})
}

// DeleteAvatar godoc
// @Summary Hapus avatar
// @Tags Profile
// @Security BearerAuth
// @Produce json
// @Success 200 {object} ProfileDataResponse
// @Failure 400 {object} ErrorResponse
// @Router /profile/avatar [delete]
func (h *userProfileHandler) DeleteAvatar(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}
	profile, prevAvatar, err := h.profileService.DeleteAvatar(userID)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, gorm.ErrRecordNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{"error": err.Error()})
		return
	}
	removeLocalAvatarFile(prevAvatar)
	c.JSON(http.StatusOK, gin.H{
		"data": userprofile.FormatUserProfileResponse(profile),
	})
}

func removeLocalAvatarFile(avatarURL string) {
	trimmed := strings.TrimSpace(avatarURL)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/uploads/avatars/") {
		return
	}
	rel := strings.TrimPrefix(trimmed, "/")
	cleaned := filepath.Clean(rel)
	baseDir := filepath.Clean(filepath.Join("uploads", "avatars"))
	if !strings.HasPrefix(cleaned, baseDir+string(os.PathSeparator)) {
		return
	}
	_ = os.Remove(cleaned)
}

func userIDFromContext(c *gin.Context) (uuid.UUID, bool) {
	userIDVal, ok := c.Get("userID")
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "userID tidak ditemukan di token"})
		return uuid.Nil, false
	}
	userID, err := uuid.Parse(userIDVal.(string))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "userID tidak valid"})
		return uuid.Nil, false
	}
	return userID, true
}
