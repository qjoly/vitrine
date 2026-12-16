package app

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/qjoly/vitrine/internal/store"
)

type UserRef struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Email     string `json:"email"`
	AvatarURL string `json:"avatar_url"`
}

type UserDTO struct {
	UserRef
	Role          string   `json:"role"`
	Groups        []string `json:"groups"`
	Auth          string   `json:"auth"`
	Disabled      bool     `json:"disabled"`
	CreatedAt     string   `json:"created_at"`
	LastLoginAt   *string  `json:"last_login_at"`
	ArtifactCount *int     `json:"artifact_count,omitempty"`
}

type VersionDTO struct {
	ID        string  `json:"id"`
	Number    int     `json:"number"`
	Label     string  `json:"label"`
	Message   string  `json:"message"`
	Author    UserRef `json:"author"`
	Via       string  `json:"via"`
	Client    string  `json:"client"`
	Size      int64   `json:"size"`
	FileCount int     `json:"file_count"`
	Entry     string  `json:"entry"`
	Kind      string  `json:"kind"`
	CreatedAt string  `json:"created_at"`
}

type FileDTO struct {
	Path        string `json:"path"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
	SHA         string `json:"sha256,omitempty"`
}

type ArtifactRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type ArtifactDTO struct {
	ID           string       `json:"id"`
	Title        string       `json:"title"`
	Description  string       `json:"description"`
	Icon         string       `json:"icon"`
	Tags         []string     `json:"tags"`
	Visibility   string       `json:"visibility"`
	IsTemplate   bool         `json:"is_template"`
	Kind         string       `json:"kind"`
	Owner        UserRef      `json:"owner"`
	Role         string       `json:"role"`
	Version      *VersionDTO  `json:"version"`
	VersionCount int          `json:"version_count"`
	ForkedFrom   *ArtifactRef `json:"forked_from"`
	Space        *SpaceRef    `json:"space,omitempty"` // only when the viewer can see the space
	Favorite     bool         `json:"favorite"`
	CommentCount int          `json:"comment_count"`
	ViewerCount  *int         `json:"viewer_count,omitempty"` // owner and editors only
	ReadOnly     bool         `json:"read_only,omitempty"`    // no comments or edits for this user, whatever the role
	CreatedAt    string       `json:"created_at"`
	UpdatedAt    string       `json:"updated_at"`
	DeletedAt    *string      `json:"deleted_at"`
	URL          string       `json:"url"`
	Files        []FileDTO    `json:"files,omitempty"`
}

// broadcast drops editor-only and viewer-specific fields before d goes to everyone watching the artifact.
func (d *ArtifactDTO) broadcast() *ArtifactDTO {
	c := *d
	c.ViewerCount = nil
	c.Space = nil
	return &c
}

type ShareDTO struct {
	Type      string   `json:"type"`
	Principal string   `json:"principal"`
	Role      string   `json:"role"`
	User      *UserRef `json:"user,omitempty"`
}

type Anchor struct {
	Selector string   `json:"selector"`
	Text     string   `json:"text"`
	File     string   `json:"file,omitempty"` // the canvas board it is on, for canvases
	X        *float64 `json:"x,omitempty"`
	Y        *float64 `json:"y,omitempty"`
}

type CommentVersion struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
}

type CommentDTO struct {
	ID         string          `json:"id"`
	ParentID   *string         `json:"parent_id"`
	Body       string          `json:"body"`
	Anchor     *Anchor         `json:"anchor"`
	Version    *CommentVersion `json:"version"`
	Author     UserRef         `json:"author"`
	Resolved   bool            `json:"resolved"`
	ResolvedAt *string         `json:"resolved_at"`
	ResolvedBy *UserRef        `json:"resolved_by"`
	CreatedAt  string          `json:"created_at"`
	UpdatedAt  string          `json:"updated_at"`
	Replies    []*CommentDTO   `json:"replies"`
}

type KVDTO struct {
	Scope     string          `json:"scope"`
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedAt string          `json:"updated_at"`
	UpdatedBy *UserRef        `json:"updated_by"`
}

type TokenDTO struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Prefix     string  `json:"prefix"`
	Kind       string  `json:"kind"`
	ClientName string  `json:"client_name"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at"`
	ExpiresAt  *string `json:"expires_at"`
}

