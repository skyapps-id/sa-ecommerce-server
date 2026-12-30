// Package smtp sends email through any SMTP server: a hosting mailbox, an
// office account, or Mailpit on a developer's machine.
package smtp

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"net/smtp"
	"net/textproto"
	"net/url"
	"strings"
	"time"

	"sa-ecommerce/server/internal/ports/mail"
)

const timeout = 30 * time.Second

var _ mail.Sender = (*Sender)(nil)

type Sender struct {
	host, port     string
	user, password string
	// implicitTLS: encrypted from the first byte (port 465), not by STARTTLS.
	implicitTLS bool
	local       bool
	tls         *tls.Config
}

// New reads smtp://user:password@host:port, with the user and password URL
// encoded ("@" is %40). smtps:// or port 465 is encrypted from the start; any
// other port must offer STARTTLS, unless the server is on this machine.
func New(dsn string) (*Sender, error) {
	// Errors never repeat the DSN: it holds the password.
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "smtp" && u.Scheme != "smtps") || u.Hostname() == "" {
		return nil, errors.New("MAIL_DSN must look like smtp://user:password@host:port, with special characters in the user and password URL encoded")
	}
	s := &Sender{host: u.Hostname(), port: u.Port(), implicitTLS: u.Scheme == "smtps" || u.Port() == "465"}
	if s.port == "" {
		s.port = "587"
		if s.implicitTLS {
			s.port = "465"
		}
	}
	if u.User != nil {
		s.user = u.User.Username()
		s.password, _ = u.User.Password()
	}
	ip := net.ParseIP(s.host)
	s.local = s.host == "localhost" || (ip != nil && ip.IsLoopback())
	s.tls = &tls.Config{ServerName: s.host, MinVersion: tls.VersionTLS12}
	return s, nil
}

func (*Sender) Name() string { return "smtp" }

func (s *Sender) Send(ctx context.Context, m mail.Message) error {
	// A local catcher such as Mailpit takes any address.
	if !s.local && mail.Reserved(m.To) {
		return fmt.Errorf("%w: %s is a test address", mail.ErrRejected, m.To)
	}
	body, err := compose(m, time.Now())
	if err != nil {
		return fmt.Errorf("smtp: compose: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c, err := s.connect(ctx)
	if err != nil {
		return fmt.Errorf("smtp: %w", err)
	}
	defer c.Close()
	if err := c.Mail(m.From.Email); err != nil {
		return fmt.Errorf("smtp: sender: %w", err)
	}
	if err := c.Rcpt(m.To); err != nil {
		err = fmt.Errorf("smtp: recipient: %w", err)
		// Only "no such address" is final. Everything else, a wrong password
		// or a full mailbox, passes once someone or something fixes it.
		var reply *textproto.Error
		if errors.As(err, &reply) && (reply.Code == 550 || reply.Code == 551 || reply.Code == 553) {
			return fmt.Errorf("%w: %w", mail.ErrRejected, err)
		}
		return err
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp: data: %w", err)
	}
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("smtp: data: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp: data: %w", err)
	}
	// The server has taken the email: a bad goodbye must not send it twice.
	_ = c.Quit()
	return nil
}

func (s *Sender) connect(ctx context.Context) (*smtp.Client, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(s.host, s.port))
	if err != nil {
		return nil, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	if s.implicitTLS {
		conn = tls.Client(conn, s.tls)
	}
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if err := s.greet(c); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (s *Sender) greet(c *smtp.Client) error {
	if !s.implicitTLS {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(s.tls); err != nil {
				return fmt.Errorf("starttls: %w", err)
			}
		} else if !s.local {
			// The emails carry links that open orders and accounts.
			return errors.New("the server offers no encryption; use its TLS port")
		}
	}
	if s.user == "" {
		return nil
	}
	if err := c.Auth(smtp.PlainAuth("", s.user, s.password, s.host)); err != nil {
		return fmt.Errorf("sign in: %w", err)
	}
	return nil
}

// compose writes the email with a plain text and an HTML version of it.
func compose(m mail.Message, now time.Time) ([]byte, error) {
	var parts bytes.Buffer
	mw := multipart.NewWriter(&parts)
	for _, p := range []struct{ kind, text string }{{"text/plain", m.Text}, {"text/html", m.HTML}} {
		w, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		q := quotedprintable.NewWriter(w)
		if _, err := q.Write([]byte(p.text)); err != nil {
			return nil, err
		}
		if err := q.Close(); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}

	var b bytes.Buffer
	// A line break in a value would start a header of its own.
	header := func(name, value string) {
		fmt.Fprintf(&b, "%s: %s\r\n", name, strings.NewReplacer("\r", "", "\n", "").Replace(value))
	}
	header("Date", now.Format(time.RFC1123Z))
	header("From", (&netmail.Address{Name: m.From.Name, Address: m.From.Email}).String())
	header("To", (&netmail.Address{Address: m.To}).String())
	if m.ReplyTo != "" {
		header("Reply-To", (&netmail.Address{Address: m.ReplyTo}).String())
	}
	header("Subject", mime.QEncoding.Encode("utf-8", m.Subject))
	if m.ID != "" {
		header("Message-ID", "<"+m.ID+"@"+m.From.Email[strings.LastIndex(m.From.Email, "@")+1:]+">")
	}
	// Out-of-office replies are not for a store's automatic email.
	header("Auto-Submitted", "auto-generated")
	header("MIME-Version", "1.0")
	header("Content-Type", `multipart/alternative; boundary="`+mw.Boundary()+`"`)
	b.WriteString("\r\n")
	b.Write(parts.Bytes())
	return b.Bytes(), nil
}
