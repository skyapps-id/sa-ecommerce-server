// Package mail serves the store's email settings and log and, in development,
// the sandbox mailbox (RFC 0020).
package mail

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/gateway/mail/sandbox"
	"sa-ecommerce/server/internal/handler/model"
	"sa-ecommerce/server/internal/handler/sandboxpage"
	"sa-ecommerce/server/internal/pkg/apperror"
	"sa-ecommerce/server/internal/pkg/locale"
	"sa-ecommerce/server/internal/pkg/request"
	"sa-ecommerce/server/internal/pkg/response"
	"sa-ecommerce/server/internal/ports/usecase"
)

type MailHandler struct {
	uc      usecase.MailUsecase
	mailbox *sandbox.Mailbox
	apiURL  string
}

// NewMailHandler: mailbox is nil unless the sandbox is in use.
func NewMailHandler(uc usecase.MailUsecase, mailbox *sandbox.Mailbox, apiURL string) *MailHandler {
	return &MailHandler{uc: uc, mailbox: mailbox, apiURL: strings.TrimRight(apiURL, "/")}
}

// @Summary Email settings
// @Description The provider and sender come from the server's environment; the name and reply address from the store profile.
// @Tags Admin Settings
// @Produce json
// @Success 200 {object} response.SuccessResponse{data=model.MailStatusResponse}
// @Failure 401 {object} response.ErrorResponse
// @Router /v1/admin/settings/email [get]
func (h *MailHandler) Status(c echo.Context) error {
	s, err := h.uc.Status(c.Request().Context())
	if err != nil {
		return err
	}
	box := ""
	if h.mailbox != nil {
		box = h.apiURL + "/v1/sandbox/emails"
	}
	return response.OK(c, model.ToMailStatusResponse(s, box))
}

// @Summary Send a test email
// @Tags Admin Settings
// @Accept json
// @Produce json
// @Param locale query string false "Language of the email: id (default) or en" Enums(id, en)
// @Param body body model.TestEmailRequest true "Address"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 400 {object} response.ErrorResponse
// @Failure 502 {object} response.ErrorResponse "MAIL_FAILED (details: reason)"
// @Router /v1/admin/settings/email/test [post]
func (h *MailHandler) Test(c echo.Context) error {
	var req model.TestEmailRequest
	if err := request.Bind(c, &req); err != nil {
		return err
	}
	if err := h.uc.SendTest(c.Request().Context(), req.To, locale.Parse(c.QueryParam("locale"))); err != nil {
		return err
	}
	return response.OKMessage(c, "sent")
}

// @Summary Emails to customers
// @Description Newest first.
// @Tags Admin Settings
// @Produce json
// @Param status query []string false "pending, sent, failed and/or skipped, comma separated; empty for all" collectionFormat(csv)
// @Param q query string false "Start of the address or order number"
// @Param page query int false "Page (default 1)"
// @Param limit query int false "Rows per page (default 20, max 100)"
// @Success 200 {object} response.SuccessResponse{data=model.EmailListResponse}
// @Failure 400 {object} response.ErrorResponse
// @Router /v1/admin/emails [get]
func (h *MailHandler) List(c echo.Context) error {
	page, _ := strconv.Atoi(c.QueryParam("page"))
	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	page = max(page, 1)
	if limit < 1 || limit > 100 {
		limit = 20
	}
	rows, more, err := h.uc.List(c.Request().Context(), entity.EmailFilter{
		Statuses: request.CSV[entity.EmailStatus](c, "status"), Query: c.QueryParam("q"), Page: page, Limit: limit})
	if err != nil {
		return err
	}
	return response.OK(c, model.ToEmailListResponse(rows, page, limit, more))
}

// @Summary Send a failed email again
// @Tags Admin Settings
// @Produce json
// @Param id path string true "Email id"
// @Success 200 {object} response.SuccessResponse{data=response.MessageData}
// @Failure 409 {object} response.ErrorResponse "EMAIL_NOT_FAILED"
// @Router /v1/admin/emails/{id}/retry [post]
func (h *MailHandler) Retry(c echo.Context) error {
	if err := h.uc.Retry(c.Request().Context(), c.Param("id")); err != nil {
		return err
	}
	return response.OKMessage(c, "queued")
}

// SandboxList is the mailbox of a store that sends nothing (development only).
func (h *MailHandler) SandboxList(c echo.Context) error {
	to := strings.ToLower(strings.TrimSpace(c.QueryParam("to")))
	return sandboxpage.Render(c, mailboxTpl, map[string]any{"To": to, "Items": h.mailbox.List(to)})
}

// SandboxShow is one email as its reader sees it; ?text shows the plain part.
func (h *MailHandler) SandboxShow(c echo.Context) error {
	it, ok := h.mailbox.Find(c.Param("id"))
	if !ok {
		return apperror.New(apperror.NotFound, "email not found; the sandbox forgets its emails when the server restarts")
	}
	c.Response().Header().Set(echo.HeaderCacheControl, "no-store")
	if c.QueryParams().Has("text") {
		return c.String(http.StatusOK, it.Text)
	}
	// Links leave this tab alone.
	return c.HTML(http.StatusOK, strings.Replace(it.HTML, "<head>", `<head><base target="_blank">`, 1))
}

var mailboxTpl = sandboxpage.Parse("Kotak email sandbox", `<p class="banner"><strong>Mode sandbox.</strong> Email toko berhenti di sini dan tidak dikirim ke siapa pun. Isinya hilang saat server dimulai ulang.</p>
<div class="card">
<h1>Kotak email</h1>
<form method="get" action="/v1/sandbox/emails" style="margin-top:1rem">
<label for="to">Penerima</label>
<input id="to" name="to" type="search" value="{{.To}}" placeholder="nama@email.com" autocomplete="off">
<button>Cari</button>
</form>
</div>
{{range .Items}}<div class="card">
<h1><a href="/v1/sandbox/emails/{{.ID}}">{{.Subject}}</a></h1>
<dl>
<div><dt>Dari</dt><dd>{{.From.Name}}</dd></div>
<div><dt>Kepada</dt><dd>{{.To}}</dd></div>
<div><dt>Waktu</dt><dd>{{.At.Local.Format "02-01-2006 15:04:05"}}</dd></div>
</dl>
<p class="muted" style="margin-top:.75rem"><a href="/v1/sandbox/emails/{{.ID}}?text">Versi teks</a></p>
</div>
{{else}}<div class="card"><p class="muted">Belum ada email. Pesanan baru atau permintaan ganti password muncul di sini dalam beberapa detik.</p></div>
{{end}}`)
