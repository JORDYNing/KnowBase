package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/config"
)

func TestOIDCPKCEKeepsFeishuOnlyLogin(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		svc := &userService{config: &config.Config{OIDCAuth: &config.OIDCAuthConfig{Enable: true, PKCEEnabled: enabled}}}
		response, err := svc.GetOIDCAuthorizationURL(t.Context(), "https://app.example/callback")
		if !errors.Is(err, ErrAlternativeLoginDisabled) || response != nil {
			t.Fatalf("unexpected OIDC authorization with PKCE %v: %v, %v", enabled, response, err)
		}
	}
}

func TestOIDCPKCERejectsMissingVerifierBeforeTokenRequest(t *testing.T) {
	withOIDCSSRFWhitelist(t, "127.0.0.1")
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests++ }))
	defer server.Close()
	svc := &userService{}
	cfg := &config.OIDCAuthConfig{PKCEEnabled: true, TokenEndpoint: server.URL}
	_, err := svc.exchangeOIDCCode(context.Background(), cfg, "code", "https://app.example/callback", "")
	if err == nil || requests != 0 {
		t.Fatal("missing verifier must fail before contacting the token endpoint")
	}
}
