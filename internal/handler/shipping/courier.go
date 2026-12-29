package shipping

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/handler/sandboxpage"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/response"
	portshipping "sa-ecommerce/server/internal/ports/shipping"
	"sa-ecommerce/server/internal/ports/usecase"
)

// maxCallback caps a callback body; real ones are a few kilobytes.
const maxCallback = 64 << 10

// CourierHandler receives courier callbacks and, in development, serves the
// sandbox courier's simulator.
type CourierHandler struct {
	uc       usecase.OrderUsecase
	sandbox  *shippingsandbox.Carrier
	frontURL string
}

// NewCourierHandler: sandbox is nil unless the sandbox carrier is in use.
func NewCourierHandler(uc usecase.OrderUsecase, sandbox *shippingsandbox.Carrier, frontURL string) *CourierHandler {
	return &CourierHandler{uc: uc, sandbox: sandbox, frontURL: strings.TrimRight(frontURL, "/")}
}

// @Summary Courier callback
// @Description One endpoint for every carrier adapter: the adapter named in the path verifies the signature and reads the body. A delivered parcel makes its order DELIVERED; other steps are accepted and ignored, and repeats are harmless.
// @Tags Webhooks
// @Accept json
// @Produce json
// @Param provider path string true "Carrier adapter, e.g. sandbox"
// @Success 200 {object} response.SuccessResponse
// @Failure 400 {object} response.ErrorResponse "unreadable body"
// @Failure 401 {object} response.ErrorResponse "SHIPPING_SIGNATURE_INVALID"
// @Failure 404 {object} response.ErrorResponse "unknown provider or tracking number"
// @Router /v1/webhooks/shipping/{provider} [post]
func (h *CourierHandler) Webhook(c echo.Context) error {
	body, err := io.ReadAll(io.LimitReader(c.Request().Body, maxCallback+1))
	if err != nil || len(body) > maxCallback {
		return apperror.New(apperror.InvalidRequest, "callback body too large or unreadable")
	}
	n := portshipping.Notification{Header: c.Request().Header.Clone(), Body: body}
	if err := h.uc.HandleShippingNotification(c.Request().Context(), c.Param("provider"), n); err != nil {
		return err
	}
	return response.OK(c, map[string]string{"message": "ok"})
}

type courierView struct {
	TrackingNo string
	Unknown    bool
	Order      *entity.Order
	City       string
	OnTheWay   bool
	Delivered  bool
	Back       string
}

// Simulator stands in for the courier's app: type the tracking number the
// admin gave the parcel, then report it delivered (development only).
func (h *CourierHandler) Simulator(c echo.Context) error {
	v := courierView{TrackingNo: strings.TrimSpace(c.QueryParam("tracking_no"))}
	if v.TrackingNo != "" {
		o, err := h.uc.FindByTracking(c.Request().Context(), v.TrackingNo)
		var app *apperror.AppError
		switch {
		case err == nil:
			v.Order, v.TrackingNo = o, o.Shipment.TrackingNo
			if a := o.Address; a != nil {
				v.City = a.City
			}
			v.OnTheWay = o.Status == entity.OrderShipped
			v.Delivered = o.Status == entity.OrderDelivered || o.Status == entity.OrderCompleted
			v.Back = h.frontURL + "/orders/" + o.OrderNo
		case errors.As(err, &app) && app.BizCode == apperror.OrderNotFound:
			v.Unknown = true
		default:
			return err
		}
	}
	return sandboxpage.Render(c, courierTpl, v)
}

// Act sends the callback, signed like a real provider's, through the same
// path as the webhook.
func (h *CourierHandler) Act(c echo.Context) error {
	ctx := c.Request().Context()
	if c.FormValue("action") != portshipping.StatusDelivered {
		return apperror.New(apperror.InvalidRequest, "unknown action")
	}
	o, err := h.uc.FindByTracking(ctx, c.FormValue("tracking_no"))
	if err != nil {
		return err
	}
	n, err := h.sandbox.Notify(shippingsandbox.Body{CourierCode: o.Shipment.CourierCode,
		TrackingNo: o.Shipment.TrackingNo, Status: portshipping.StatusDelivered})
	if err != nil {
		return err
	}
	if err := h.uc.HandleShippingNotification(ctx, h.sandbox.Name(), n); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/v1/sandbox/shipments?tracking_no="+url.QueryEscape(o.Shipment.TrackingNo))
}

var courierTpl = sandboxpage.Parse("Sandbox pengiriman", `<p class="banner"><strong>Mode sandbox.</strong> Halaman ini tiruan untuk pengujian. Tidak ada paket yang benar-benar dikirim.</p>
<div class="card">
<h1>Simulator kurir</h1>
<p class="muted">Pengganti aplikasi kurir. Masukkan no. resi yang diinput admin saat mengirim pesanan.</p>
<form method="get" action="/v1/sandbox/shipments" style="margin-top:1rem">
<label for="tracking">No. resi</label>
<input id="tracking" name="tracking_no" value="{{.TrackingNo}}" autocomplete="off" autocapitalize="characters" spellcheck="false" maxlength="100" required{{if not .Order}} autofocus{{end}}>
<button{{if not .Order}} class="primary"{{end}}>Cari paket</button>
</form>
{{if .Unknown}}<p class="note bad" role="alert">Resi tidak ditemukan. Pesanan harus sudah dikirim dengan kurir sandbox, bukan kurir toko.</p>{{end}}
</div>
{{if .Order}}
<div class="card">
<h1>Paket {{.TrackingNo}}</h1>
<dl>
<div><dt>Pesanan</dt><dd>{{.Order.OrderNo}}</dd></div>
<div><dt>Kurir</dt><dd>{{.Order.Shipment.CourierName}} {{.Order.Shipment.ServiceName}}</dd></div>
{{if .Order.Address}}<div><dt>Penerima</dt><dd>{{.Order.Address.RecipientName}}</dd></div>{{end}}
{{if .City}}<div><dt>Tujuan</dt><dd>{{.City}}</dd></div>{{end}}
</dl>
{{if .OnTheWay}}
<form method="post" action="/v1/sandbox/shipments">
<input type="hidden" name="tracking_no" value="{{.TrackingNo}}">
<button class="primary" name="action" value="delivered">Paket sampai ke penerima</button>
</form>
{{else if .Delivered}}
<p class="note ok" role="status">Paket sudah sampai. Status pesanan di toko berubah sendiri.</p>
{{else}}
<p class="note" role="status">Pesanan ini tidak sedang dikirim.</p>
{{end}}
<p class="muted" style="margin-top:1rem"><a href="{{.Back}}">Buka pesanan di toko</a></p>
</div>
{{end}}`)
