package remote

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/sylphiras/phoenix-panel/internal/activity"
	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/backups"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
	"github.com/sylphiras/phoenix-panel/internal/s3"
)

const defaultMaxPartSize = 5 * 1024 * 1024 * 1024

// backupWithServer loads a (non-deleted) backup by UUID and its server.
func (h *Handler) backupWithServer(ctx context.Context, uuid string) (*models.Backup, *models.Server, error) {
	var b models.Backup
	err := h.DB.GetContext(ctx, &b, "SELECT * FROM backups WHERE uuid = ? AND deleted_at IS NULL LIMIT 1", uuid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, api.ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	var s models.Server
	if err := h.DB.GetContext(ctx, &s, "SELECT * FROM servers WHERE id = ?", b.ServerID); err != nil {
		return nil, nil, err
	}
	return &b, &s, nil
}

func (h *Handler) s3Client() *s3.Client {
	if h.Backups == nil || h.Backups.Adapter() != backups.AdapterS3 {
		return nil
	}
	return h.Backups.S3
}

// backupUpload is BackupRemoteUploadController: presigned part URLs for a
// multipart upload to S3.
func (h *Handler) backupUpload(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	var size int64
	if v, ok := r.URL.Query()["size"]; ok {
		size = phpIntval(v[len(v)-1])
	}
	if size == 0 {
		return api.BadRequest(`A non-empty "size" query parameter must be provided.`)
	}
	b, s, err := h.backupWithServer(ctx, chi.URLParam(r, "backup"))
	if err != nil {
		return err
	}
	if s.NodeID != node(r).ID {
		return errNodeForbidden
	}
	if b.CompletedAt != nil {
		return api.Conflict("This backup is already in a completed state.")
	}
	client := h.s3Client()
	if client == nil {
		return api.BadRequest("The configured backup adapter is not an S3 compatible adapter.")
	}
	key := backups.Key(s.UUID, b.UUID)
	uploadID, err := client.CreateMultipartUpload(ctx, key, "application/x-gzip")
	if err != nil {
		return err
	}
	partSize := h.Cfg.BackupMaxPartSize
	if partSize <= 0 {
		partSize = defaultMaxPartSize
	}
	lifespan := time.Duration(h.Cfg.BackupPresignMinutes) * time.Minute
	parts := []string{}
	count := int(math.Ceil(float64(size) / float64(partSize)))
	for i := 0; i < count; i++ {
		parts = append(parts, client.PresignUploadPart(key, uploadID, i+1, lifespan))
	}
	if _, err := h.DB.ExecContext(ctx, "UPDATE backups SET upload_id = ?, updated_at = ? WHERE id = ?", uploadID, time.Now().UTC(), b.ID); err != nil {
		return err
	}
	out := orderedmap.New()
	out.Set("parts", parts)
	out.Set("part_size", partSize)
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

// backupStatus is BackupStatusController::index.
func (h *Handler) backupStatus(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := h.validator().Validate(ctx, in, api.Rules{
		{Field: "successful", Rules: "required|boolean"},
		{Field: "checksum", Rules: "nullable|string|required_if:successful,true"},
		{Field: "checksum_type", Rules: "nullable|string|required_if:successful,true"},
		{Field: "size", Rules: "nullable|numeric|required_if:successful,true"},
		{Field: "parts", Rules: "nullable|array"},
		{Field: "parts.*.etag", Rules: "required|string"},
		{Field: "parts.*.part_number", Rules: "required|numeric"},
	}); err != nil {
		return err
	}
	b, s, err := h.backupWithServer(ctx, chi.URLParam(r, "backup"))
	if err != nil {
		return err
	}
	if s.NodeID != node(r).ID {
		return api.NewError(http.StatusForbidden, "HttpForbiddenException", "Requesting node does not have permission to access this server.")
	}
	if b.IsSuccessful {
		return api.BadRequest("Cannot update the status of a backup that is already marked as completed.")
	}
	successful := inputBoolean(in["successful"])
	event := "server:backup.fail"
	if successful {
		event = "server:backup.complete"
	}
	entry := activity.FromRequest(r, event).Subject(models.MorphBackup, b.ID).Subject(models.MorphServer, uint64(s.ID)).Property("name", b.Name)

	locked := b.IsLocked && successful
	var checksum *string
	var bytes any = 0
	if successful {
		cs := phpConcat(in["checksum_type"]) + ":" + phpConcat(in["checksum"])
		checksum = &cs
		bytes = in["size"]
	}
	tx, err := h.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx, "UPDATE backups SET is_successful = ?, is_locked = ?, checksum = ?, bytes = ?, completed_at = ?, updated_at = ? WHERE id = ?",
		successful, locked, checksum, sqlNumber(bytes), now, now, b.ID); err != nil {
		return err
	}
	if client := h.s3Client(); client != nil {
		if err := h.completeMultipartUpload(ctx, client, s, b, successful, in["parts"]); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := h.Activity.Log(ctx, entry); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}

// phpConcat converts a value for string concatenation.
func phpConcat(v any) string {
	s, err := phpStringify(v)
	if err != nil {
		return "Array"
	}
	return s
}

// sqlNumber passes a validated numeric value to MySQL.
func sqlNumber(v any) any {
	switch t := v.(type) {
	case nil:
		return nil
	case string:
		return t
	case int:
		return t
	}
	s, _ := phpStringify(v)
	return s
}

func (h *Handler) completeMultipartUpload(ctx context.Context, client *s3.Client, s *models.Server, b *models.Backup, successful bool, rawParts any) error {
	if b.UploadID == nil || *b.UploadID == "" || *b.UploadID == "0" {
		if !successful {
			return nil
		}
		return api.Display("DisplayException", "Cannot complete backup request: no upload_id present on model.")
	}
	key := backups.Key(s.UUID, b.UUID)
	if !successful {
		return client.AbortMultipartUpload(ctx, key, *b.UploadID)
	}
	var parts []s3.Part
	if rawParts == nil {
		list, err := client.ListParts(ctx, key, *b.UploadID)
		if err != nil {
			return err
		}
		parts = list
	} else {
		list, _ := toList(rawParts)
		for _, p := range list {
			m, _ := p.(map[string]any)
			etag, _ := m["etag"].(string)
			num, err := strconv.ParseInt(phpConcat(m["part_number"]), 10, 64)
			if err != nil {
				return fmt.Errorf("invalid part number %v", m["part_number"])
			}
			parts = append(parts, s3.Part{ETag: etag, PartNumber: num})
		}
	}
	return client.CompleteMultipartUpload(ctx, key, *b.UploadID, parts)
}

// backupRestore is BackupStatusController::restore.
func (h *Handler) backupRestore(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	b, s, err := h.backupWithServer(ctx, chi.URLParam(r, "backup"))
	if err != nil {
		return err
	}
	if s.NodeID != node(r).ID {
		return errNodeForbidden
	}
	if _, err := h.DB.ExecContext(ctx, "UPDATE servers SET status = NULL, updated_at = ? WHERE id = ? AND status IS NOT NULL", time.Now().UTC(), s.ID); err != nil {
		return err
	}
	// "server.backup.restore-failed" (with a period) is Pterodactyl's spelling.
	event := "server.backup.restore-failed"
	if inputBoolean(in["successful"]) {
		event = "server:backup.restore-complete"
	}
	e := activity.FromRequest(r, event).Subject(models.MorphBackup, b.ID).Subject(models.MorphServer, uint64(s.ID)).Property("name", b.Name)
	if err := h.Activity.Log(ctx, e); err != nil {
		return err
	}
	api.NoContent(w)
	return nil
}
