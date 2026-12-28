package attachments

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func buildMultipartFileHeader(t *testing.T, fieldName, fileName string, content []byte) *multipart.FileHeader {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile(fieldName, fileName)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("part.Write: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("writer.Close: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if err := req.ParseMultipartForm(int64(len(content)) + 1024*1024); err != nil {
		t.Fatalf("ParseMultipartForm: %v", err)
	}
	files := req.MultipartForm.File[fieldName]
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	return files[0]
}

// minimal valid PNG header + IHDR bytes so http.DetectContentType returns image/png
var validPNGBytes = []byte{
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

func TestFormatAttachmentResponseUsesAuthenticatedEndpoint(t *testing.T) {
	id := uuid.New()
	txID := uuid.New()
	att := Attachment{
		ID:            id,
		TransactionID: txID,
		FilePath:      "uploads/attachments/3_1765008686008680571_diagram.png",
		FileName:      "struk.png",
		UploadedAt:    time.Now(),
	}

	resp := FormatAttachmentResponse(att)
	wantURL := "/api/v1/attachments/" + id.String()
	if resp.FileURL != wantURL {
		t.Fatalf("FileURL = %q, want %q (must not expose raw filesystem path)", resp.FileURL, wantURL)
	}
}

func TestValidateAttachmentFileRejectsUnsafeTypesAndAcceptsValid(t *testing.T) {
	cases := []struct {
		name      string
		fileName  string
		content   []byte
		wantError bool
	}{
		{
			name:      "valid png",
			fileName:  "receipt.png",
			content:   validPNGBytes,
			wantError: false,
		},
		{
			name:      "valid pdf",
			fileName:  "invoice.pdf",
			content:   []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n"),
			wantError: false,
		},
		{
			name:      "svg rejected",
			fileName:  "xss.svg",
			content:   []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
			wantError: true,
		},
		{
			name:      "html spoofed as png rejected",
			fileName:  "fake.png",
			content:   []byte("<html><body><script>alert(1)</script></body></html>"),
			wantError: true,
		},
		{
			name:      "empty file rejected",
			fileName:  "empty.png",
			content:   []byte{},
			wantError: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fh := buildMultipartFileHeader(t, "attachments", tc.fileName, tc.content)
			ext, _, err := ValidateAttachmentFile(fh)
			if tc.wantError && err == nil {
				t.Fatalf("expected error for %s, got nil (ext=%q)", tc.name, ext)
			}
			if !tc.wantError && err != nil {
				t.Fatalf("unexpected error for %s: %v", tc.name, err)
			}
		})
	}
}

func TestResolveFilePathSupportsLegacyAndBlocksTraversal(t *testing.T) {
	dir := t.TempDir()
	legacyName := "3_1765008686008680571_diagram.png"
	legacyPath := filepath.Join(dir, legacyName)
	if err := os.WriteFile(legacyPath, validPNGBytes, 0600); err != nil {
		t.Fatalf("write legacy file: %v", err)
	}

	svc := NewService(nil, dir, "/api/v1/attachments")

	// Legacy stored path referencing uploads/attachments/<name> should still resolve inside dir.
	resolved, err := svc.ResolveFilePath(Attachment{
		FilePath: "uploads/attachments/" + legacyName,
	})
	if err != nil {
		t.Fatalf("expected legacy path to resolve, got err: %v", err)
	}
	if !strings.HasPrefix(resolved, filepath.Clean(dir)+string(os.PathSeparator)) {
		t.Fatalf("resolved path escaped upload dir: %q", resolved)
	}

	// Traversal attempts must fail.
	for _, bad := range []string{
		"../../etc/passwd",
		"../secret.txt",
		"/etc/passwd",
		`..\..\Windows\win.ini`,
	} {
		if _, err := svc.ResolveFilePath(Attachment{FilePath: bad}); err == nil {
			t.Fatalf("expected traversal path %q to be rejected", bad)
		}
	}
}
