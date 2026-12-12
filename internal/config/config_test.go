package config

import (
	"testing"
	"time"
)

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

func TestDigestSchedule(t *testing.T) {
	c, err := Load("test")
	if err != nil {
		t.Fatal(err)
	}
	if c.Digest.Off || c.Digest.Weekday != time.Monday || c.Digest.Hour != 8 || c.Digest.Minute != 0 {
		t.Fatalf("default: %+v", c.Digest)
	}
	for in, want := range map[string]string{
		"off": "off", "OFF": "off", "fri 17:30": "Friday 17:30 UTC", "Sunday 7:05": "Sunday 07:05 UTC", " tue 00:00 ": "Tuesday 00:00 UTC",
	} {
		t.Setenv("VITRINE_DIGEST", in)
		c, err := Load("test")
		if err != nil || c.Digest.String() != want {
			t.Errorf("%q: %v %v, want %s", in, c.Digest, err, want)
		}
	}
	for _, in := range []string{"monday", "mo 08:00", "mon 25:00", "mon 8h", "never", "xyz 08:00"} {
		t.Setenv("VITRINE_DIGEST", in)
		if _, err := Load("test"); err == nil {
			t.Errorf("%q should be refused", in)
		}
	}
}

func TestDigestIn(t *testing.T) {
	d := Digest{Weekday: time.Monday, Hour: 8}
	// Saturday 2026-12-12 is in the week of Monday 2026-12-07; Sunday stays in it, Monday starts the next.
	for in, want := range map[string]string{
		"2026-12-12T15:00:00Z":      "2026-12-07T08:00:00Z",
		"2026-12-13T23:59:00Z":      "2026-12-07T08:00:00Z",
		"2026-12-14T00:00:00Z":      "2026-12-14T08:00:00Z",
		"2026-12-14T07:00:00+02:00": "2026-12-14T08:00:00Z",
	} {
		at, _ := time.Parse(time.RFC3339, in)
		if got := d.In(at).Format(time.RFC3339); got != want {
			t.Errorf("In(%s) = %s, want %s", in, got, want)
		}
	}
	sun := Digest{Weekday: time.Sunday, Hour: 20, Minute: 30}
	at, _ := time.Parse(time.RFC3339, "2026-12-08T10:00:00Z")
	if got := sun.In(at).Format(time.RFC3339); got != "2026-12-13T20:30:00Z" {
		t.Errorf("sunday: %s", got)
	}
}

func TestDemoOffByDefault(t *testing.T) {
	c, err := Load("test")
	if err != nil {
		t.Fatal(err)
	}
	if c.Demo.Enabled || !c.AllowPublic || !c.Webhooks {
		t.Fatalf("demo must be off by default: %+v", c.Demo)
	}
}

func TestDemoForcesFeaturesOff(t *testing.T) {
	t.Setenv("VITRINE_DEMO", "true")
	t.Setenv("VITRINE_DEMO_NOTICE", " Resets every night. ")
	t.Setenv("VITRINE_PASSWORD_LOGIN", "false")
	t.Setenv("VITRINE_SIGNUP", "true")
	t.Setenv("VITRINE_OIDC_AUTO_REDIRECT", "true")
	t.Setenv("VITRINE_SMTP_URL", "smtp://u:p@mail.example.com:587")
	t.Setenv("VITRINE_SMTP_FROM", "Vitrine <v@example.com>")
	t.Setenv("VITRINE_AI_PROVIDER", "anthropic")
	t.Setenv("VITRINE_AI_API_KEY", "sk-test")
	c, err := Load("test")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Demo.Enabled || c.Demo.Email != "demo@example.com" || c.Demo.Password != "vitrine-demo" || c.Demo.Notice != "Resets every night." {
		t.Fatalf("demo: %+v", c.Demo)
	}
	if !c.PasswordLogin || c.Signup || c.OIDC.AutoRedirect || c.AllowPublic || c.Webhooks || c.SMTP.Enabled() || c.AI.Enabled() {
		t.Fatalf("demo must force password login on and the rest off: %+v", c)
	}
}

func TestDemoValidatesAccount(t *testing.T) {
	t.Setenv("VITRINE_DEMO", "1")
	t.Setenv("VITRINE_DEMO_PASSWORD", "short")
	if _, err := Load("test"); err == nil {
		t.Fatal("short demo password: want an error")
	}
	t.Setenv("VITRINE_DEMO_PASSWORD", "long-enough-password")
	t.Setenv("VITRINE_DEMO_EMAIL", "not an email")
	if _, err := Load("test"); err == nil {
		t.Fatal("invalid demo email: want an error")
	}
	t.Setenv("VITRINE_DEMO_EMAIL", " Visitor@Example.com ")
	c, err := Load("test")
	if err != nil || c.Demo.Email != "visitor@example.com" {
		t.Fatalf("demo account: %+v, err = %v", c, err)
	}
}
