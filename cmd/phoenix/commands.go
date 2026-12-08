package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/mail"
	"os"
	"regexp"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jmoiron/sqlx"
	"gopkg.in/yaml.v3"

	"github.com/sylphiras/phoenix-panel/internal/config"
	"github.com/sylphiras/phoenix-panel/internal/crypto/hash"
	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/database"
	"github.com/sylphiras/phoenix-panel/internal/eggs"
	"github.com/sylphiras/phoenix-panel/internal/maintenance"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/nodes"
	"github.com/sylphiras/phoenix-panel/internal/users"
	"github.com/sylphiras/phoenix-panel/internal/version"
)

// command is a CLI command. Names follow Pterodactyl's Artisan commands
// (p:user:make is also accepted as user:make).
type command struct {
	name, help string
	run        func(ctx context.Context, g *globals, args []string) error
}

type globals struct {
	envFile string
	logFile string
	debug   bool
}

var commands = []command{
	{"key:generate", "create APP_KEY in the .env file", keyGenerate},
	{"environment:setup", "set the panel URL, timezone, listen address and egg author", environmentSetup},
	{"environment:database", "set the MySQL connection details", environmentDatabase},
	{"database:create", "create the panel's database and MySQL user (needs an admin account such as root)", databaseCreate},
	{"environment:mail", "set the e-mail driver and SMTP details", environmentMail},
	{"user:make", "create a user", userMake},
	{"user:password", "set a user's password, and optionally make them an administrator", userPassword},
	{"user:disable2fa", "turn off two-factor authentication for a user", userDisable2FA},
	{"user:delete", "delete a user who owns no servers", userDelete},
	{"location:make", "create a location", locationMake},
	{"location:delete", "delete a location without nodes", locationDelete},
	{"node:list", "list nodes", nodeList},
	{"node:make", "create a node", nodeMake},
	{"node:delete", "delete a node without servers", nodeDelete},
	{"node:configuration", "print a node's Wings configuration (--format yaml for config.yml)", nodeConfiguration},
	{"allocation:make", "add allocations (IP and ports) to a node", allocationMake},
	{"maintenance:prune-backups", "mark unfinished backups older than BACKUP_PRUNE_AGE minutes as failed", pruneBackups},
	{"maintenance:prune-activity", "delete activity logs older than APP_ACTIVITY_PRUNE_DAYS days", pruneActivity},
	{"db:seed", "add Pterodactyl's default nests and eggs, or update them to the bundled versions", dbSeed},
	{"demo:enable", "turn this panel into the public demo with a read-only demo account (official demo server only)", demoEnable},
	{"demo:check", "check this is the official demo server", demoCheck},
	{"demo:disable", "turn the public demo mode off", demoDisable},
	{"info", "show the panel's configuration", info},
}

func findCommand(name string) *command {
	name = strings.TrimPrefix(name, "p:")
	for i := range commands {
		if commands[i].name == name {
			return &commands[i]
		}
	}
	return nil
}

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	return fs
}

func loadConfig(g *globals) (*config.Config, error) { return config.Load(g.envFile) }

func openDB(ctx context.Context, g *globals) (*config.Config, *sqlx.DB, error) {
	cfg, err := loadConfig(g)
	if err != nil {
		return nil, nil, err
	}
	db, err := database.Open(ctx, cfg.DB)
	if err != nil {
		return nil, nil, fmt.Errorf("connecting to the database (run `phoenix environment:database`): %w", err)
	}
	return cfg, db, nil
}

// ---- Environment ----

func newAppKey() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "base64:" + base64.StdEncoding.EncodeToString(b)
}

func keyGenerate(_ context.Context, g *globals, args []string) error {
	fs := newFlags("key:generate")
	force := fs.Bool("force", false, "replace an existing key (encrypted data becomes unreadable)")
	show := fs.Bool("show", false, "print a key without changing the .env file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *show {
		fmt.Println(newAppKey())
		return nil
	}
	f, err := readEnvFile(g.envFile)
	if err != nil {
		return err
	}
	if v, ok := f.Get("APP_KEY"); ok && v != "" && !*force {
		return errors.New("APP_KEY is already set. Changing it makes node tokens, database passwords and 2FA secrets unreadable; use --force if you are sure")
	}
	f.Set("APP_KEY", newAppKey())
	if err := f.Save(); err != nil {
		return err
	}
	fmt.Println("Application key set in", g.envFile)
	return nil
}

