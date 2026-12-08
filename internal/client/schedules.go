package client

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
	"github.com/sylphiras/phoenix-panel/internal/schedules"
)

func (h *Handler) location() *time.Location {
	if h.Cfg.Timezone != "" {
		if loc, err := time.LoadLocation(h.Cfg.Timezone); err == nil {
			return loc
		}
	}
	return time.UTC
}

func (h *Handler) scheduleRunner() *schedules.Runner {
	if h.Schedules != nil {
		return h.Schedules
	}
	return &schedules.Runner{DB: h.DB, Wings: h.Wings, Log: h.Log, Loc: h.location()}
}

func taskItem(t *models.Task) api.Item {
	attrs := orderedmap.New()
	attrs.Set("id", t.ID)
	attrs.Set("sequence_id", t.SequenceID)
	attrs.Set("action", t.Action)
	attrs.Set("payload", t.Payload)
	attrs.Set("time_offset", t.TimeOffset)
	attrs.Set("is_queued", t.IsQueued)
	attrs.Set("continue_on_failure", t.ContinueOnFailure)
	attrs.Set("created_at", api.AtomLocal(t.CreatedAt))
	attrs.Set("updated_at", api.AtomLocal(t.UpdatedAt))
	return api.NewItem("schedule_task", attrs)
}

// scheduleItem is the client ScheduleTransformer, which always includes
// the tasks.
func (h *Handler) scheduleItem(ctx context.Context, s *models.Schedule) (api.Item, error) {
	cron := orderedmap.New()
	cron.Set("day_of_week", s.CronDayOfWeek)
	cron.Set("day_of_month", s.CronDayOfMonth)
	cron.Set("month", s.CronMonth)
	cron.Set("hour", s.CronHour)
	cron.Set("minute", s.CronMinute)
	attrs := orderedmap.New()
	attrs.Set("id", s.ID)
	attrs.Set("name", s.Name)
	attrs.Set("cron", cron)
	attrs.Set("is_active", s.IsActive)
	attrs.Set("is_processing", s.IsProcessing)
	attrs.Set("only_when_online", s.OnlyWhenOnline)
	attrs.Set("last_run_at", api.AtomLocal(s.LastRunAt))
	attrs.Set("next_run_at", api.AtomLocal(s.NextRunAt))
	attrs.Set("created_at", api.AtomLocal(s.CreatedAt))
	attrs.Set("updated_at", api.AtomLocal(s.UpdatedAt))
	it := api.NewItem("server_schedule", attrs)
	var tasks []models.Task
	if err := h.DB.SelectContext(ctx, &tasks, "SELECT * FROM tasks WHERE schedule_id = ?", s.ID); err != nil {
		return it, err
	}
	list := api.List{Data: []api.Item{}}
	for i := range tasks {
		list.Data = append(list.Data, taskItem(&tasks[i]))
	}
	it.With("tasks", list)
	return it, nil
}

func (h *Handler) writeSchedule(w http.ResponseWriter, r *http.Request, id uint32) error {
	var s models.Schedule
	if err := h.DB.GetContext(r.Context(), &s, "SELECT * FROM schedules WHERE id = ?", id); err != nil {
		return err
	}
	it, err := h.scheduleItem(r.Context(), &s)
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, it)
	return nil
}

func (h *Handler) listSchedules(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermScheduleRead); err != nil {
		return err
	}
	var list []models.Schedule
	if err := h.DB.SelectContext(r.Context(), &list, "SELECT * FROM schedules WHERE server_id = ?", srv(r).Server.ID); err != nil {
		return err
	}
	out := api.List{}
	for i := range list {
		it, err := h.scheduleItem(r.Context(), &list[i])
		if err != nil {
			return err
		}
		out.Data = append(out.Data, it)
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (h *Handler) viewSchedule(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermScheduleRead); err != nil {
		return err
	}
	return h.writeSchedule(w, r, srv(r).Schedule.ID)
}

var scheduleRules = api.Rules{
	{Field: "name", Rules: "required|string|max:191"},
	{Field: "is_active", Rules: "filled|boolean"},
	{Field: "minute", Rules: "required|string"},
	{Field: "hour", Rules: "required|string"},
	{Field: "day_of_month", Rules: "required|string"},
	{Field: "day_of_week", Rules: "required|string"},
}

var typeError = api.NewError(http.StatusInternalServerError, "TypeError", "An unexpected error was encountered while processing this request, please try again.")

