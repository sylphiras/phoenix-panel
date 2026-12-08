// Package mail sends the panel's notification e-mails. Messages have the
// same structure and wording as Pterodactyl's Laravel notifications:
// greeting, intro lines, an action button, outro lines and "Regards".
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sylphiras/phoenix-panel/internal/crypto/laravel"
	"github.com/sylphiras/phoenix-panel/internal/settings"
)

// Message is a notification e-mail (Laravel's MailMessage).
type Message struct {
	To         string
	Subject    string
	Level      string // "", "success" or "error"
	Greeting   string
	IntroLines []string
	ActionText string
	ActionURL  string
	OutroLines []string
}

// Line adds a paragraph: before the action button when there is none yet,
// after it otherwise (like MailMessage::line).
func (m *Message) Line(s string) *Message {
	if m.ActionText == "" {
		m.IntroLines = append(m.IntroLines, s)
	} else {
		m.OutroLines = append(m.OutroLines, s)
	}
	return m
}

// Action sets the button.
func (m *Message) Action(text, url string) *Message {
	m.ActionText, m.ActionURL = text, url
	return m
}

// Config is the transport configuration (config/mail.php), read from the
// environment and, for SMTP, the panel's mail settings.
type Config struct {
	Mailer     string // smtp or log
	Host       string
	Port       int
	Encryption string // tls, ssl or empty
	Username   string
	Password   string
	FromAddr   string
	FromName   string
	EHLODomain string
}

// Mailer sends messages.
type Mailer struct {
	Settings *settings.Store
	Enc      *laravel.Encrypter
	Log      *slog.Logger
	// AppName and AppURL are used in the layout.
	AppName func(ctx context.Context) string
	AppURL  string
	// send is replaced in tests.
	send func(ctx context.Context, cfg Config, from, to string, msg []byte) error
}

// ConfigFor resolves the active configuration.
func (m *Mailer) ConfigFor(ctx context.Context) Config {
	env := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := os.LookupEnv(k); ok {
				return v
			}
		}
		return ""
	}
	c := Config{
		Mailer: env("MAIL_MAILER", "MAIL_DRIVER"), Host: env("MAIL_HOST"), Encryption: env("MAIL_ENCRYPTION"),
		Username: env("MAIL_USERNAME"), Password: env("MAIL_PASSWORD"), FromAddr: env("MAIL_FROM_ADDRESS", "MAIL_FROM"),
		FromName: env("MAIL_FROM_NAME"), EHLODomain: env("MAIL_EHLO_DOMAIN", "SERVER_NAME"),
	}
	if c.Mailer == "" {
		c.Mailer = "smtp"
	}
	if _, ok := os.LookupEnv("MAIL_ENCRYPTION"); !ok {
		c.Encryption = "tls"
	}
	if c.Host == "" {
		c.Host = "127.0.0.1"
	}
	c.Port, _ = strconv.Atoi(env("MAIL_PORT"))
	if c.Port == 0 {
		c.Port = 2525
	}
	if c.FromAddr == "" {
		c.FromAddr = "hello@example.com"
	}
	if c.FromName == "" {
		c.FromName = "Pterodactyl Panel"
	}
	// SettingsServiceProvider only applies the e-mail settings to SMTP.
	if c.Mailer == "smtp" && m.Settings != nil {
		get := func(k string) (string, bool) {
			v, ok := m.Settings.Raw(ctx, "settings::"+k)
			return v, ok
		}
		if v, ok := get("mail:mailers:smtp:host"); ok {
			c.Host = v
		}
		if v, ok := get("mail:mailers:smtp:port"); ok {
			if p, err := strconv.Atoi(v); err == nil {
				c.Port = p
			}
		}
		if v, ok := get("mail:mailers:smtp:encryption"); ok {
			c.Encryption = v
		}
		if v, ok := get("mail:mailers:smtp:username"); ok {
			c.Username = v
		}
		if v, ok := get("mail:mailers:smtp:password"); ok {
			if m.Enc != nil {
				if dec, err := m.Enc.DecryptString(v); err == nil {
					v = dec
				}
			}
			c.Password = v
		}
		if v, ok := get("mail:from:address"); ok {
			c.FromAddr = v
		}
		if v, ok := get("mail:from:name"); ok {
			c.FromName = v
		}
	}
	for _, p := range []*string{&c.Encryption, &c.Username, &c.Password} {
		if *p == "(empty)" || *p == "(null)" || *p == "null" {
			*p = ""
		}
	}
	return c
}

