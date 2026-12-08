package client

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/backups"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
	"github.com/sylphiras/phoenix-panel/internal/wings"
)

func (h *Handler) backupService() *backups.Service {
	if h.Backups != nil {
		return h.Backups
	}
	return &backups.Service{DB: h.DB, Wings: h.Wings, Default: h.Cfg.BackupDriver, ThrottleLimit: h.Cfg.BackupThrottleLimit, ThrottlePeriod: h.Cfg.BackupThrottlePeriod, Loc: h.location()}
}

// backupItem is the client BackupTransformer.
func backupItem(b *models.Backup) api.Item {
	attrs := orderedmap.New()
	attrs.Set("uuid", b.UUID)
	attrs.Set("is_successful", b.IsSuccessful)
	attrs.Set("is_locked", b.IsLocked)
	attrs.Set("name", b.Name)
	ignored := json.RawMessage(b.IgnoredFiles)
	if len(ignored) == 0 || !json.Valid(ignored) {
		ignored = json.RawMessage("null")
	}
	attrs.Set("ignored_files", ignored)
	attrs.Set("checksum", b.Checksum)
	attrs.Set("bytes", b.Bytes)
	attrs.Set("created_at", api.AtomLocal(b.CreatedAt))
	attrs.Set("completed_at", api.AtomLocal(b.CompletedAt))
	return api.NewItem("backup", attrs)
}

// backupPerPage is min($request->query('per_page') ?? 20, 50) as given to
// paginate().
func backupPerPage(raw string, present bool) int {
	if !present {
		return 20
	}
	if !isNumericString(raw) {
		return 50
	}
	f, _ := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	n := int(f)
	if f > 50 {
		n = 50
	}
	if n <= 0 {
		return 15
	}
	return n
}

func isNumericString(s string) bool {
	_, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err == nil && strings.TrimSpace(s) != ""
}

func (h *Handler) listBackups(w http.ResponseWriter, r *http.Request) error {
	if !srv(r).can(user(r), PermBackupRead) {
		return api.ErrUnauthorized
	}
	ctx := r.Context()
	sc := srv(r)
	q := r.URL.Query()
	_, present := q["per_page"]
	perPage := backupPerPage(q.Get("per_page"), present)
	page, err := strconv.Atoi(q.Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	var total int
	if err := h.DB.GetContext(ctx, &total, "SELECT COUNT(*) FROM backups WHERE server_id = ? AND deleted_at IS NULL", sc.Server.ID); err != nil {
		return err
	}
	var rows []models.Backup
	if err := h.DB.SelectContext(ctx, &rows, "SELECT * FROM backups WHERE server_id = ? AND deleted_at IS NULL ORDER BY id LIMIT ? OFFSET ?", sc.Server.ID, perPage, (page-1)*perPage); err != nil {
		return err
	}
	count, err := h.backupService().NonFailedCount(ctx, sc.Server.ID)
	if err != nil {
		return err
	}
	list := api.List{}
	for i := range rows {
		list.Data = append(list.Data, backupItem(&rows[i]))
	}
	list.Meta = api.Pagination(r, total, len(rows), page, perPage)
	list.Meta["backup_count"] = count
	api.WriteJSON(w, http.StatusOK, list)
	return nil
}

func (h *Handler) storeBackup(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermBackupCreate); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := h.validator().Validate(r.Context(), in, api.Rules{
		{Field: "name", Rules: "nullable|string|max:191"},
		{Field: "is_locked", Rules: "nullable|boolean"},
		{Field: "ignored", Rules: "nullable|string"},
	}); err != nil {
		return err
	}
	sc := srv(r)
	opts := backups.Options{Ignored: strings.Split(in.String("ignored"), "\n")}
	if v, ok := in["name"].(string); ok {
		opts.Name = &v
	}
	locked := inputBoolean(in["is_locked"])
	if sc.can(user(r), PermBackupDelete) {
		opts.Locked = locked
	}
	b, err := h.backupService().Initiate(r.Context(), sc.Server, opts)
	if err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:backup.start").Subject(models.MorphBackup, b.ID).Property("name", b.Name).Property("locked", locked))
	api.WriteJSON(w, http.StatusOK, backupItem(b))
	return nil
}

func (h *Handler) viewBackup(w http.ResponseWriter, r *http.Request) error {
	if !srv(r).can(user(r), PermBackupRead) {
		return api.ErrUnauthorized
	}
	api.WriteJSON(w, http.StatusOK, backupItem(srv(r).Backup))
	return nil
}

