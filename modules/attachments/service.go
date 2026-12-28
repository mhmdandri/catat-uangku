package attachments

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	MaxAttachmentSizeBytes   int64 = 5 * 1024 * 1024 // 5 MB
	MaxAttachmentsPerRequest       = 5
)

var (
	ErrInvalidAttachmentFile = errors.New("file lampiran tidak valid atau tipe file tidak diizinkan")
	ErrAttachmentTooLarge    = errors.New("ukuran file lampiran melebihi batas maksimal 5MB")
	ErrTooManyAttachments    = errors.New("jumlah lampiran melebihi batas maksimal 5 file")
	ErrInvalidAttachmentPath = errors.New("path lampiran tidak valid")
)

var allowedAttachmentTypes = map[string]struct {
	canonicalExt string
	mime         string
}{
	".jpg":  {canonicalExt: ".jpg", mime: "image/jpeg"},
	".jpeg": {canonicalExt: ".jpg", mime: "image/jpeg"},
	".png":  {canonicalExt: ".png", mime: "image/png"},
	".webp": {canonicalExt: ".webp", mime: "image/webp"},
	".pdf":  {canonicalExt: ".pdf", mime: "application/pdf"},
}

type Service interface {
	SaveFiles(tx *gorm.DB, transactionID uuid.UUID, files []*multipart.FileHeader) ([]Attachment, error)
	FindByID(id uuid.UUID) (Attachment, error)
	DeleteByID(id uuid.UUID) (Attachment, error)
	ResolveFilePath(att Attachment) (string, error)
	RemoveFile(storedPath string) error
	BuildResponse([]Attachment, string) []AttachmentResponse
}

type service struct {
	repository Repository
	uploadDir  string
	baseURL    string
}

func NewService(repository Repository, uploadDir, baseURL string) *service {
	return &service{repository: repository, uploadDir: uploadDir, baseURL: baseURL}
}

// ValidateAttachmentFile memvalidasi ukuran, ekstensi allowlist, dan isi MIME file lampiran.
func ValidateAttachmentFile(fileHeader *multipart.FileHeader) (string, string, error) {
	if fileHeader == nil || fileHeader.Size <= 0 {
		return "", "", ErrInvalidAttachmentFile
	}
	if fileHeader.Size > MaxAttachmentSizeBytes {
		return "", "", ErrAttachmentTooLarge
	}

	rawExt := strings.ToLower(strings.TrimSpace(filepath.Ext(fileHeader.Filename)))
	spec, ok := allowedAttachmentTypes[rawExt]
	if !ok {
		return "", "", ErrInvalidAttachmentFile
	}

	src, err := fileHeader.Open()
	if err != nil {
		return "", "", ErrInvalidAttachmentFile
	}
	defer src.Close()

	header := make([]byte, 512)
	n, err := src.Read(header)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", "", ErrInvalidAttachmentFile
	}
	if n == 0 {
		return "", "", ErrInvalidAttachmentFile
	}

	detected := http.DetectContentType(header[:n])
	if detected != spec.mime {
		return "", "", ErrInvalidAttachmentFile
	}

	return spec.canonicalExt, detected, nil
}