// coerceString coerces a value passed to a non-strict string parameter.
func coerceString(v any) (string, bool) {
	if n, ok := v.(json.Number); ok {
		v = numberFloat(n)
	}
	switch t := v.(type) {
	case string:
		return t, true
	case bool:
		if t {
			return "1", true
		}
		return "", true
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1e15 {
			return strconv.FormatInt(int64(t), 10), true
		}
		return strconv.FormatFloat(t, 'G', 14, 64), true
	}
	return "", false
}

// scheduleModelCheck is the Schedule model's own validation on save: the
// request never validates "month", so a non-string month only fails here.
func scheduleModelCheck(in api.Input, id string) error {
	if _, ok := in["month"].(string); ok {
		return nil
	}
	return api.NewError(http.StatusInternalServerError, "DataValidationException",
		`Could not save Pterodactyl\Models\Schedule[`+id+`]: failed to validate data: {"cron_month":["The cron month must be a string."]}`)
}

// nextRunAt is ScheduleController::getNextRunAt.
func (h *Handler) nextRunAt(in api.Input) (time.Time, error) {
	var parts [5]string
	for i, k := range []string{"minute", "hour", "day_of_month", "month", "day_of_week"} {
		s, ok := coerceString(in[k])
		if !ok {
			return time.Time{}, typeError
		}
		parts[i] = s
	}
	t, err := schedules.NextRun(parts[0], parts[1], parts[2], parts[3], parts[4], h.location())
	if err != nil {
		return time.Time{}, api.Display("DisplayException", "The cron data provided does not evaluate to a valid expression.")
	}
	return t, nil
}

func numberFloat(n json.Number) float64 {
	f, _ := n.Float64()
	return f
}

func phpBool(v any) bool {
	if n, ok := v.(json.Number); ok {
		v = numberFloat(n)
	}
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case float64:
		return t != 0
	case string:
		return t != "" && t != "0"
	}
	return true
}

func (h *Handler) storeSchedule(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermScheduleCreate); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := h.validator().Validate(r.Context(), in, scheduleRules); err != nil {
		return err
	}
	next, err := h.nextRunAt(in)
	if err != nil {
		return err
	}
	if err := scheduleModelCheck(in, ""); err != nil {
		return err
	}
	sc := srv(r)
	now := time.Now()
	res, err := h.DB.ExecContext(r.Context(), `INSERT INTO schedules (server_id, name, cron_day_of_week, cron_month, cron_day_of_month, cron_hour, cron_minute, is_active, is_processing, only_when_online, next_run_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, ?, ?)`, sc.Server.ID, in.String("name"), in.String("day_of_week"), in.String("month"),
		in.String("day_of_month"), in.String("hour"), in.String("minute"), phpBool(in["is_active"]), phpBool(in["only_when_online"]), next, now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	h.log(r, serverEvent(r, "server:schedule.create").Subject(models.MorphSchedule, uint64(id)).Property("name", in.String("name")))
	return h.writeSchedule(w, r, uint32(id))
}

func (h *Handler) updateSchedule(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermScheduleUpdate); err != nil {
		return err
	}
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	if err := h.validator().Validate(r.Context(), in, scheduleRules); err != nil {
		return err
	}
	next, err := h.nextRunAt(in)
	if err != nil {
		return err
	}
	s := srv(r).Schedule
	if err := scheduleModelCheck(in, strconv.FormatUint(uint64(s.ID), 10)); err != nil {
		return err
	}
	active := phpBool(in["is_active"])
	q := "UPDATE schedules SET name = ?, cron_day_of_week = ?, cron_month = ?, cron_day_of_month = ?, cron_hour = ?, cron_minute = ?, is_active = ?, only_when_online = ?, next_run_at = ?, updated_at = ?"
	if s.IsActive != active {
		q += ", is_processing = 0"
	}
	if _, err := h.DB.ExecContext(r.Context(), q+" WHERE id = ?", in.String("name"), in.String("day_of_week"), in.String("month"),
		in.String("day_of_month"), in.String("hour"), in.String("minute"), active, phpBool(in["only_when_online"]), next, time.Now(), s.ID); err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:schedule.update").Subject(models.MorphSchedule, uint64(s.ID)).Property("name", s.Name).Property("active", active))
	return h.writeSchedule(w, r, s.ID)
}

func (h *Handler) executeSchedule(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermScheduleUpdate); err != nil {
		return err
	}
	s := srv(r).Schedule
	if err := h.scheduleRunner().Process(r.Context(), s, true); err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:schedule.execute").Subject(models.MorphSchedule, uint64(s.ID)).Property("name", s.Name))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write([]byte("[]"))
	return nil
}

