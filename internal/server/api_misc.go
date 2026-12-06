package server

import (
	"net/http"
	"strings"

	"gallery/internal/store"
)

// ---- albums -----------------------------------------------------------------

func (s *Server) hAlbums(w http.ResponseWriter, r *http.Request) error {
	a, err := s.st.ListAlbums(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"albums": a})
	return nil
}

func (s *Server) hCreateAlbum(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name, Description string
		ParentID          *int64  `json:"parent_id"`
		IDs               []int64 `json:"ids"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 200 {
		return httpErr(400, "album name required")
	}
	id, err := s.st.CreateAlbum(r.Context(), in.Name, in.Description, in.ParentID)
	if err != nil {
		return err
	}
	if len(in.IDs) > 0 {
		s.st.AddToAlbum(r.Context(), id, dedupeIDs(in.IDs))
	}
	s.broker.Publish("albums", map[string]any{"id": id})
	writeJSON(w, 201, map[string]any{"id": id})
	return nil
}

func (s *Server) hPatchAlbum(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var p store.AlbumPatch
	if err := readJSON(r, &p); err != nil {
		return err
	}
	if err := s.st.PatchAlbum(r.Context(), id, p); err != nil {
		return httpErr(400, err.Error())
	}
	s.broker.Publish("albums", map[string]any{"id": id})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) hDeleteAlbum(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.st.DeleteAlbum(r.Context(), id); err != nil {
		return err
	}
	s.broker.Publish("albums", map[string]any{"id": id, "deleted": true})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) hAlbumOrder(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ IDs []int64 }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.st.SetAlbumOrder(r.Context(), id, dedupeIDs(in.IDs)); err != nil {
		return err
	}
	s.broker.Publish("albums", map[string]any{"id": id})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---- tags ---------------------------------------------------------------------

func (s *Server) hTags(w http.ResponseWriter, r *http.Request) error {
	t, err := s.st.ListTags(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"tags": t})
	return nil
}

func (s *Server) hRenameTag(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Name string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.st.RenameTag(r.Context(), id, in.Name); err != nil {
		return err
	}
	s.broker.Publish("tags", map[string]any{})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) hDeleteTag(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.st.DeleteTag(r.Context(), id); err != nil {
		return err
	}
	s.broker.Publish("tags", map[string]any{})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---- people -------------------------------------------------------------------

func (s *Server) hPeople(w http.ResponseWriter, r *http.Request) error {
	p, err := s.st.ListPeople(r.Context(), false)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"people": p})
	return nil
}

func (s *Server) hPatchPerson(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Name string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.st.RenamePerson(r.Context(), id, strings.TrimSpace(in.Name)); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) hMergePeople(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Into int64 }
	if err := readJSON(r, &in); err != nil || in.Into <= 0 {
		return httpErr(400, "into required")
	}
	if err := s.st.MergePeople(r.Context(), id, in.Into); err != nil {
		return httpErr(400, "merge failed")
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) hHidePerson(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.st.HidePerson(r.Context(), id); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// ---- stats / admin ---------------------------------------------------------------

func (s *Server) hStats(w http.ResponseWriter, r *http.Request) error {
	st, err := s.st.Stats(r.Context())
	if err != nil {
		return err
	}
	out := map[string]any{"stats": st, "tools": s.tools.Summary(), "presets": presetList()}
	if s.ai.Enabled() {
		if h, err := s.ai.Health(r.Context()); err == nil {
			out["ai"] = h
		} else {
			out["ai"] = map[string]any{"status": "unreachable", "error": err.Error()}
		}
	}
	writeJSON(w, 200, out)
	return nil
}

func (s *Server) hJobs(w http.ResponseWriter, r *http.Request) error {
	j, err := s.st.RecentJobs(r.Context(), 100)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"jobs": j})
	return nil
}

// hReindex re-queues work: ?what=ai|ai-all|retry
func (s *Server) hReindex(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	what := r.URL.Query().Get("what")
	n := 0
	switch what {
	case "retry":
		c, err := s.st.RetryFailedJobs(ctx)
		if err != nil {
			return err
		}
		n = int(c)
		for _, p := range s.pools {
			select {
			case p.wake <- struct{}{}:
			default:
			}
		}
	case "ai", "ai-all":
		if !s.ai.Enabled() {
			return httpErr(503, "AI service is not configured")
		}
		if what == "ai-all" {
			s.st.ClearFaces(ctx)
		}
		ids, err := s.st.MediaIDsForAI(ctx, what == "ai-all")
		if err != nil {
			return err
		}
		for _, id := range ids {
			s.st.SetAIStatus(ctx, id, "queued")
			s.enqueue(ctx, "ai", id, "{}", -1)
		}
		n = len(ids)
	default:
		return httpErr(400, "what must be one of: retry, ai, ai-all")
	}
	writeJSON(w, 200, map[string]any{"ok": true, "queued": n})
	return nil
}

func presetList() []string {
	return []string{"bw", "noir", "sepia", "vivid", "warm", "cool", "fade", "vintage", "dramatic", "matte"}
}
