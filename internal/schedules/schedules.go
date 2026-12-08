// Package schedules runs server schedules like Pterodactyl's
// ProcessScheduleService, RunTaskJob and the p:schedule:process command.
package schedules

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/cron"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/wings"
)

// BackupStarter is InitiateBackupService::handle($server, null, true) with
// ignored files.
type BackupStarter func(ctx context.Context, s *models.Server, ignored []string) error

// Runner processes schedules.
type Runner struct {
	DB     *sqlx.DB
	Wings  *wings.Client
	Log    *slog.Logger
	Loc    *time.Location
	Backup BackupStarter
}

func (r *Runner) loc() *time.Location {
	if r.Loc == nil {
		return time.UTC
	}
	return r.Loc
}

// NextRun is Utilities::getScheduleNextRunDate (and
// Schedule::getNextRunDate) evaluated in the app timezone.
func NextRun(minute, hour, dayOfMonth, month, dayOfWeek string, loc *time.Location) (time.Time, error) {
	if loc == nil {
		loc = time.UTC
	}
	return cron.Next(minute, hour, dayOfMonth, month, dayOfWeek, time.Now().In(loc))
}

func isDaemonError(err error) bool {
	var ae *api.Error
	return errors.As(err, &ae) && ae.Code == "DaemonConnectionException"
}

func (r *Runner) server(ctx context.Context, id uint32) (*models.Server, *models.Node, error) {
	var s models.Server
	if err := r.DB.GetContext(ctx, &s, "SELECT * FROM servers WHERE id = ?", id); err != nil {
		return nil, nil, err
	}
	var n models.Node
	if err := r.DB.GetContext(ctx, &n, "SELECT * FROM nodes WHERE id = ?", s.NodeID); err != nil {
		return nil, nil, err
	}
	return &s, &n, nil
}

// Process is ProcessScheduleService::handle. With now set the first task
// runs before Process returns and its error is returned; later tasks run
// in the background after their time offsets.
func (r *Runner) Process(ctx context.Context, sch *models.Schedule, now bool) error {
	var task models.Task
	if err := r.DB.GetContext(ctx, &task, "SELECT * FROM tasks WHERE schedule_id = ? ORDER BY sequence_id LIMIT 1", sch.ID); err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}
		return api.Display("DisplayException", "Cannot process schedule for task execution: no tasks are registered.")
	}
	next, err := NextRun(sch.CronMinute, sch.CronHour, sch.CronDayOfMonth, sch.CronMonth, sch.CronDayOfWeek, r.loc())
	if err != nil {
		return err
	}
	tx, err := r.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	nowTS := time.Now()
	if _, err := tx.ExecContext(ctx, "UPDATE schedules SET is_processing = 1, next_run_at = ?, updated_at = ? WHERE id = ?", next, nowTS, sch.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE tasks SET is_queued = 1, updated_at = ? WHERE id = ?", nowTS, task.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	if sch.OnlyWhenOnline {
		s, n, err := r.server(ctx, sch.ServerID)
		if err != nil {
			r.failed(context.WithoutCancel(ctx), &task)
			return nil
		}
		details, err := r.Wings.ServerDetails(ctx, n, s.UUID)
		state := "offline"
		if err == nil {
			if st, ok := details["state"].(string); ok {
				state = st
			}
		}
		if err != nil || slices.Contains([]string{"offline", "stopping"}, state) {
			r.failed(context.WithoutCancel(ctx), &task)
			return nil
		}
	}
	if !now {
		r.dispatch(task, false)
		return nil
	}
	if err := r.runTask(ctx, &task, true); err != nil {
		r.failed(context.WithoutCancel(ctx), &task)
		return err
	}
	return nil
}