func (h *Handler) toggleBackupLock(w http.ResponseWriter, r *http.Request) error {
	sc := srv(r)
	if !sc.can(user(r), PermBackupDelete) {
		return api.ErrUnauthorized
	}
	b := sc.Backup
	event := "server:backup.lock"
	if b.IsLocked {
		event = "server:backup.unlock"
	}
	now := time.Now()
	if _, err := h.DB.ExecContext(r.Context(), "UPDATE backups SET is_locked = ?, updated_at = ? WHERE id = ?", !b.IsLocked, now, b.ID); err != nil {
		return err
	}
	b.IsLocked = !b.IsLocked
	h.log(r, serverEvent(r, event).Subject(models.MorphBackup, b.ID).Property("name", b.Name))
	api.WriteJSON(w, http.StatusOK, backupItem(b))
	return nil
}

func (h *Handler) deleteBackup(w http.ResponseWriter, r *http.Request) error {
	sc := srv(r)
	if !sc.can(user(r), PermBackupDelete) {
		return api.ErrUnauthorized
	}
	b := sc.Backup
	if err := h.backupService().Delete(r.Context(), b); err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:backup.delete").Subject(models.MorphBackup, b.ID).Property("name", b.Name).Property("failed", !b.IsSuccessful))
	api.NoContent(w)
	return nil
}

// backupDownloadURL is DownloadLinkService::handle.
func (h *Handler) backupDownloadURL(ctx context.Context, b *models.Backup, u *models.User, sc *serverCtx) (string, error) {
	if b.Disk == backups.AdapterS3 {
		svc := h.backupService()
		if svc.S3 == nil {
			return "", api.NewError(http.StatusInternalServerError, "InvalidArgumentException", "An unexpected error was encountered while processing this request, please try again.")
		}
		return svc.S3.Presign(http.MethodGet, backups.Key(sc.Server.UUID, b.UUID), nil, 5*time.Minute), nil
	}
	token, err := h.nodeJWT(sc.Node, jwtOptions{
		Expires: time.Now().Add(15 * time.Minute), User: u, IdentifiedBy: strconv.FormatUint(uint64(u.ID), 10) + sc.Server.UUID,
		Claims: [][2]any{{"backup_uuid", b.UUID}, {"server_uuid", sc.Server.UUID}}, Scope: "backup-download",
	})
	if err != nil {
		return "", err
	}
	return wings.BaseURL(sc.Node) + "/download/backup?token=" + token, nil
}

func (h *Handler) downloadBackup(w http.ResponseWriter, r *http.Request) error {
	sc := srv(r)
	if !sc.can(user(r), PermBackupDownload) {
		return api.ErrUnauthorized
	}
	b := sc.Backup
	if b.Disk != backups.AdapterS3 && b.Disk != backups.AdapterWings {
		return api.NewError(http.StatusBadRequest, "BadRequestHttpException", "The backup requested references an unknown disk driver type and cannot be downloaded.")
	}
	u, err := h.backupDownloadURL(r.Context(), b, user(r), sc)
	if err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:backup.download").Subject(models.MorphBackup, b.ID).Property("name", b.Name))
	api.WriteJSON(w, http.StatusOK, struct {
		Object     string            `json:"object"`
		Attributes map[string]string `json:"attributes"`
	}{"signed_url", map[string]string{"url": u}})
	return nil
}

func (h *Handler) restoreBackup(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermBackupRestore); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := h.validator().Validate(r.Context(), in, api.Rules{{Field: "truncate", Rules: "required|boolean"}}); err != nil {
		return err
	}
	sc := srv(r)
	b := sc.Backup
	if sc.Server.Status != nil {
		return api.NewError(http.StatusBadRequest, "BadRequestHttpException", "This server is not currently in a state that allows for a backup to be restored.")
	}
	if !b.IsSuccessful || b.CompletedAt == nil {
		return api.NewError(http.StatusBadRequest, "BadRequestHttpException", "This backup cannot be restored at this time: not completed or failed.")
	}
	ctx := r.Context()
	url := ""
	if b.Disk == backups.AdapterS3 {
		if url, err = h.backupDownloadURL(ctx, b, user(r), sc); err != nil {
			return err
		}
	}
	tx, err := h.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.ExecContext(ctx, "UPDATE servers SET status = ?, updated_at = ? WHERE id = ?", models.ServerStatusRestoringBackup, time.Now(), sc.Server.ID); err != nil {
		return err
	}
	if err := h.Wings.RestoreBackup(ctx, sc.Node, sc.Server.UUID, b.UUID, b.Disk, url, phpBool(in["truncate"])); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:backup.restore").Subject(models.MorphBackup, b.ID).Property("name", b.Name).Property("truncate", in["truncate"]))
	api.NoContent(w)
	return nil
}