func (h *Handler) deleteSchedule(w http.ResponseWriter, r *http.Request) error {
	if err := authorize(r, PermScheduleDelete); err != nil {
		return err
	}
	s := srv(r).Schedule
	if _, err := h.DB.ExecContext(r.Context(), "DELETE FROM tasks WHERE schedule_id = ?", s.ID); err != nil {
		return err
	}
	if _, err := h.DB.ExecContext(r.Context(), "DELETE FROM schedules WHERE id = ?", s.ID); err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:schedule.delete").Subject(models.MorphSchedule, uint64(s.ID)).Property("name", s.Name))
	api.NoContent(w)
	return nil
}

// taskPermission is Task::permissionForAction.
func taskPermission(action string, payload any) string {
	switch action {
	case "command":
		return PermControlConsole
	case "backup":
		return PermBackupCreate
	case "power":
		p, _ := coerceString(payload)
		switch strings.TrimSpace(p) {
		case "start":
			return PermControlStart
		case "stop", "kill":
			return PermControlStop
		case "restart":
			return PermControlRestart
		}
	}
	return ""
}

// validateTask is StoreTaskRequest's authorize() and rules().
func (h *Handler) validateTask(r *http.Request) (api.Input, error) {
	in, err := api.ReadInput(r)
	if err != nil {
		return nil, err
	}
	if err := authorize(r, PermScheduleUpdate); err != nil {
		return nil, err
	}
	action, _ := coerceString(in["action"])
	if p := taskPermission(action, in["payload"]); p != "" && !srv(r).can(user(r), p) {
		return nil, api.ErrUnauthorized
	}
	payloadRules := "required_unless:action,backup|string|nullable"
	if in["action"] == "power" {
		payloadRules += "|in:start,stop,restart,kill"
	}
	if err := h.validator().Validate(r.Context(), in, api.Rules{
		{Field: "action", Rules: "required|in:command,power,backup"},
		{Field: "payload", Rules: payloadRules},
		{Field: "time_offset", Rules: "required|numeric|min:0|max:900"},
		{Field: "sequence_id", Rules: "sometimes|required|numeric|min:1"},
		{Field: "continue_on_failure", Rules: "sometimes|required|boolean"},
	}); err != nil {
		return nil, err
	}
	return in, nil
}

// phpIntval is intval() of an input value.
func phpIntval(v any) int {
	if n, ok := v.(json.Number); ok {
		v = numberFloat(n)
	}
	switch t := v.(type) {
	case float64:
		return int(t)
	case bool:
		if t {
			return 1
		}
		return 0
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err == nil {
			return int(f)
		}
		n := 0
		fmt.Sscanf(strings.TrimSpace(t), "%d", &n) //nolint:errcheck
		return n
	}
	return 0
}

// inputBoolean is Request::boolean().
func inputBoolean(v any) bool {
	if n, ok := v.(json.Number); ok {
		v = numberFloat(n)
	}
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t == 1
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "1", "true", "on", "yes":
			return true
		}
	}
	return false
}

func (h *Handler) perScheduleTaskLimit() int {
	if h.Cfg.PerScheduleTaskLimit > 0 {
		return h.Cfg.PerScheduleTaskLimit
	}
	return 10
}

func (h *Handler) storeTask(w http.ResponseWriter, r *http.Request) error {
	in, err := h.validateTask(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	sc := srv(r)
	limit := h.perScheduleTaskLimit()
	var count int
	if err := h.DB.GetContext(ctx, &count, "SELECT COUNT(*) FROM tasks WHERE schedule_id = ?", sc.Schedule.ID); err != nil {
		return err
	}
	if count >= limit {
		return api.Display("ServiceLimitExceededException", fmt.Sprintf("Schedules may not have more than %d tasks associated with them. Creating this task would put this schedule over the limit.", limit))
	}
	if sc.Server.BackupLimit == 0 && in["action"] == "backup" {
		return api.NewError(http.StatusForbidden, "HttpForbiddenException", "A backup task cannot be created when the server's backup limit is set to 0.")
	}
	tx, err := h.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	var last int
	if err := tx.GetContext(ctx, &last, "SELECT COALESCE(MAX(sequence_id), 0) FROM tasks WHERE schedule_id = ?", sc.Schedule.ID); err != nil {
		return err
	}
	seq := last + 1
	req := seq
	if v, ok := in["sequence_id"]; ok {
		req = phpIntval(v)
	}
	if req < 1 {
		req = 1
	}
	if req < seq {
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET sequence_id = sequence_id + 1, updated_at = ? WHERE schedule_id = ? AND sequence_id >= ?", time.Now(), sc.Schedule.ID, req); err != nil {
			return err
		}
		seq = req
	}
	payload := ""
	if p, ok := coerceString(in["payload"]); ok {
		payload = p
	}
	now := time.Now()
	res, err := tx.ExecContext(ctx, "INSERT INTO tasks (schedule_id, sequence_id, action, payload, time_offset, is_queued, continue_on_failure, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?)",
		sc.Schedule.ID, seq, in.String("action"), payload, phpIntval(in["time_offset"]), inputBoolean(in["continue_on_failure"]), now, now)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	var task models.Task
	if err := h.DB.GetContext(ctx, &task, "SELECT * FROM tasks WHERE id = ?", id); err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:task.create").Subject(models.MorphSchedule, uint64(sc.Schedule.ID)).Subject(models.MorphTask, uint64(task.ID)).
		Property("name", sc.Schedule.Name).Property("action", task.Action).Property("payload", task.Payload))
	api.WriteJSON(w, http.StatusOK, taskItem(&task))
	return nil
}

