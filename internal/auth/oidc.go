package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/qjoly/vitrine/internal/config"
)

// OIDC is a lazily-initialised relying party, so a down IdP does not block startup.
type OIDC struct {
	cfg         config.OIDC
	redirectURL string

	mu       sync.Mutex
	provider *oidc.Provider
	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func NewOIDC(cfg config.OIDC, publicURL string) *OIDC {
	return &OIDC{cfg: cfg, redirectURL: publicURL + "/auth/oidc/callback"}
}

func (o *OIDC) init(ctx context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.provider != nil {
		return nil
	}
	p, err := oidc.NewProvider(ctx, o.cfg.Issuer)
	if err != nil {
		return fmt.Errorf("oidc discovery: %w", err)
	}
	scopes := o.cfg.Scopes
	if !contains(scopes, oidc.ScopeOpenID) {
		scopes = append([]string{oidc.ScopeOpenID}, scopes...)
	}
	o.provider = p
	o.oauth = &oauth2.Config{ClientID: o.cfg.ClientID, ClientSecret: o.cfg.ClientSecret, Endpoint: p.Endpoint(),
		RedirectURL: o.redirectURL, Scopes: scopes}
	o.verifier = p.Verifier(&oidc.Config{ClientID: o.cfg.ClientID})
	return nil
}

// AuthURL returns the IdP redirect URL with state, nonce and PKCE.
func (o *OIDC) AuthURL(ctx context.Context, state, nonce, verifier string) (string, error) {
	if err := o.init(ctx); err != nil {
		return "", err
	}
	return o.oauth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), nil
}

// Identity is what Vitrine keeps from the IdP.
type Identity struct {
	Issuer, Subject, Email, Name, Picture string
	EmailVerified                         bool
	Groups                                []string
}

func (o *OIDC) Exchange(ctx context.Context, code, nonce, verifier string) (*Identity, error) {
	if err := o.init(ctx); err != nil {
		return nil, err
	}
	tok, err := o.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, fmt.Errorf("code exchange: %w", err)
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return nil, errors.New("no id_token in token response")
	}
	idt, err := o.verifier.Verify(ctx, raw)
	if err != nil {
		return nil, fmt.Errorf("id_token: %w", err)
	}
	if idt.Nonce != nonce {
		return nil, errors.New("id_token nonce mismatch")
	}
	claims := map[string]any{}
	if err := idt.Claims(&claims); err != nil {
		return nil, err
	}
	// Merge userinfo when the ID token is thin (common with groups or email).
	if _, hasGroups := claims[o.cfg.GroupsClaim]; !hasGroups || claims["email"] == nil {
		if ui, err := o.provider.UserInfo(ctx, oauth2.StaticTokenSource(tok)); err == nil {
			extra := map[string]any{}
			if ui.Claims(&extra) == nil {
				for k, v := range extra {
					if _, ok := claims[k]; !ok {
						claims[k] = v
					}
				}
			}
		}
	}
	id := &Identity{Issuer: idt.Issuer, Subject: idt.Subject}
	id.Email = strings.ToLower(str(claims["email"]))
	id.Name = firstNonEmpty(str(claims["name"]), strings.TrimSpace(str(claims["given_name"])+" "+str(claims["family_name"])), str(claims["preferred_username"]))
	id.Picture = str(claims["picture"])
	switch v := claims["email_verified"].(type) {
	case bool:
		id.EmailVerified = v
	case string:
		id.EmailVerified = v == "true"
	case nil:
		id.EmailVerified = true // IdPs that omit the claim are trusted to send real addresses
	}
	id.Groups = groups(claims[o.cfg.GroupsClaim])
	if id.Email == "" {
		return nil, errors.New("the identity provider did not return an email address (add the email scope)")
	}
	return id, nil
}

func groups(v any) []string {
	switch g := v.(type) {
	case []any:
		var out []string
		for _, x := range g {
			if s := str(x); s != "" {
				out = append(out, strings.TrimPrefix(s, "/"))
			}
		}
		return out
	case string:
		return strings.FieldsFunc(g, func(r rune) bool { return r == ',' || r == ' ' })
	}
	return nil
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// Intersects reports whether any group is in the allow list.
func Intersects(groups, allowed []string) bool {
	for _, g := range groups {
		if contains(allowed, g) {
			return true
		}
	}
	return false
}
