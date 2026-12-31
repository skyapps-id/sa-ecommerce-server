package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/labstack/echo/v4"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/auditdiff"
	"sa-ecommerce/server/internal/pkg/logger"
	"sa-ecommerce/server/internal/ports/usecase"
)

// maxAuditBody is how much of a request or answer the log looks at.
const maxAuditBody = 1 << 20

// snapshotKey marks the log's own reads: they are not checked or logged again.
const snapshotKey = "audit.snapshot"

// changesKey holds what SetAuditChanges was given.
const changesKey = "audit.changes"

// SetAuditChanges says what a request changed, for one that sends no JSON or
// answers with more than the log should keep, such as an import. An "id" is the
// document's; nil means that nothing changed and nothing is logged.
func SetAuditChanges(c echo.Context, changes map[string]any) { c.Set(changesKey, changes) }

// Audit logs every change that succeeds, on routes with an Action. What
// changed comes from reading the same document before and after (RFC 0021 A2).
func Audit(table map[string]Access, uc usecase.AuditUsecase) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			req := c.Request()
			action := table[AccessKey(req.Method, c.Path())].Action
			if action == "" {
				return next(c)
			}
			body := readBody(req)
			doc := documentOf(table, c)
			before := snapshot(c, doc)

			res := c.Response()
			tee := &teeWriter{ResponseWriter: res.Writer}
			res.Writer = tee
			err := next(c)
			res.Writer = tee.ResponseWriter
			if err != nil || res.Status >= http.StatusBadRequest {
				return err
			}

			answer := dataOf(tee.buf.Bytes())
			var after any
			switch {
			case before != nil && req.Method == http.MethodDelete && strings.HasSuffix(req.URL.Path, "/"+documentID(c)):
				// The document itself is gone.
			case before != nil:
				after = snapshot(c, doc)
			case req.Method == http.MethodPost && auditdiff.ID(answer) != "":
				after = answer
			}
			if set, ok := c.Get(changesKey).(map[string]any); ok {
				if set == nil {
					return nil
				}
				before, after, body, answer = nil, set, nil, set
			}
			ent, verb, _ := strings.Cut(action, ".")
			admin := AdminFrom(c).Subject
			l := entity.AuditLog{AdminID: admin.ID, Actor: admin.Name, Action: action, Entity: ent, EntityID: documentID(c),
				Label: auditdiff.Label(after, before, answer), Changes: auditdiff.Changes(before, after, body),
				IP: c.RealIP(), UserAgent: req.UserAgent()}
			if l.EntityID == "" || verb == "create" {
				l.EntityID = auditdiff.ID(answer)
			}
			uc.Record(req.Context(), l)
			return nil
		}
	}
}

// readBody is the JSON sent, nil for anything else; the handler still gets it.
func readBody(req *http.Request) any {
	if req.Body == nil || !strings.HasPrefix(req.Header.Get(echo.HeaderContentType), echo.MIMEApplicationJSON) {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(req.Body, maxAuditBody))
	req.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(b), req.Body), req.Body}
	if err != nil {
		return nil
	}
	return decode(b)
}

func decode(b []byte) any {
	d := json.NewDecoder(bytes.NewReader(b))
	// Long numbers keep their digits.
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil
	}
	return v
}

// dataOf unwraps {"data": …}.
func dataOf(b []byte) any {
	m, _ := decode(b).(map[string]any)
	return m["data"]
}

// documentID is the first parameter of the path: the document it is about.
func documentID(c echo.Context) string {
	if v := c.ParamValues(); len(v) > 0 && len(c.ParamNames()) > 0 {
		return v[0]
	}
	return ""
}

// document is where to read what a route changes.
type document struct {
	path string
	// item is set when path is a list: the row to take from it.
	item string
}

// documentOf finds the GET of a route's own path, or of the nearest path above
// it that names a document ("/x/:id" for "/x/:id/post"). Without one it is the
// row of the list above ("/x" for "/x/:id").
func documentOf(table map[string]Access, c echo.Context) document {
	pattern, url := c.Path(), c.Request().URL.Path
	reads := func(p string) bool { _, ok := table[AccessKey(http.MethodGet, p)]; return ok }
	// A collection is not the document: posting there adds a new one.
	if c.Request().Method != http.MethodPost && reads(pattern) {
		return document{path: url}
	}
	for {
		i, j := strings.LastIndex(pattern, "/"), strings.LastIndex(url, "/")
		if i <= 0 || j <= 0 {
			return document{}
		}
		if strings.HasPrefix(pattern[i:], "/:") {
			if reads(pattern) {
				return document{path: url}
			}
			if reads(pattern[:i]) {
				return document{path: url[:j], item: url[j+1:]}
			}
		}
		pattern, url = pattern[:i], url[:j]
	}
}

// snapshot reads a document the way the dashboard would; nil when it cannot.
func snapshot(c echo.Context, d document) (out any) {
	if d.path == "" {
		return nil
	}
	defer func() {
		// The change matters more than its description.
		if r := recover(); r != nil {
			logger.ErrorCtx(c.Request().Context(), "audit snapshot failed", "path", d.path, "panic", r)
			out = nil
		}
	}()
	req := (&http.Request{Method: http.MethodGet, URL: &url.URL{Path: d.path}, Header: http.Header{}}).
		WithContext(c.Request().Context())
	rec := &recorder{header: http.Header{}}
	inner := c.Echo().NewContext(req, rec)
	c.Echo().Router().Find(http.MethodGet, d.path, inner)
	inner.Set(adminKey, c.Get(adminKey))
	inner.Set(snapshotKey, true)
	if err := inner.Handler()(inner); err != nil || rec.status != http.StatusOK {
		return nil
	}
	data := dataOf(rec.body.Bytes())
	if d.item == "" {
		return data
	}
	if m, ok := data.(map[string]any); ok {
		data = m["list"]
	}
	rows, _ := data.([]any)
	for _, row := range rows {
		m, _ := row.(map[string]any)
		if m["id"] == d.item || m["doc_type"] == d.item {
			return m
		}
	}
	return nil
}

type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) WriteHeader(status int)      { r.status = status }
func (r *recorder) Write(b []byte) (int, error) { return r.body.Write(b) }

// teeWriter keeps the start of an answer while it is sent.
type teeWriter struct {
	http.ResponseWriter
	buf bytes.Buffer
}

func (w *teeWriter) Write(b []byte) (int, error) {
	if room := maxAuditBody - w.buf.Len(); room > 0 {
		w.buf.Write(b[:min(room, len(b))])
	}
	return w.ResponseWriter.Write(b)
}

func (w *teeWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
