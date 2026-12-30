package mail

import (
	_ "embed"
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"

	"sa-ecommerce/server/internal/entity"
)

// view is one email, before it becomes HTML and plain text.
type view struct {
	Lang       lang
	Subject    string
	Heading    string
	Paragraphs []string
	Button     *button
	Rows       []row
	Items      []item
	Totals     []row
	Total      *row
	// Note is the small print under the button.
	Note string

	// Filled in by dress.
	Store   string
	HomeURL string
	LogoURL string
	Brand   string
	OnBrand string
	Contact []string
}

type button struct{ Label, URL string }

type row struct{ Label, Value string }

type item struct {
	Name     string
	Label    string
	ImageURL string
	Qty      int
	Total    string
}

const defaultBrand = "#4338ca"

// dress gives the email the store's name, logo, colour and contacts.
func (v *view) dress(p *entity.StoreProfile, homeURL string) {
	// One line: it also becomes the sender's name.
	v.Store = strings.Join(strings.Fields(p.Name), " ")
	v.HomeURL, v.LogoURL = homeURL, p.LogoURL
	v.Brand = p.ThemeColor
	if v.Brand == "" {
		v.Brand = defaultBrand
	}
	v.OnBrand = readableOn(v.Brand)
	for _, c := range []string{p.Email, p.WhatsApp, p.Phone} {
		if c != "" && (len(v.Contact) == 0 || v.Contact[len(v.Contact)-1] != c) {
			v.Contact = append(v.Contact, c)
		}
	}
}

// Preview is the line mail apps show beside the subject.
func (v *view) Preview() string {
	for _, p := range v.Paragraphs {
		if !strings.HasSuffix(p, ",") {
			return p
		}
	}
	return v.Heading
}

func (v *view) FallbackText() string {
	return v.Lang.t("Tombol tidak berfungsi? Buka tautan ini:", "Button not working? Open this link:")
}

func (v *view) ContactText() string {
	return v.Lang.t("Ada pertanyaan? Hubungi kami:", "Questions? Contact us:")
}

//go:embed email.html
var emailHTML string

var tpl = template.Must(template.New("email").Parse(emailHTML))

func (v *view) html() (string, error) {
	var b strings.Builder
	if err := tpl.Execute(&b, v); err != nil {
		return "", err
	}
	return b.String(), nil
}

// text is the same email for apps that show no HTML.
func (v *view) text() string {
	var b strings.Builder
	line := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	line("%s\n", v.Heading)
	for _, p := range v.Paragraphs {
		line("%s\n", p)
	}
	for _, r := range v.Rows {
		line("%s: %s", r.Label, r.Value)
	}
	if v.Button != nil {
		line("\n%s:\n%s", v.Button.Label, v.Button.URL)
	}
	if len(v.Items) > 0 {
		line("")
	}
	for _, it := range v.Items {
		name := it.Name
		if it.Label != "" {
			name += " (" + it.Label + ")"
		}
		line("%d x %s  %s", it.Qty, name, it.Total)
	}
	for _, r := range v.Totals {
		line("%s: %s", r.Label, r.Value)
	}
	if v.Total != nil {
		line("%s: %s", v.Total.Label, v.Total.Value)
	}
	if v.Note != "" {
		line("\n%s", v.Note)
	}
	line("\n%s\n%s", v.Store, v.HomeURL)
	if len(v.Contact) > 0 {
		line("%s", strings.Join(v.Contact, " / "))
	}
	return b.String()
}

// readableOn is black or white, whichever stands out more on a #rrggbb colour.
func readableOn(hex string) string {
	n, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	if err != nil {
		return "#ffffff"
	}
	lin := func(c uint64) float64 {
		s := float64(c&0xff) / 255
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	lum := 0.2126*lin(n>>16) + 0.7152*lin(n>>8) + 0.0722*lin(n)
	if 1.05/(lum+0.05) >= 4.5 {
		return "#ffffff"
	}
	return "#18181b"
}