// Send renders and delivers a message.
func (m *Mailer) Send(ctx context.Context, msg *Message) error {
	cfg := m.ConfigFor(ctx)
	appName := "Pterodactyl"
	if m.AppName != nil {
		appName = m.AppName(ctx)
	}
	raw, err := m.render(cfg, appName, msg)
	if err != nil {
		return err
	}
	if cfg.Mailer == "log" || cfg.Mailer == "array" {
		if m.Log != nil {
			m.Log.Info("mail (log driver)", "to", msg.To, "subject", msg.Subject, "body", plainText(appName, msg))
		}
		return nil
	}
	if cfg.Mailer != "smtp" {
		return fmt.Errorf("mail driver %q is not supported by Phoenix; use smtp or log", cfg.Mailer)
	}
	send := m.send
	if send == nil {
		send = sendSMTP
	}
	return send(ctx, cfg, cfg.FromAddr, msg.To, raw)
}

// SendAsync sends in the background (notifications are queued in
// Pterodactyl) and logs failures.
func (m *Mailer) SendAsync(msg *Message) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := m.Send(ctx, msg); err != nil && m.Log != nil {
			m.Log.Error("sending e-mail failed", "to", msg.To, "subject", msg.Subject, "error", err)
		}
	}()
}

func plainText(appName string, msg *Message) string {
	var b strings.Builder
	switch {
	case msg.Greeting != "":
		b.WriteString(msg.Greeting)
	case msg.Level == "error":
		b.WriteString("Whoops!")
	default:
		b.WriteString("Hello!")
	}
	b.WriteString("\n\n")
	if len(msg.IntroLines) > 0 {
		b.WriteString(strings.Join(msg.IntroLines, "\n") + "\n\n")
	}
	if msg.ActionText != "" {
		fmt.Fprintf(&b, "%s: %s\n\n", msg.ActionText, msg.ActionURL)
	}
	if len(msg.OutroLines) > 0 {
		b.WriteString(strings.Join(msg.OutroLines, "\n") + "\n\n")
	}
	b.WriteString("Regards,\n" + appName + "\n")
	return b.String()
}

var htmlLayout = template.Must(template.New("email").Parse(`<!DOCTYPE html>
<html><head><meta name="viewport" content="width=device-width, initial-scale=1.0"><meta http-equiv="Content-Type" content="text/html; charset=UTF-8"></head>
<body style="margin:0;padding:0;width:100%;background-color:#F2F4F6;font-family:Arial,'Helvetica Neue',Helvetica,sans-serif;">
<table width="100%" cellpadding="0" cellspacing="0"><tr><td align="center" style="width:100%;margin:0;padding:0;background-color:#F2F4F6;">
<table width="100%" cellpadding="0" cellspacing="0">
<tr><td style="padding:25px 0;text-align:center;"><a href="{{.URL}}" target="_blank" style="font-size:16px;font-weight:bold;color:#2F3133;text-decoration:none;">{{.App}}</a></td></tr>
<tr><td width="100%" style="width:100%;margin:0;padding:0;border-top:1px solid #EDEFF2;border-bottom:1px solid #EDEFF2;background-color:#FFF;">
<table align="center" width="570" cellpadding="0" cellspacing="0" style="width:auto;max-width:570px;margin:0 auto;padding:0;"><tr><td style="padding:35px;">
<h1 style="margin-top:0;color:#2F3133;font-size:19px;font-weight:bold;text-align:left;">{{.Greeting}}</h1>
{{range .Msg.IntroLines}}<p style="margin-top:0;color:#74787E;font-size:16px;line-height:1.5em;">{{.}}</p>
{{end}}{{if .Msg.ActionText}}<table align="center" width="100%" cellpadding="0" cellspacing="0" style="width:100%;margin:30px auto;padding:0;text-align:center;"><tr><td align="center">
<a href="{{.Msg.ActionURL}}" target="_blank" style="display:block;display:inline-block;width:200px;min-height:20px;padding:10px;background-color:{{.Color}};border-radius:3px;color:#ffffff;font-size:15px;line-height:25px;text-align:center;text-decoration:none;">{{.Msg.ActionText}}</a>
</td></tr></table>
{{end}}{{range .Msg.OutroLines}}<p style="margin-top:0;color:#74787E;font-size:16px;line-height:1.5em;">{{.}}</p>
{{end}}<p style="margin-top:0;color:#74787E;font-size:16px;line-height:1.5em;">Regards,<br>{{.App}}</p>
{{if .Msg.ActionText}}<table style="margin-top:25px;padding-top:25px;border-top:1px solid #EDEFF2;"><tr><td>
<p style="margin-top:0;color:#74787E;font-size:12px;line-height:1.5em;">If you’re having trouble clicking the "{{.Msg.ActionText}}" button, copy and paste the URL below into your web browser:</p>
<p style="margin-top:0;color:#74787E;font-size:12px;line-height:1.5em;"><a href="{{.Msg.ActionURL}}" target="_blank" style="color:#3869D4;">{{.Msg.ActionURL}}</a></p>
</td></tr></table>{{end}}
</td></tr></table></td></tr>
<tr><td><table align="center" width="570" cellpadding="0" cellspacing="0" style="width:auto;max-width:570px;margin:0 auto;padding:0;text-align:center;"><tr><td style="padding:35px;color:#AEAEAE;">
<p style="margin-top:0;color:#AEAEAE;font-size:12px;line-height:1.5em;">&copy; {{.Year}} <a href="{{.URL}}" target="_blank" style="color:#3869D4;">{{.App}}</a>. All rights reserved.</p>
</td></tr></table></td></tr>
</table></td></tr></table></body></html>`))

