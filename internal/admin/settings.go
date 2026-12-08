package admin

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/sylphiras/phoenix-panel/internal/api"
	"github.com/sylphiras/phoenix-panel/internal/auth"
	"github.com/sylphiras/phoenix-panel/internal/mail"
	"github.com/sylphiras/phoenix-panel/internal/users"
)

// generalKeys are the settings of Settings/IndexController and
// Settings/AdvancedController, in form order.
var generalKeys = []string{
	"app:name",
	"pterodactyl:auth:2fa_required",
	"app:locale",
	"recaptcha:enabled",
	"recaptcha:secret_key",
	"recaptcha:website_key",
	"pterodactyl:guzzle:timeout",
	"pterodactyl:guzzle:connect_timeout",
	"pterodactyl:client_features:allocations:enabled",
	"pterodactyl:client_features:allocations:range_start",
	"pterodactyl:client_features:allocations:range_end",
}

// generalRules are BaseSettingsFormRequest and AdvancedSettingsFormRequest.
// Every field is optional here so the two pages can save separately; a
// field that is sent is checked with Pterodactyl's rule.
func generalRules(in api.Input) api.Rules {
	allocs := "pterodactyl:client_features:allocations:enabled"
	rangeRule := "nullable|integer|between:1024,65535"
	if v, ok := in[allocs]; ok && (v == "true" || v == true) {
		rangeRule = "required|integer|between:1024,65535"
	}
	return api.Rules{
		{Field: "app:name", Rules: "sometimes|required|string|max:191"},
		{Field: "pterodactyl:auth:2fa_required", Rules: "sometimes|required|integer|in:0,1,2"},
		{Field: "app:locale", Rules: "sometimes|required|in:" + users.LanguagesCSV()},
		{Field: "recaptcha:enabled", Rules: "sometimes|required|in:true,false"},
		{Field: "recaptcha:secret_key", Rules: "sometimes|required|string|max:191"},
		{Field: "recaptcha:website_key", Rules: "sometimes|required|string|max:191"},
		{Field: "pterodactyl:guzzle:timeout", Rules: "sometimes|required|integer|between:1,60"},
		{Field: "pterodactyl:guzzle:connect_timeout", Rules: "sometimes|required|integer|between:1,60"},
		{Field: allocs, Rules: "sometimes|required|in:true,false"},
		{Field: "pterodactyl:client_features:allocations:range_start", Rules: "sometimes|" + rangeRule},
		{Field: "pterodactyl:client_features:allocations:range_end", Rules: "sometimes|" + rangeRule + "|gt:pterodactyl:client_features:allocations:range_start"},
	}
}

var generalAttributes = map[string]string{
	"app:name":                                            "Company Name",
	"pterodactyl:auth:2fa_required":                       "Require 2-Factor Authentication",
	"app:locale":                                          "Default Language",
	"recaptcha:enabled":                                   "reCAPTCHA Enabled",
	"recaptcha:secret_key":                                "reCAPTCHA Secret Key",
	"recaptcha:website_key":                               "reCAPTCHA Website Key",
	"pterodactyl:guzzle:timeout":                          "HTTP Request Timeout",
	"pterodactyl:guzzle:connect_timeout":                  "HTTP Connection Timeout",
	"pterodactyl:client_features:allocations:enabled":     "Auto Create Allocations Enabled",
	"pterodactyl:client_features:allocations:range_start": "Starting Port",
	"pterodactyl:client_features:allocations:range_end":   "Ending Port",
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) error {
	out := map[string]any{}
	for _, k := range generalKeys {
		out[k] = h.Settings.Get(r.Context(), k)
	}
	data(w, map[string]any{"settings": out, "languages": users.Languages})
	return nil
}

func (h *Handler) updateSettings(w http.ResponseWriter, r *http.Request) error {
	in, err := api.ReadInput(r)
	if err != nil {
		return err
	}
	rules := generalRules(in)
	v := h.validator()
	v.Attributes = generalAttributes
	if err := v.Validate(r.Context(), in, rules); err != nil {
		return err
	}
	for k, val := range api.Validated(in, rules) {
		if err := h.Settings.Set(r.Context(), k, settingString(val)); err != nil {
			return err
		}
	}
	api.NoContent(w)
	return nil
}

