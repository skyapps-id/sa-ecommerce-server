package shipping

// Providers are the carriers in use. The admin decides which one serves each
// service group, and may change it while the server runs: ask every time.
type Providers interface {
	// Serving names the carrier of a service group; empty when it is off.
	Serving(group string) string
	// Named finds a connected carrier, chosen for new orders or not: older
	// parcels still report through it.
	Named(name string) (Carrier, bool)
	// All are the connected carriers.
	All() []Carrier
}

// Only is one carrier that serves every group.
func Only(c Carrier) Providers { return only{c} }

type only struct{ c Carrier }

func (o only) Serving(string) string             { return o.c.Name() }
func (o only) Named(name string) (Carrier, bool) { return o.c, name == o.c.Name() }
func (o only) All() []Carrier                    { return []Carrier{o.c} }
