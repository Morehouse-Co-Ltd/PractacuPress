package payments

import (
	"context"
	"io"
)

// AttachmentContentPort exposes the article fields the attachment routes need.
// It is implemented by the content service.
type AttachmentContentPort interface {
	AttachmentContent(ctx context.Context, siteID, contentID string) (AttachmentContent, error)
}

// AttachmentContent is one published article's attachment metadata.
type AttachmentContent struct {
	SiteID          string
	ContentID       string
	Kind            string
	AuthorID        string
	Published       bool
	Paywalled       bool
	LockAttachments bool
	AttachmentIDs   []string
}

// AttachmentMediaPort is implemented by the media service.
type AttachmentMediaPort interface {
	DescribeAttachment(ctx context.Context, siteID, assetID string) (AttachmentInfo, error)
	OpenAttachment(ctx context.Context, siteID, assetID string) (AttachmentFile, io.ReadCloser, error)
}

// AttachmentInfo mirrors the media service projection without importing it.
type AttachmentInfo struct {
	ID       string `json:"id"`
	FileName string `json:"file_name"`
	MIME     string `json:"mime_type"`
	Size     int64  `json:"size"`
}

// AttachmentFile is the storage metadata of one opened attachment.
type AttachmentFile struct {
	ID       string
	FileName string
	MIME     string
	Size     int64
}

// AttachmentView is one row of the article attachment list.
type AttachmentView struct {
	ID       string `json:"id"`
	FileName string `json:"file_name"`
	MIME     string `json:"mime_type"`
	Size     int64  `json:"size"`
	Locked   bool   `json:"locked"`
	URL      string `json:"url,omitempty"`
}