func sanitizeDisplayFileName(raw string) string {
	base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/"))
	var b strings.Builder
	for _, r := range base {
		if unicode.IsControl(r) || r == '/' || r == '\\' || r == '"' {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())
	if cleaned == "" || cleaned == "." || cleaned == ".." {
		return "attachment"
	}
	runes := []rune(cleaned)
	if len(runes) > 100 {
		ext := filepath.Ext(cleaned)
		extRunes := []rune(ext)
		if len(extRunes) < 20 {
			cleaned = string(runes[:100-len(extRunes)]) + ext
		} else {
			cleaned = string(runes[:100])
		}
	}
	return cleaned
}

func (s *service) SaveFiles(tx *gorm.DB, transactionID uuid.UUID, files []*multipart.FileHeader) ([]Attachment, error) {
	if len(files) == 0 {
		return []Attachment{}, nil
	}
	if len(files) > MaxAttachmentsPerRequest {
		return nil, ErrTooManyAttachments
	}
	if err := os.MkdirAll(s.uploadDir, 0750); err != nil {
		return nil, err
	}

	out := make([]Attachment, 0, len(files))
	writtenPaths := make([]string, 0, len(files))
	cleanup := func() {
		for _, p := range writtenPaths {
			_ = os.Remove(p)
		}
	}

	for _, fileHeader := range files {
		att, writtenPath, err := s.saveSingleFile(tx, transactionID, fileHeader)
		if err != nil {
			cleanup()
			return nil, err
		}
		writtenPaths = append(writtenPaths, writtenPath)
		out = append(out, att)
	}
	return out, nil
}

func (s *service) saveSingleFile(tx *gorm.DB, transactionID uuid.UUID, fileHeader *multipart.FileHeader) (Attachment, string, error) {
	canonicalExt, _, err := ValidateAttachmentFile(fileHeader)
	if err != nil {
		return Attachment{}, "", err
	}

	src, err := fileHeader.Open()
	if err != nil {
		return Attachment{}, "", err
	}
	defer src.Close()

	// Gunakan nama file murni yang dibuat server (UUID + ekstensi tervalidasi)
	serverFileName := uuid.NewString() + canonicalExt
	dstPath := filepath.Join(s.uploadDir, serverFileName)
	dst, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0640)
	if err != nil {
		return Attachment{}, "", err
	}

	written, copyErr := io.Copy(dst, io.LimitReader(src, MaxAttachmentSizeBytes+1))
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(dstPath)
		if copyErr != nil {
			return Attachment{}, "", copyErr
		}
		return Attachment{}, "", closeErr
	}
	if written <= 0 {
		_ = os.Remove(dstPath)
		return Attachment{}, "", ErrInvalidAttachmentFile
	}
	if written > MaxAttachmentSizeBytes {
		_ = os.Remove(dstPath)
		return Attachment{}, "", ErrAttachmentTooLarge
	}

	att := Attachment{
		TransactionID: transactionID,
		FilePath:      filepath.ToSlash(dstPath),
		FileName:      sanitizeDisplayFileName(fileHeader.Filename),
		UploadedAt:    time.Now(),
	}
	if err := tx.Create(&att).Error; err != nil {
		_ = os.Remove(dstPath)
		return Attachment{}, "", err
	}
	return att, dstPath, nil
}

func (s *service) FindByID(id uuid.UUID) (Attachment, error) {
	return s.repository.FindByID(id)
}

func (s *service) DeleteByID(id uuid.UUID) (Attachment, error) {
	att, err := s.repository.FindByID(id)
	if err != nil {
		return Attachment{}, err
	}
	if err := s.repository.Delete(id); err != nil {
		return Attachment{}, err
	}
	_ = s.RemoveFile(att.FilePath)
	return att, nil
}

// ResolveFilePath menyelesaikan path attachment secara aman di dalam uploadDir,
// mendukung format baru maupun format legacy "uploads/attachments/<filename>".
func (s *service) ResolveFilePath(att Attachment) (string, error) {
	return s.resolveSafePath(att.FilePath)
}

func (s *service) RemoveFile(storedPath string) error {
	resolved, err := s.resolveSafePath(storedPath)
	if err != nil {
		return err
	}
	if err := os.Remove(resolved); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *service) resolveSafePath(storedPath string) (string, error) {
	raw := strings.TrimSpace(storedPath)
	if raw == "" {
		return "", ErrInvalidAttachmentPath
	}
	normalized := strings.ReplaceAll(raw, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", ErrInvalidAttachmentPath
		}
	}

	// Normalisasi prefix yang sah (uploadDir atau legacy "uploads/attachments/")
	rel := normalized
	baseDirSlash := strings.Trim(filepath.ToSlash(filepath.Clean(s.uploadDir)), "/")
	trimmedRel := strings.TrimPrefix(rel, "/")
	switch {
	case baseDirSlash != "" && strings.HasPrefix(trimmedRel, baseDirSlash+"/"):
		rel = strings.TrimPrefix(trimmedRel, baseDirSlash+"/")
	case strings.HasPrefix(trimmedRel, "uploads/attachments/"):
		rel = strings.TrimPrefix(trimmedRel, "uploads/attachments/")
	case strings.HasPrefix(normalized, "/"):
		return "", ErrInvalidAttachmentPath
	}

	// File harus berupa single filename di dalam uploadDir (bukan subdirektori/arbitrary path)
	if rel == "" || rel == "." || rel == ".." || strings.Contains(rel, "/") || strings.Contains(rel, "\\") {
		return "", ErrInvalidAttachmentPath
	}

	absBase, err := filepath.Abs(s.uploadDir)
	if err != nil {
		return "", ErrInvalidAttachmentPath
	}
	cleanBase := filepath.Clean(absBase)
	candidate := filepath.Clean(filepath.Join(cleanBase, rel))
	if !strings.HasPrefix(candidate, cleanBase+string(os.PathSeparator)) {
		return "", ErrInvalidAttachmentPath
	}

	info, err := os.Lstat(candidate)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
		return "", ErrInvalidAttachmentPath
	}

	return candidate, nil
}

func (s *service) BuildResponse(attachment []Attachment, _ string) []AttachmentResponse {
	return FormatAttachmentResponses(attachment)
}
