package app

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/qjoly/vitrine/internal/store"
)

type CommentInput struct {
	Body     string
	ParentID string
	Anchor   *Anchor
	Version  string // number or id; defaults to the live version
	Session  string // names the agent session posting it, see CommentEvents
}

func (s *Service) commentViews(ctx context.Context, actor *Actor, list []*store.Comment) ([]*CommentDTO, error) {
	var uids, vids []string
	for _, c := range list {
		uids = append(uids, c.AuthorID, c.ResolvedBy)
		vids = append(vids, c.VersionID)
	}
	users, err := s.Store.UsersByIDs(ctx, uids)
	if err != nil {
		return nil, err
	}
	versions, err := s.Store.VersionsByIDs(ctx, vids)
	if err != nil {
		return nil, err
	}
	out := make([]*CommentDTO, 0, len(list))
	for _, c := range list {
		d := &CommentDTO{ID: c.ID, Body: c.Body, Author: refFor(actor, users[c.AuthorID]), Resolved: c.ResolvedAt > 0,
			ResolvedAt: tsPtr(c.ResolvedAt), CreatedAt: ts(c.CreatedAt), UpdatedAt: ts(c.UpdatedAt), Replies: []*CommentDTO{}}
		if c.ParentID != "" {
			p := c.ParentID
			d.ParentID = &p
		}
		if c.AnchorJSON != "" {
			var a Anchor
			if json.Unmarshal([]byte(c.AnchorJSON), &a) == nil {
				d.Anchor = &a
			}
		}
		if v := versions[c.VersionID]; v != nil {
			d.Version = &CommentVersion{ID: v.ID, Number: v.Number}
		}
		if c.ResolvedBy != "" {
			r := refFor(actor, users[c.ResolvedBy])
			d.ResolvedBy = &r
		}
		out = append(out, d)
	}
	return out, nil
}

