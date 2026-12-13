package payments

import (
	"context"
	"io"

	"github.com/practacu/practacu-press/internal/content"
	"github.com/practacu/practacu-press/internal/media"
)

// ContentAdapter adapts the content service to the payment ports.
type ContentAdapter struct {
	Service *content.Service
}

// PurchaseTarget implements ContentPort.
func (a ContentAdapter) PurchaseTarget(ctx context.Context, siteID, contentID string) (PurchaseTarget, error) {
	info, err := a.Service.PurchaseInfo(ctx, siteID, contentID)
	if err != nil {
		return PurchaseTarget{}, err
	}
	return PurchaseTarget{
		ContentID:  info.ContentID,
		Title:      info.Title,
		PriceMinor: info.PriceMinor,
		Paywalled:  info.Paywalled,
		Published:  info.Published,
	}, nil
}

// AttachmentContent implements AttachmentContentPort.
func (a ContentAdapter) AttachmentContent(ctx context.Context, siteID, contentID string) (AttachmentContent, error) {
	info, err := a.Service.AttachmentContent(ctx, siteID, contentID)
	if err != nil {
		return AttachmentContent{}, err
	}
	return AttachmentContent{
		SiteID:          info.SiteID,
		ContentID:       info.ContentID,
		Kind:            string(info.Kind),
		AuthorID:        info.AuthorID,
		Published:       info.Published,
		Paywalled:       info.Paywalled,
		LockAttachments: info.LockAttachments,
		AttachmentIDs:   info.AttachmentIDs,
	}, nil
}

// MediaAdapter adapts the media service to the payment attachment port.
type MediaAdapter struct {
	Service *media.Service
}

// DescribeAttachment implements AttachmentMediaPort.
func (a MediaAdapter) DescribeAttachment(ctx context.Context, siteID, assetID string) (AttachmentInfo, error) {
	info, err := a.Service.DescribeAttachment(ctx, siteID, assetID)
	if err != nil {
		return AttachmentInfo{}, err
	}
	return AttachmentInfo{ID: info.ID, FileName: info.FileName, MIME: info.MIME, Size: info.Size}, nil
}

// OpenAttachment implements AttachmentMediaPort.
func (a MediaAdapter) OpenAttachment(ctx context.Context, siteID, assetID string) (AttachmentFile, io.ReadCloser, error) {
	asset, reader, err := a.Service.OpenAttachment(ctx, siteID, assetID)
	if err != nil {
		return AttachmentFile{}, nil, err
	}
	return AttachmentFile{
		ID: asset.ID, FileName: asset.FileName, MIME: asset.MIME, Size: asset.Size,
	}, reader, nil
}
