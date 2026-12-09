package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	contract "github.com/hsin19/finchie/apps/backend/api"
	"github.com/hsin19/finchie/apps/backend/internal/db/dbq"
	"github.com/hsin19/finchie/apps/backend/internal/domain"
	"github.com/hsin19/finchie/apps/backend/internal/testdb"
)

const testMailbox = "finchie@mailbox.example"

func newAPI(t *testing.T) (*echo.Echo, *pgxpool.Pool) {
	t.Helper()
	return newAPIWith(t, NewServer(nil, nil, nil, 1<<20, testMailbox, ""))
}

// newAPIWith serves server with a test database and an insert-only job client: jobs are queued but
// nothing works them in these tests.
func newAPIWith(t *testing.T, server *Server) (*echo.Echo, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.Pool(t)
	jobs, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	server.pool, server.jobs = pool, jobs
	e := echo.New()
	Register(e, server)
	return e, pool
}

// postFile uploads with the Content-Type a browser would declare for the file.
func postFile(t *testing.T, e *echo.Echo, field, name, declared string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, name))
	header.Set("Content-Type", declared)
	part, err := form.CreatePart(header)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return serve(e, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/documents", &body), form.FormDataContentType())
}

// uploadEmail uploads an e-mail as a browser would, declaring nothing of it, and returns the document stored.
func uploadEmail(t *testing.T, e *echo.Echo, name, content string) Document {
	t.Helper()
	return decode[Document](t, postFile(t, e, "file", name, "application/octet-stream", []byte(content)))
}

func serve(e *echo.Echo, request *http.Request, contentType string) *httptest.ResponseRecorder {
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	recorder := httptest.NewRecorder()
	e.ServeHTTP(recorder, request)
	return recorder
}

func get(t *testing.T, e *echo.Echo, path string) *httptest.ResponseRecorder {
	t.Helper()
	return serve(e, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil), "")
}

// send sends a JSON body and fails the test unless the answer has the status wanted.
func send(t *testing.T, e *echo.Echo, want int, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := serve(e, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)), "application/json")
	if recorder.Code != want {
		t.Fatalf("%s %s %s: %d %s, want %d", method, path, body, recorder.Code, recorder.Body, want)
	}
	return recorder
}

func post(t *testing.T, e *echo.Echo, want int, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return send(t, e, want, http.MethodPost, path, body)
}

func patch(t *testing.T, e *echo.Echo, want int, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return send(t, e, want, http.MethodPatch, path, body)
}

// fetch reads what a GET answers, which must be a 200.
func fetch[T any](t *testing.T, e *echo.Echo, path string) T {
	t.Helper()
	return decode[T](t, send(t, e, http.StatusOK, http.MethodGet, path, ""))
}

func decode[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(recorder.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode %q: %v", recorder.Body.String(), err)
	}
	return value
}

func scalar(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func queuedJobs(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	return scalar(t, pool, "SELECT count(*) FROM river_job WHERE kind = 'parse_document'")
}

func documentPath(id int64) string {
	return fmt.Sprintf("/api/documents/%d", id)
}

func TestWhatDoesNotExistIsNotFound(t *testing.T) {
	e, _ := newAPI(t)
	for _, r := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/documents/999", ""},
		{http.MethodGet, "/api/documents/999/content", ""},
		{http.MethodDelete, "/api/documents/999", ""},
		{http.MethodPost, "/api/documents/999/reparse", ""},
		{http.MethodGet, "/api/statements/999", ""},
		{http.MethodGet, "/api/statements/999/transactions", ""},
		{http.MethodGet, "/api/transactions/999", ""},
		{http.MethodGet, "/api/accounts/999", ""},
		{http.MethodGet, "/api/accounts/999/lines", ""},
		{http.MethodPatch, "/api/accounts/999", `{"name": "x"}`},
		{http.MethodPut, "/api/accounts/999/holdings", `{"holdings": []}`},
		{http.MethodPost, "/api/accounts/999/fills", augustsGap},
		{http.MethodPut, "/api/units/999999/price", `{"value": "1"}`},
		{http.MethodDelete, "/api/units/999999/price", ""},
	} {
		send(t, e, http.StatusNotFound, r.method, r.path, r.body)
	}
}