func environmentSetup(_ context.Context, g *globals, args []string) error {
	fs := newFlags("environment:setup")
	author := fs.String("author", "", "e-mail address exported eggs are credited to (APP_SERVICE_AUTHOR)")
	url := fs.String("url", "", "the panel's URL, e.g. https://panel.example.com (APP_URL)")
	tz := fs.String("timezone", "", "timezone, e.g. Europe/Berlin (APP_TIMEZONE)")
	listen := fs.String("listen", "", "address Phoenix listens on, e.g. 127.0.0.1:8080 (PHOENIX_LISTEN)")
	noInteraction := fs.Bool("no-interaction", false, "never prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	f, err := readEnvFile(g.envFile)
	if err != nil {
		return err
	}
	p := newPrompter(*noInteraction)
	cur := func(k, def string) string {
		if v, ok := f.Get(k); ok && v != "" {
			return v
		}
		return def
	}
	a, err := p.ask("Egg Author Email", *author, cur("APP_SERVICE_AUTHOR", "unknown@unknown.com"))
	if err != nil {
		return err
	}
	if _, err := mail.ParseAddress(a); err != nil {
		return fmt.Errorf("%q is not a valid e-mail address", a)
	}
	u, err := p.ask("Application URL", *url, cur("APP_URL", "http://localhost"))
	if err != nil {
		return err
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return fmt.Errorf("the URL must start with http:// or https://")
	}
	zone, err := p.ask("Application Timezone", *tz, cur("APP_TIMEZONE", "UTC"))
	if err != nil {
		return err
	}
	if _, err := time.LoadLocation(zone); err != nil {
		return fmt.Errorf("unknown timezone %q", zone)
	}
	l, err := p.ask("Listen address", *listen, cur("PHOENIX_LISTEN", "127.0.0.1:8080"))
	if err != nil {
		return err
	}
	f.Set("APP_SERVICE_AUTHOR", a)
	f.Set("APP_URL", strings.TrimRight(u, "/"))
	f.Set("APP_TIMEZONE", zone)
	f.Set("PHOENIX_LISTEN", l)
	if v, _ := f.Get("APP_ENV"); v == "" {
		f.Set("APP_ENV", "production")
	}
	if v, _ := f.Get("APP_KEY"); v == "" {
		f.Set("APP_KEY", newAppKey())
		fmt.Println(" Generated a new APP_KEY.")
	}
	if strings.HasPrefix(u, "https://") {
		f.Set("SESSION_SECURE_COOKIE", "true")
	}
	if err := f.Save(); err != nil {
		return err
	}
	fmt.Println("Environment saved to", g.envFile)
	return nil
}

func environmentDatabase(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("environment:database")
	host := fs.String("host", "", "database host")
	port := fs.String("port", "", "database port")
	name := fs.String("database", "", "database name")
	user := fs.String("username", "", "database user")
	pass := fs.String("password", "", "database password")
	noInteraction := fs.Bool("no-interaction", false, "never prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	f, err := readEnvFile(g.envFile)
	if err != nil {
		return err
	}
	p := newPrompter(*noInteraction)
	cur := func(k, def string) string {
		if v, ok := f.Get(k); ok && v != "" {
			return v
		}
		return def
	}
	h, err := p.ask("Database Host", *host, cur("DB_HOST", "127.0.0.1"))
	if err != nil {
		return err
	}
	pt, err := p.ask("Database Port", *port, cur("DB_PORT", "3306"))
	if err != nil {
		return err
	}
	if _, err := strconv.Atoi(pt); err != nil {
		return fmt.Errorf("the port must be a number")
	}
	n, err := p.ask("Database Name", *name, cur("DB_DATABASE", "panel"))
	if err != nil {
		return err
	}
	u, err := p.ask("Database Username", *user, cur("DB_USERNAME", "pterodactyl"))
	if err != nil {
		return err
	}
	pw := *pass
	if pw == "" {
		pw = os.Getenv("PHOENIX_DB_PASSWORD")
	}
	if pw == "" {
		existing, _ := f.Get("DB_PASSWORD")
		if existing != "" && p.interactive && p.confirm("A password is already set. Keep it?", true) {
			pw = existing
		} else if pw, err = p.secret("Database Password", "", true); err != nil {
			return err
		}
	}
	c := mysql.NewConfig()
	c.User, c.Passwd, c.Net, c.Addr, c.DBName = u, pw, "tcp", h+":"+pt, n
	c.Timeout = 5 * time.Second
	db, err := sql.Open("mysql", c.FormatDSN())
	if err == nil {
		err = db.PingContext(ctx)
		db.Close()
	}
	if err != nil {
		return fmt.Errorf("could not connect to MySQL with these details, nothing was saved: %w", err)
	}
	f.Set("DB_CONNECTION", "mysql")
	f.Set("DB_HOST", h)
	f.Set("DB_PORT", pt)
	f.Set("DB_DATABASE", n)
	f.Set("DB_USERNAME", u)
	f.Set("DB_PASSWORD", pw)
	if err := f.Save(); err != nil {
		return err
	}
	fmt.Println("Connected. Database settings saved to", g.envFile)
	return nil
}

var sqlName = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

// databaseCreate creates the database and user Phoenix connects with, as an
// installer would with the mysql client. It needs no mysql client, which
// Windows installs usually do not have on the PATH.
func databaseCreate(ctx context.Context, _ *globals, args []string) error {
	fs := newFlags("database:create")
	host := fs.String("host", "127.0.0.1", "database server host")
	port := fs.Int("port", 3306, "database server port")
	adminUser := fs.String("admin-user", "root", "account allowed to create databases and users")
	adminPass := fs.String("admin-password", "", "its password (or set PHOENIX_DB_ADMIN_PASSWORD)")
	name := fs.String("database", "panel", "database to create")
	user := fs.String("username", "pterodactyl", "user to create (or update)")
	pass := fs.String("password", "", "the user's password (or set PHOENIX_DB_PASSWORD)")
	userHost := fs.String("user-host", "127.0.0.1", `host the user connects from ("%" for any)`)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *adminPass == "" {
		*adminPass = os.Getenv("PHOENIX_DB_ADMIN_PASSWORD")
	}
	if *pass == "" {
		*pass = os.Getenv("PHOENIX_DB_PASSWORD")
	}
	if *pass == "" {
		return errors.New("a password for the new user is required (-password or PHOENIX_DB_PASSWORD)")
	}
	if !sqlName.MatchString(*name) || !sqlName.MatchString(*user) {
		return errors.New("the database and user names may only use letters, digits and _")
	}
	if *userHost == "" || strings.ContainsAny(*userHost, "'`\\") {
		return errors.New("invalid -user-host")
	}
	c := mysql.NewConfig()
	c.User, c.Passwd, c.Net, c.Addr = *adminUser, *adminPass, "tcp", fmt.Sprintf("%s:%d", *host, *port)
	c.Timeout = 10 * time.Second
	// Placeholders are filled in by the driver, so passwords are escaped.
	c.InterpolateParams = true
	db, err := sql.Open("mysql", c.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("connecting as %s: %w", *adminUser, err)
	}
	account := fmt.Sprintf("'%s'@'%s'", *user, *userHost)
	stmts := []struct {
		q    string
		args []any
	}{
		{"CREATE DATABASE IF NOT EXISTS `" + *name + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci", nil},
		{"CREATE USER IF NOT EXISTS " + account + " IDENTIFIED BY ?", []any{*pass}},
		{"ALTER USER " + account + " IDENTIFIED BY ?", []any{*pass}},
		{"GRANT ALL PRIVILEGES ON `" + *name + "`.* TO " + account, nil},
		{"FLUSH PRIVILEGES", nil},
	}
	for _, st := range stmts {
		if _, err := db.ExecContext(ctx, st.q, st.args...); err != nil {
			return fmt.Errorf("%s: %w", strings.SplitN(st.q, " IDENTIFIED", 2)[0], err)
		}
	}
	fmt.Printf("Created database %s and user %s.\n", *name, account)
	return nil
}

func environmentMail(_ context.Context, g *globals, args []string) error {
	fs := newFlags("environment:mail")
	driver := fs.String("driver", "", "smtp or log")
	host := fs.String("host", "", "SMTP host")
	port := fs.String("port", "", "SMTP port")
	user := fs.String("username", "", "SMTP username")
	pass := fs.String("password", "", "SMTP password")
	enc := fs.String("encryption", "", "tls, ssl or none")
	from := fs.String("email", "", "address e-mails are sent from")
	fromName := fs.String("from", "", "name e-mails are sent from")
	noInteraction := fs.Bool("no-interaction", false, "never prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	f, err := readEnvFile(g.envFile)
	if err != nil {
		return err
	}
	p := newPrompter(*noInteraction)
	cur := func(k, def string) string {
		if v, ok := f.Get(k); ok && v != "" {
			return v
		}
		return def
	}
	d, err := p.choice("Which driver should be used for sending emails?", *driver, cur("MAIL_MAILER", "smtp"), []string{"smtp", "log"})
	if err != nil {
		return err
	}
	f.Set("MAIL_MAILER", d)
	if d == "smtp" {
		h, err := p.ask("SMTP Host (e.g. smtp.gmail.com)", *host, cur("MAIL_HOST", ""))
		if err != nil {
			return err
		}
		pt, err := p.ask("SMTP Port", *port, cur("MAIL_PORT", "587"))
		if err != nil {
			return err
		}
		u, err := p.ask("SMTP Username", *user, cur("MAIL_USERNAME", "-"))
		if err != nil {
			return err
		}
		if u == "-" {
			u = ""
		}
		pw, err := p.secret("SMTP Password", *pass, true)
		if err != nil {
			return err
		}
		e, err := p.choice("Encryption method to use", *enc, cur("MAIL_ENCRYPTION", "tls"), []string{"tls", "ssl", "none"})
		if err != nil {
			return err
		}
		if e == "none" {
			e = ""
		}
		f.Set("MAIL_HOST", h)
		f.Set("MAIL_PORT", pt)
		f.Set("MAIL_USERNAME", u)
		if pw != "" || *pass != "" {
			f.Set("MAIL_PASSWORD", pw)
		}
		f.Set("MAIL_ENCRYPTION", e)
	}
	addr, err := p.ask("Email address emails should originate from", *from, cur("MAIL_FROM_ADDRESS", "no-reply@example.com"))
	if err != nil {
		return err
	}
	name, err := p.ask("Name that emails should appear from", *fromName, cur("MAIL_FROM_NAME", "Phoenix Panel"))
	if err != nil {
		return err
	}
	f.Set("MAIL_FROM_ADDRESS", addr)
	f.Set("MAIL_FROM_NAME", name)
	if err := f.Save(); err != nil {
		return err
	}
	fmt.Println("Mail settings saved to", g.envFile)
	return nil
}

// ---- Users ----

// passwordRe is MakeUserCommand's password rule.
var (
	passwordUpper = regexp.MustCompile(`[A-Z]`)
	passwordLower = regexp.MustCompile(`[a-z]`)
	passwordDigit = regexp.MustCompile(`\d`)
	usernameRe    = regexp.MustCompile(`^[a-z0-9]([\w\.-]+)[a-z0-9]$`)
)

func validPassword(s string) bool {
	return len(s) >= 8 && passwordUpper.MatchString(s) && passwordLower.MatchString(s) && passwordDigit.MatchString(s)
}

func userMake(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("user:make")
	email := fs.String("email", "", "e-mail address")
	username := fs.String("username", "", "username")
	first := fs.String("name-first", "", "first name")
	last := fs.String("name-last", "", "last name")
	password := fs.String("password", "", "password (8+ characters with upper and lower case and a number)")
	noPassword := fs.Bool("no-password", false, "send the user an e-mail to set their password instead")
	admin := fs.String("admin", "", "make the user an administrator (yes/no)")
	noInteraction := fs.Bool("no-interaction", false, "never prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	users.AppKey = cfg.AppKey
	p := newPrompter(*noInteraction)

	isAdmin := strings.ToLower(*admin) == "yes" || *admin == "1" || strings.ToLower(*admin) == "true"
	if *admin == "" {
		isAdmin = p.confirm("Is this user an administrator?", false)
	}
	e, err := p.ask("Email Address", *email, "")
	if err != nil {
		return err
	}
	if _, err := mail.ParseAddress(e); err != nil {
		return fmt.Errorf("%q is not a valid e-mail address", e)
	}
	u, err := p.ask("Username", *username, "")
	if err != nil {
		return err
	}
	u = strings.ToLower(u)
	if !usernameRe.MatchString(u) || len(u) > 191 {
		return fmt.Errorf("the username must start and end with a letter or number and contain only letters, numbers, dashes, underscores and periods")
	}
	var n int
	if err := db.GetContext(ctx, &n, "SELECT COUNT(*) FROM users WHERE email = ? OR username = ?", e, u); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("a user with that e-mail address or username already exists")
	}
	fn, err := p.ask("First Name", *first, "")
	if err != nil {
		return err
	}
	ln, err := p.ask("Last Name", *last, "")
	if err != nil {
		return err
	}
	pw := *password
	if !*noPassword && pw == "" {
		if p.interactive {
			fmt.Println(" Passwords must be at least 8 characters, with mixed case and at least one number.")
			fmt.Println(" Leave it empty to send the user an e-mail to choose one.")
		}
		if pw, err = p.secret("Password", "", true); err != nil {
			return err
		}
	}
	if pw != "" && !validPassword(pw) {
		return fmt.Errorf("the password must be at least 8 characters long and contain upper and lower case letters and a number")
	}
	user, token, err := users.Create(ctx, db, users.CreateInput{Email: e, Username: u, NameFirst: fn, NameLast: ln, Password: pw, RootAdmin: isAdmin})
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "UUID\t%s\nEmail\t%s\nUsername\t%s\nName\t%s\nAdmin\t%s\n", user.UUID, user.Email, user.Username, user.Name(), yesNo(user.RootAdmin))
	tw.Flush()
	if token != nil {
		fmt.Printf("\nNo password was set. The user can choose one at:\n%s/auth/password/reset/%s?email=%s\n", cfg.AppURL, *token, e)
	}
	return nil
}

func yesNo(b bool) string {
	if b {
		return "Yes"
	}
	return "No"
}

func findUser(ctx context.Context, db *sqlx.DB, ref string) (*models.User, error) {
	var u models.User
	err := db.GetContext(ctx, &u, "SELECT * FROM users WHERE email = ? OR username = ? OR uuid = ? OR CAST(id AS CHAR) = ? LIMIT 1", ref, ref, ref, ref)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("no user matches %q", ref)
	}
	return &u, err
}

func userDisable2FA(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("user:disable2fa")
	email := fs.String("email", "", "the user's e-mail address or username")
	noInteraction := fs.Bool("no-interaction", false, "never prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	ref, err := newPrompter(*noInteraction).ask("What is the email address of the user to disable 2-Factor for?", *email, "")
	if err != nil {
		return err
	}
	u, err := findUser(ctx, db, ref)
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "UPDATE users SET use_totp = 0, totp_secret = NULL, updated_at = ? WHERE id = ?", time.Now(), u.ID); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM recovery_tokens WHERE user_id = ?", u.ID); err != nil {
		return err
	}
	fmt.Printf("Two-factor authentication has been disabled for %s.\n", u.Email)
	return nil
}

// userPassword sets a user's password. The installer uses it when the
// administrator it is asked to create already exists in the database.
func userPassword(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("user:password")
	ref := fs.String("user", "", "the user's e-mail address or username")
	password := fs.String("password", "", "new password (8+ characters with upper and lower case and a number)")
	admin := fs.String("admin", "", "also set whether the user is an administrator (yes/no)")
	noInteraction := fs.Bool("no-interaction", false, "never prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	p := newPrompter(*noInteraction)
	r, err := p.ask("Email address or username", *ref, "")
	if err != nil {
		return err
	}
	u, err := findUser(ctx, db, r)
	if err != nil {
		return err
	}
	pw := *password
	if pw == "" {
		if pw, err = p.secret("New password", "", false); err != nil {
			return err
		}
	}
	if !validPassword(pw) {
		return fmt.Errorf("the password must be at least 8 characters long and contain upper and lower case letters and a number")
	}
	hashed, err := hash.Make(pw)
	if err != nil {
		return err
	}
	isAdmin := u.RootAdmin
	switch strings.ToLower(*admin) {
	case "yes", "true", "1":
		isAdmin = true
	case "no", "false", "0":
		isAdmin = false
	}
	if _, err := db.ExecContext(ctx, "UPDATE users SET password = ?, root_admin = ?, updated_at = ? WHERE id = ?", hashed, isAdmin, time.Now(), u.ID); err != nil {
		return err
	}
	if err := users.InvalidateSessions(ctx, db, u.ID); err != nil {
		return err
	}
	fmt.Printf("Password updated for %s (%s)\n", u.Username, u.Email)
	return nil
}

func userDelete(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("user:delete")
	ref := fs.String("user", "", "ID, e-mail address or username")
	noInteraction := fs.Bool("no-interaction", false, "never prompt (deletes without confirmation)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	p := newPrompter(*noInteraction)
	r, err := p.ask("Search for user (ID, email or username)", *ref, "")
	if err != nil {
		return err
	}
	u, err := findUser(ctx, db, r)
	if err != nil {
		return err
	}
	if !p.confirm(fmt.Sprintf("Delete %s (%s)?", u.Username, u.Email), *noInteraction) {
		return errors.New("cancelled")
	}
	if err := users.Delete(ctx, db, u.ID); err != nil {
		return err
	}
	fmt.Println("User deleted.")
	return nil
}

// ---- Locations and nodes ----

func locationMake(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("location:make")
	short := fs.String("short", "", "short code, e.g. us.nyc")
	long := fs.String("long", "", "description")
	noInteraction := fs.Bool("no-interaction", false, "never prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	p := newPrompter(*noInteraction)
	s, err := p.ask("Short Code", *short, "")
	if err != nil {
		return err
	}
	if len(s) > 60 {
		return errors.New("the short code may be at most 60 characters")
	}
	l, _ := p.ask("Description", *long, "-")
	if l == "-" {
		l = ""
	}
	var n int
	if err := db.GetContext(ctx, &n, "SELECT COUNT(*) FROM locations WHERE short = ?", s); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("location %q already exists", s)
	}
	now := time.Now()
	res, err := db.ExecContext(ctx, "INSERT INTO locations (short, `long`, created_at, updated_at) VALUES (?, ?, ?, ?)", s, nullString(l), now, now)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	fmt.Printf("Created location %s (ID %d).\n", s, id)
	return nil
}

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func locationDelete(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("location:delete")
	short := fs.String("short", "", "short code or ID")
	noInteraction := fs.Bool("no-interaction", false, "never prompt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	s, err := newPrompter(*noInteraction).ask("Location short code or ID", *short, "")
	if err != nil {
		return err
	}
	var loc models.Location
	if err := db.GetContext(ctx, &loc, "SELECT * FROM locations WHERE short = ? OR CAST(id AS CHAR) = ? LIMIT 1", s, s); err != nil {
		return fmt.Errorf("no location matches %q", s)
	}
	var n int
	if err := db.GetContext(ctx, &n, "SELECT COUNT(*) FROM nodes WHERE location_id = ?", loc.ID); err != nil {
		return err
	}
	if n > 0 {
		return errors.New("cannot delete a location that has active nodes attached to it")
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM locations WHERE id = ?", loc.ID); err != nil {
		return err
	}
	fmt.Println("Location deleted.")
	return nil
}

func nodeList(ctx context.Context, g *globals, args []string) error {
	_, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	list := []models.Node{}
	if err := db.SelectContext(ctx, &list, "SELECT * FROM nodes ORDER BY id"); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tUUID\tName\tAddress")
	for _, n := range list {
		fmt.Fprintf(tw, "%d\t%s\t%s\t%s://%s:%d\n", n.ID, n.UUID, n.Name, n.Scheme, n.FQDN, n.DaemonListen)
	}
	return tw.Flush()
}

func nodeConfiguration(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("node:configuration")
	format := fs.String("format", "json", "json, or yaml for Wings' config.yml")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: phoenix node:configuration [--format json|yaml] <node id or uuid>")
	}
	if *format != "json" && *format != "yaml" {
		return errors.New("--format must be json or yaml")
	}
	cfg, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	enc, err := laravel.New(cfg.AppKey)
	if err != nil {
		return err
	}
	var n models.Node
	if err := db.GetContext(ctx, &n, "SELECT * FROM nodes WHERE uuid = ? OR CAST(id AS CHAR) = ? LIMIT 1", fs.Arg(0), fs.Arg(0)); err != nil {
		return fmt.Errorf("no node matches %q", fs.Arg(0))
	}
	c, err := nodes.Configuration(ctx, db, enc, cfg.AppURL, &n)
	if err != nil {
		return err
	}
	if *format == "yaml" {
		out := yaml.NewEncoder(os.Stdout)
		out.SetIndent(2)
		if err := out.Encode(c); err != nil {
			return err
		}
		return out.Close()
	}
	out := json.NewEncoder(os.Stdout)
	out.SetIndent("", "  ")
	return out.Encode(c)
}

func info(ctx context.Context, g *globals, _ []string) error {
	cfg, err := loadConfig(g)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	row := func(k, v string) { fmt.Fprintf(tw, "%s\t%s\n", k, v) }
	row("Version", version.Version+" ("+version.Commit+")")
	row("Environment file", g.envFile)
	row("URL", cfg.AppURL)
	row("Listen", cfg.Listen)
	row("Timezone", cfg.Timezone)
	row("Environment", cfg.Env)
	row("Application key", yesNo(cfg.AppKey != ""))
	row("Database", fmt.Sprintf("%s@%s:%d/%s", cfg.DB.Username, cfg.DB.Host, cfg.DB.Port, cfg.DB.Database))
	db, err := database.Open(ctx, cfg.DB)
	if err != nil {
		row("Database status", "unreachable: "+err.Error())
	} else {
		var users, servers, nodeCount int
		_ = db.GetContext(ctx, &users, "SELECT COUNT(*) FROM users")
		_ = db.GetContext(ctx, &servers, "SELECT COUNT(*) FROM servers")
		_ = db.GetContext(ctx, &nodeCount, "SELECT COUNT(*) FROM nodes")
		row("Database status", fmt.Sprintf("connected (%d users, %d servers, %d nodes)", users, servers, nodeCount))
		db.Close()
	}
	return tw.Flush()
}

// ---- Maintenance (these also run automatically while `serve` is up) ----

func pruneBackups(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("maintenance:prune-backups")
	age := fs.Int("prune-age", 0, "minutes (default BACKUP_PRUNE_AGE, 360)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	since := cfg.BackupPruneAge
	if *age != 0 {
		since = *age
	}
	if since <= 0 {
		return errors.New(`the "--prune-age" argument must be a value greater than 0`)
	}
	n, err := maintenance.PruneOrphanedBackups(ctx, db, since, time.Now())
	if err != nil {
		return err
	}
	if n == 0 {
		fmt.Println("There are no orphaned backups to be marked as failed.")
	} else {
		fmt.Printf("Marked %d uncompleted backups that are older than %d minutes as failed.\n", n, since)
	}
	return nil
}

func pruneActivity(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("maintenance:prune-activity")
	days := fs.Int("days", 0, "days (default APP_ACTIVITY_PRUNE_DAYS, 90)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	d := cfg.ActivityPruneDays
	if *days != 0 {
		d = *days
	}
	n, err := maintenance.PruneActivity(ctx, db, d, time.Now())
	if err != nil {
		return err
	}
	fmt.Printf("Deleted %d activity log entries older than %d days.\n", n, d)
	return nil
}

func dbSeed(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("db:seed")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	res, err := eggs.Seed(ctx, db)
	if err != nil {
		return err
	}
	fmt.Printf("Default eggs: %d nests created, %d eggs created, %d eggs updated.\n", res.NestsCreated, res.EggsCreated, res.EggsUpdated)
	return nil
}
