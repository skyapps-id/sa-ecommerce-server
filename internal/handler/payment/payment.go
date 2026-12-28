// Package payment receives payment gateway callbacks and, in development,
// serves the sandbox gateway's payment page.
package payment

import (
	"html/template"
	"io"
	"net/http"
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
	Order   *entity.Order
	Payment *entity.Payment
	Total   string
	Open    bool
	Notice  string
	Back    string
}

// SandboxPage is the sandbox gateway's payment page (development only).
func (h *PaymentHandler) SandboxPage(c echo.Context) error {
	o, p, err := h.uc.FindPayment(c.Request().Context(), c.Param("invoice"))
	if err != nil {
		return err
	}
	v := sandboxView{Order: o, Payment: p, Total: rupiah(money.String(p.Amount)), Back: h.back(p, o),
		Open: p.Status == entity.PaymentPending && o.Status == entity.OrderPendingPayment}
	if !v.Open {
		v.Notice = "Tagihan ini sudah " + p.Status + " (pesanan " + string(o.Status) + ")."
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextHTMLCharsetUTF8)
	c.Response().WriteHeader(http.StatusOK)
	return sandboxTpl.Execute(c.Response(), v)
}

// SandboxAct sends the callback the shopper chose, signed like a real
// provider's, through the same path as the webhook, then returns to the store.
func (h *PaymentHandler) SandboxAct(c echo.Context) error {
	ctx := c.Request().Context()
	o, p, err := h.uc.FindPayment(ctx, c.Param("invoice"))
	if err != nil {
		return err
	}
	status := map[string]string{"pay": payment.StatusPaid, "fail": payment.StatusFailed,
		"expire": payment.StatusExpired}[c.FormValue("action")]
	if status == "" {
		return apperror.New(apperror.InvalidRequest, "unknown action")
	}
	method := c.FormValue("method")
	if !allowedMethods[method] {
		method = "SANDBOX_VA"
	}
	ref := ""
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
	return c.Redirect(http.StatusSeeOther, h.back(p, o))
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

var allowedMethods = map[string]bool{
	"SANDBOX_VA": true, "SANDBOX_QRIS": true, "SANDBOX_EWALLET": true, "SANDBOX_CARD": true,
}

var sandboxTpl = template.Must(template.New("sandbox").Parse(`<!doctype html>
<html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>Sandbox pembayaran {{.Payment.InvoiceNo}}</title>
<style>
*{box-sizing:border-box}body{margin:0;font:16px/1.5 system-ui,-apple-system,"Segoe UI",sans-serif;background:#f4f4f5;color:#18181b}
main{max-width:30rem;margin:0 auto;padding:1.5rem 1rem}
.banner{background:#fef3c7;color:#78350f;border:1px solid #fcd34d;border-radius:.75rem;padding:.75rem 1rem;font-size:.875rem}
.card{background:#fff;border:1px solid #e4e4e7;border-radius:1rem;padding:1.25rem;margin-top:1rem}
h1{font-size:1.25rem;margin:0 0 .25rem}.muted{color:#52525b;font-size:.875rem;margin:0}
.total{font-size:1.75rem;font-weight:700;margin:.75rem 0 0}
fieldset{border:0;padding:0;margin:1rem 0 0}legend{font-weight:600;margin-bottom:.5rem}
label{display:flex;align-items:center;gap:.75rem;min-height:2.75rem;padding:.5rem .75rem;border:1px solid #e4e4e7;border-radius:.75rem;margin-top:.5rem;cursor:pointer}
label:has(input:checked){border-color:#4338ca;background:#eef2ff}
input[type=radio]{width:1.125rem;height:1.125rem;accent-color:#4338ca}
button{width:100%;min-height:2.75rem;border-radius:.75rem;font:inherit;font-weight:600;cursor:pointer;margin-top:.75rem;border:1px solid #d4d4d8;background:#fff}
button.primary{background:#4338ca;border-color:#4338ca;color:#fff;margin-top:1.25rem}
button:focus-visible,a:focus-visible{outline:3px solid #a5b4fc;outline-offset:2px}
.row{display:flex;gap:.5rem}.row button{flex:1}
a{color:#4338ca}
</style></head><body><main>
<p class="banner"><strong>Mode sandbox.</strong> Ini halaman bayar tiruan untuk pengujian. Tidak ada uang yang berpindah.</p>
<div class="card">
<h1>Pesanan {{.Order.OrderNo}}</h1>
<p class="muted">Tagihan {{.Payment.InvoiceNo}} · {{.Order.ContactName}}</p>
<p class="total">Rp {{.Total}}</p>
{{if .Open}}
<form method="post">
<fieldset><legend>Metode bayar</legend>
<label><input type="radio" name="method" value="SANDBOX_VA" checked> Virtual account bank</label>
<label><input type="radio" name="method" value="SANDBOX_QRIS"> QRIS</label>
<label><input type="radio" name="method" value="SANDBOX_EWALLET"> E-wallet</label>
<label><input type="radio" name="method" value="SANDBOX_CARD"> Kartu kredit/debit</label>
</fieldset>
<button class="primary" name="action" value="pay">Bayar sekarang</button>
<div class="row">
<button name="action" value="fail">Simulasikan gagal</button>
<button name="action" value="expire">Simulasikan kedaluwarsa</button>
</div>
</form>
{{else}}
<p>{{.Notice}}</p>
{{end}}
<p class="muted" style="margin-top:1rem"><a href="{{.Back}}">Kembali ke toko</a></p>
</div>
</main></body></html>`))
