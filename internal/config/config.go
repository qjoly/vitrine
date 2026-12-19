// Package config loads Vitrine settings from VITRINE_* environment variables.
package config

import (
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type OIDC struct {
	Issuer        string
	ClientID      string
	ClientSecret  string
	Scopes        []string
	Name          string
	GroupsClaim   string
	AdminGroups   []string
	AllowedGroups []string
	AutoRedirect  bool
}

func (o OIDC) Enabled() bool { return o.Issuer != "" && o.ClientID != "" }

type AI struct {
	Provider  string // anthropic | openai | ""
	BaseURL   string
	APIKey    string
	Model     string
	Quick     string // model for modelTier "quick"; empty: Model
	Complex   string // model for modelTier "complex"; empty: Model
	Images    bool   // the models accept image inputs
	Effort    string // low | medium | high | none (Anthropic only)
	RateLimit int    // requests per user per minute
}

func (a AI) Enabled() bool { return a.Provider != "" && a.APIKey != "" }

// ModelFor maps a page-requested tier to an operator-configured model.
func (a AI) ModelFor(tier string) string {
	switch {
	case tier == "quick" && a.Quick != "":
		return a.Quick
	case tier == "complex" && a.Complex != "":
		return a.Complex
	}
	return a.Model
}

// SMTP sends notification emails; empty URL disables email.
type SMTP struct {
	URL  *url.URL // smtp://user:pass@host:587 (STARTTLS) or smtps://…:465
	From string
}

func (m SMTP) Enabled() bool { return m.URL != nil }

// Digest is when the weekly digest goes out, in UTC; Off disables it.
type Digest struct {
	Off     bool
	Weekday time.Weekday
	Hour    int
	Minute  int
}

// In returns the digest time of the ISO week (Monday to Sunday, UTC) that holds t.
func (d Digest) In(t time.Time) time.Time {
	t = t.UTC()
	monday := time.Date(t.Year(), t.Month(), t.Day()-(int(t.Weekday())+6)%7, 0, 0, 0, 0, time.UTC)
	return monday.AddDate(0, 0, (int(d.Weekday)+6)%7).Add(time.Duration(d.Hour)*time.Hour + time.Duration(d.Minute)*time.Minute)
}

// String reads like "Monday 08:00 UTC".
func (d Digest) String() string {
	if d.Off {
		return "off"
	}
	return fmt.Sprintf("%s %02d:%02d UTC", d.Weekday, d.Hour, d.Minute)
}

// ParseDigest reads "mon 08:00" (any weekday, 24-hour UTC time) or "off".
func ParseDigest(v string) (Digest, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "off" {
		return Digest{Off: true}, nil
	}
	bad := fmt.Errorf("VITRINE_DIGEST must look like \"mon 08:00\" (UTC) or \"off\"")
	day, hm, ok := strings.Cut(v, " ")
	if !ok || len(day) < 3 {
		return Digest{}, bad
	}
	d := Digest{Weekday: -1}
	for w := time.Sunday; w <= time.Saturday; w++ {
		if name := strings.ToLower(w.String()); strings.HasPrefix(name, day) {
			d.Weekday = w
		}
	}
	at, err := time.Parse("15:04", strings.TrimSpace(hm))
	if d.Weekday < 0 || err != nil {
		return Digest{}, bad
	}
	d.Hour, d.Minute = at.Hour(), at.Minute()
	return d, nil
}

// Demo runs a public sandbox: one shared account whose credentials are shown on the login page.
type Demo struct {
	Enabled  bool
	Email    string
	Password string
	Notice   string // e.g. "Everything resets every night at 03:00 UTC."
}

type Config struct {
	Listen          string
	PublicURL       *url.URL
	ContentURL      *url.URL
	DatabaseURL     string
	Secret          string
	OIDC            OIDC
	PasswordLogin   bool
	Signup          bool
	AdminEmail      string
	AdminPassword   string
	AllowPublic     bool
	Network         string // cdn | open | none
	AllowedHosts    []string
	ESMCDN          string
	ReactVersion    string
	AI              AI
	SMTP            SMTP
	Digest          Digest
	Demo            Demo
	Webhooks        bool // users may send notifications to a webhook
	WebhookPrivate  bool // webhooks may reach private networks and plain http
	MaxFileSize     int64
	MaxArtifactSize int64
	SessionTTL      time.Duration
	ViewTokenTTL    time.Duration
	LogFormat       string
	Version         string
	Revision        string // commit sha, empty when unknown
}

// SplitOrigins reports whether artifact content is served from its own origin.
func (c *Config) SplitOrigins() bool {
	return c.ContentURL.Host != c.PublicURL.Host || c.ContentURL.Scheme != c.PublicURL.Scheme
}

func (c *Config) PublicOrigin() string  { return origin(c.PublicURL) }
func (c *Config) ContentOrigin() string { return origin(c.ContentURL) }
func (c *Config) SecureCookies() bool   { return c.PublicURL.Scheme == "https" }

func origin(u *url.URL) string { return u.Scheme + "://" + u.Host }

func Load(version string) (*Config, error) {
	c := &Config{
		Listen:         env("VITRINE_LISTEN", ":8080"),
		DatabaseURL:    env("VITRINE_DATABASE_URL", "sqlite://vitrine.db"),
		Secret:         os.Getenv("VITRINE_SECRET"),
		PasswordLogin:  envBool("VITRINE_PASSWORD_LOGIN", true),
		Signup:         envBool("VITRINE_SIGNUP", false),
		AdminEmail:     strings.ToLower(strings.TrimSpace(os.Getenv("VITRINE_ADMIN_EMAIL"))),
		AdminPassword:  os.Getenv("VITRINE_ADMIN_PASSWORD"),
		AllowPublic:    envBool("VITRINE_ALLOW_PUBLIC", true),
		Network:        env("VITRINE_ARTIFACT_NETWORK", "cdn"),
		AllowedHosts:   envList("VITRINE_ARTIFACT_ALLOWED_HOSTS"),
		ESMCDN:         strings.TrimRight(env("VITRINE_ESM_CDN", "https://esm.sh"), "/"),
		ReactVersion:   env("VITRINE_REACT_VERSION", "19"),
		LogFormat:      env("VITRINE_LOG_FORMAT", "text"),
		Webhooks:       envBool("VITRINE_WEBHOOKS", true),
		WebhookPrivate: envBool("VITRINE_WEBHOOK_ALLOW_PRIVATE", false),
		Version:        version,
		OIDC: OIDC{
			// Kept verbatim: discovery compares it byte for byte (authentik ends it with a slash).
			Issuer:        strings.TrimSpace(os.Getenv("VITRINE_OIDC_ISSUER")),
			ClientID:      os.Getenv("VITRINE_OIDC_CLIENT_ID"),
			ClientSecret:  os.Getenv("VITRINE_OIDC_CLIENT_SECRET"),
			Scopes:        strings.Fields(env("VITRINE_OIDC_SCOPES", "openid profile email")),
			Name:          env("VITRINE_OIDC_NAME", "Single sign-on"),
			GroupsClaim:   env("VITRINE_OIDC_GROUPS_CLAIM", "groups"),
			AdminGroups:   envList("VITRINE_OIDC_ADMIN_GROUPS"),
			AllowedGroups: envList("VITRINE_OIDC_ALLOWED_GROUPS"),
			AutoRedirect:  envBool("VITRINE_OIDC_AUTO_REDIRECT", false),
		},
		AI: AI{
			Provider: strings.ToLower(os.Getenv("VITRINE_AI_PROVIDER")),
			BaseURL:  strings.TrimRight(os.Getenv("VITRINE_AI_BASE_URL"), "/"),
			APIKey:   os.Getenv("VITRINE_AI_API_KEY"),
			Model:    os.Getenv("VITRINE_AI_MODEL"),
			Quick:    os.Getenv("VITRINE_AI_MODEL_QUICK"),
			Complex:  os.Getenv("VITRINE_AI_MODEL_COMPLEX"),
			Images:   envBool("VITRINE_AI_IMAGES", true),
			Effort:   env("VITRINE_AI_EFFORT", "medium"),
		},
	}

	var err error
	if c.PublicURL, err = parseURL("VITRINE_PUBLIC_URL", env("VITRINE_PUBLIC_URL", "http://localhost:8080")); err != nil {
		return nil, err
	}
	c.ContentURL = c.PublicURL
	if v := os.Getenv("VITRINE_CONTENT_URL"); v != "" {
		if c.ContentURL, err = parseURL("VITRINE_CONTENT_URL", v); err != nil {
			return nil, err
		}
	}
	if v := os.Getenv("VITRINE_SMTP_URL"); v != "" {
		u, err := url.Parse(v)
		if err != nil || u.Hostname() == "" || (u.Scheme != "smtp" && u.Scheme != "smtps") {
			return nil, fmt.Errorf("VITRINE_SMTP_URL must look like smtp://user:pass@host:587 or smtps://user:pass@host:465")
		}
		c.SMTP = SMTP{URL: u, From: os.Getenv("VITRINE_SMTP_FROM")}
		if c.SMTP.From == "" {
			return nil, fmt.Errorf("VITRINE_SMTP_FROM is required with VITRINE_SMTP_URL")
		}
	}
	if c.Digest, err = ParseDigest(env("VITRINE_DIGEST", "mon 08:00")); err != nil {
		return nil, err
	}
	if c.AI.RateLimit, err = envInt("VITRINE_AI_RATE_LIMIT", 20); err != nil {
		return nil, err
	}
	if c.MaxFileSize, err = envSize("VITRINE_MAX_FILE_SIZE", 10<<20); err != nil {
		return nil, err
	}
	if c.MaxArtifactSize, err = envSize("VITRINE_MAX_ARTIFACT_SIZE", 50<<20); err != nil {
		return nil, err
	}
	if c.SessionTTL, err = envDuration("VITRINE_SESSION_TTL", 720*time.Hour); err != nil {
		return nil, err
	}
	if c.ViewTokenTTL, err = envDuration("VITRINE_VIEW_TOKEN_TTL", 12*time.Hour); err != nil {
		return nil, err
	}
	if c.Secret != "" && len(c.Secret) < 32 {
		// View tokens are public HMACs: a short key falls to an offline guess.
		return nil, fmt.Errorf("VITRINE_SECRET must be at least 32 characters")
	}
	switch c.Network {
	case "cdn", "open", "none":
	default:
		return nil, fmt.Errorf("VITRINE_ARTIFACT_NETWORK must be cdn, open or none")
	}
	switch c.AI.Provider {
	case "", "anthropic", "openai":
	default:
		return nil, fmt.Errorf("VITRINE_AI_PROVIDER must be anthropic or openai")
	}
	if c.AI.Provider == "anthropic" {
		c.AI.Model = or(c.AI.Model, "claude-opus-5-5")
	}
	if c.AI.Provider == "openai" {
		c.AI.BaseURL = or(c.AI.BaseURL, "https://api.openai.com/v1")
		c.AI.Model = or(c.AI.Model, "gpt-4o-mini")
	}
	if err := c.loadDemo(); err != nil {
		return nil, err
	}
	return c, nil
}

// loadDemo reads demo mode and turns off what strangers sharing one account could abuse.
func (c *Config) loadDemo() error {
	c.Demo = Demo{
		Enabled:  envBool("VITRINE_DEMO", false),
		Email:    strings.ToLower(strings.TrimSpace(env("VITRINE_DEMO_EMAIL", "demo@example.com"))),
		Password: env("VITRINE_DEMO_PASSWORD", "vitrine-demo"),
		Notice:   strings.TrimSpace(os.Getenv("VITRINE_DEMO_NOTICE")),
	}
	if !c.Demo.Enabled {
		return nil
	}
	if _, err := mail.ParseAddress(c.Demo.Email); err != nil {
		return fmt.Errorf("VITRINE_DEMO_EMAIL must be an email address")
	}
	if len(c.Demo.Password) < 10 {
		return fmt.Errorf("VITRINE_DEMO_PASSWORD must be at least 10 characters")
	}
	c.PasswordLogin, c.Signup, c.OIDC.AutoRedirect = true, false, false
	// Public links would host anyone's pages (only the seed adds some), webhooks reach out (SSRF), email reaches strangers.
	c.AllowPublic, c.Webhooks, c.SMTP = false, false, SMTP{}
	c.AI.Provider, c.AI.APIKey = "", ""
	return nil
}

func parseURL(name, v string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimRight(v, "/"))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("%s must be an absolute http(s) URL", name)
	}
	return u, nil
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

func envBool(k string, def bool) bool {
	v, err := strconv.ParseBool(os.Getenv(k))
	if err != nil {
		return def
	}
	return v
}

func envInt(k string, def int) (int, error) {
	v := os.Getenv(k)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", k, err)
	}
	return n, nil
}

func envDuration(k string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(k)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", k, err)
	}
	return d, nil
}

func envList(k string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(os.Getenv(k), func(r rune) bool { return r == ',' || r == ' ' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// envSize parses sizes such as "10MB", "512KB" or plain bytes.
func envSize(k string, def int64) (int64, error) {
	v := strings.ToUpper(strings.TrimSpace(os.Getenv(k)))
	if v == "" {
		return def, nil
	}
	mult := int64(1)
	for _, u := range []struct {
		s string
		m int64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"B", 1}} {
		if strings.HasSuffix(v, u.s) {
			mult, v = u.m, strings.TrimSpace(strings.TrimSuffix(v, u.s))
			break
		}
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: invalid size", k)
	}
	return n * mult, nil
}
