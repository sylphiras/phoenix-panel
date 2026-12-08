package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/crypto/hash"
	"github.com/sylphiras/phoenix-panel/internal/demo"
	"github.com/sylphiras/phoenix-panel/internal/models"
	"github.com/sylphiras/phoenix-panel/internal/users"
)

// demoEnable turns this panel into the public demo: it creates (or resets)
// a read-only demo account and shows its sign-in details on the login page.
// It only works on the official demo server (see internal/demo).
func demoEnable(ctx context.Context, g *globals, args []string) error {
	fs := newFlags("demo:enable")
	username := fs.String("username", "demo", "the demo account's username")
	email := fs.String("email", "", "the demo account's e-mail address (default demo@<panel domain>)")
	password := fs.String("password", "Demo1234", "the demo account's password; it is shown on the login page")
	if err := fs.Parse(args); err != nil {
		return err
	}
	fmt.Println("Checking this server may run the public demo…")
	if err := demo.VerifyHost(ctx); err != nil {
		return err
	}
	u := strings.ToLower(strings.TrimSpace(*username))
	if !usernameRe.MatchString(u) {
		return fmt.Errorf("%q is not a valid username", *username)
	}
	if !validPassword(*password) {
		return fmt.Errorf("the password must be at least 8 characters long and contain upper and lower case letters and a number")
	}
	cfg, db, err := openDB(ctx, g)
	if err != nil {
		return err
	}
	defer db.Close()
	users.AppKey = cfg.AppKey
	e := *email
	if e == "" {
		host := "example.com"
		if pu, err := url.Parse(cfg.AppURL); err == nil && strings.Contains(pu.Hostname(), ".") && !isIP(pu.Hostname()) {
			host = pu.Hostname()
		}
		e = "demo@" + host
	}

	var existing models.User
	err = db.GetContext(ctx, &existing, "SELECT * FROM users WHERE username = ? LIMIT 1", u)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, _, err := users.Create(ctx, db, users.CreateInput{Email: e, Username: u, NameFirst: "Demo", NameLast: "User", Password: *password}); err != nil {
			return fmt.Errorf("creating the demo account: %w", err)
		}
		fmt.Printf("Created the demo account %s\n", u)
	case err != nil:
		return err
	default:
		// Reset an existing account: the demo must never be an administrator
		// (admin pages show node tokens and other secrets) or use 2FA.
		hashed, err := hash.Make(*password)
		if err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, "UPDATE users SET password = ?, root_admin = 0, use_totp = 0, totp_secret = NULL, updated_at = ? WHERE id = ?", hashed, time.Now(), existing.ID); err != nil {
			return err
		}
		if err := users.InvalidateSessions(ctx, db, existing.ID); err != nil {
			return err
		}
		fmt.Printf("Reset the demo account %s\n", u)
	}

	f, err := readEnvFile(g.envFile)
	if err != nil {
		return err
	}
	f.Set("PHOENIX_DEMO", "true")
	f.Set("PHOENIX_DEMO_USER", u)
	f.Set("PHOENIX_DEMO_PASSWORD", *password)
	if err := f.Save(); err != nil {
		return err
	}
	fmt.Println("Demo mode is on. Restart Phoenix to apply it. The login page shows the demo account; it can look around but not change anything.")
	fmt.Println("To show it a server, add it as the server's owner or as a subuser in the admin area.")
	return nil
}

// demoCheck exits with an error unless this is the official demo server. The
// installer runs it before installing anything for the public demo.
func demoCheck(ctx context.Context, _ *globals, args []string) error {
	if err := newFlags("demo:check").Parse(args); err != nil {
		return err
	}
	if err := demo.VerifyHost(ctx); err != nil {
		return err
	}
	fmt.Println("This server may run the public demo.")
	return nil
}

// demoDisable turns demo mode off. The demo account is kept but is no longer
// shown or restricted, so delete it with user:delete if you no longer need it.
func demoDisable(_ context.Context, g *globals, _ []string) error {
	f, err := readEnvFile(g.envFile)
	if err != nil {
		return err
	}
	user, _ := f.Get("PHOENIX_DEMO_USER")
	f.Set("PHOENIX_DEMO", "false")
	if err := f.Save(); err != nil {
		return err
	}
	fmt.Println("Demo mode is off. Restart Phoenix to apply it.")
	if user != "" {
		fmt.Printf("The demo account %s still exists; remove it with `phoenix user:delete --user %s` or change its password, since it was public.\n", user, user)
	}
	return nil
}

func isIP(s string) bool { return net.ParseIP(s) != nil }