func TestUploadStoresTheDocumentAndQueuesOneParse(t *testing.T) {
	e, pool := newAPI(t)
	first := postFile(t, e, "file", "statement.eml", "application/octet-stream", []byte("From: bank\r\n\r\nhello"))
	if first.Code != http.StatusCreated {
		t.Fatalf("status = %d: %s", first.Code, first.Body)
	}
	doc := decode[Document](t, first)
	if doc.Status != Pending || doc.ContentType != "message/rfc822" || doc.SizeBytes != 19 || len(doc.Sha256) != 64 {
		t.Fatalf("document = %+v", doc)
	}

	again := postFile(t, e, "file", "renamed.eml", "application/octet-stream", []byte("From: bank\r\n\r\nhello"))
	if again.Code != http.StatusOK || decode[Document](t, again).Id != doc.Id {
		t.Fatalf("re-upload: %d %s", again.Code, again.Body)
	}
	if n := queuedJobs(t, pool); n != 1 {
		t.Fatalf("queued jobs = %d, want 1", n)
	}
	if docs := fetch[DocumentPage](t, e, "/api/documents?limit=10"); len(docs.Items) != 1 {
		t.Fatalf("documents = %+v", docs)
	}
	if statements := fetch[[]Statement](t, e, "/api/statements"); len(statements) != 0 {
		t.Fatalf("statements = %+v", statements)
	}
	if reparsed := decode[Document](t, post(t, e, http.StatusAccepted, documentPath(doc.Id)+"/reparse", "")); reparsed.Id != doc.Id || reparsed.Status != Pending {
		t.Fatalf("re-parse = %+v", reparsed)
	}
}

func TestUploadRefusesAnythingButAnEmailBeforeStoringIt(t *testing.T) {
	e, pool := newAPI(t)
	cases := map[string][]byte{
		"statement.pdf": []byte("%PDF-1.7 ..."),
		"renamed.eml":   []byte("%PDF-1.7 ..."),
		"image.png":     []byte("\x89PNG\r\n\x1a\n"),
		"notes.txt":     []byte("just some text"),
	}
	for name, content := range cases {
		recorder := postFile(t, e, "file", name, "application/octet-stream", content)
		if recorder.Code != http.StatusUnsupportedMediaType || decode[Problem](t, recorder).Message == "" {
			t.Errorf("%s: %d %s", name, recorder.Code, recorder.Body)
		}
	}
	if docs := fetch[DocumentPage](t, e, "/api/documents"); len(docs.Items) != 0 {
		t.Fatalf("documents = %+v", docs)
	}
	if n := queuedJobs(t, pool); n != 0 {
		t.Fatalf("queued jobs = %d", n)
	}
}

func TestUploadRejectsBadRequests(t *testing.T) {
	e, pool := newAPIWith(t, NewServer(nil, nil, nil, 16, testMailbox, ""))
	cases := map[string]struct {
		field   string
		content []byte
		want    int
	}{
		"missing file field": {"attachment", []byte("x"), http.StatusBadRequest},
		"empty file":         {"file", nil, http.StatusBadRequest},
		"too large":          {"file", bytes.Repeat([]byte("x"), 17), http.StatusRequestEntityTooLarge},
	}
	for name, tc := range cases {
		if got := postFile(t, e, tc.field, "a.eml", "application/octet-stream", tc.content).Code; got != tc.want {
			t.Errorf("%s: status = %d, want %d", name, got, tc.want)
		}
	}
	// Not a multipart form at all.
	for _, contentType := range []string{"", "application/json", "multipart/form-data"} {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/documents", strings.NewReader(`{"file": "x"}`))
		if recorder := serve(e, request, contentType); recorder.Code != http.StatusBadRequest || decode[Problem](t, recorder).Message == "" {
			t.Errorf("Content-Type %q: %d %s", contentType, recorder.Code, recorder.Body)
		}
	}
	if n := queuedJobs(t, pool); n != 0 {
		t.Fatalf("queued jobs = %d", n)
	}
}

