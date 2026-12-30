// Package mailjet sends email through Mailjet's Send API v3.1.
package mailjet

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"sa-ecommerce/server/internal/ports/mail"
)

const sendURL = "https://api.mailjet.com/v3.1/send"

var _ mail.Sender = (*Sender)(nil)

type Sender struct {
	public, private string
	url             string
	http            *http.Client
}

func New(apiKeyPublic, apiKeyPrivate string) *Sender {
	return &Sender{public: apiKeyPublic, private: apiKeyPrivate, url: sendURL, http: &http.Client{Timeout: 15 * time.Second}}
}

func (*Sender) Name() string { return "mailjet" }

type address struct {
	Email string `json:"Email"`
	Name  string `json:"Name,omitempty"`
}

type message struct {
	From     address   `json:"From"`
	ReplyTo  *address  `json:"ReplyTo,omitempty"`
	To       []address `json:"To"`
	Subject  string    `json:"Subject"`
	TextPart string    `json:"TextPart"`
	HTMLPart string    `json:"HTMLPart"`
	CustomID string    `json:"CustomID,omitempty"`
	// Links in these emails open orders and accounts: they go to the reader as
	// they are, not through a click counter.
	TrackClicks string `json:"TrackClicks"`
	TrackOpens  string `json:"TrackOpens"`
}

type answer struct {
	ErrorMessage string `json:"ErrorMessage"`
	Messages     []struct {
		Status string `json:"Status"`
		Errors []struct {
			ErrorMessage string `json:"ErrorMessage"`
		} `json:"Errors"`
	} `json:"Messages"`
}

func (a *answer) problem() string {
	for _, m := range a.Messages {
		for _, e := range m.Errors {
			if e.ErrorMessage != "" {
				return e.ErrorMessage
			}
		}
	}
	return a.ErrorMessage
}

func (s *Sender) Send(ctx context.Context, m mail.Message) error {
	if reserved(m.To) {
		return fmt.Errorf("%w: %s is a test address", mail.ErrRejected, m.To)
	}
	msg := message{From: address(m.From), To: []address{{Email: m.To}}, Subject: m.Subject, TextPart: m.Text,
		HTMLPart: m.HTML, CustomID: m.ID, TrackClicks: "disabled", TrackOpens: "disabled"}
	if m.ReplyTo != "" {
		msg.ReplyTo = &address{Email: m.ReplyTo}
	}
	body, err := json.Marshal(map[string]any{"Messages": []message{msg}})
	if err != nil {
		return fmt.Errorf("mailjet: encode: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("mailjet: request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(s.public, s.private)
	resp, err := s.http.Do(req)
	if err != nil {
		return fmt.Errorf("mailjet: send: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var a answer
	_ = json.Unmarshal(raw, &a)
	ok := resp.StatusCode < 300 && len(a.Messages) == 1 && a.Messages[0].Status == "success"
	if ok {
		return nil
	}
	err = fmt.Errorf("mailjet %d: %s", resp.StatusCode, a.problem())
	// Only a complaint about the email itself is final. Bad keys, limits and
	// outages pass once someone or something fixes them.
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode < 300 {
		return fmt.Errorf("%w: %w", mail.ErrRejected, err)
	}
	return err
}

// reserved are the domains nobody has (RFC 2606). Sending there only bounces,
// and bounces cost the sender its reputation.
func reserved(email string) bool {
	domain := strings.ToLower(email[strings.LastIndex(email, "@")+1:])
	for _, d := range []string{"test", "example", "invalid", "localhost", "example.com", "example.net", "example.org"} {
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return true
		}
	}
	return false
}
