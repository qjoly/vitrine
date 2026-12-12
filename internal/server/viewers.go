package server

import "net/http"

func (s *Server) listViewers(w http.ResponseWriter, r *http.Request) error {
	v, err := s.svc.Viewers(r.Context(), actorOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	writeJSON(w, 200, v)
	return nil
}
