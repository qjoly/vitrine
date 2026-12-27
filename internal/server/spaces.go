package server

import (
	"encoding/json"
	"net/http"

	"github.com/qjoly/vitrine/internal/app"
)

type spaceBody struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Icon        *string `json:"icon"`
}

func (b spaceBody) input() app.SpaceInput {
	return app.SpaceInput{Name: b.Name, Description: b.Description, Icon: b.Icon}
}

func (s *Server) listSpaces(w http.ResponseWriter, r *http.Request) error {
	out, err := s.svc.Spaces(r.Context(), actorOf(r))
	if err != nil {
		return err
	}
	writeJSON(w, 200, out)
	return nil
}

func (s *Server) createSpace(w http.ResponseWriter, r *http.Request) error {
	var in spaceBody
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	sp, err := s.svc.CreateSpace(r.Context(), actorOf(r), in.input())
	if err != nil {
		return err
	}
	writeJSON(w, 201, sp)
	return nil
}

func (s *Server) getSpace(w http.ResponseWriter, r *http.Request) error {
	sp, err := s.svc.GetSpace(r.Context(), actorOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, sp)
	return nil
}

func (s *Server) patchSpace(w http.ResponseWriter, r *http.Request) error {
	var in spaceBody
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	sp, err := s.svc.UpdateSpace(r.Context(), actorOf(r), r.PathValue("id"), in.input())
	if err != nil {
		return err
	}
	writeJSON(w, 200, sp)
	return nil
}

func (s *Server) deleteSpace(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.DeleteSpace(r.Context(), actorOf(r), r.PathValue("id")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) putSpaceMember(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Type, Principal, Role string }
	if err := readJSON(r, &in, 64<<10); err != nil {
		return err
	}
	m, err := s.svc.PutSpaceMember(r.Context(), actorOf(r), r.PathValue("id"), in.Type, in.Principal, in.Role)
	if err != nil {
		return err
	}
	writeJSON(w, 200, m)
	return nil
}

func (s *Server) removeSpaceMember(w http.ResponseWriter, r *http.Request) error {
	if err := s.svc.RemoveSpaceMember(r.Context(), actorOf(r), r.PathValue("id"), r.PathValue("type"), r.PathValue("principal")); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) moveArtifact(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		SpaceID json.RawMessage `json:"space_id"`
	}
	if err := readJSON(r, &in, 4<<10); err != nil {
		return err
	}
	var id string
	if len(in.SpaceID) == 0 {
		return app.BadRequest("space_id is required (null takes the artifact out of its space)")
	}
	if string(in.SpaceID) != "null" {
		if err := json.Unmarshal(in.SpaceID, &id); err != nil || id == "" {
			return app.BadRequest("space_id must be a space id or null")
		}
	}
	a, err := s.svc.MoveToSpace(r.Context(), actorOf(r), r.PathValue("id"), id)
	if err != nil {
		return err
	}
	writeJSON(w, 200, a)
	return nil
}

func (s *Server) spaceWebhook(w http.ResponseWriter, r *http.Request) error {
	h, err := s.svc.SpaceWebhook(r.Context(), actorOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, h)
	return nil
}

func (s *Server) saveSpaceWebhook(w http.ResponseWriter, r *http.Request) error {
	var in struct{ URL, Format string }
	if err := readJSON(r, &in, 8<<10); err != nil {
		return err
	}
	h, err := s.svc.SetSpaceWebhook(r.Context(), actorOf(r), r.PathValue("id"), in.URL, in.Format)
	if err != nil {
		return err
	}
	writeJSON(w, 200, h)
	return nil
}

func (s *Server) testSpaceWebhook(w http.ResponseWriter, r *http.Request) error {
	status, err := s.svc.TestSpaceWebhook(r.Context(), actorOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"status": status})
	return nil
}
