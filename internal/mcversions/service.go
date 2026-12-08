package mcversions

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/backups"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/orderedmap"
	"github.com/sylphiras/phoenix-panel/internal/settings"
	"github.com/sylphiras/phoenix-panel/internal/wings"
)

// Setting keys.
const (
	KeyEnabled    = "phoenix:versions:enabled"
	KeyCatalogURL = "phoenix:versions:catalog_url"
)

func init() {
	settings.RegisterDefaults(map[string]string{
		KeyEnabled:    "true",
		KeyCatalogURL: "",
	})
}

// Change statuses.
const (
	StatusBackup     = "backup"
	StatusInstalling = "installing"
	StatusDone       = "done"
	StatusFailed     = "failed"
)

// staleAfter is how long a switch may run before it is treated as
// interrupted (the panel restarted while it ran).
const staleAfter = time.Hour

// Change is a row of phoenix_version_changes.
type Change struct {
	ID         uint64     `db:"id" json:"id"`
	ServerID   uint32     `db:"server_id" json:"-"`
	UserID     *uint32    `db:"user_id" json:"-"`
	Username   *string    `db:"username" json:"user"`
	Loader     string     `db:"loader" json:"loader"`
	Version    string     `db:"version" json:"version"`
	BuildID    *uint64    `db:"build_id" json:"build_id"`
	BuildName  string     `db:"build_name" json:"build"`
	Java       *int       `db:"java" json:"java"`
	Image      *string    `db:"image" json:"image"`
	BackupUUID *string    `db:"backup_uuid" json:"backup_uuid"`
	Status     string     `db:"status" json:"status"`
	Error      *string    `db:"error" json:"error"`
	CreatedAt  *time.Time `db:"created_at" json:"created_at"`
	UpdatedAt  *time.Time `db:"updated_at" json:"updated_at"`
	FinishedAt *time.Time `db:"finished_at" json:"finished_at"`
}

// Running reports whether the switch is still in progress.
func (c *Change) Running() bool {
	if c.Status != StatusBackup && c.Status != StatusInstalling {
		return false
	}
	return c.UpdatedAt == nil || time.Since(*c.UpdatedAt) < staleAfter
}

// Service starts and runs version switches.
type Service struct {
	DB       *sqlx.DB
	Wings    *wings.Client
	Backups  *backups.Service
	Settings *settings.Store
	Catalog  *Catalog
	Log      *slog.Logger

	// PollInterval is how often a running backup is checked.
	PollInterval time.Duration
	// BackupTimeout is how long to wait for the backup.
	BackupTimeout time.Duration

	wg sync.WaitGroup
}

// Wait blocks until every switch started by this Service has finished.
func (s *Service) Wait() { s.wg.Wait() }

// Enabled reports whether admins allow version switching.
func (s *Service) Enabled(ctx context.Context) bool { return s.Settings.Bool(ctx, KeyEnabled) }

func display(msg string, args ...any) error {
	return api.Display("DisplayException", fmt.Sprintf(msg, args...))
}

// JarFile returns the server's SERVER_JARFILE, or an error saying why the
// server cannot switch versions.
func (s *Service) JarFile(ctx context.Context, srv *models.Server) (string, error) {
	var v struct {
		Default string         `db:"default_value"`
		Value   sql.NullString `db:"variable_value"`
	}
	err := s.DB.GetContext(ctx, &v, `SELECT egg_variables.default_value, server_variables.variable_value
		FROM egg_variables LEFT JOIN server_variables ON server_variables.variable_id = egg_variables.id AND server_variables.server_id = ?
		WHERE egg_variables.egg_id = ? AND egg_variables.env_variable = 'SERVER_JARFILE' LIMIT 1`, srv.ID, srv.EggID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", display("This server's egg has no SERVER_JARFILE variable, so its Minecraft version cannot be switched here.")
	}
	if err != nil {
		return "", err
	}
	jar := v.Default
	if v.Value.Valid && strings.TrimSpace(v.Value.String) != "" {
		jar = v.Value.String
	}
	clean, err := CleanJarFile(jar)
	if err != nil {
		return "", display("This server's jar file name (SERVER_JARFILE) is not a plain path inside the server folder.")
	}
	return clean, nil
}

const changeColumns = `phoenix_version_changes.*, users.username`
const changeFrom = ` FROM phoenix_version_changes LEFT JOIN users ON users.id = phoenix_version_changes.user_id`

// History returns the latest switches of a server, newest first.
func (s *Service) History(ctx context.Context, serverID uint32, limit int) ([]Change, error) {
	out := []Change{}
	err := s.DB.SelectContext(ctx, &out, "SELECT "+changeColumns+changeFrom+" WHERE server_id = ? ORDER BY phoenix_version_changes.id DESC LIMIT ?", serverID, limit)
	return out, err
}