// Comments returns threads (top-level comments with nested replies), oldest first.
func (s *Service) Comments(ctx context.Context, actor *Actor, id string, includeResolved bool) ([]*CommentDTO, error) {
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	list, err := s.Store.Comments(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	views, err := s.commentViews(ctx, actor, list)
	if err != nil {
		return nil, err
	}
	byID := map[string]*CommentDTO{}
	threads := []*CommentDTO{}
	for _, d := range views {
		byID[d.ID] = d
	}
	for _, d := range views {
		if d.ParentID != nil {
			if p := byID[*d.ParentID]; p != nil {
				p.Replies = append(p.Replies, d)
			}
			continue
		}
		threads = append(threads, d)
	}
	if !includeResolved {
		open := threads[:0]
		for _, t := range threads {
			if !t.Resolved {
				open = append(open, t)
			}
		}
		threads = open
	}
	return threads, nil
}

func (s *Service) AddComment(ctx context.Context, actor *Actor, id string, in CommentInput) (*CommentDTO, error) {
	if actor.User == nil {
		return nil, Unauthorized()
	}
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	if err := s.DemoPublic(a, actor.User); err != nil {
		return nil, err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || len(body) > 10000 {
		return nil, BadRequest("body must be 1-10000 characters")
	}
	c := &store.Comment{ArtifactID: a.ID, AuthorID: actor.User.ID, Body: body, VersionID: a.CurrentVersionID,
		Via: actor.Via, Client: actor.Client, Session: in.Session}
	if in.ParentID != "" {
		p, err := s.Store.Comment(ctx, in.ParentID)
		if err != nil || p.ArtifactID != a.ID {
			return nil, NotFound("parent comment")
		}
		// Replies always attach to the thread root.
		c.ParentID = p.ID
		if p.ParentID != "" {
			c.ParentID = p.ParentID
		}
	}
	if in.Version != "" {
		v, err := s.Store.Version(ctx, a.ID, in.Version)
		if err != nil {
			return nil, NotFound("version")
		}
		c.VersionID = v.ID
	}
	if in.Anchor != nil && c.ParentID == "" {
		in.Anchor.Selector = clip(in.Anchor.Selector, 1000)
		in.Anchor.Text = clip(in.Anchor.Text, 500)
		in.Anchor.File = clip(in.Anchor.File, 1024)
		b, _ := json.Marshal(in.Anchor)
		c.AnchorJSON = string(b)
	}
	if err := s.Store.CreateComment(ctx, c); err != nil {
		return nil, err
	}
	views, err := s.commentViews(ctx, actor, []*store.Comment{c})
	if err != nil {
		return nil, err
	}
	s.Audit(ctx, actor, "comment.create", "artifact", a.ID, a.Title, map[string]any{"comment": c.ID})
	s.publish(a.ID, "comment", views[0])
	s.notifyComment(ctx, actor, a, c)
	return views[0], nil
}

// CommentEvent is a new comment as told to a subscribed agent: enough to triage, the thread is read apart.
type CommentEvent struct {
	Session       string `json:"session"` // the subscriber's, not the author's
	ID            string `json:"comment_id"`
	ThreadID      string `json:"thread_id"`
	ArtifactID    string `json:"artifact_id"`
	ArtifactTitle string `json:"artifact_title"`
	Author        string `json:"author"`
	Agent         string `json:"agent,omitempty"` // the MCP or API client that posted it for its author
	Excerpt       string `json:"excerpt"`
	URL           string `json:"url"`
	CreatedAt     string `json:"created_at"`
	At            int64  `json:"-"`
}

// CommentEvents returns the comments created at or after since (ms), oldest first, without
// those the actor posted from session: an agent would be woken by its own replies.
func (s *Service) CommentEvents(ctx context.Context, actor *Actor, id, session string, since int64) ([]CommentEvent, error) {
	a, _, err := s.Load(ctx, actor, id, "viewer")
	if err != nil {
		return nil, err
	}
	list, err := s.Store.CommentsSince(ctx, a.ID, since)
	if err != nil {
		return nil, err
	}
	uids := make([]string, 0, len(list))
	for _, c := range list {
		uids = append(uids, c.AuthorID)
	}
	users, err := s.Store.UsersByIDs(ctx, uids)
	if err != nil {
		return nil, err
	}
	out := make([]CommentEvent, 0, len(list))
	for _, c := range list {
		// Over MCP without a session it may be the subscriber: better miss it than have an agent wake itself.
		if c.AuthorID == actor.UserID() && c.Via == "mcp" && (c.Session == session || c.Session == "") {
			continue
		}
		e := CommentEvent{Session: session, ID: c.ID, ThreadID: c.ID, ArtifactID: a.ID, ArtifactTitle: a.Title, Author: refFor(actor, users[c.AuthorID]).Name,
			Excerpt: excerpt(c.Body), URL: s.ArtifactURL(a.ID) + "?panel=comments", CreatedAt: ts(c.CreatedAt), At: c.CreatedAt}
		if c.ParentID != "" {
			e.ThreadID = c.ParentID
		}
		if c.Via == "mcp" || c.Via == "api" {
			if e.Agent = c.Client; e.Agent == "" {
				e.Agent = strings.ToUpper(c.Via) + " client"
			}
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *Service) UpdateComment(ctx context.Context, actor *Actor, cid string, body *string, resolved *bool) (*CommentDTO, error) {
	c, err := s.Store.Comment(ctx, cid)
	if err != nil {
		return nil, NotFound("comment")
	}
	a, role, err := s.Load(ctx, actor, c.ArtifactID, "viewer")
	if err != nil {
		return nil, err
	}
	if err := s.DemoPublic(a, actor.User); err != nil {
		return nil, err
	}
	isAuthor := c.AuthorID == actor.UserID()
	if body != nil {
		if !isAuthor {
			return nil, Forbidden("only the author can edit a comment")
		}
		b := strings.TrimSpace(*body)
		if b == "" || len(b) > 10000 {
			return nil, BadRequest("body must be 1-10000 characters")
		}
		c.Body = b
	}
	if resolved != nil {
		if c.ParentID != "" {
			return nil, BadRequest("resolve the thread, not a reply")
		}
		if !isAuthor && rank(role) < rank("editor") {
			return nil, Forbidden("only editors or the author can resolve a thread")
		}
		if *resolved {
			c.ResolvedAt, c.ResolvedBy = store.Now(), actor.UserID()
		} else {
			c.ResolvedAt, c.ResolvedBy = 0, ""
		}
	}
	if err := s.Store.UpdateComment(ctx, c); err != nil {
		return nil, err
	}
	views, err := s.commentViews(ctx, actor, []*store.Comment{c})
	if err != nil {
		return nil, err
	}
	s.publish(a.ID, "comment", views[0])
	return views[0], nil
}

func (s *Service) DeleteComment(ctx context.Context, actor *Actor, cid string) error {
	c, err := s.Store.Comment(ctx, cid)
	if err != nil {
		return NotFound("comment")
	}
	a, role, err := s.Load(ctx, actor, c.ArtifactID, "viewer")
	if err != nil {
		return err
	}
	if err := s.DemoPublic(a, actor.User); err != nil {
		return err
	}
	if c.AuthorID != actor.UserID() && role != "owner" {
		return Forbidden("only the author or the owner can delete a comment")
	}
	refs := []string{c.ID}
	if c.ParentID == "" {
		if all, err := s.Store.Comments(ctx, a.ID); err == nil {
			for _, x := range all {
				if x.ParentID == c.ID {
					refs = append(refs, x.ID)
				}
			}
		}
	}
	if err := s.Store.DeleteComment(ctx, c.ID); err != nil {
		return err
	}
	if err := s.Store.DeleteNotifications(ctx, a.ID, refs); err != nil {
		s.Log.Warn("delete notifications", "err", err)
	}
	s.publish(a.ID, "comment", map[string]any{"id": c.ID, "deleted": true})
	return nil
}

// ArtifactThreads is one artifact's comment threads, for a cross-artifact read.
type ArtifactThreads struct {
	ID      string        `json:"id"`
	Title   string        `json:"title"`
	URL     string        `json:"url"`
	Role    string        `json:"role"`
	Threads []*CommentDTO `json:"threads"`
}

// AllComments reads threads on every artifact the actor owns or can edit, most recent activity first.
// since (ms, optional) keeps only artifacts whose comments changed after it.
func (s *Service) AllComments(ctx context.Context, actor *Actor, includeResolved bool, since int64, limit int) ([]*ArtifactThreads, bool, error) {
	if actor.User == nil {
		return nil, false, Unauthorized()
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	editable := map[string]*ArtifactDTO{}
	var ids []string
	for _, f := range []string{"mine", "shared"} {
		items, _, err := s.List(ctx, actor, ListInput{Filter: f, Limit: 200})
		if err != nil {
			return nil, false, err
		}
		for _, a := range items {
			if (a.Role == "owner" || a.Role == "editor") && editable[a.ID] == nil {
				editable[a.ID] = a
				ids = append(ids, a.ID)
			}
		}
	}
	activity, err := s.Store.CommentActivity(ctx, ids)
	if err != nil {
		return nil, false, err
	}
	ids = ids[:0]
	for id, at := range activity {
		if at > since {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return activity[ids[i]] > activity[ids[j]] })
	out := []*ArtifactThreads{}
	more := false
	for _, id := range ids {
		threads, err := s.Comments(ctx, actor, id, includeResolved)
		if err != nil {
			return nil, false, err
		}
		if len(threads) == 0 {
			continue
		}
		if len(out) == limit {
			more = true
			break
		}
		a := editable[id]
		out = append(out, &ArtifactThreads{ID: a.ID, Title: a.Title, URL: a.URL, Role: a.Role, Threads: threads})
	}
	return out, more, nil
}
