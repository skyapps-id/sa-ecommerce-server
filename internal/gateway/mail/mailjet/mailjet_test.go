package mailjet

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"sa-ecommerce/server/internal/ports/mail"
)

func TestSend(t *testing.T) {
	var got struct{ Messages []message }
	status, reply := 200, `{"Messages":[{"Status":"success"}]}`
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if u, p, _ := r.BasicAuth(); u != "pub" || p != "priv" {
			t.Errorf("auth = %q %q", u, p)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	defer srv.Close()
	s := New("pub", "priv")
	s.url = srv.URL
	m := mail.Message{ID: "1", From: mail.Address{Email: "toko@skyapps.id", Name: "Toko"}, ReplyTo: "cs@skyapps.id",
		To: "budi@mail.id", Subject: "Halo", HTML: "<p>Halo</p>", Text: "Halo"}

	if err := s.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if g := got.Messages[0]; g.From.Name != "Toko" || g.ReplyTo.Email != "cs@skyapps.id" || g.To[0].Email != "budi@mail.id" ||
		g.HTMLPart != m.HTML || g.TextPart != "Halo" || g.CustomID != "1" || g.TrackClicks != "disabled" {
		t.Fatalf("sent %+v", g)
	}

	for _, c := range []struct {
		status int
		reply  string
		final  bool
	}{
		{400, `{"Messages":[{"Status":"error","Errors":[{"ErrorMessage":"bad address"}]}]}`, true},
		{401, `{"ErrorMessage":"API key authentication failure"}`, false},
		{429, ``, false},
		{502, `<html>`, false},
	} {
		status, reply = c.status, c.reply
		err := s.Send(context.Background(), m)
		if err == nil || errors.Is(err, mail.ErrRejected) != c.final {
			t.Errorf("%d: %v", c.status, err)
		}
	}

	calls = 0
	for _, to := range []string{"siti@mail.test", "a@example.com", "b@Shop.EXAMPLE"} {
		m.To = to
		if err := s.Send(context.Background(), m); !errors.Is(err, mail.ErrRejected) {
			t.Errorf("%s: %v", to, err)
		}
	}
	if calls != 0 {
		t.Errorf("%d emails left for test addresses", calls)
	}
}
