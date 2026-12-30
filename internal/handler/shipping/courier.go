package shipping

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	shippingsandbox "sa-ecommerce/server/internal/gateway/shipping/sandbox"
	"sa-ecommerce/server/internal/handler/sandboxpage"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/clock"
	"sa-ecommerce/server/internal/pkg/response"
	portshipping "sa-ecommerce/server/internal/ports/shipping"
	"sa-ecommerce/server/internal/ports/usecase"
)

// maxCallback caps a callback body; real ones are a few kilobytes.
const maxCallback = 64 << 10

// wib is when the simulator says things happened.
var wib = time.FixedZone("WIB", 7*3600)

// CourierHandler receives courier callbacks and, in development, serves the
// sandbox courier's simulator.
type CourierHandler struct {
	uc       usecase.OrderUsecase
	sandbox  *shippingsandbox.Carrier
	frontURL string
}

// NewCourierHandler: sandbox is nil outside development.
func NewCourierHandler(uc usecase.OrderUsecase, sandbox *shippingsandbox.Carrier, frontURL string) *CourierHandler {
	return &CourierHandler{uc: uc, sandbox: sandbox, frontURL: strings.TrimRight(frontURL, "/")}
}

// @Summary Courier callback
// @Description One endpoint for every carrier adapter: the adapter named in the path verifies the signature and reads the body. A delivered parcel makes its order DELIVERED; pick-up, transit, out for delivery and failed attempts are added to the parcel's steps. Anything else is accepted and ignored, and repeats are harmless.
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
	// Booked and not collected yet.
	Waiting   bool
	Delivered bool
	Back      string
	Steps     []courierStep
}

type courierStep struct {
	Label, Detail, At string
}

// stepLabels are the steps the simulator can report, in the order they happen.
var stepLabels = map[string]string{
	entity.ShipmentPickedUp:       "Sudah di-pickup",
	entity.ShipmentInTransit:      "Dalam perjalanan",
	entity.ShipmentOutForDelivery: "Sedang diantar ke tujuan",
	entity.ShipmentDeliveryFailed: "Gagal diantar",
}

