// Package sandboxpage is the shared look of the sandbox simulator pages
// (development only).
package sandboxpage

import (
	"html/template"
	"net/http"

	"github.com/labstack/echo/v4"
)

const css = `*{box-sizing:border-box}body{margin:0;font:16px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif;background:#f4f4f5;color:#18181b}
main{max-width:30rem;margin:0 auto;padding:1.5rem 1rem}
.banner{background:#fef3c7;color:#78350f;border:1px solid #fcd34d;border-radius:.75rem;padding:.75rem 1rem;font-size:.875rem}
.card{background:#fff;border:1px solid #e4e4e7;border-radius:1rem;padding:1.25rem;margin-top:1rem}
h1{font-size:1.25rem;margin:0 0 .25rem}.muted{color:#52525b;font-size:.875rem;margin:0}
.total{font-size:1.75rem;font-weight:700;margin:.75rem 0 0}
label{display:block;font-weight:600;margin-bottom:.5rem}
input{width:100%;min-height:2.75rem;padding:.5rem .75rem;border:1px solid #d4d4d8;border-radius:.75rem;font:inherit;font-family:ui-monospace,Menlo,monospace}
dl{margin:.75rem 0 0}dl div{display:flex;justify-content:space-between;gap:1rem;padding:.375rem 0;font-size:.875rem}
dt{color:#52525b}dd{margin:0;text-align:right;overflow-wrap:anywhere}
.note{border-radius:.75rem;padding:.75rem 1rem;margin:1rem 0 0;font-size:.875rem;background:#f4f4f5}
.ok{background:#dcfce7;color:#14532d}.bad{background:#fee2e2;color:#7f1d1d}
button{width:100%;min-height:2.75rem;border-radius:.75rem;font:inherit;font-weight:600;cursor:pointer;margin-top:.75rem;border:1px solid #d4d4d8;background:#fff}
button.primary{background:#4338ca;border-color:#4338ca;color:#fff;margin-top:1.25rem}
button:focus-visible,a:focus-visible,input:focus-visible{outline:3px solid #a5b4fc;outline-offset:2px}
.row{display:flex;gap:.5rem}.row button{flex:1}
a{color:#4338ca}
`

// Parse builds a page from its title and the markup inside <main>.
func Parse(title, body string) *template.Template {
	return template.Must(template.New("sandbox").Parse(`<!doctype html>
<html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>` + title + `</title>
<style>
` + css + `</style></head><body><main>
` + body + `
</main></body></html>`))
}

// Render sends the page; its state changes, so it is never cached.
func Render(c echo.Context, t *template.Template, data any) error {
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextHTMLCharsetUTF8)
	c.Response().WriteHeader(http.StatusOK)
	return t.Execute(c.Response(), data)
}