func (h *Handler) updateTask(w http.ResponseWriter, r *http.Request) error {
	in, err := h.validateTask(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	sc := srv(r)
	task := sc.Task
	if sc.Server.BackupLimit == 0 && in["action"] == "backup" {
		return api.NewError(http.StatusForbidden, "HttpForbiddenException", "A backup task cannot be created when the server's backup limit is set to 0.")
	}
	tx, err := h.DB.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	seq := int(task.SequenceID)
	if v, ok := in["sequence_id"]; ok {
		seq = phpIntval(v)
	}
	if seq < 1 {
		seq = 1
	}
	now := time.Now()
	cur := int(task.SequenceID)
	if seq < cur {
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET sequence_id = sequence_id + 1, updated_at = ? WHERE schedule_id = ? AND sequence_id >= ? AND sequence_id < ?", now, sc.Schedule.ID, seq, cur); err != nil {
			return err
		}
	} else if seq > cur {
		if _, err := tx.ExecContext(ctx, "UPDATE tasks SET sequence_id = sequence_id - 1, updated_at = ? WHERE schedule_id = ? AND sequence_id > ? AND sequence_id <= ?", now, sc.Schedule.ID, cur, seq); err != nil {
			return err
		}
	}
	payload := ""
	if p, ok := coerceString(in["payload"]); ok {
		payload = p
	}
	if _, err := tx.ExecContext(ctx, "UPDATE tasks SET sequence_id = ?, action = ?, payload = ?, time_offset = ?, continue_on_failure = ?, updated_at = ? WHERE id = ?",
		seq, in.String("action"), payload, phpIntval(in["time_offset"]), inputBoolean(in["continue_on_failure"]), now, task.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// The activity log uses the task as it was before the update.
	h.log(r, serverEvent(r, "server:task.update").Subject(models.MorphSchedule, uint64(sc.Schedule.ID)).Subject(models.MorphTask, uint64(task.ID)).
		Property("name", sc.Schedule.Name).Property("action", task.Action).Property("payload", task.Payload))
	var fresh models.Task
	if err := h.DB.GetContext(ctx, &fresh, "SELECT * FROM tasks WHERE id = ?", task.ID); err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, taskItem(&fresh))
	return nil
}

func (h *Handler) deleteTask(w http.ResponseWriter, r *http.Request) error {
	sc := srv(r)
	if !sc.can(user(r), PermScheduleUpdate) {
		return api.NewError(http.StatusForbidden, "HttpForbiddenException", "You do not have permission to perform this action.")
	}
	ctx := r.Context()
	if _, err := h.DB.ExecContext(ctx, "UPDATE tasks SET sequence_id = sequence_id - 1, updated_at = ? WHERE schedule_id = ? AND sequence_id > ?", time.Now(), sc.Schedule.ID, sc.Task.SequenceID); err != nil {
		return err
	}
	if _, err := h.DB.ExecContext(ctx, "DELETE FROM tasks WHERE id = ?", sc.Task.ID); err != nil {
		return err
	}
	h.log(r, serverEvent(r, "server:task.delete").Subject(models.MorphSchedule, uint64(sc.Schedule.ID)).Subject(models.MorphTask, uint64(sc.Task.ID)).
		Property("name", sc.Schedule.Name))
	api.NoContent(w)
	return nil
}
