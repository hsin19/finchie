package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	parserv2 "github.com/hsin19/finchie/apps/backend/internal/gen/finchie/parser/v2"
)

// openingParser answers OpenDocument; the API never calls the embedded (nil) ParseDocument.
type openingParser struct {
	parserv2.ParserServiceClient
	response *parserv2.OpenDocumentResponse
	err      error
	requests []*parserv2.OpenDocumentRequest
}

func (p *openingParser) OpenDocument(_ context.Context, in *parserv2.OpenDocumentRequest, _ ...grpc.CallOption) (*parserv2.OpenDocumentResponse, error) {
	p.requests = append(p.requests, in)
	return p.response, p.err
}

const storedEmail = "From: bank\r\n\r\nhello"

// previewAPI stores one e-mail and answers previews of it with parser; path is the path of its preview.
func previewAPI(t *testing.T, parser *openingParser) (e *echo.Echo, id int64, path string) {
	t.Helper()
	e, _ = newAPIWith(t, NewServer(nil, nil, parser, 1<<20, testMailbox, ""))
	id = uploadEmail(t, e, "statement.eml", storedEmail).Id
	return e, id, documentPath(id) + "/preview"
}

func statementEmail(html, text string) *parserv2.OpenDocumentResponse {
	return &parserv2.OpenDocumentResponse{
		Email: &parserv2.Email{
			Sender:    "範例銀行 <statements@bank.example>",
			Recipient: "someone@example.com",
			Subject:   "信用卡電子帳單",
			Date:      timestamppb.New(time.Date(2026, 11, 6, 1, 30, 0, 0, time.UTC)),
			Html:      html,
			Text:      text,
		},
		Files: []*parserv2.File{
			{Filename: "帳單.pdf", ContentType: "application/pdf", Content: []byte("%PDF decrypted"), Primary: true},
			{Filename: "slip.html", ContentType: "text/html", Content: []byte("<script>alert(1)</script>")},
		},
	}
}

func TestPreviewShowsTheEmailAndItsFilesFromTheStoredOriginal(t *testing.T) {
	parser := &openingParser{response: statementEmail("<p>本期帳單</p>", "")}
	e, id, path := previewAPI(t, parser)

	preview := fetch[DocumentPreview](t, e, path)
	email := preview.Email
	if email == nil || email.Sender != "範例銀行 <statements@bank.example>" || email.Subject != "信用卡電子帳單" ||
		!email.HasBody || email.Date == nil || !email.Date.Equal(time.Date(2026, 11, 6, 1, 30, 0, 0, time.UTC)) {
		t.Fatalf("email = %+v", email)
	}
	want := []PreviewFile{
		{Index: 0, Filename: "帳單.pdf", ContentType: "application/pdf", SizeBytes: 14, Primary: true},
		{Index: 1, Filename: "slip.html", ContentType: "text/html", SizeBytes: 25},
	}
	if fmt.Sprint(preview.Files) != fmt.Sprint(want) {
		t.Fatalf("files = %+v, want %+v", preview.Files, want)
	}
	if sent := parser.requests[0]; sent.GetDocumentId() != fmt.Sprint(id) || string(sent.GetContent()) != storedEmail {
		t.Fatalf("parser got %+v", sent)
	}
}

// Files open in place only as a PDF, and the statement's PDF is the first file.
func TestPreviewFilesOpenOnlyPDFsInPlace(t *testing.T) {
	e, _, path := previewAPI(t, &openingParser{response: statementEmail("", "")})
	const pdf = "inline; filename*=utf-8''%E5%B8%B3%E5%96%AE.pdf"
	for _, tc := range []struct {
		path, contentType, disposition, body string
	}{
		{"/pdf", "application/pdf", pdf, "%PDF decrypted"},
		{"/files/0", "application/pdf", pdf, "%PDF decrypted"},
		// Whatever the e-mail declares, nothing but a PDF is shown on the app's origin.
		{"/files/1", "application/octet-stream", "attachment; filename=slip.html", "<script>alert(1)</script>"},
	} {
		recorder := get(t, e, path+tc.path)
		header := recorder.Header()
		if recorder.Code != http.StatusOK || header.Get("Content-Type") != tc.contentType || header.Get("Content-Disposition") != tc.disposition ||
			header.Get("X-Content-Type-Options") != "nosniff" || header.Get("Cache-Control") != "no-store" || recorder.Body.String() != tc.body {
			t.Fatalf("%s: %d %v %q", tc.path, recorder.Code, header, recorder.Body)
		}
	}
	if header := send(t, e, http.StatusNotFound, http.MethodGet, path+"/files/2", "").Header(); header.Get("Content-Type") != "application/json" ||
		header.Get("Content-Disposition") != "" {
		t.Fatalf("no file 2: %v", header)
	}

	e, _, path = previewAPI(t, &openingParser{response: &parserv2.OpenDocumentResponse{Email: &parserv2.Email{Text: "hello"}}})
	send(t, e, http.StatusNotFound, http.MethodGet, path+"/pdf", "")
}

