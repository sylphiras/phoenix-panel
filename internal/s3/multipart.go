package s3

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Part is one uploaded part of a multipart upload.
type Part struct {
	ETag       string
	PartNumber int64
}

// CreateMultipartUpload starts a multipart upload and returns its upload id.
func (c *Client) CreateMultipartUpload(ctx context.Context, key, contentType string) (string, error) {
	headers := map[string]string{}
	if contentType != "" {
		headers["Content-Type"] = contentType
	}
	if c.Cfg.StorageClass != "" {
		headers["x-amz-storage-class"] = c.Cfg.StorageClass
	}
	body, err := c.Do(ctx, http.MethodPost, key, url.Values{"uploads": {""}}, nil, headers)
	if err != nil {
		return "", err
	}
	var res struct {
		UploadID string `xml:"UploadId"`
	}
	if err := xml.Unmarshal(body, &res); err != nil {
		return "", fmt.Errorf("s3: CreateMultipartUpload: %w", err)
	}
	return res.UploadID, nil
}

// PresignUploadPart returns a presigned PUT URL for one part.
func (c *Client) PresignUploadPart(key, uploadID string, part int, expires time.Duration) string {
	return c.Presign(http.MethodPut, key, url.Values{"partNumber": {strconv.Itoa(part)}, "uploadId": {uploadID}}, expires)
}

// ListParts lists the parts uploaded so far.
func (c *Client) ListParts(ctx context.Context, key, uploadID string) ([]Part, error) {
	body, err := c.Do(ctx, http.MethodGet, key, url.Values{"uploadId": {uploadID}}, nil, nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Parts []struct {
			ETag       string `xml:"ETag"`
			PartNumber int64  `xml:"PartNumber"`
		} `xml:"Part"`
	}
	if err := xml.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("s3: ListParts: %w", err)
	}
	parts := make([]Part, 0, len(res.Parts))
	for _, p := range res.Parts {
		parts = append(parts, Part{ETag: p.ETag, PartNumber: p.PartNumber})
	}
	return parts, nil
}

// CompleteMultipartUpload finishes an upload from its parts.
func (c *Client) CompleteMultipartUpload(ctx context.Context, key, uploadID string, parts []Part) error {
	type xmlPart struct {
		ETag       string `xml:"ETag"`
		PartNumber int64  `xml:"PartNumber"`
	}
	doc := struct {
		XMLName xml.Name  `xml:"CompleteMultipartUpload"`
		Parts   []xmlPart `xml:"Part"`
	}{}
	for _, p := range parts {
		doc.Parts = append(doc.Parts, xmlPart{p.ETag, p.PartNumber})
	}
	body, err := xml.Marshal(doc)
	if err != nil {
		return err
	}
	_, err = c.Do(ctx, http.MethodPost, key, url.Values{"uploadId": {uploadID}}, body, map[string]string{"Content-Type": "application/xml"})
	return err
}

// AbortMultipartUpload cancels an upload.
func (c *Client) AbortMultipartUpload(ctx context.Context, key, uploadID string) error {
	_, err := c.Do(ctx, http.MethodDelete, key, url.Values{"uploadId": {uploadID}}, nil, nil)
	return err
}
