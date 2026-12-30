package payment

import "errors"

// ErrUnavailable: no gateway takes this payment now.
var ErrUnavailable = errors.New("payment: no gateway for this method")

// Providers are the gateways in use. The admin decides which one takes each
// kind of payment, and may change it while the server runs: ask every time.
type Providers interface {
	// Options is what the store offers now.
	Options() Options
	// For is the gateway that starts a payment by this method; an empty method
	// is for a gateway whose own page asks.
	For(method string) (Gateway, error)
	// Named finds a connected gateway, chosen for new payments or not: older
	// payments still report through it.
	Named(name string) (Gateway, bool)
	// All are the connected gateways.
	All() []Gateway
}

// Only is one gateway that takes everything it can.
func Only(g Gateway) Providers { return only{g} }

type only struct{ g Gateway }

func (o only) Options() Options { return o.g.Options() }
func (o only) For(method string) (Gateway, error) {
	if _, ok := o.g.Options().Find(method); method != "" && !ok {
		return nil, ErrUnavailable
	}
	return o.g, nil
}
func (o only) Named(name string) (Gateway, bool) { return o.g, name == o.g.Name() }
func (o only) All() []Gateway                    { return []Gateway{o.g} }