func (m *Mailer) render(cfg Config, appName string, msg *Message) ([]byte, error) {
	greeting := msg.Greeting
	if greeting == "" {
		greeting = "Hello!"
		if msg.Level == "error" {
			greeting = "Whoops!"
		}
	}
	color := "#3869D4"
	switch msg.Level {
	case "success":
		color = "#22BC66"
	case "error":
		color = "#dc4d2f"
	}
	var htmlBody bytes.Buffer
	if err := htmlLayout.Execute(&htmlBody, map[string]any{
		"App": appName, "URL": m.AppURL, "Greeting": greeting, "Msg": msg, "Color": color, "Year": time.Now().Year(),
	}); err != nil {
		return nil, err
	}
	boundary := randomHex(16)
	var b bytes.Buffer
	from := cfg.FromAddr
	if cfg.FromName != "" {
		from = mime.QEncoding.Encode("utf-8", cfg.FromName) + " <" + cfg.FromAddr + ">"
	}
	domain := cfg.FromAddr[strings.LastIndex(cfg.FromAddr, "@")+1:]
	headers := [][2]string{
		{"From", from},
		{"To", msg.To},
		{"Subject", mime.QEncoding.Encode("utf-8", msg.Subject)},
		{"Date", time.Now().Format(time.RFC1123Z)},
		{"Message-ID", "<" + randomHex(16) + "@" + domain + ">"},
		{"MIME-Version", "1.0"},
		{"Content-Type", `multipart/alternative; boundary="` + boundary + `"`},
	}
	for _, h := range headers {
		fmt.Fprintf(&b, "%s: %s\r\n", h[0], h[1])
	}
	b.WriteString("\r\n")
	for _, part := range []struct{ typ, body string }{{"text/plain", plainText(appName, msg)}, {"text/html", htmlBody.String()}} {
		fmt.Fprintf(&b, "--%s\r\nContent-Type: %s; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n", boundary, part.typ)
		w := quotedprintable.NewWriter(&b)
		if _, err := w.Write([]byte(part.body)); err != nil {
			return nil, err
		}
		w.Close()
		b.WriteString("\r\n")
	}
	fmt.Fprintf(&b, "--%s--\r\n", boundary)
	return b.Bytes(), nil
}

func randomHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func sendSMTP(ctx context.Context, cfg Config, from, to string, msg []byte) error {
	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	d := net.Dialer{Timeout: 30 * time.Second}
	var conn net.Conn
	var err error
	tlsCfg := &tls.Config{ServerName: cfg.Host}
	// "ssl" (or port 465) is implicit TLS; "tls" upgrades with STARTTLS.
	if cfg.Encryption == "ssl" || cfg.Port == 465 {
		conn, err = tls.DialWithDialer(&d, "tcp", addr, tlsCfg)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		conn.Close()
		return err
	}
	defer c.Close()
	local := cfg.EHLODomain
	if local == "" {
		local = "localhost"
	}
	if err := c.Hello(local); err != nil {
		return err
	}
	// Like Symfony Mailer, upgrade with STARTTLS whenever the server offers it.
	if ok, _ := c.Extension("STARTTLS"); ok && cfg.Encryption != "ssl" && cfg.Port != 465 {
		if err := c.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if cfg.Username != "" {
		if ok, _ := c.Extension("AUTH"); !ok {
			return errors.New("smtp: server does not support AUTH")
		}
		if err := c.Auth(plainAuth{cfg.Username, cfg.Password, cfg.Host}); err != nil {
			return err
		}
	}
	if err := c.Mail(from); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// plainAuth is PLAIN auth that, unlike net/smtp's, also allows servers
// without TLS (Symfony Mailer does), since self-hosted relays often run
// on localhost or a private network.
type plainAuth struct{ user, pass, host string }

func (a plainAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.user + "\x00" + a.pass), nil
}

func (a plainAuth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, errors.New("smtp: unexpected server challenge")
	}
	return nil, nil
}