// Simulator stands in for the courier's app: type the tracking number the
// admin gave the parcel, then report each step until it is delivered (development only).
func (h *CourierHandler) Simulator(c echo.Context) error {
	v := courierView{TrackingNo: strings.TrimSpace(c.QueryParam("tracking_no"))}
	if v.TrackingNo != "" {
		o, err := h.uc.FindByTracking(c.Request().Context(), h.sandbox.Name(), v.TrackingNo)
		var app *apperror.AppError
		switch {
		case err == nil:
			v.Order, v.TrackingNo = o, parcelNo(o)
			if a := o.Address; a != nil {
				v.City = a.City
			}
			v.Waiting = o.Status == entity.OrderProcessing && o.Booking.Open()
			v.OnTheWay = o.Status == entity.OrderShipped || v.Waiting
			v.Delivered = o.Status == entity.OrderDelivered || o.Status == entity.OrderCompleted
			if o.Shipment != nil {
				for _, e := range o.Shipment.Events {
					v.Steps = append(v.Steps, courierStep{Label: stepLabels[e.Status], At: e.HappenedAt.In(wib).Format("02/01/2006 15:04"),
						Detail: strings.Trim(e.Location+" · "+e.Note, " ·")})
				}
			}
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
	action := c.FormValue("action")
	if action != portshipping.StatusDelivered && action != portshipping.StatusCancelled && !entity.ValidShipmentStep(action) {
		return apperror.New(apperror.InvalidRequest, "unknown action")
	}
	o, err := h.uc.FindByTracking(ctx, h.sandbox.Name(), c.FormValue("tracking_no"))
	if err != nil {
		return err
	}
	no, ref := parcelNo(o), ""
	if b := o.Booking; b.Open() && b.Provider == h.sandbox.Name() {
		ref = b.ProviderRef
	}
	n, err := h.sandbox.Notify(shippingsandbox.Body{Ref: ref, CourierCode: o.CourierCode,
		TrackingNo: no, Status: action, Location: c.FormValue("location"),
		Note: c.FormValue("note"), At: clock.Now()})
	if err != nil {
		return err
	}
	if err := h.uc.HandleShippingNotification(ctx, h.sandbox.Name(), n); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/v1/sandbox/shipments?tracking_no="+url.QueryEscape(no))
}

// parcelNo is the number the parcel travels under, or will.
func parcelNo(o *entity.Order) string {
	if o.Shipment != nil {
		return o.Shipment.TrackingNo
	}
	if o.Booking != nil {
		return o.Booking.TrackingNo
	}
	return ""
}

var courierTpl = sandboxpage.Parse("Sandbox pengiriman", `<p class="banner"><strong>Mode sandbox.</strong> Halaman ini tiruan untuk pengujian. Tidak ada paket yang benar-benar dikirim.</p>
<div class="card">
<h1>Simulator kurir</h1>
<p class="muted">Pengganti aplikasi kurir. Masukkan no. resi yang diinput admin saat mengirim pesanan, atau yang didapat saat admin memanggil kurir.</p>
<form method="get" action="/v1/sandbox/shipments" style="margin-top:1rem">
<label for="tracking">No. resi</label>
<input id="tracking" name="tracking_no" value="{{.TrackingNo}}" autocomplete="off" autocapitalize="characters" spellcheck="false" maxlength="100" required{{if not .Order}} autofocus{{end}}>
<button{{if not .Order}} class="primary"{{end}}>Cari paket</button>
</form>
{{if .Unknown}}<p class="note bad" role="alert">Resi tidak ditemukan. Pesanan harus sudah dikirim, atau kurirnya sudah dipanggil, dengan kurir sandbox, bukan kurir toko.</p>{{end}}
</div>
{{if .Order}}
<div class="card">
<h1>Paket {{.TrackingNo}}</h1>
<dl>
<div><dt>Pesanan</dt><dd>{{.Order.OrderNo}}</dd></div>
<div><dt>Kurir</dt><dd>{{.Order.CourierName}} {{.Order.ServiceName}}</dd></div>
{{if .Order.Address}}<div><dt>Penerima</dt><dd>{{.Order.Address.RecipientName}}</dd></div>{{end}}
{{if .City}}<div><dt>Tujuan</dt><dd>{{.City}}</dd></div>{{end}}
</dl>
{{if .OnTheWay}}
<form method="post" action="/v1/sandbox/shipments">
<input type="hidden" name="tracking_no" value="{{.TrackingNo}}">
<label for="location" style="margin-top:1rem">Lokasi (opsional)</label>
<input id="location" name="location" maxlength="120" placeholder="mis. Gudang Bandung" autocomplete="off">
<label for="note" style="margin-top:1rem">Keterangan (opsional)</label>
<input id="note" name="note" maxlength="300" placeholder="mis. Rumah kosong" autocomplete="off">
<button name="action" value="picked_up">Sudah di-pickup</button>
<button name="action" value="in_transit">Dalam perjalanan</button>
<button name="action" value="out_for_delivery">Sedang diantar ke tujuan</button>
<button name="action" value="delivery_failed">Gagal diantar</button>
<button class="primary" name="action" value="delivered">Paket sampai ke penerima</button>
{{if .Waiting}}<button name="action" value="cancelled">Kurir batal mengambil</button>{{end}}
</form>
{{else if .Delivered}}
<p class="note ok" role="status">Paket sudah sampai. Status pesanan di toko berubah sendiri.</p>
{{else}}
<p class="note" role="status">Pesanan ini tidak sedang dikirim.</p>
{{end}}
{{if .Steps}}<h2 style="margin-top:1.25rem">Sudah dilaporkan</h2>
<dl>{{range .Steps}}<div><dt>{{.At}}</dt><dd>{{.Label}}{{if .Detail}}<br><span class="muted">{{.Detail}}</span>{{end}}</dd></div>{{end}}</dl>{{end}}
<p class="muted" style="margin-top:1rem"><a href="{{.Back}}">Buka pesanan di toko</a></p>
</div>
{{end}}`)
