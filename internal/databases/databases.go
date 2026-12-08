// Package databases manages the MySQL databases created for servers on
// database hosts, like Pterodactyl's DatabaseManagementService and
// DatabasePasswordService.
package databases

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/crypto/hash"
	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

// Manager creates, deletes and rotates server databases.
type Manager struct {
	DB  *sqlx.DB
	Enc *laravel.Encrypter
	// Enabled mirrors pterodactyl.client_features.databases.enabled.
	Enabled bool
	// AllowRandom mirrors pterodactyl.client_features.databases.allow_random.
	AllowRandom bool
}

var nameRe = regexp.MustCompile(`^(s[\d]+_)(.*)$`)

// UniqueName is DatabaseManagementService::generateUniqueDatabaseName.
func UniqueName(name string, serverID uint32) string {
	prefix := fmt.Sprintf("s%d_", serverID)
	max := 48 - len(prefix)
	if len(name) > max {
		name = name[:max]
	}
	return prefix + name
}

// RandomPassword is Utilities::randomStringWithSpecialCharacters.
func RandomPassword(n int) string {
	b := []byte(hash.RandomString(n))
	specials := []byte{'!', '@', '=', '.', '+', '^'}
	count := 2 + randInt(5)
	for i := 0; i < count; i++ {
		b[randInt(n)] = specials[randInt(len(specials))]
	}
	return string(b)
}

func randInt(n int) int {
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		panic(err)
	}
	return int(v.Int64())
}