func TestDocumentListPagesOnFromTheLastDocumentAndFilters(t *testing.T) {
	e, pool := newAPI(t)
	// Oldest first: a1 parsed, a2 failed, a3 skipped (no parser handles it), b4 needs review.
	states := []struct{ name, status, failure string }{
		{"a1-bill.eml", "parsed", ""},
		{"a2-bill.eml", "failed", "layout"},
		{"a3-promo.eml", "skipped", "unsupported"},
		{"b4-BILL.eml", "needs_review", ""},
	}
	ids := map[string]int64{}
	for i, s := range states {
		doc := uploadEmail(t, e, s.name, fmt.Sprintf("From: bank\r\n\r\n%d", i))
		ids[s.name] = doc.Id
		var failure *string
		if s.failure != "" {
			failure = &s.failure
		}
		if _, err := pool.Exec(t.Context(), "UPDATE documents SET status = $1, failure = $2 WHERE id = $3", s.status, failure, doc.Id); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(query string, want ...string) DocumentPage {
		t.Helper()
		page := fetch[DocumentPage](t, e, "/api/documents?"+query)
		if got := mapped(page.Items, func(d Document) string { return d.Filename }); !slices.Equal(got, want) {
			t.Fatalf("%s = %v, want %v", query, got, want)
		}
		return page
	}

	first := expect("limit=2", "b4-BILL.eml", "a3-promo.eml")
	next := expect(fmt.Sprintf("limit=2&before=%d", first.Items[1].Id), "a2-bill.eml", "a1-bill.eml")
	want := []StateCount{{State: Parsed, Count: 1}, {State: NeedsReview, Count: 1}, {State: Failed, Count: 1}, {State: Skipped, Count: 1}}
	if !slices.Equal(next.ByState, want) {
		t.Fatalf("byState = %+v, want %+v", next.ByState, want)
	}
	// A failure no parser handles is skipped, not failed.
	expect("state=failed&state=needs_review", "b4-BILL.eml", "a2-bill.eml")
	// The counts follow the search but not the state filter.
	bills := expect("query=+bill+&state=parsed", "a1-bill.eml")
	want = []StateCount{{State: Parsed, Count: 1}, {State: NeedsReview, Count: 1}, {State: Failed, Count: 1}}
	if !slices.Equal(bills.ByState, want) {
		t.Fatalf("bills byState = %+v, want %+v", bills.ByState, want)
	}
	// Documents already shown are fetched again by id, wherever they fall in the list.
	expect(fmt.Sprintf("id=%d&id=%d", ids["a1-bill.eml"], ids["a3-promo.eml"]), "a3-promo.eml", "a1-bill.eml")
}

func TestAnUploadedEmailIsStoredAsOneAndServedAsADownload(t *testing.T) {
	e, pool := newAPI(t)
	cases := []struct {
		name, declared, content, served, disposition string
	}{
		{"statement.eml", "application/octet-stream", "From: bank\r\n\r\nhello", "application/octet-stream", "attachment; filename=statement.eml"},
		// What the browser declares is ignored: stored as declared, it would run as a page on the app's origin.
		{"page.html", "text/html", "From: bank\r\n\r\n<script>alert(1)</script>", "application/octet-stream", "attachment; filename=page.html"},
	}
	// A document stored as a bare PDF before ADR 0014 opens in place.
	legacy, err := dbq.New(pool).UpsertDocument(t.Context(), dbq.UpsertDocumentParams{
		Sha256: []byte("legacy"), Filename: "hsbc.pdf", ContentType: "application/pdf", Content: []byte("%PDF"),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		doc := decode[Document](t, postFile(t, e, "file", tc.name, tc.declared, []byte(tc.content)))
		if doc.ContentType != "message/rfc822" {
			t.Fatalf("%s: stored content type = %q", tc.name, doc.ContentType)
		}
		expectContent(t, e, doc.Id, tc.served, tc.disposition, tc.content)
	}
	expectContent(t, e, legacy.ID, "application/pdf", "inline; filename=hsbc.pdf", "%PDF")
}

func expectContent(t *testing.T, e *echo.Echo, id int64, contentType, disposition, body string) {
	t.Helper()
	recorder := get(t, e, documentPath(id)+"/content")
	header := recorder.Header()
	if recorder.Code != http.StatusOK || header.Get("Content-Type") != contentType || recorder.Body.String() != body ||
		header.Get("Content-Disposition") != disposition || header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("content of %d: %d %v %q", id, recorder.Code, header, recorder.Body)
	}
}

func TestTheContractIsServedAsJSON(t *testing.T) {
	e := echo.New()
	Register(e, NewServer(nil, nil, nil, 0, "", ""))
	want, err := contract.JSON()
	if err != nil {
		t.Fatal(err)
	}
	recorder := get(t, e, "/api/openapi.json")
	if recorder.Code != http.StatusOK || recorder.Header().Get(echo.HeaderContentType) != echo.MIMEApplicationJSON {
		t.Fatalf("contract: %d %v", recorder.Code, recorder.Header())
	}
	if !bytes.Equal(recorder.Body.Bytes(), want) {
		t.Fatal("body is not the contract as converted")
	}
}

func TestTheMailFilterForwardsToTheDeploymentsMailbox(t *testing.T) {
	e, _ := newAPI(t)
	recorder := get(t, e, "/api/mail-filters.xml")
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "application/xml" ||
		recorder.Header().Get("Content-Disposition") != `attachment; filename="finchie-mail-filters.xml"` {
		t.Fatalf("mail filter: %d %v", recorder.Code, recorder.Header())
	}
	if body := recorder.Body.String(); !strings.Contains(body, `name="forwardTo" value="`+testMailbox+`"`) {
		t.Fatalf("filter does not forward to %s:\n%s", testMailbox, body)
	}

	e = echo.New()
	Register(e, NewServer(nil, nil, nil, 1<<20, "", ""))
	recorder = get(t, e, "/api/mail-filters.xml")
	if recorder.Code != http.StatusNotFound || !strings.Contains(decode[Problem](t, recorder).Message, "BACKEND_MAILBOX_ADDRESS") {
		t.Fatalf("mail filter without a mailbox address: %d %s", recorder.Code, recorder.Body)
	}
}

// The web app reads the deployment's settings rather than keeping its own, and sends telemetry only where
// the deployment says.
func TestTheWebAppReadsTheDeploymentsSettings(t *testing.T) {
	e, _ := newAPIWith(t, NewServer(nil, nil, nil, 32<<20, testMailbox, ""))
	settings := fetch[Settings](t, e, "/api/settings")
	if settings.MaxUploadBytes != 32<<20 || settings.SourceIntervalHours != 6 || settings.BaseCurrency != "TWD" {
		t.Fatalf("settings = %+v", settings)
	}
	if settings.FaroUrl != nil {
		t.Fatalf("faroUrl without BACKEND_FARO_URL = %q", *settings.FaroUrl)
	}
	const collector = "https://faro-collector.example/collect/key"
	e, _ = newAPIWith(t, NewServer(nil, nil, nil, 32<<20, testMailbox, collector))
	if url := fetch[Settings](t, e, "/api/settings").FaroUrl; url == nil || *url != collector {
		t.Fatalf("faroUrl = %v, want %q", url, collector)
	}
}

func fail(t *testing.T, pool *pgxpool.Pool, id int64, failure domain.Failure) {
	t.Helper()
	queries := dbq.New(pool)
	// As the worker fails one: what it held goes first.
	if _, err := queries.DeleteStatementsForDocument(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	detail := "synthetic"
	if err := queries.FinishDocument(t.Context(), dbq.FinishDocumentParams{
		ID: id, Status: failure.Status(), Failure: &failure, Error: &detail, Warnings: []string{},
	}); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyADocumentThatHoldsNothingOfTheLedgerCanBeDeleted(t *testing.T) {
	e, pool := newAPI(t)
	holder := store(t, pool, "bill.eml", septemberShop())
	duplicate := store(t, pool, "bill-forwarded.eml", septemberShop())
	failed := store(t, pool, "broken.eml", septemberShop())
	fail(t, pool, failed, domain.Layout)
	skipped := store(t, pool, "promo.eml", septemberShop())
	fail(t, pool, skipped, domain.Unsupported)
	pending := uploadEmail(t, e, "new.eml", "From: bank\r\n\r\nhello")

	for id, want := range map[int64]bool{holder: false, pending.Id: false, duplicate: true, failed: true, skipped: true} {
		if got := fetch[Document](t, e, documentPath(id)).Deletable; got != want {
			t.Errorf("document %d deletable = %v, want %v", id, got, want)
		}
	}
	// What holds a statement, and what is being parsed, stays.
	for _, id := range []int64{holder, pending.Id} {
		if decode[Problem](t, send(t, e, http.StatusConflict, http.MethodDelete, documentPath(id), "")).Message == "" {
			t.Fatalf("DELETE document %d: no message", id)
		}
		fetch[Document](t, e, documentPath(id))
	}
	for _, id := range []int64{duplicate, failed, skipped} {
		send(t, e, http.StatusNoContent, http.MethodDelete, documentPath(id), "")
		send(t, e, http.StatusNotFound, http.MethodGet, documentPath(id), "")
		send(t, e, http.StatusNotFound, http.MethodGet, documentPath(id)+"/content", "")
	}
	send(t, e, http.StatusNotFound, http.MethodDelete, documentPath(duplicate), "")

	// The statement the duplicate repeated is still the holder's, with its line.
	if n := scalar(t, pool, "SELECT count(*) FROM statements"); n != 1 {
		t.Fatalf("statements = %d, want the holder's", n)
	}
	if n := scalar(t, pool, "SELECT count(*) FROM transactions"); n != 1 {
		t.Fatalf("lines = %d, want the holder's one", n)
	}
	if doc := fetch[Document](t, e, documentPath(holder)); doc.Status != Parsed {
		t.Fatalf("holder = %+v", doc)
	}
}

func TestDeletingADocumentParsesTheDuplicatesOfItAgain(t *testing.T) {
	e, pool := newAPI(t)
	holder := store(t, pool, "bill.eml", septemberShop())
	duplicate := store(t, pool, "bill-forwarded.eml", septemberShop())
	// The holder no longer reads: its statement is gone, and the duplicate still names it.
	fail(t, pool, holder, domain.Layout)
	before := queuedJobs(t, pool)

	send(t, e, http.StatusNoContent, http.MethodDelete, documentPath(holder), "")
	if doc := fetch[Document](t, e, documentPath(duplicate)); doc.Status != Pending || doc.DuplicateOf != nil {
		t.Fatalf("duplicate after its holder was deleted = %+v, want pending, parsed again to hold the statement", doc)
	}
	if n := queuedJobs(t, pool) - before; n != 1 {
		t.Fatalf("parse jobs queued = %d, want 1", n)
	}
}
