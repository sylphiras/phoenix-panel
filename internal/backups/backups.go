// Package backups mirrors Pterodactyl's backup services: InitiateBackupService
// and DeleteBackupService, for the Wings and S3 drivers.
package backups

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/s3"
	"github.com/sylphiras/phoenix-panel/internal/wings"
)

// Adapters.
const (
	AdapterWings = "wings"
	AdapterS3    = "s3"
)

// Service creates and deletes backups.
type Service struct {
	DB    *sqlx.DB
	Wings *wings.Client
	S3    *s3.Client
	// Default is backups.default (APP_BACKUP_DRIVER).
	Default string
	// ThrottleLimit and ThrottlePeriod are backups.throttles.
	ThrottleLimit  int
	ThrottlePeriod int
	Loc            *time.Location
}

func (s *Service) adapter() string {
	if s.Default == "" {
		return AdapterWings
	}
	return s.Default
}

func (s *Service) now() time.Time {
	if s.Loc != nil {
		return time.Now().In(s.Loc)
	}
	return time.Now()
}

// Key is the S3 object key of a backup.
func Key(serverUUID, backupUUID string) string {
	return fmt.Sprintf("%s/%s.tar.gz", serverUUID, backupUUID)
}

func (s *Service) node(ctx context.Context, srv *models.Server) (*models.Node, error) {
	var n models.Node
	return &n, s.DB.GetContext(ctx, &n, "SELECT * FROM nodes WHERE id = ?", srv.NodeID)
}

// NonFailedCount is BackupRepository::getNonFailedBackups()->count().
func (s *Service) NonFailedCount(ctx context.Context, serverID uint32) (int, error) {
	var n int
	err := s.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM backups WHERE server_id = ? AND deleted_at IS NULL AND (completed_at IS NULL OR is_successful = 1)", serverID)
	return n, err
}

// Options are the InitiateBackupService settings.
type Options struct {
	Name     *string
	Ignored  []string
	Locked   bool
	Override bool
}

// Initiate is InitiateBackupService::handle.
func (s *Service) Initiate(ctx context.Context, srv *models.Server, o Options) (*models.Backup, error) {
	if s.ThrottlePeriod > 0 {
		var recent []time.Time
		since := s.now().Add(-time.Duration(s.ThrottlePeriod) * time.Second)
		if err := s.DB.SelectContext(ctx, &recent, "SELECT created_at FROM backups WHERE server_id = ? AND (completed_at IS NULL OR is_successful = 1) AND created_at >= ? ORDER BY id", srv.ID, since); err != nil {
			return nil, err
		}
		if len(recent) >= s.ThrottleLimit {
			retry := int(recent[len(recent)-1].Add(time.Duration(s.ThrottlePeriod) * time.Second).Sub(time.Now()).Seconds())
			e := api.NewError(http.StatusTooManyRequests, "TooManyRequestsHttpException",
				fmt.Sprintf("Only %d backups may be generated within a %d second span of time.", s.ThrottleLimit, s.ThrottlePeriod))
			e.Headers = map[string]string{"Retry-After": strconv.Itoa(retry)}
			return nil, e
		}
	}
	count, err := s.NonFailedCount(ctx, srv.ID)
	if err != nil {
		return nil, err
	}
	tooMany := api.Display("TooManyBackupsException", fmt.Sprintf("Cannot create a new backup, this server has reached its limit of %d backups.", srv.BackupLimit))
	if srv.BackupLimit == 0 || count >= int(srv.BackupLimit) {
		if !o.Override || srv.BackupLimit <= 0 {
			return nil, tooMany
		}
		var oldest models.Backup
		err := s.DB.GetContext(ctx, &oldest, "SELECT * FROM backups WHERE server_id = ? AND deleted_at IS NULL AND (completed_at IS NULL OR is_successful = 1) AND is_locked = 0 ORDER BY created_at LIMIT 1", srv.ID)
		if err != nil {
			return nil, tooMany
		}
		if err := s.Delete(ctx, &oldest); err != nil {
			return nil, err
		}
	}

	name := ""
	if o.Name != nil {
		name = strings.TrimSpace(*o.Name)
	}
	now := s.now()
	if name == "" {
		name = "Backup at " + now.Format("2006-01-02 15:04:05")
	}
	ignored := []string{}
	for _, v := range o.Ignored {
		if len(v) > 0 {
			ignored = append(ignored, v)
		}
	}
	ignoredJSON, _ := json.Marshal(ignored)
	b := &models.Backup{ServerID: srv.ID, UUID: uuid.NewString(), Name: name, IgnoredFiles: string(ignoredJSON), Disk: s.adapter(), IsLocked: o.Locked, CreatedAt: &now, UpdatedAt: &now}
	n, err := s.node(ctx, srv)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	res, err := tx.ExecContext(ctx, "INSERT INTO backups (server_id, uuid, is_successful, is_locked, name, ignored_files, disk, checksum, bytes, created_at, updated_at) VALUES (?, ?, 0, ?, ?, ?, ?, NULL, 0, ?, ?)",
		b.ServerID, b.UUID, b.IsLocked, b.Name, b.IgnoredFiles, b.Disk, now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	b.ID = uint64(id)
	if err := s.Wings.Backup(ctx, n, srv.UUID, s.adapter(), b.UUID, strings.Join(ignored, "\n")); err != nil {
		return nil, err
	}
	return b, tx.Commit()
}

// Delete is DeleteBackupService::handle.
func (s *Service) Delete(ctx context.Context, b *models.Backup) error {
	if b.IsLocked && b.IsSuccessful && b.CompletedAt != nil {
		return api.Display("BackupLockedException", "Cannot delete a backup that is marked as locked.")
	}
	var srv models.Server
	if err := s.DB.GetContext(ctx, &srv, "SELECT * FROM servers WHERE id = ?", b.ServerID); err != nil {
		return err
	}
	if b.Disk == AdapterS3 {
		tx, err := s.DB.BeginTxx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback() //nolint:errcheck
		if _, err := tx.ExecContext(ctx, "UPDATE backups SET deleted_at = ?, updated_at = ? WHERE id = ?", s.now(), s.now(), b.ID); err != nil {
			return err
		}
		if s.S3 == nil {
			return fmt.Errorf("the S3 backup driver is not configured")
		}
		if err := s.S3.DeleteObject(ctx, Key(srv.UUID, b.UUID)); err != nil {
			return err
		}
		return tx.Commit()
	}
	n, err := s.node(ctx, &srv)
	if err != nil {
		return err
	}
	if err := s.Wings.DeleteBackup(ctx, n, srv.UUID, b.UUID); err != nil && wings.StatusOf(err) != http.StatusNotFound {
		return err
	}
	_, err = s.DB.ExecContext(ctx, "UPDATE backups SET deleted_at = ?, updated_at = ? WHERE id = ?", s.now(), s.now(), b.ID)
	return err
}

// Adapter is the configured default adapter (BackupManager::adapter()).
func (s *Service) Adapter() string { return s.adapter() }