// TS formats unix milliseconds as RFC 3339.
func TS(ms int64) string { return ts(ms) }

func ts(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z") }

func tsPtr(ms int64) *string {
	if ms == 0 {
		return nil
	}
	s := ts(ms)
	return &s
}

func Ref(u *store.User) UserRef {
	if u == nil {
		return UserRef{Name: "Deleted user"}
	}
	return UserRef{ID: u.ID, Name: displayName(u), Email: u.Email, AvatarURL: u.AvatarURL}
}

// refFor hides emails from anonymous visitors and guests (except their own).
func refFor(actor *Actor, u *store.User) UserRef {
	r := Ref(u)
	if u != nil && (actor == nil || actor.User == nil || (actor.User.IsGuest() && actor.User.ID != u.ID)) {
		r.Email = ""
		if u.Name == "" {
			r.Name, _, _ = strings.Cut(u.Email, "@")
		}
	}
	return r
}

// For returns c as refFor would show it to actor, for comments built for someone else.
func (c *CommentDTO) For(actor *Actor) *CommentDTO {
	if actor != nil && actor.User != nil && !actor.User.IsGuest() {
		return c
	}
	hide := func(r UserRef) UserRef {
		if r.Email == "" || (actor != nil && actor.User != nil && actor.User.ID == r.ID) {
			return r
		}
		if r.Name == r.Email {
			r.Name, _, _ = strings.Cut(r.Email, "@")
		}
		r.Email = ""
		return r
	}
	out := *c
	out.Author = hide(c.Author)
	if c.ResolvedBy != nil {
		r := hide(*c.ResolvedBy)
		out.ResolvedBy = &r
	}
	out.Replies = make([]*CommentDTO, len(c.Replies))
	for i, r := range c.Replies {
		out.Replies[i] = r.For(actor)
	}
	return &out
}

func displayName(u *store.User) string {
	if u.Name != "" {
		return u.Name
	}
	return u.Email
}

func UserView(u *store.User) UserDTO {
	auth := "password"
	if u.OIDCSubject != "" {
		auth = "oidc"
	}
	return UserDTO{UserRef: Ref(u), Role: u.Role, Groups: u.Groups, Auth: auth, Disabled: u.Disabled,
		CreatedAt: ts(u.CreatedAt), LastLoginAt: tsPtr(u.LastLoginAt)}
}

func versionView(v *store.Version, author UserRef) *VersionDTO {
	if v == nil {
		return nil
	}
	return &VersionDTO{ID: v.ID, Number: v.Number, Label: v.Label, Message: v.Message, Author: author,
		Via: v.Via, Client: v.Client, Size: v.Size, FileCount: v.FileCount, Entry: v.Entry, Kind: v.Kind, CreatedAt: ts(v.CreatedAt)}
}

func filesView(files []*store.File) []FileDTO {
	out := make([]FileDTO, 0, len(files))
	for _, f := range files {
		out = append(out, FileDTO{Path: f.Path, Size: f.Size, ContentType: f.ContentType, SHA: f.SHA})
	}
	return out
}

func TokenView(t *store.Token, clientName string) TokenDTO {
	kind := "pat"
	if t.Kind == "grant" {
		kind = "oauth"
	}
	return TokenDTO{ID: t.ID, Name: t.Name, Prefix: t.Prefix, Kind: kind, ClientName: clientName,
		CreatedAt: ts(t.CreatedAt), LastUsedAt: tsPtr(t.LastUsedAt), ExpiresAt: tsPtr(t.ExpiresAt)}
}
