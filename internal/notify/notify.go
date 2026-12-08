// Package notify builds and sends the panel's notification e-mails with
// the wording of Pterodactyl's app/Notifications.
package notify

import (
	"context"
	"net/url"
	"strings"

	"github.com/jmoiron/sqlx"

	"github.com/sylphiras/phoenix-panel/internal/mail"
	"github.com/sylphiras/phoenix-panel/internal/models"
)

// Notifier sends notifications.
type Notifier struct {
	DB     *sqlx.DB
	Mailer *mail.Mailer
	AppURL string
	// AppName returns the configured panel name (settings app:name).
	AppName func(ctx context.Context) string
}

func (n *Notifier) url(path string) string { return strings.TrimRight(n.AppURL, "/") + path }

func (n *Notifier) user(ctx context.Context, id uint32) (*models.User, error) {
	var u models.User
	return &u, n.DB.GetContext(ctx, &u, "SELECT * FROM users WHERE id = ?", id)
}

// AccountCreated is sent when an administrator creates a user.
func (n *Notifier) AccountCreated(ctx context.Context, userID uint32, token *string) error {
	u, err := n.user(ctx, userID)
	if err != nil {
		return err
	}
	m := &mail.Message{To: u.Email, Subject: "Account Created", Greeting: "Hello " + u.Name() + "!"}
	m.Line("You are receiving this email because an account has been created for you on " + n.AppName(ctx) + ".").
		Line("Username: " + u.Username).
		Line("Email: " + u.Email)
	if token != nil {
		m.Action("Setup Your Account", n.url("/auth/password/reset/"+*token+"?email="+url.QueryEscape(u.Email)))
	}
	n.Mailer.SendAsync(m)
	return nil
}

// PasswordReset sends a reset link (SendPasswordReset).
func (n *Notifier) PasswordReset(u *models.User, token string) {
	m := &mail.Message{To: u.Email, Subject: "Reset Password"}
	m.Line("You are receiving this email because we received a password reset request for your account.").
		Action("Reset Password", n.url("/auth/password/reset/"+token+"?email="+url.QueryEscape(u.Email))).
		Line("If you did not request a password reset, no further action is required.")
	n.Mailer.SendAsync(m)
}

// AddedToServer tells a user they became a subuser.
func (n *Notifier) AddedToServer(u *models.User, serverName, uuidShort string) {
	m := &mail.Message{To: u.Email, Subject: "Added To Server", Greeting: "Hello " + u.Name() + "!"}
	m.Line("You have been added as a subuser for the following server, allowing you certain control over the server.").
		Line("Server Name: "+serverName).
		Action("Visit Server", n.url("/server/"+uuidShort))
	n.Mailer.SendAsync(m)
}

// RemovedFromServer tells a user they are no longer a subuser.
func (n *Notifier) RemovedFromServer(u *models.User, serverName string) {
	m := &mail.Message{To: u.Email, Subject: "Removed From Server", Level: "error", Greeting: "Hello " + u.Name() + "."}
	m.Line("You have been removed as a subuser for the following server.").
		Line("Server Name: "+serverName).
		Action("Visit Panel", n.url("/"))
	n.Mailer.SendAsync(m)
}

// ServerInstalled tells the owner their server finished installing.
func (n *Notifier) ServerInstalled(u *models.User, serverName string) {
	m := &mail.Message{To: u.Email, Subject: "Server Installed", Greeting: "Hello " + u.Username + "."}
	m.Line("Your server has finished installing and is now ready for you to use.").
		Line("Server Name: "+serverName).
		Action("Login and Begin Using", n.url("/"))
	n.Mailer.SendAsync(m)
}

// MailTested sends the admin test message synchronously so errors can be
// shown.
func (n *Notifier) MailTested(ctx context.Context, u *models.User) error {
	m := &mail.Message{To: u.Email, Subject: "Pterodactyl Test Message", Greeting: "Hello " + u.Name() + "!"}
	m.Line("This is a test of the Pterodactyl mail system. You're good to go!")
	return n.Mailer.Send(ctx, m)
}
