package access

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/labstack/echo/v5"
)

const audience = "finchie-aud"

func TestOnlyWhatAnAccessTokenMayDoGetsThrough(t *testing.T) {
	// team stands in for https://<team>.cloudflareaccess.com: it publishes a signing key and signs tokens.
	key, otherKey := newKey(t), newKey(t)
	keys := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /cdn-cgi/access/certs", func(w http.ResponseWriter, _ *http.Request) { _ = json.NewEncoder(w).Encode(keys) })
	team := httptest.NewServer(mux)
	t.Cleanup(team.Close)
	token := func(key *rsa.PrivateKey, change func(map[string]any)) string {
		claims := map[string]any{
			"iss": team.URL, "aud": []string{audience}, "email": "owner@example.com",
			"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
		}
		change(claims)
		signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
		if err != nil {
			t.Fatal(err)
		}
		payload, _ := json.Marshal(claims)
		signed, err := signer.Sign(payload)
		if err != nil {
			t.Fatal(err)
		}
		compact, _ := signed.CompactSerialize()
		return compact
	}
	person := token(key, func(map[string]any) {})
	// A service token's JWT has no e-mail address.
	service := func(clientID string) string {
		return token(key, func(c map[string]any) {
			delete(c, "email")
			c["common_name"] = clientID
		})
	}
	mailbox, agent := service("mailbox-id.access"), service("agent-id.access")

	serve := func(teamDomain, agentClientID string) *echo.Echo {
		e := echo.New()
		e.Use(New(t.Context(), teamDomain, audience, agentClientID).Middleware("/healthz"))
		for _, route := range []string{"GET /healthz", "GET /api/statements", "GET /api/documents", "GET /api/documents/:id/preview/pdf",
			"POST /api/documents", "POST /api/documents/:id/reparse", "PATCH /api/accounts/:id", "DELETE /api/documents/:id"} {
			method, path, _ := strings.Cut(route, " ")
			e.Add(method, path, func(c *echo.Context) error { return c.String(http.StatusOK, "ok") })
		}
		return e
	}
	// Without the agents' service token, the team domain ending in a slash; and with it.
	servers := map[bool]*echo.Echo{false: serve(team.URL+"/", ""), true: serve(team.URL, "agent-id.access")}

	cases := []struct {
		name                string
		withAgent           bool
		method, path, token string
		status              int
	}{
		{"valid token", false, http.MethodGet, "/api/statements", person, http.StatusOK},
		{"no token", false, http.MethodGet, "/api/statements", "", http.StatusUnauthorized},
		{"another application", false, http.MethodGet, "/api/statements", token(key, func(c map[string]any) { c["aud"] = []string{"other-app"} }), http.StatusUnauthorized},
		{"another team", false, http.MethodGet, "/api/statements", token(key, func(c map[string]any) { c["iss"] = "https://other.cloudflareaccess.com" }), http.StatusUnauthorized},
		{"expired", false, http.MethodGet, "/api/statements", token(key, func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() }), http.StatusUnauthorized},
		{"signed with an unknown key", false, http.MethodGet, "/api/statements", token(otherKey, func(map[string]any) {}), http.StatusUnauthorized},
		{"garbage", false, http.MethodGet, "/api/statements", "not-a-jwt", http.StatusUnauthorized},
		{"health check needs none", false, http.MethodGet, "/healthz", "", http.StatusOK},
		{"person uploads", false, http.MethodPost, "/api/documents", person, http.StatusOK},
		// Without the agents' token, a service token (the mailbox Worker's) may upload and nothing else.
		{"service token uploads", false, http.MethodPost, "/api/documents", agent, http.StatusOK},
		{"service token lists documents", false, http.MethodGet, "/api/documents", agent, http.StatusForbidden},
		{"service token reads statements", false, http.MethodGet, "/api/statements", agent, http.StatusForbidden},
		{"service token re-parses", false, http.MethodPost, "/api/documents/1/reparse", agent, http.StatusForbidden},
		// The agents' service token (apps/cli) may read everything and change nothing; any other service
		// token still only uploads.
		{"agent reads statements", true, http.MethodGet, "/api/statements", agent, http.StatusOK},
		{"agent reads a statement's PDF", true, http.MethodGet, "/api/documents/1/preview/pdf", agent, http.StatusOK},
		{"agent re-parses", true, http.MethodPost, "/api/documents/1/reparse", agent, http.StatusForbidden},
		{"agent renames an account", true, http.MethodPatch, "/api/accounts/1", agent, http.StatusForbidden},
		{"agent deletes a document", true, http.MethodDelete, "/api/documents/1", agent, http.StatusForbidden},
		{"agent uploads, as any service token may", true, http.MethodPost, "/api/documents", agent, http.StatusOK},
		{"another service token reads statements", true, http.MethodGet, "/api/statements", mailbox, http.StatusForbidden},
		{"another service token uploads", true, http.MethodPost, "/api/documents", mailbox, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, nil)
			if tc.token != "" {
				request.Header.Set(Header, tc.token)
			}
			recorder := httptest.NewRecorder()
			servers[tc.withAgent].ServeHTTP(recorder, request)
			if recorder.Code != tc.status {
				t.Fatalf("status = %d, want %d (%s)", recorder.Code, tc.status, recorder.Body)
			}
		})
	}
}

func newKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}