// dispatch queues a RunTaskJob after the task's time offset.
func (r *Runner) dispatch(task models.Task, manual bool) {
	go func() {
		if task.TimeOffset > 0 {
			time.Sleep(time.Duration(task.TimeOffset) * time.Second)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := r.runTask(ctx, &task, manual); err != nil {
			r.Log.Warn("schedule task failed", "task", task.ID, "error", err)
			r.failed(ctx, &task)
		}
	}()
}

// runTask is RunTaskJob::handle.
func (r *Runner) runTask(ctx context.Context, task *models.Task, manual bool) error {
	var sch models.Schedule
	if err := r.DB.GetContext(ctx, &sch, "SELECT * FROM schedules WHERE id = ?", task.ScheduleID); err != nil {
		return err
	}
	if !sch.IsActive && !manual {
		r.failed(ctx, task)
		return nil
	}
	s, n, err := r.server(ctx, sch.ServerID)
	if err != nil {
		return err
	}
	if s.Status != nil {
		r.failed(ctx, task)
		return nil
	}
	switch task.Action {
	case "power":
		err = r.Wings.Power(ctx, n, s.UUID, task.Payload)
	case "command":
		err = r.Wings.Commands(ctx, n, s.UUID, []string{task.Payload})
	case "backup":
		if r.Backup == nil {
			err = errors.New("backups are not available")
		} else {
			err = r.Backup(ctx, s, strings.Split(task.Payload, "\n"))
		}
	default:
		err = errors.New("Invalid task action provided: " + task.Action)
	}
	if err != nil && !(task.ContinueOnFailure && isDaemonError(err)) {
		return err
	}
	r.markNotQueued(ctx, task)
	var next models.Task
	err = r.DB.GetContext(ctx, &next, "SELECT * FROM tasks WHERE schedule_id = ? AND sequence_id > ? ORDER BY sequence_id ASC LIMIT 1", task.ScheduleID, task.SequenceID)
	if err != nil {
		r.markComplete(ctx, task.ScheduleID)
		return nil
	}
	if _, err := r.DB.ExecContext(ctx, "UPDATE tasks SET is_queued = 1, updated_at = ? WHERE id = ?", time.Now(), next.ID); err != nil {
		return err
	}
	r.dispatch(next, manual)
	return nil
}

// failed is RunTaskJob::failed.
func (r *Runner) failed(ctx context.Context, task *models.Task) {
	r.markNotQueued(ctx, task)
	r.markComplete(ctx, task.ScheduleID)
}

func (r *Runner) markNotQueued(ctx context.Context, task *models.Task) {
	if _, err := r.DB.ExecContext(ctx, "UPDATE tasks SET is_queued = 0, updated_at = ? WHERE id = ?", time.Now(), task.ID); err != nil {
		r.Log.Warn("updating task failed", "task", task.ID, "error", err)
	}
}

func (r *Runner) markComplete(ctx context.Context, scheduleID uint32) {
	now := time.Now().In(r.loc())
	if _, err := r.DB.ExecContext(ctx, "UPDATE schedules SET is_processing = 0, last_run_at = ?, updated_at = ? WHERE id = ?", now, now, scheduleID); err != nil {
		r.Log.Warn("updating schedule failed", "schedule", scheduleID, "error", err)
	}
}

// ProcessRunnable is p:schedule:process: start every active, idle schedule
// that is due on a server without a special status.
func (r *Runner) ProcessRunnable(ctx context.Context) {
	var due []models.Schedule
	err := r.DB.SelectContext(ctx, &due, `SELECT schedules.* FROM schedules
		WHERE EXISTS (SELECT 1 FROM servers WHERE servers.id = schedules.server_id AND servers.status IS NULL)
		AND is_active = 1 AND is_processing = 0 AND next_run_at <= ?`, time.Now().In(r.loc()))
	if err != nil {
		if ctx.Err() == nil {
			r.Log.Warn("loading due schedules failed", "error", err)
		}
		return
	}
	for i := range due {
		var n int
		if err := r.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM tasks WHERE schedule_id = ?", due[i].ID); err != nil || n == 0 {
			continue
		}
		if err := r.Process(ctx, &due[i], false); err != nil {
			r.Log.Error("processing schedule failed", "schedule_id", due[i].ID, "error", err)
		}
	}
}

// Loop runs ProcessRunnable every minute, like the Laravel scheduler.
func (r *Runner) Loop(ctx context.Context) {
	for {
		now := time.Now()
		wait := now.Truncate(time.Minute).Add(time.Minute).Sub(now)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		r.ProcessRunnable(ctx)
	}
}
