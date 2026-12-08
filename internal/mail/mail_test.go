package mail

import (
	"context"
	"strings"
	"testing"
)

func TestSendRendersNotification(t *testing.T) {
	t.Setenv("MAIL_MAILER", "smtp")
	t.Setenv("MAIL_FROM_ADDRESS", "panel@example.com")
	var got string
	m := &Mailer{AppURL: "https://panel.example.com", AppName: func(context.Context) string { return "Phoenix" },
		send: func(_ context.Context, cfg Config, from, to string, msg []byte) error {
			if from != "panel@example.com" || to != "user@example.com" || cfg.Encryption != "tls" {
				t.Errorf("unexpected envelope %s -> %s (%+v)", from, to, cfg)
			}
			got = string(msg)
			return nil
		}}
	msg := &Message{To: "user@example.com", Subject: "Reset Password"}
	msg.Line("intro line").Action("Reset Password", "https://panel.example.com/auth/password/reset/abc").Line("outro line")
	if err := m.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Subject: Reset Password", "Hello!", "intro line", "Reset Password: https://panel.example.com/auth/password/reset/abc", "outro line", "Regards,", "multipart/alternative"} {
		if !strings.Contains(got, want) {
			t.Errorf("message is missing %q", want)
		}
	}
	if len(msg.IntroLines) != 1 || len(msg.OutroLines) != 1 {
		t.Errorf("lines were not split around the action: %+v", msg)
	}
}
