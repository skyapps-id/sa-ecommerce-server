package marketplace

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/gateway/marketplace/simulator"
	"sa-ecommerce/server/internal/handler/sandboxpage"
	"sa-ecommerce/server/internal/pkg/apperror"
)

var wib = time.FixedZone("WIB", 7*3600)

// SimulatorHandler is the pages of the built-in Shopee (development only).
type SimulatorHandler struct{ sim *simulator.Simulator }

func NewSimulatorHandler(sim *simulator.Simulator) *SimulatorHandler {
	return &SimulatorHandler{sim: sim}
}

// Image is a picture of a product there.
func (h *SimulatorHandler) Image(c echo.Context) error {
	data := h.sim.Photo(c.Param("id"))
	return c.Blob(http.StatusOK, http.DetectContentType(data), data)
}

// API answers the calls of the store.
func (h *SimulatorHandler) API(c echo.Context) error {
	h.sim.ServeHTTP(c.Response(), c.Request())
	return nil
}

var statusText = map[string]string{"UNPAID": "Belum dibayar", "READY_TO_SHIP": "Perlu dikirim", "IN_CANCEL": "Pembeli minta batal",
	"PROCESSED": "Dikemas", "SHIPPED": "Dikirim", "TO_CONFIRM_RECEIVE": "Sudah sampai", "TO_RETURN": "Pembeli minta retur",
	"COMPLETED": "Selesai", "CANCELLED": "Dibatalkan"}

var actionText = map[string]string{"pay": "Pembeli bayar", "pack": "Kemas & cetak resi", "ask_cancel": "Pembeli minta batal", "cancel": "Batalkan",
	"ship": "Serahkan ke kurir", "deliver": "Paket sampai", "fail": "Gagal kirim", "complete": "Selesaikan", "ask_return": "Pembeli minta retur",
	"refund": "Kabulkan retur (uang kembali)"}

type simAction struct{ Code, Label string }

type simOrder struct {
	Number, Status, Buyer, Goods, At string
	Total, Income                    int64
	Settled                          bool
	Actions                          []simAction
}

type simChoice struct {
	Value, Label string
	Price        int64
	Stock        int
}

type simMove struct {
	Label, At string
	Amount    int64
}

type simView struct {
	Choices []simChoice
	Orders  []simOrder
	Balance int64
	Moves   []simMove
}

var moveText = map[string]string{"ESCROW_VERIFIED_ADD": "Pesanan cair", "ESCROW_VERIFIED_MINUS": "Pesanan rugi", "PAID_ADS_CHARGE": "Iklan",
	"WITHDRAWAL_CREATED": "Penarikan", "WITHDRAWAL_CANCELLED": "Penarikan batal", "AFFILIATE_FEE_DEDUCT": "Komisi afiliasi",
	"ADJUSTMENT_MINUS": "Potongan", "ADJUSTMENT_ADD": "Kompensasi", "SELLER_LOAN_REPAYMENT": "Cicilan pinjaman"}

// Page shows the orders and lets a buyer buy.
func (h *SimulatorHandler) Page(c echo.Context) error {
	items, orders, err := h.sim.View(c.Request().Context())
	if err != nil {
		return err
	}
	var v simView
	for _, it := range items {
		if it.Unlisted {
			continue
		}
		for _, m := range it.Models {
			label := it.Name
			if m.Name != "" {
				label += " (" + m.Name + ")"
			}
			v.Choices = append(v.Choices, simChoice{Value: strconv.FormatInt(it.ID, 10) + "/" + strconv.FormatInt(m.ID, 10), Label: label,
				Price: m.Price, Stock: m.Stock})
		}
	}
	for _, o := range orders {
		x := simOrder{Number: o.Number, Status: statusText[o.Status], Buyer: o.Buyer, Total: o.Total(), Income: o.Income(),
			Settled: o.Status == "COMPLETED", At: time.Unix(o.Created, 0).In(wib).Format("02/01/2006 15:04")}
		for i, l := range o.Lines {
			if i > 0 {
				x.Goods += ", "
			}
			x.Goods += strconv.Itoa(l.Qty) + "× " + l.Name
			if l.Variant != "" {
				x.Goods += " (" + l.Variant + ")"
			}
		}
		for _, a := range simulator.Actions(o) {
			x.Actions = append(x.Actions, simAction{a, actionText[a]})
		}
		v.Orders = append(v.Orders, x)
	}
	balance, moves, err := h.sim.Balance(c.Request().Context())
	if err != nil {
		return err
	}
	v.Balance = balance
	for _, x := range moves[:min(len(moves), 10)] {
		v.Moves = append(v.Moves, simMove{Label: strings.TrimSpace(moveText[x.Type] + " " + x.Order), Amount: x.Amount,
			At: time.Unix(x.At, 0).In(wib).Format("02/01/2006 15:04")})
	}
	return sandboxpage.Render(c, simTpl, v)
}

func unknown(err error) error {
	if errors.Is(err, simulator.ErrUnknown) {
		return apperror.New(apperror.InvalidRequest, err.Error())
	}
	return err
}

// Act places an order or moves one on.
func (h *SimulatorHandler) Act(c echo.Context) error {
	ctx := c.Request().Context()
	var err error
	if move := c.FormValue("move"); move != "" {
		amount, _ := strconv.ParseInt(c.FormValue("amount"), 10, 64)
		err = h.sim.Move(ctx, move, amount)
	} else if number := c.FormValue("number"); number != "" {
		err = h.sim.Act(ctx, number, c.FormValue("action"))
	} else {
		item, model := int64(0), int64(0)
		if a, b, ok := cut(c.FormValue("product")); ok {
			item, model = a, b
		}
		qty, _ := strconv.Atoi(c.FormValue("qty"))
		off, _ := strconv.Atoi(c.FormValue("off"))
		shipping, _ := strconv.ParseInt(c.FormValue("shipping"), 10, 64)
		_, err = h.sim.Buy(ctx, item, model, qty, c.FormValue("unpaid") == "",
			simulator.Terms{Off: off, Affiliate: c.FormValue("affiliate") != "", Shipping: shipping})
	}
	if err != nil {
		return unknown(err)
	}
	return c.Redirect(http.StatusSeeOther, simulator.Path)
}

// Auth stands in for the page where the shop's owner says yes.
func (h *SimulatorHandler) Auth(c echo.Context) error {
	return sandboxpage.Render(c, authTpl, map[string]string{"Redirect": c.QueryParam("redirect_uri"), "State": c.QueryParam("state")})
}

func (h *SimulatorHandler) Authorize(c echo.Context) error {
	to, err := h.sim.Authorize(c.Request().Context(), c.FormValue("redirect_uri"), c.FormValue("state"))
	if err != nil {
		return unknown(err)
	}
	return c.Redirect(http.StatusSeeOther, to)
}
