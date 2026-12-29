package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// MSG91 sends DLT-registered template SMS through MSG91's Flow API
// (POST https://control.msg91.com/api/v5/flow). Indian SMS must use a
// template registered on the DLT platform; the template's variables are
// filled per message.
type MSG91 struct {
	AuthKey string
	BaseURL string // default https://control.msg91.com
	Client  *http.Client
}

// SendTemplate sends one SMS from a template with the given variables
// (names as in the template, e.g. "name", "link").
func (m MSG91) SendTemplate(ctx context.Context, templateID, toE164 string, vars map[string]string) error {
	if templateID == "" {
		return fmt.Errorf("msg91: no template configured")
	}
	rcpt := map[string]string{"mobiles": strings.TrimPrefix(toE164, "+")}
	for k, v := range vars {
		rcpt[k] = v
	}
	body, _ := json.Marshal(map[string]any{"template_id": templateID, "short_url": "0", "recipients": []any{rcpt}})
	base := m.BaseURL
	if base == "" {
		base = "https://control.msg91.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v5/flow", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("authkey", m.AuthKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	c := m.Client
	if c == nil {
		c = &http.Client{Timeout: 8 * time.Second}
	}
	res, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("msg91: %w", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	var out struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode/100 != 2 || out.Type == "error" {
		return fmt.Errorf("msg91: status %d: %s", res.StatusCode, firstNonEmpty(out.Message, string(raw)))
	}
	return nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// MSG91OTP sends one-time codes through MSG91 as an SMS (notification.SMS).
// Indian SMS must match a DLT template, so it sends the code in the
// template's ##otp## variable rather than the free text it is given.
type MSG91OTP struct {
	MSG91
	TemplateID string
}

var otpCode = regexp.MustCompile(`\b\d{6}\b`)

// SendSMS implements SMS.
func (m MSG91OTP) SendSMS(ctx context.Context, toE164, message string) error {
	code := otpCode.FindString(message)
	if code == "" {
		return fmt.Errorf("msg91: only one-time codes can be sent (no code in the message)")
	}
	return m.SendTemplate(ctx, m.TemplateID, toE164, map[string]string{"otp": code})
}
