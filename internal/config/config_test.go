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
