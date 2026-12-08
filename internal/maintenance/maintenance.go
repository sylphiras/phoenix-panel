// Package maintenance runs the housekeeping jobs Pterodactyl schedules in
// its console Kernel: marking orphaned backups as failed and pruning old
// activity logs.
package maintenance

import (
	"context"
	"log/slog"
	"time"

	"github.com/jmoiron/sqlx"
)

// PruneOrphanedBackups is p:maintenance:prune-backups: backups that never
// completed and are older than ageMinutes are marked as failed, so they stop
// counting as "in progress". It returns the number of backups changed.
func PruneOrphanedBackups(ctx context.Context, db *sqlx.DB, ageMinutes int, now time.Time) (int64, error) {
	if ageMinutes <= 0 {
		return 0, nil
	}
	res, err := db.ExecContext(ctx, "UPDATE backups SET is_successful = 0, completed_at = ?, updated_at = ? WHERE completed_at IS NULL AND created_at <= ?",
		now, now, now.Add(-time.Duration(ageMinutes)*time.Minute))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PruneActivity is model:prune for ActivityLog: entries older than days are
// deleted along with their subjects.
func PruneActivity(ctx context.Context, db *sqlx.DB, days int, now time.Time) (int64, error) {
	if days <= 0 {
		return 0, nil
	}
	cutoff := now.AddDate(0, 0, -days)
	if _, err := db.ExecContext(ctx, "DELETE activity_log_subjects FROM activity_log_subjects INNER JOIN activity_logs ON activity_logs.id = activity_log_subjects.activity_log_id WHERE activity_logs.timestamp <= ?", cutoff); err != nil {
		return 0, err
	}
	res, err := db.ExecContext(ctx, "DELETE FROM activity_logs WHERE timestamp <= ?", cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Loop runs the jobs on Pterodactyl's schedule (backups every 30 minutes,
// activity daily) until ctx ends.
func Loop(ctx context.Context, db *sqlx.DB, log *slog.Logger, backupAge, activityDays int) {
	backups := time.NewTicker(30 * time.Minute)
	defer backups.Stop()
	activity := time.NewTicker(24 * time.Hour)
	defer activity.Stop()
	runBackups := func() {
		if n, err := PruneOrphanedBackups(ctx, db, backupAge, time.Now()); err != nil && ctx.Err() == nil {
			log.Warn("pruning orphaned backups failed", "error", err)
		} else if n > 0 {
			log.Info("marked orphaned backups as failed", "count", n, "older_than_minutes", backupAge)
		}
	}
	runActivity := func() {
		if n, err := PruneActivity(ctx, db, activityDays, time.Now()); err != nil && ctx.Err() == nil {
			log.Warn("pruning activity logs failed", "error", err)
		} else if n > 0 {
			log.Info("pruned old activity logs", "count", n, "older_than_days", activityDays)
		}
	}
	runBackups()
	runActivity()
	for {
		select {
		case <-ctx.Done():
			return
		case <-backups.C:
			runBackups()
		case <-activity.C:
			runActivity()
		}
	}
}
