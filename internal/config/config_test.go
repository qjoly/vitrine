package config

import "testing"

func TestLoadKeepsIssuerSlash(t *testing.T) {
	t.Setenv("VITRINE_PUBLIC_URL", "https://vitrine.example.com")
	t.Setenv("VITRINE_OIDC_ISSUER", "https://idp.example.com/application/o/vitrine/")
	c, err := Load("test")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.OIDC.Issuer; got != "https://idp.example.com/application/o/vitrine/" {
		t.Fatalf("issuer = %q", got)
	}
}
