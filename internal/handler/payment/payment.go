// Package payment receives payment gateway callbacks and, in development,
// serves the sandbox gateway's payment page.
package payment

import (
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	paymentsandbox "sa-ecommerce/server/internal/gateway/payment/sandbox"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/payment"
	"sa-ecommerce/server/internal/ports/usecase"
)

// maxCallback caps a callback body; real ones are a few kilobytes.
const maxCallback = 64 << 10

type PaymentHandler struct {
	uc       usecase.OrderUsecase
	sandbox  *paymentsandbox.Gateway
	frontURL string
}

// NewPaymentHandler: sandbox is nil unless the sandbox gateway is in use.
func NewPaymentHandler(uc usecase.OrderUsecase, sandbox *paymentsandbox.Gateway, frontURL string) *PaymentHandler {
	return &PaymentHandler{uc: uc, sandbox: sandbox, frontURL: strings.TrimRight(frontURL, "/")}
}

// @Summary Payment gateway callback
// @Description One endpoint for every gateway adapter: the adapter named in the path verifies the signature and reads the body. Every callback is stored as received; repeats are harmless.
// @Tags Webhooks
// @Accept json
// @Produce json
// @Param provider path string true "Gateway adapter, e.g. sandbox"
// @Success 200 {object} response.SuccessResponse
// @Failure 400 {object} response.ErrorResponse "PAYMENT_AMOUNT_MISMATCH or unreadable body"
// @Failure 401 {object} response.ErrorResponse "PAYMENT_SIGNATURE_INVALID"
// @Failure 404 {object} response.ErrorResponse "unknown provider or invoice"
// @Router /v1/webhooks/payments/{provider} [post]
func (h *PaymentHandler) Webhook(c echo.Context) error {
	body, err := io.ReadAll(io.LimitReader(c.Request().Body, maxCallback+1))
	if err != nil || len(body) > maxCallback {
		return apperror.New(apperror.InvalidRequest, "callback body too large or unreadable")
	}
	n := payment.Notification{Header: c.Request().Header.Clone(), Path: c.Request().URL.Path, Body: body}
	if err := h.uc.HandlePaymentNotification(c.Request().Context(), c.Param("provider"), n); err != nil {
		return err
	}
	return response.OK(c, map[string]string{"message": "ok"})
}

type sandboxView struct {
	// Simulator is the page where a code is typed; otherwise one attempt's own page.
	Simulator bool
	Code      string
	Unknown   bool
	Order     *entity.Order
	Payment   *entity.Payment
	Method    string
	Total     string
	Open      bool
	Paid      bool
	Notice    string
	Back      string
}

// SandboxSimulator stands in for the shopper's banking app or e-wallet: they
// type the virtual account number or QRIS text the store shows, see the bill
// and pay it (development only).
func (h *PaymentHandler) SandboxSimulator(c echo.Context) error {
	v := sandboxView{Simulator: true, Code: strings.TrimSpace(c.QueryParam("code"))}
	if v.Code != "" {
		o, p, err := h.uc.FindPaymentByCode(c.Request().Context(), v.Code)
		var app *apperror.AppError
		switch {
		case err == nil:
			h.fill(&v, o, p)
		case errors.As(err, &app) && app.BizCode == apperror.OrderNotFound:
			v.Unknown = true
		default:
			return err
		}
	}
	return render(c, v)
}

// SandboxPage is where an e-wallet or card is paid (development only).
func (h *PaymentHandler) SandboxPage(c echo.Context) error {
	o, p, err := h.uc.FindPayment(c.Request().Context(), c.Param("invoice"))
	if err != nil {
		return err
	}
	var v sandboxView
	h.fill(&v, o, p)
	return render(c, v)
}

func (h *PaymentHandler) fill(v *sandboxView, o *entity.Order, p *entity.Payment) {
	v.Order, v.Payment = o, p
	v.Total, v.Back = rupiah(money.String(p.Amount)), h.back(p, o)
	if p.Method != nil {
		if m, ok := h.sandbox.Options().Find(*p.Method); ok {
			v.Method = m.Name
		}
	}
	v.Open = p.Status == entity.PaymentPending && o.Status == entity.OrderPendingPayment
	v.Paid = p.Status == entity.PaymentPaid
	switch {
	case v.Open:
	case v.Paid:
		v.Notice = "Pembayaran berhasil. Kembali ke tab toko, status pesanannya berubah sendiri."
	case p.Status == entity.PaymentFailed:
		v.Notice = "Pembayaran gagal. Buat kode baru dari halaman pesanan."
	default:
		v.Notice = "Kode ini sudah tidak berlaku. Pakai kode terbaru di halaman pesanan."
	}
}