// Current returns the last successful switch, or nil.
func (s *Service) Current(ctx context.Context, serverID uint32) (*Change, error) {
	var c Change
	err := s.DB.GetContext(ctx, &c, "SELECT "+changeColumns+changeFrom+" WHERE server_id = ? AND status = ? ORDER BY phoenix_version_changes.id DESC LIMIT 1", serverID, StatusDone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &c, err
}

// Get returns one switch of a server.
func (s *Service) Get(ctx context.Context, serverID uint32, id uint64) (*Change, error) {
	var c Change
	err := s.DB.GetContext(ctx, &c, "SELECT "+changeColumns+changeFrom+" WHERE server_id = ? AND phoenix_version_changes.id = ?", serverID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, api.ErrNotFound
	}
	if err == nil && (c.Status == StatusBackup || c.Status == StatusInstalling) && !c.Running() {
		c.Status = StatusFailed
		msg := "The switch was interrupted."
		c.Error = &msg
	}
	return &c, err
}

// Request is a switch a user asked for.
type Request struct {
	Loader  string
	Version string
	// BuildID picks a build; 0 means the newest.
	BuildID uint64
	// Backup takes a backup before any file changes.
	Backup bool
	// ChangeImage allows switching the Docker image to the Java the
	// version needs (the user may change the image).
	ChangeImage bool
	UserID      uint32
}

// Started is the answer to Start.
type Started struct {
	Change *Change `json:"change"`
	// JavaWarning is set when the version needs a newer Java than the
	// server's image and the egg offers none.
	JavaWarning *string `json:"java_warning"`
}

func (s *Service) images(ctx context.Context, eggID uint32) ([]Image, error) {
	var raw models.JSON
	if err := s.DB.GetContext(ctx, &raw, "SELECT docker_images FROM eggs WHERE id = ?", eggID); err != nil {
		return nil, err
	}
	var out []Image
	if len(raw) == 0 {
		return out, nil
	}
	decoded, err := orderedmap.Decode(raw)
	if err != nil {
		return nil, err
	}
	switch d := decoded.(type) {
	case *orderedmap.Map:
		for _, k := range d.Keys() {
			v, _ := d.Get(k)
			out = append(out, Image{Label: k, Image: fmt.Sprint(v)})
		}
	case []any:
		for _, v := range d {
			out = append(out, Image{Label: fmt.Sprint(v), Image: fmt.Sprint(v)})
		}
	}
	return out, nil
}

// Resolve finds the build a request asks for.
func (s *Service) Resolve(ctx context.Context, loader Loader, version string, buildID uint64) (*Version, *Build, error) {
	v, err := s.Catalog.Version(ctx, loader.ID, version)
	if errors.Is(err, api.ErrNotFound) {
		return nil, nil, display("%s has no Minecraft version %s.", loader.Name, version)
	}
	if err != nil {
		return nil, nil, err
	}
	if buildID == 0 || buildID == v.Latest.ID {
		return v, &v.Latest, nil
	}
	builds, err := s.Catalog.Builds(ctx, loader.ID, version)
	if err != nil {
		return nil, nil, err
	}
	for i := range builds {
		if builds[i].ID == buildID {
			return v, &builds[i], nil
		}
	}
	return nil, nil, display("That build of %s %s no longer exists.", loader.Name, version)
}

// Start checks a request, takes the backup if asked and runs the switch
// in the background. The server must be stopped.
func (s *Service) Start(ctx context.Context, srv *models.Server, node *models.Node, req Request) (*Started, error) {
	if !s.Enabled(ctx) {
		return nil, api.Forbidden("Switching Minecraft versions is turned off on this panel.")
	}
	loader, ok := LoaderByID(req.Loader)
	if !ok {
		return nil, display("Unknown server type %q.", req.Loader)
	}
	jar, err := s.JarFile(ctx, srv)
	if err != nil {
		return nil, err
	}
	version, build, err := s.Resolve(ctx, loader, req.Version, req.BuildID)
	if err != nil {
		return nil, err
	}
	plan, err := Plan(*build, loader, jar)
	if err != nil {
		s.Log.Warn("refusing a version build", "loader", loader.ID, "version", version.ID, "build", build.ID, "error", err)
		return nil, display("This build cannot be installed automatically. Please pick another one.")
	}

	history, err := s.History(ctx, srv.ID, 1)
	if err != nil {
		return nil, err
	}
	if len(history) > 0 && history[0].Running() {
		return nil, api.Conflict("A version switch is already running for this server.")
	}
	details, err := s.Wings.ServerDetails(ctx, node, srv.UUID)
	if err != nil {
		return nil, err
	}
	if state, _ := details["state"].(string); state != "" && state != "offline" {
		return nil, display("Stop the server before switching its version.")
	}

	out := &Started{}
	var image *string
	images, err := s.images(ctx, srv.EggID)
	if err != nil {
		return nil, err
	}
	pick, fits := PickImage(images, srv.Image, version.Java)
	adminImage := true
	for _, i := range images {
		if i.Image == srv.Image {
			adminImage = false
		}
	}
	switch {
	case !fits:
		w := fmt.Sprintf("Minecraft %s needs Java %d, and this server's egg has no image for it. The server keeps its current image and may not start.", version.ID, version.Java)
		out.JavaWarning = &w
	case pick != "" && (adminImage || !req.ChangeImage):
		w := fmt.Sprintf("Minecraft %s needs Java %d. Change the Docker image on the Startup page if the server does not start.", version.ID, version.Java)
		out.JavaWarning = &w
	case pick != "":
		image = &pick
	}

	status := StatusInstalling
	var backupUUID *string
	if req.Backup {
		name := fmt.Sprintf("Before switching to %s %s", loader.Name, version.ID)
		b, err := s.Backups.Initiate(ctx, srv, backups.Options{Name: &name})
		if err != nil {
			return nil, err
		}
		backupUUID = &b.UUID
		status = StatusBackup
	}

	now := time.Now().UTC()
	var java *int
	if version.Java > 0 {
		java = &version.Java
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO phoenix_version_changes (server_id, user_id, loader, version, build_id, build_name, java, image, backup_uuid, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		srv.ID, nullUser(req.UserID), loader.ID, version.ID, build.ID, build.Name, java, image, backupUUID, status, now, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	srvCopy, nodeCopy := *srv, *node
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.run(uint64(id), &srvCopy, &nodeCopy, plan, backupUUID, image)
	}()
	out.Change, err = s.Get(ctx, srv.ID, uint64(id))
	return out, err
}

func nullUser(id uint32) any {
	if id == 0 {
		return nil
	}
	return id
}

func (s *Service) setStatus(ctx context.Context, id uint64, status string, failure error) {
	now := time.Now().UTC()
	var msg any
	var finished any
	if failure != nil {
		m := failure.Error()
		var ae *api.Error
		if errors.As(failure, &ae) {
			m = ae.Detail
		}
		if len(m) > 500 {
			m = m[:500]
		}
		msg = m
	}
	if status == StatusDone || status == StatusFailed {
		finished = now
	}
	if _, err := s.DB.ExecContext(ctx, "UPDATE phoenix_version_changes SET status = ?, error = ?, updated_at = ?, finished_at = ? WHERE id = ?", status, msg, now, finished, id); err != nil {
		s.Log.Error("saving a version switch failed", "id", id, "error", err)
	}
}

func (s *Service) run(id uint64, srv *models.Server, node *models.Node, plan []Action, backupUUID *string, image *string) {
	ctx, cancel := context.WithTimeout(context.Background(), staleAfter)
	defer cancel()
	if backupUUID != nil {
		if err := s.waitForBackup(ctx, *backupUUID); err != nil {
			s.Log.Warn("version switch stopped: backup failed", "server", srv.UUID, "error", err)
			s.setStatus(ctx, id, StatusFailed, err)
			return
		}
		s.setStatus(ctx, id, StatusInstalling, nil)
	}
	if err := s.apply(ctx, srv, node, plan); err != nil {
		s.Log.Warn("version switch failed", "server", srv.UUID, "error", err)
		s.setStatus(ctx, id, StatusFailed, err)
		return
	}
	if image != nil {
		// Only when nobody changed the image in the meantime.
		if _, err := s.DB.ExecContext(ctx, "UPDATE servers SET image = ?, updated_at = ? WHERE id = ? AND image = ?", *image, time.Now().UTC(), srv.ID, srv.Image); err != nil {
			s.setStatus(ctx, id, StatusFailed, err)
			return
		}
	}
	s.setStatus(ctx, id, StatusDone, nil)
}

func (s *Service) waitForBackup(ctx context.Context, backupUUID string) error {
	poll := s.PollInterval
	if poll <= 0 {
		poll = 3 * time.Second
	}
	limit := s.BackupTimeout
	if limit <= 0 {
		limit = 30 * time.Minute
	}
	deadline := time.Now().Add(limit)
	for {
		var b models.Backup
		err := s.DB.GetContext(ctx, &b, "SELECT * FROM backups WHERE uuid = ?", backupUUID)
		if err != nil {
			return err
		}
		if b.CompletedAt != nil {
			if !b.IsSuccessful {
				return errors.New("The backup failed, so no files were changed.")
			}
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("The backup did not finish in time, so no files were changed.")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}

// apply runs the plan through Wings.
func (s *Service) apply(ctx context.Context, srv *models.Server, node *models.Node, plan []Action) error {
	for _, a := range plan {
		root := a.Root
		var err error
		switch a.Kind {
		case ActPull:
			err = s.Wings.PullFileWait(ctx, node, srv.UUID, a.URL, root, a.File)
		case ActDecompress:
			err = s.Wings.DecompressFile(ctx, node, srv.UUID, &root, a.File)
		case ActDelete:
			err = s.Wings.DeleteFiles(ctx, node, srv.UUID, &root, []string{a.File})
		case ActRename:
			err = s.Wings.RenameFiles(ctx, node, srv.UUID, &root, []map[string]string{{"from": a.File, "to": a.To}})
		}
		if err != nil && !a.Optional {
			return err
		}
		if err != nil && wings.StatusOf(err) != http.StatusNotFound && wings.StatusOf(err) != 0 {
			s.Log.Debug("optional version switch step failed", "kind", a.Kind, "file", a.File, "error", err)
		}
	}
	return nil
}
