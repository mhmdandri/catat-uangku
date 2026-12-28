package handler

import (
	"catatan-keuangan/modules/attachments"
	"catatan-keuangan/modules/common"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AttachmentAuthorizer memverifikasi apakah user berhak membaca/menghapus lampiran suatu transaksi.
type AttachmentAuthorizer interface {
	AuthorizeAttachmentRead(userID, transactionID uuid.UUID) error
	AuthorizeAttachmentWrite(userID, transactionID uuid.UUID) error
}

type attachmentHandler struct {
	attachmentService attachments.Service
	authorizer        AttachmentAuthorizer
}

func NewAttachmentHandler(attachmentService attachments.Service, authorizer AttachmentAuthorizer) *attachmentHandler {
	return &attachmentHandler{
		attachmentService: attachmentService,
		authorizer:        authorizer,
	}
}

func (h *attachmentHandler) GetAttachment(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id lampiran tidak valid"})
		return
	}

	att, err := h.attachmentService.FindByID(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "lampiran tidak ditemukan"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal mengambil lampiran"})
		return
	}

	if err := h.authorizer.AuthorizeAttachmentRead(userID, att.TransactionID); err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "lampiran tidak ditemukan"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal memverifikasi akses lampiran"})
		return
	}

	resolvedPath, err := h.attachmentService.ResolveFilePath(att)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			c.JSON(http.StatusNotFound, gin.H{"error": "file lampiran tidak ditemukan"})
			return
		}
		c.JSON(http.StatusNotFound, gin.H{"error": "lampiran tidak dapat diakses"})
		return
	}

	f, err := os.Open(resolvedPath)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "file lampiran tidak ditemukan"})
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		c.JSON(http.StatusNotFound, gin.H{"error": "file lampiran tidak ditemukan"})
		return
	}

	head := make([]byte, 512)
	n, _ := f.Read(head)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal membaca lampiran"})
		return
	}

	contentType := "application/octet-stream"
	if n > 0 {
		contentType = http.DetectContentType(head[:n])
	}

	forceDownload := c.Query("download") == "1" || strings.EqualFold(c.Query("download"), "true")
	safeInline := contentType == "image/jpeg" || contentType == "image/png" || contentType == "image/webp" || contentType == "application/pdf"
	dispositionType := "attachment"
	if !forceDownload && safeInline {
		dispositionType = "inline"
	}

	displayName := filepath.Base(strings.TrimSpace(att.FileName))
	if displayName == "" || displayName == "." || displayName == ".." {
		displayName = att.ID.String() + filepath.Ext(resolvedPath)
	}
	disposition := mime.FormatMediaType(dispositionType, map[string]string{"filename": displayName})
	if disposition == "" {
		disposition = fmt.Sprintf(`%s; filename="%s"`, dispositionType, att.ID.String())
	}

	c.Header("Cache-Control", "private, no-store, max-age=0")
	c.Header("Pragma", "no-cache")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Header("Content-Type", contentType)
	c.Header("Content-Disposition", disposition)

	http.ServeContent(c.Writer, c.Request, displayName, info.ModTime(), f)
}

func (h *attachmentHandler) DeleteAttachment(c *gin.Context) {
	userID, ok := userIDFromContext(c)
	if !ok {
		return
	}

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id lampiran tidak valid"})
		return
	}

	att, err := h.attachmentService.FindByID(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "lampiran tidak ditemukan"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal mengambil lampiran"})
		return
	}

	if err := h.authorizer.AuthorizeAttachmentWrite(userID, att.TransactionID); err != nil {
		if errors.Is(err, common.ErrForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "akses tidak diizinkan"})
			return
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "lampiran tidak ditemukan"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal memverifikasi akses lampiran"})
		return
	}

	if _, err := h.attachmentService.DeleteByID(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal menghapus lampiran"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "lampiran berhasil dihapus"})
}