// settingString stores a value the way SettingsRepository does (null as
// an empty string).
func settingString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	}
	return ""
}

var mailKeys = []string{
	"mail:mailers:smtp:host",
	"mail:mailers:smtp:port",
	"mail:mailers:smtp:encryption",
	"mail:mailers:smtp:username",
	"mail:mailers:smtp:password",
	"mail:from:address",
	"mail:from:name",
}

var mailRules = api.Rules{
	{Field: "mail:mailers:smtp:host", Rules: "required|string"},
	{Field: "mail:mailers:smtp:port", Rules: "required|integer|between:1,65535"},
	{Field: "mail:mailers:smtp:encryption", Rules: "present|nullable|in:tls,ssl"},
	{Field: "mail:mailers:smtp:username", Rules: "nullable|string|max:191"},
	{Field: "mail:mailers:smtp:password", Rules: "nullable|string|max:191"},
	{Field: "mail:from:address", Rules: "required|email"},
	{Field: "mail:from:name", Rules: "nullable|string|max:191"},
}

var mailAttributes = map[string]string{
	"mail:mailers:smtp:host":       "SMTP Host",
	"mail:mailers:smtp:port":       "SMTP Port",
	"mail:mailers:smtp:encryption": "SMTP Encryption",
	"mail:mailers:smtp:username":   "SMTP Username",
	"mail:mailers:smtp:password":   "SMTP Password",
	"mail:from:address":            "Mail From Address",
	"mail:from:name":               "Mail From Name",
}

var errNotSMTP = api.Display("DisplayException", "This feature is only available if SMTP is the selected email driver for the Panel.")

func (h *Handler) getMail(w http.ResponseWriter, r *http.Request) error {
	c := h.Mailer.ConfigFor(r.Context())
	data(w, map[string]any{
		"driver": c.Mailer,
		"settings": map[string]any{
			"mail:mailers:smtp:host":       c.Host,
			"mail:mailers:smtp:port":       c.Port,
			"mail:mailers:smtp:encryption": c.Encryption,
			"mail:mailers:smtp:username":   c.Username,
			"mail:from:address":            c.FromAddr,
			"mail:from:name":               c.FromName,
		},
		"password_set": c.Password != "",
	})
	return nil
}

// updateMail is Settings/MailController::update.
func (h *Handler) updateMail(w http.ResponseWriter, r *http.Request) error {
	if h.Mailer.ConfigFor(r.Context()).Mailer != "smtp" {
		return errNotSMTP
	}
	in, err := h.validate(r, mailRules, mailAttributes)
	if err != nil {
		return err
	}
	// MailSettingsFormRequest::normalize drops an empty password so the
	// stored one is kept; "!e" clears it.
	if p, _ := in["mail:mailers:smtp:password"].(string); p == "" {
		delete(in, "mail:mailers:smtp:password")
	} else if p == "!e" {
		in["mail:mailers:smtp:password"] = ""
	}
	for _, k := range mailKeys {
		val, ok := in[k]
		if !ok {
			continue
		}
		s := settingString(val)
		if k == "mail:mailers:smtp:password" && s != "" {
			if s, err = h.Enc.EncryptString(s); err != nil {
				return err
			}
		}
		if err := h.Settings.Set(r.Context(), k, s); err != nil {
			return err
		}
	}
	api.NoContent(w)
	return nil
}

// testMail is Settings/MailController::test: it sends the MailTested
// notification to the signed-in admin.
func (h *Handler) testMail(w http.ResponseWriter, r *http.Request) error {
	u := auth.FromContext(r.Context()).User
	name := h.Settings.Get(r.Context(), "app:name")
	msg := &mail.Message{To: u.Email, Subject: name + " Test Message", Greeting: "Hello " + u.Name() + "!"}
	msg.Line("This is a test of the " + name + " mail system. You're good to go!")
	if err := h.Mailer.Send(r.Context(), msg); err != nil {
		return api.Display("DisplayException", "Sending the test e-mail failed: "+err.Error())
	}
	api.NoContent(w)
	return nil
}
