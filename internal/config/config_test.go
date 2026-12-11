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

func TestAIModelTiers(t *testing.T) {
	t.Setenv("VITRINE_AI_PROVIDER", "anthropic")
	t.Setenv("VITRINE_AI_MODEL_COMPLEX", "claude-fable-5-2")
	t.Setenv("VITRINE_AI_IMAGES", "false")
	c, err := Load("test")
	if err != nil {
		t.Fatal(err)
	}
	if c.AI.ModelFor("complex") != "claude-fable-5-2" || c.AI.ModelFor("quick") != "claude-opus-5-5" || c.AI.ModelFor("gpt-9") != "claude-opus-5-5" || c.AI.Images {
		t.Fatalf("tiers: %+v", c.AI)
	}
}