// hostConn opens a connection to a database host as its admin user.
func (m *Manager) hostConn(ctx context.Context, hostID uint32) (*sqlx.DB, error) {
	var h models.DatabaseHost
	if err := m.DB.GetContext(ctx, &h, "SELECT * FROM database_hosts WHERE id = ?", hostID); err != nil {
		return nil, err
	}
	pw := ""
	if h.Password != "" {
		p, err := m.Enc.DecryptString(h.Password)
		if err != nil {
			return nil, fmt.Errorf("decrypting database host password: %w", err)
		}
		pw = p
	}
	c := mysql.NewConfig()
	c.User, c.Passwd, c.Net, c.Addr = h.Username, pw, "tcp", fmt.Sprintf("%s:%d", h.Host, h.Port)
	c.Timeout = 5 * time.Second
	c.InterpolateParams = true
	db, err := sqlx.Open("mysql", c.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func ident(s string) string { return "`" + strings.ReplaceAll(s, "`", "``") + "`" }

func account(user, remote string) string { return ident(user) + "@" + ident(remote) }

func escape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\x00", `\0`, "\n", `\n`, "\r", `\r`, "\x1a", `\Z`)
	return "'" + r.Replace(s) + "'"
}

func grantable(ctx context.Context, conn *sqlx.DB, database string) string {
	var row struct {
		Name  string `db:"Variable_name"`
		Value string `db:"Value"`
	}
	err := conn.GetContext(ctx, &row, `SHOW GLOBAL VARIABLES LIKE 'partial\_revokes'`)
	if err == nil && row.Value == "ON" {
		return database
	}
	return strings.NewReplacer(`\`, `\\`, `_`, `\_`, `%`, `\%`).Replace(database)
}

func createUser(ctx context.Context, conn *sqlx.DB, d *models.Database, password string) error {
	stmt := fmt.Sprintf("CREATE USER %s IDENTIFIED BY %s", account(d.Username, d.Remote), escape(password))
	if d.MaxConnections != nil && *d.MaxConnections != 0 {
		stmt += fmt.Sprintf(" WITH MAX_USER_CONNECTIONS %d", *d.MaxConnections)
	}
	if _, err := conn.ExecContext(ctx, stmt); err != nil {
		return err
	}
	_, err := conn.ExecContext(ctx, fmt.Sprintf(
		"GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, DROP, ALTER, REFERENCES, INDEX, LOCK TABLES, CREATE ROUTINE, ALTER ROUTINE, EXECUTE, CREATE TEMPORARY TABLES, CREATE VIEW, SHOW VIEW, EVENT, TRIGGER ON %s.* TO %s",
		ident(grantable(ctx, conn, d.Database)), account(d.Username, d.Remote)))
	return err
}

// Create mirrors DatabaseManagementService::create. name must already be
// prefixed with s{server}_.
func (m *Manager) Create(ctx context.Context, s *models.Server, hostID uint32, name, remote string, checkLimit bool) (*models.Database, error) {
	if !m.Enabled {
		return nil, errors.New("Client database creation is not enabled in this Panel.")
	}
	if checkLimit && s.DatabaseLimit != nil {
		var n int
		if err := m.DB.GetContext(ctx, &n, "SELECT COUNT(*) FROM `databases` WHERE server_id = ?", s.ID); err != nil {
			return nil, err
		}
		if n >= int(*s.DatabaseLimit) {
			return nil, api.Display("TooManyDatabasesException", "Operation aborted: creating a new database would put this server over the defined limit.")
		}
	}
	if name == "" || !nameRe.MatchString(name) {
		return nil, errors.New(`the database name must be prefixed with "s{server_id}_"`)
	}
	var exists int
	if err := m.DB.GetContext(ctx, &exists, "SELECT COUNT(*) FROM `databases` WHERE server_id = ? AND `database` = ?", s.ID, name); err != nil {
		return nil, err
	}
	if exists > 0 {
		return nil, api.Display("DuplicateDatabaseNameException", "A database with that name already exists for this server.")
	}
	password := RandomPassword(24)
	encrypted, err := m.Enc.EncryptString(password)
	if err != nil {
		return nil, err
	}
	d := &models.Database{
		ServerID: s.ID, DatabaseHostID: hostID, Database: name, Remote: remote,
		Username: fmt.Sprintf("u%d_%s", s.ID, hash.RandomString(10)), Password: encrypted,
	}

	conn, err := m.hostConn(ctx, hostID)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	tx, err := m.DB.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	now := time.Now()
	res, err := tx.ExecContext(ctx, "INSERT INTO `databases` (server_id, database_host_id, `database`, username, remote, password, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		d.ServerID, d.DatabaseHostID, d.Database, d.Username, d.Remote, d.Password, now, now)
	if err != nil {
		return nil, err
	}
	cleanup := func() {
		_, _ = conn.ExecContext(ctx, "DROP DATABASE IF EXISTS "+ident(d.Database))
		_, _ = conn.ExecContext(ctx, "DROP USER IF EXISTS "+account(d.Username, d.Remote))
		_, _ = conn.ExecContext(ctx, "FLUSH PRIVILEGES")
	}
	if _, err := conn.ExecContext(ctx, "CREATE DATABASE IF NOT EXISTS "+ident(d.Database)); err != nil {
		cleanup()
		return nil, err
	}
	if err := createUser(ctx, conn, d, password); err != nil {
		cleanup()
		return nil, err
	}
	if _, err := conn.ExecContext(ctx, "FLUSH PRIVILEGES"); err != nil {
		cleanup()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		cleanup()
		return nil, err
	}
	id, _ := res.LastInsertId()
	var out models.Database
	if err := m.DB.GetContext(ctx, &out, "SELECT * FROM `databases` WHERE id = ?", id); err != nil {
		return nil, err
	}
	// Pterodactyl returns the freshly created model, which has no
	// max_connections attribute until it is reloaded.
	out.MaxConnections = nil
	return &out, nil
}

// Delete mirrors DatabaseManagementService::delete.
func (m *Manager) Delete(ctx context.Context, d *models.Database) error {
	conn, err := m.hostConn(ctx, d.DatabaseHostID)
	if err != nil {
		return err
	}
	defer conn.Close()
	for _, stmt := range []string{"DROP DATABASE IF EXISTS " + ident(d.Database), "DROP USER IF EXISTS " + account(d.Username, d.Remote), "FLUSH PRIVILEGES"} {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	_, err = m.DB.ExecContext(ctx, "DELETE FROM `databases` WHERE id = ?", d.ID)
	return err
}

// RotatePassword mirrors DatabasePasswordService and returns the new password.
func (m *Manager) RotatePassword(ctx context.Context, d *models.Database) (string, error) {
	password := RandomPassword(24)
	encrypted, err := m.Enc.EncryptString(password)
	if err != nil {
		return "", err
	}
	conn, err := m.hostConn(ctx, d.DatabaseHostID)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	tx, err := m.DB.BeginTxx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback() //nolint:errcheck
	var locked uint32
	if err := tx.GetContext(ctx, &locked, "SELECT id FROM `databases` WHERE id = ? FOR UPDATE", d.ID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", api.ErrNotFound
		}
		return "", err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE `databases` SET password = ?, updated_at = ? WHERE id = ?", encrypted, time.Now(), d.ID); err != nil {
		return "", err
	}
	if _, err := conn.ExecContext(ctx, "DROP USER IF EXISTS "+account(d.Username, d.Remote)); err != nil {
		return "", err
	}
	if err := createUser(ctx, conn, d, password); err != nil {
		return "", err
	}
	if _, err := conn.ExecContext(ctx, "FLUSH PRIVILEGES"); err != nil {
		return "", err
	}
	return password, tx.Commit()
}

// Deploy mirrors DeployServerDatabaseService (client-created databases):
// prefer a host linked to the server's node, else a random host if allowed.
func (m *Manager) Deploy(ctx context.Context, s *models.Server, name, remote string) (*models.Database, error) {
	var hosts []models.DatabaseHost
	if err := m.DB.SelectContext(ctx, &hosts, "SELECT * FROM database_hosts"); err != nil {
		return nil, err
	}
	noHost := api.Display("NoSuitableDatabaseHostException", "No database host was found that meets the requirements for this server.")
	if len(hosts) == 0 {
		return nil, noHost
	}
	var nodeHosts []models.DatabaseHost
	for _, h := range hosts {
		if h.NodeID != nil && *h.NodeID == s.NodeID {
			nodeHosts = append(nodeHosts, h)
		}
	}
	if len(nodeHosts) == 0 && !m.AllowRandom {
		return nil, noHost
	}
	pool := nodeHosts
	if len(pool) == 0 {
		pool = hosts
	}
	host := pool[randInt(len(pool))]
	return m.Create(ctx, s, host.ID, UniqueName(name, s.ID), remote, true)
}
