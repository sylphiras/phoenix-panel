package wings

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

func filesPath(serverUUID, action string) string {
	return "/api/servers/" + serverUUID + "/files/" + action
}

func orRoot(root *string) string {
	if root == nil {
		return "/"
	}
	return *root
}

// FileContents is GET files/contents. When maxSize > 0 and the file is
// larger, a FileSizeTooLargeException-style error is returned.
func (c *Client) FileContents(ctx context.Context, n *models.Node, serverUUID, path string, maxSize int64) ([]byte, error) {
	resp, body, err := c.Do(ctx, n, Request{Method: http.MethodGet, Path: filesPath(serverUUID, "contents"), Query: url.Values{"file": {path}}})
	if err != nil {
		return nil, err
	}
	length, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	if maxSize > 0 && length > maxSize {
		return nil, api.Display("FileSizeTooLargeException", "")
	}
	return body, nil
}

// WriteFile is POST files/write.
func (c *Client) WriteFile(ctx context.Context, n *models.Node, serverUUID, path string, content []byte) error {
	_, _, err := c.Do(ctx, n, Request{Method: http.MethodPost, Path: filesPath(serverUUID, "write"), Query: url.Values{"file": {path}}, Body: content})
	return err
}

// ListDirectory is GET files/list-directory.
func (c *Client) ListDirectory(ctx context.Context, n *models.Node, serverUUID, dir string) ([]map[string]any, error) {
	_, body, err := c.Do(ctx, n, Request{Method: http.MethodGet, Path: filesPath(serverUUID, "list-directory"), Query: url.Values{"directory": {dir}}})
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	return out, json.Unmarshal(body, &out)
}

// CreateDirectory is POST files/create-directory.
func (c *Client) CreateDirectory(ctx context.Context, n *models.Node, serverUUID, name, path string) error {
	return c.call(ctx, n, http.MethodPost, filesPath(serverUUID, "create-directory"), map[string]any{"name": name, "path": path})
}

// RenameFiles is PUT files/rename.
func (c *Client) RenameFiles(ctx context.Context, n *models.Node, serverUUID string, root *string, files any) error {
	return c.call(ctx, n, http.MethodPut, filesPath(serverUUID, "rename"), map[string]any{"root": orRoot(root), "files": files})
}

// CopyFile is POST files/copy.
func (c *Client) CopyFile(ctx context.Context, n *models.Node, serverUUID, location string) error {
	return c.call(ctx, n, http.MethodPost, filesPath(serverUUID, "copy"), map[string]any{"location": location})
}

// DeleteFiles is POST files/delete.
func (c *Client) DeleteFiles(ctx context.Context, n *models.Node, serverUUID string, root *string, files []string) error {
	return c.call(ctx, n, http.MethodPost, filesPath(serverUUID, "delete"), map[string]any{"root": orRoot(root), "files": files})
}

// CompressFiles is POST files/compress and returns the new file's stat.
func (c *Client) CompressFiles(ctx context.Context, n *models.Node, serverUUID string, root *string, files []string) (map[string]any, error) {
	_, body, err := c.Do(ctx, n, Request{Method: http.MethodPost, Path: filesPath(serverUUID, "compress"),
		JSON: map[string]any{"root": orRoot(root), "files": files}, Timeout: 15 * time.Minute})
	if err != nil {
		return nil, err
	}
	var out map[string]any
	return out, json.Unmarshal(body, &out)
}

// DecompressFile is POST files/decompress.
func (c *Client) DecompressFile(ctx context.Context, n *models.Node, serverUUID string, root *string, file string) error {
	_, _, err := c.Do(ctx, n, Request{Method: http.MethodPost, Path: filesPath(serverUUID, "decompress"),
		JSON: map[string]any{"root": orRoot(root), "file": file}, Timeout: 15 * time.Minute})
	return err
}

// ChmodFiles is POST files/chmod.
func (c *Client) ChmodFiles(ctx context.Context, n *models.Node, serverUUID string, root *string, files any) error {
	return c.call(ctx, n, http.MethodPost, filesPath(serverUUID, "chmod"), map[string]any{"root": orRoot(root), "files": files})
}

// PullFile is POST files/pull.
func (c *Client) PullFile(ctx context.Context, n *models.Node, serverUUID, fileURL string, dir *string, filename *string, useHeader, foreground *bool) error {
	payload := map[string]any{"url": fileURL, "root": orRoot(dir)}
	if filename != nil {
		payload["file_name"] = *filename
	}
	if useHeader != nil {
		payload["use_header"] = *useHeader
	}
	if foreground != nil {
		payload["foreground"] = *foreground
	}
	return c.call(ctx, n, http.MethodPost, filesPath(serverUUID, "pull"), payload)
}

// PullFileWait is POST files/pull in the foreground: Wings answers once the
// download is written, so the caller can run the next step. Downloads of
// large modded servers take a while, hence the long timeout.
func (c *Client) PullFileWait(ctx context.Context, n *models.Node, serverUUID, fileURL, dir, filename string) error {
	_, _, err := c.Do(ctx, n, Request{Method: http.MethodPost, Path: filesPath(serverUUID, "pull"), Timeout: 30 * time.Minute,
		JSON: map[string]any{"url": fileURL, "root": dir, "file_name": filename, "use_header": false, "foreground": true}})
	return err
}
