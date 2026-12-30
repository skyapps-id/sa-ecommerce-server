package smtp

import (
	"bufio"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	netmail "net/mail"
	"strings"
	"testing"

	"sa-ecommerce/server/internal/ports/mail"
)

// server answers like a small SMTP server; replies replaces an answer by command.
func server(t *testing.T, replies map[string]string) (addr string, got chan string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	got = make(chan string, 1)
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		say := func(s string) { _, _ = io.WriteString(conn, s+"\r\n") }
		say("220 ready")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.Fields(line)[0])
			if a, ok := replies[cmd]; ok {
				say(a)
				continue
			}
			switch cmd {
			case "EHLO":
				say("250-here")
				say("250 AUTH PLAIN")
			case "AUTH":
				say("235 ok")
			case "DATA":
				say("354 go")
				var b strings.Builder
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					// A leading dot travels doubled.
					if strings.HasPrefix(l, "..") {
						l = l[1:]
					}
					b.WriteString(l)
				}
				got <- b.String()
				say("250 taken")
			case "QUIT":
				say("221 bye")
				return
			default:
				say("250 ok")
			}
		}
	}()
	return l.Addr().String(), got
}

func message() mail.Message {
	return mail.Message{ID: "m1", From: mail.Address{Email: "toko@skyapps.id", Name: "Toko Émas"}, ReplyTo: "cs@skyapps.id",
		To: "siti@mail.test", Subject: "Pesanan dikirim · SA-1\r\nBcc: x@y.id", Text: "Halo\n.\nSiti", HTML: `<a href="https://toko.id/?token=a=b">Lihat</a>`}
}

func send(t *testing.T, dsn string) error {
	t.Helper()
	s, err := New(dsn)
	if err != nil {
		t.Fatal(err)
	}
	return s.Send(context.Background(), message())
}

func TestSend(t *testing.T) {
	addr, got := server(t, nil)
	if err := send(t, "smtp://toko%40skyapps.id:p%40ss@"+addr); err != nil {
		t.Fatal(err)
	}
	m, err := netmail.ReadMessage(strings.NewReader(<-got))
	if err != nil {
		t.Fatal(err)
	}
	if m.Header.Get("Bcc") != "" {
		t.Fatal("the subject added a header")
	}
	from, err := m.Header.AddressList("From")
	if err != nil || from[0].Name != "Toko Émas" || from[0].Address != "toko@skyapps.id" {
		t.Fatalf("from %v %v", from, err)
	}
	subject, _ := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if !strings.HasPrefix(subject, "Pesanan dikirim · SA-1") || m.Header.Get("Reply-To") != "<cs@skyapps.id>" || m.Header.Get("Message-ID") != "<m1@skyapps.id>" {
		t.Fatalf("headers %v", m.Header)
	}
	_, params, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	mr := multipart.NewReader(m.Body, params["boundary"])
	for _, want := range []string{"Halo\r\n.\r\nSiti", `<a href="https://toko.id/?token=a=b">Lihat</a>`} {
		p, err := mr.NextRawPart()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(quotedprintable.NewReader(p))
		if string(body) != want {
			t.Fatalf("part %q, want %q", body, want)
		}
	}
}

func TestSendFailures(t *testing.T) {
	for _, c := range []struct {
		name, cmd, reply string
		final            bool
	}{
		{"no such address", "RCPT", "550 no such user", true},
		{"full mailbox", "RCPT", "452 mailbox full", false},
		{"wrong password", "AUTH", "535 bad credentials", false},
		{"sender not ours", "MAIL", "553 not your address", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			addr, _ := server(t, map[string]string{c.cmd: c.reply})
			err := send(t, "smtp://u:p@"+addr)
			if err == nil || errors.Is(err, mail.ErrRejected) != c.final {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestPlainTextIsRefused(t *testing.T) {
	addr, got := server(t, nil)
	s, err := New("smtp://u:p@" + addr)
	if err != nil {
		t.Fatal(err)
	}
	s.local = false
	m := message()
	m.To = "siti@skyapps.id"
	if err := s.Send(context.Background(), m); err == nil || !strings.Contains(err.Error(), "no encryption") {
		t.Fatalf("got %v", err)
	}
	if len(got) != 0 {
		t.Fatal("the email went out unencrypted")
	}
	if err := s.Send(context.Background(), message()); !errors.Is(err, mail.ErrRejected) {
		t.Fatalf("a test address: %v", err)
	}
}

func TestDSN(t *testing.T) {
	for dsn, want := range map[string]string{
		"smtp://a:b@smtp.hostinger.com:465": "465 true",
		"smtps://a:b@mail.id":               "465 true",
		"smtp://a:b@mail.id":                "587 false",
		"smtp://127.0.0.1:1025":             "1025 false",
	} {
		s, err := New(dsn)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.port + map[bool]string{true: " true", false: " false"}[s.implicitTLS]; got != want {
			t.Fatalf("%s: %s", dsn, got)
		}
	}
	for _, dsn := range []string{"", "mail.id:465", "https://mail.id", "smtp://a:rahasia%zz@mail.id"} {
		if _, err := New(dsn); err == nil || strings.Contains(err.Error(), "rahasia") {
			t.Fatalf("%q: %v", dsn, err)
		}
	}
}