func TestPreviewBodyIsASandboxedPageWhoseLinksOpenANewTab(t *testing.T) {
	cases := []struct {
		name, html, text string
		want             string
	}{
		{"html with doctype", "<!DOCTYPE html>\n<html><p>本期帳單</p></html>", "", `<!DOCTYPE html><base target="_blank">` + "\n<html><p>本期帳單</p></html>"},
		{"html fragment", "<p>本期帳單</p>", "", `<base target="_blank"><p>本期帳單</p>`},
		{
			"head", `<!DOCTYPE html><html><HEAD lang="zh"><base target="_self"></head><body><header>本期帳單</header>`, "",
			`<!DOCTYPE html><html><HEAD lang="zh"><base target="_blank"><base target="_self"></head><body><header>本期帳單</header>`,
		},
		// Whatever may precede a doctype stays ahead of it, so the page keeps standards mode.
		{"byte-order mark", "\ufeff<!doctype html><p>本期帳單</p>", "", "\ufeff<!doctype html>" + `<base target="_blank"><p>本期帳單</p>`},
		{"comment", "<!-- bank template -->\n<!DOCTYPE html><p>本期帳單</p>", "", "<!-- bank template -->\n<!DOCTYPE html>" + `<base target="_blank"><p>本期帳單</p>`},
		{
			"xml prolog", `<?xml version="1.0" encoding="utf-8"?><!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN"><p>本期帳單</p>`, "",
			`<?xml version="1.0" encoding="utf-8"?><!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN"><base target="_blank"><p>本期帳單</p>`,
		},
		{"byte-order mark without doctype", "\ufeff<p>本期帳單</p>", "", "\ufeff" + `<base target="_blank"><p>本期帳單</p>`},
		{"plain text", "", "a < b", "a &lt; b</pre>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, _, path := previewAPI(t, &openingParser{response: statementEmail(tc.html, tc.text)})
			recorder := get(t, e, path+"/body")
			header := recorder.Header()
			if recorder.Code != http.StatusOK || header.Get("Content-Type") != "text/html; charset=utf-8" ||
				!strings.HasPrefix(header.Get("Content-Security-Policy"), "sandbox ") ||
				!strings.Contains(header.Get("Content-Security-Policy"), "default-src 'none'") ||
				header.Get("Referrer-Policy") != "no-referrer" || header.Get("X-Content-Type-Options") != "nosniff" ||
				header.Get("Cache-Control") != "no-store" {
				t.Fatalf("body: %d %v", recorder.Code, header)
			}
			if !strings.HasSuffix(recorder.Body.String(), tc.want) {
				t.Fatalf("body = %q, want it to end with %q", recorder.Body, tc.want)
			}
		})
	}
}

func TestPreviewBodyOfABarePDFIsNotFound(t *testing.T) {
	bare := &parserv2.OpenDocumentResponse{Files: []*parserv2.File{{Filename: "a.pdf", ContentType: "application/pdf"}}}
	e, _, path := previewAPI(t, &openingParser{response: bare})
	send(t, e, http.StatusNotFound, http.MethodGet, path+"/body", "")
	if preview := fetch[DocumentPreview](t, e, path); preview.Email != nil {
		t.Fatalf("email = %+v", preview.Email)
	}
}

func TestPreviewReportsWhatStoppedIt(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		code    int
		message string
	}{
		{"unreadable", status.Error(codes.InvalidArgument, "unreadable"), http.StatusUnprocessableEntity, "cannot open this document: unreadable"},
		{"too large", status.Error(codes.ResourceExhausted, "grpc: received message larger than max"), http.StatusUnprocessableEntity, "too large"},
		{"parser down", status.Error(codes.Unavailable, "connection refused"), http.StatusServiceUnavailable, "not reachable"},
		// The browser went away: not a server error.
		{"cancelled", status.Error(codes.Canceled, "context canceled"), 499, "cancelled"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, _, path := previewAPI(t, &openingParser{err: tc.err})
			for _, part := range []string{"", "/pdf", "/body", "/files/0"} {
				if message := decode[Problem](t, send(t, e, tc.code, http.MethodGet, path+part, "")).Message; !strings.Contains(message, tc.message) {
					t.Fatalf("%s: %q, want a message about %q", part, message, tc.message)
				}
			}
		})
	}

	parser := &openingParser{}
	e, _, _ := previewAPI(t, parser)
	if recorder := get(t, e, "/api/documents/999/preview"); recorder.Code != http.StatusNotFound || len(parser.requests) != 0 {
		t.Fatalf("unknown document: %d, parser called %d times", recorder.Code, len(parser.requests))
	}
}
