package attachments

import (
	"fmt"

	"github.com/google/uuid"
)

type AttachmentResponse struct {
	ID            uuid.UUID `json:"id"`
	TransactionID uuid.UUID `json:"transaction_id"`
	FileName      string    `json:"file_name"`
	FileURL       string    `json:"file_url"`
	UploadedAt    string    `json:"uploaded_at"`
}

func FormatAttachmentResponse(att Attachment) AttachmentResponse {
	return AttachmentResponse{
		ID:            att.ID,
		TransactionID: att.TransactionID,
		FileName:      att.FileName,
		FileURL:       fmt.Sprintf("/api/v1/attachments/%s", att.ID.String()),
		UploadedAt:    att.UploadedAt.Format("2006-01-02 15:04:05"),
	}
}

func FormatAttachmentResponses(atts []Attachment) []AttachmentResponse {
	formatted := make([]AttachmentResponse, 0, len(atts))
	for _, att := range atts {
		formatted = append(formatted, FormatAttachmentResponse(att))
	}
	return formatted
}
