// Package mail is the port for email providers: each one is an adapter, and
// the built-in sandbox keeps the emails to look at instead of sending them.
package mail

import (
	"context"
	"errors"
)

// ErrRejected: the provider will never take this email; trying again is useless.
var ErrRejected = errors.New("mail: rejected")

type Address struct {
	Email string
	Name  string
}

type Message struct {
	// ID names the email at the provider, to find it in their log.
	ID   string
	From Address
	// ReplyTo is empty when nobody reads the answers.
	ReplyTo string
	To      string
	Subject string
	HTML    string
	Text    string
}

type Sender interface {
	Name() string
	Send(ctx context.Context, m Message) error
}