func render(c echo.Context, v sandboxView) error {
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextHTMLCharsetUTF8)
	c.Response().WriteHeader(http.StatusOK)
	return sandboxTpl.Execute(c.Response(), v)
}

// SandboxAct sends the callback the shopper chose, signed like a real
// provider's, through the same path as the webhook. A code stays in the
// simulator, as a banking app would; the others return to the store.
func (h *PaymentHandler) SandboxAct(c echo.Context) error {
	ctx := c.Request().Context()
	o, p, err := h.uc.FindPayment(ctx, c.Param("invoice"))
	if err != nil {
		return err
	}
	next := h.back(p, o)
	if p.Code != "" {
		next = "/v1/sandbox/payments?code=" + url.QueryEscape(p.Code)
	}
	if p.Status != entity.PaymentPending {
		// A closed code, or the button pressed twice.
		return c.Redirect(http.StatusSeeOther, next)
	}
	status := map[string]string{"pay": payment.StatusPaid, "fail": payment.StatusFailed,
		"expire": payment.StatusExpired}[c.FormValue("action")]
	if status == "" {
		return apperror.New(apperror.InvalidRequest, "unknown action")
	}
	method, ref := "SANDBOX_VA", ""
	if p.Method != nil {
		method = *p.Method
	}
	if p.ProviderRef != nil {
		ref = *p.ProviderRef
	}
	n, err := h.sandbox.Notify(paymentsandbox.Body{InvoiceNo: p.InvoiceNo, ProviderRef: ref, Status: status,
		Amount: money.String(p.Amount), Method: method})
	if err != nil {
		return err
	}
	if err := h.uc.HandlePaymentNotification(ctx, h.sandbox.Name(), n); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, next)
}

func (h *PaymentHandler) back(p *entity.Payment, o *entity.Order) string {
	if u, ok := h.sandbox.ReturnURL(p.InvoiceNo); ok && u != "" {
		return u
	}
	return h.frontURL + "/orders/" + o.OrderNo
}

// rupiah groups thousands the Indonesian way: 175000 -> 175.000.
func rupiah(whole string) string {
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	return b.String()
}

var sandboxTpl = template.Must(template.New("sandbox").Parse(`<!doctype html>
<html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>Sandbox pembayaran</title>
<style>
*{box-sizing:border-box}body{margin:0;font:16px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif;background:#f4f4f5;color:#18181b}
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
</style></head><body><main>
<p class="banner"><strong>Mode sandbox.</strong> Halaman ini tiruan untuk pengujian. Tidak ada uang yang berpindah.</p>
{{if .Simulator}}
<div class="card">
<h1>Simulator pembayaran</h1>
<p class="muted">Pengganti m-banking atau e-wallet. Masukkan nomor virtual account atau kode QRIS dari halaman pesanan.</p>
<form method="get" action="/v1/sandbox/payments" style="margin-top:1rem">
<label for="code">Kode pembayaran</label>
<input id="code" name="code" value="{{.Code}}" placeholder="9901… atau SANDBOX-QRIS-…" autocomplete="off" autocapitalize="characters" spellcheck="false" maxlength="100" required{{if not .Order}} autofocus{{end}}>
<button{{if not .Order}} class="primary"{{end}}>Cek tagihan</button>
</form>
{{if .Unknown}}<p class="note bad" role="alert">Kode tidak ditemukan. Cek lagi kode di halaman pesanan.</p>{{end}}
</div>
{{end}}
{{if .Order}}
<div class="card">
<h1>Pesanan {{.Order.OrderNo}}</h1>
<p class="total">Rp {{.Total}}</p>
<dl>
{{if .Method}}<div><dt>Metode</dt><dd>{{.Method}}</dd></div>{{end}}
<div><dt>Atas nama</dt><dd>{{.Order.ContactName}}</dd></div>
<div><dt>No. tagihan</dt><dd>{{.Payment.InvoiceNo}}</dd></div>
</dl>
{{if .Open}}
<form method="post" action="/v1/sandbox/payments/{{.Payment.InvoiceNo}}">
<button class="primary" name="action" value="pay">Bayar sekarang</button>
<div class="row">
<button name="action" value="fail">Simulasikan gagal</button>
<button name="action" value="expire">Simulasikan kedaluwarsa</button>
</div>
</form>
{{else}}
<p class="note{{if .Paid}} ok{{end}}" role="status">{{.Notice}}</p>
{{end}}
<p class="muted" style="margin-top:1rem"><a href="{{.Back}}">Kembali ke toko</a></p>
</div>
{{end}}
</main></body></html>`))
