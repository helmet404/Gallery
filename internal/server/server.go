// Package server wires the HTTP API, the background workers and the static frontend.
package server

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gallery/internal/ai"
	"gallery/internal/config"
	"gallery/internal/media"
	"gallery/internal/store"
)

func logf(format string, args ...any) { log.Printf(format, args...) }

type Server struct {
	cfg     *config.Config
	st      *store.Store
	tools   *media.Tools
	ai      *ai.Client
	broker  *Broker
	limit   *limiter
	setupMu sync.Mutex // serialises first-run account creation
	web     fs.FS
	emb     *embIndex

	pairMu     sync.Mutex
	pools      []*pool
	previewSem chan struct{}
	stripMu    sync.Mutex
	stripBusy  map[string]*sync.Mutex
	etags      sync.Map
}

func New(cfg *config.Config, st *store.Store, tools *media.Tools, aic *ai.Client, webFS fs.FS) (*Server, error) {
	for _, d := range []string{"originals", "derived", "tmp"} {
		if err := os.MkdirAll(filepath.Join(cfg.DataDir, d), 0o755); err != nil {
			return nil, err
		}
	}
	if cfg.WebDir != "" {
		webFS = os.DirFS(cfg.WebDir)
	}
	s := &Server{cfg: cfg, st: st, tools: tools, ai: aic, broker: NewBroker(), limit: newLimiter(), web: webFS,
		emb: newEmbIndex(), previewSem: make(chan struct{}, 3), stripBusy: map[string]*sync.Mutex{}}
	return s, nil
}

// ---- paths ------------------------------------------------------------------

func (s *Server) origPath(sha, ext string) string {
	return filepath.Join(s.cfg.DataDir, "originals", sha[:2], sha[2:4], sha+"."+ext)
}

func (s *Server) layout(sha string) media.Layout {
	return media.Layout{Dir: filepath.Join(s.cfg.DataDir, "derived", sha[:2], sha[2:4], sha), Ext: s.tools.DerivedExt}
}

// existing returns the first existing derived file among the webp/jpg variants.
func existing(dir, base string) string {
	for _, e := range []string{"webp", "jpg"} {
		p := filepath.Join(dir, base+"."+e)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func (s *Server) rel(p string) string {
	r, err := filepath.Rel(s.cfg.DataDir, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}

// ---- routing ---------------------------------------------------------------

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	auth := func(h func(http.ResponseWriter, *http.Request) error) http.Handler { return s.requireAuth(handler(h)) }
	admin := func(h func(http.ResponseWriter, *http.Request) error) http.Handler { return s.requireAdmin(handler(h)) }

	mux.Handle("GET /api/setup", handler(s.hSetupStatus))
	mux.Handle("POST /api/setup", handler(s.hSetup))
	mux.Handle("POST /api/login", handler(s.hLogin))
	mux.Handle("POST /api/logout", handler(s.hLogout))
	mux.Handle("GET /api/me", handler(s.hMe))
	mux.Handle("POST /api/me/password", auth(s.hChangePassword))
	mux.Handle("GET /api/users", admin(s.hListUsers))
	mux.Handle("POST /api/users", admin(s.hCreateUser))
	mux.Handle("DELETE /api/users/{id}", admin(s.hDeleteUser))

	mux.Handle("GET /api/events", s.requireAuth(s.broker))
	mux.Handle("GET /api/stats", auth(s.hStats))
	mux.Handle("GET /api/jobs", auth(s.hJobs))
	mux.Handle("POST /api/admin/reindex", admin(s.hReindex))

	mux.Handle("POST /api/upload", auth(s.hUpload))
	mux.Handle("PUT /api/upload", auth(s.hUpload))

	mux.Handle("GET /api/media", auth(s.hListMedia))
	mux.Handle("GET /api/search", auth(s.hSearch))
	mux.Handle("GET /api/items", auth(s.hItems))
	mux.Handle("GET /api/media/{id}", auth(s.hGetMedia))
	mux.Handle("PATCH /api/media/{id}", auth(s.hPatchMedia))
	mux.Handle("POST /api/media/{id}/tags", auth(s.hMediaTags))
	mux.Handle("POST /api/media/{id}/edit", auth(s.hEdit))
	mux.Handle("POST /api/media/{id}/edit/preview", auth(s.hEditPreview))
	mux.Handle("GET /api/media/{id}/similar", auth(s.hSimilar))
	mux.Handle("GET /api/media/{id}/download", auth(s.hDownload))
	mux.Handle("GET /api/download", auth(s.hZip))
	mux.Handle("POST /api/batch", auth(s.hBatch))
	mux.Handle("POST /api/trash/empty", auth(s.hEmptyTrash))

	mux.Handle("GET /api/albums", auth(s.hAlbums))
	mux.Handle("POST /api/albums", auth(s.hCreateAlbum))
	mux.Handle("PATCH /api/albums/{id}", auth(s.hPatchAlbum))
	mux.Handle("DELETE /api/albums/{id}", auth(s.hDeleteAlbum))
	mux.Handle("PUT /api/albums/{id}/order", auth(s.hAlbumOrder))

	mux.Handle("GET /api/tags", auth(s.hTags))
	mux.Handle("PATCH /api/tags/{id}", auth(s.hRenameTag))
	mux.Handle("DELETE /api/tags/{id}", auth(s.hDeleteTag))

	mux.Handle("GET /api/people", auth(s.hPeople))
	mux.Handle("PATCH /api/people/{id}", auth(s.hPatchPerson))
	mux.Handle("POST /api/people/{id}/merge", auth(s.hMergePeople))
	mux.Handle("DELETE /api/people/{id}", auth(s.hHidePerson))

	mux.Handle("GET /media/face/{id}", auth(s.hFace))
	mux.Handle("GET /media/{id}/{variant}", auth(s.hVariant))

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /", s.hStatic)

	return secureHeaders(sameOrigin(recoverer(mux)))
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'self'")
		next.ServeHTTP(w, r)
	})
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				logf("panic %s %s: %v", r.Method, r.URL.Path, v)
				writeJSON(w, 500, map[string]any{"error": "internal error"})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// ---- static frontend --------------------------------------------------------

func (s *Server) hStatic(w http.ResponseWriter, r *http.Request) {
	p := path.Clean("/" + r.URL.Path)
	if p == "/" {
		p = "/index.html"
	}
	name := strings.TrimPrefix(p, "/")
	b, err := fs.ReadFile(s.web, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var tag string
	if v, ok := s.etags.Load(name); ok && s.cfg.WebDir == "" {
		tag = v.(string)
	} else {
		sum := sha1.Sum(b)
		tag = `"` + hex.EncodeToString(sum[:8]) + `"`
		if s.cfg.WebDir == "" {
			s.etags.Store(name, tag)
		}
	}
	w.Header().Set("ETag", tag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	switch path.Ext(name) {
	case ".html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case ".js", ".mjs":
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".json", ".webmanifest":
		w.Header().Set("Content-Type", "application/json")
	}
	w.Write(b)
}

// ---- lifecycle --------------------------------------------------------------

// Start boots workers and background janitors; it returns when ctx is cancelled.
func (s *Server) Start(ctx context.Context) error {
	if err := s.bootstrapAdmin(ctx); err != nil {
		return err
	}
	if err := s.st.ResetRunningJobs(ctx); err != nil {
		return err
	}
	s.recoverStuck(ctx)
	s.startPools(ctx)
	go s.janitor(ctx)
	go s.emb.load(ctx, s.st)
	return nil
}

func (s *Server) janitor(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	s.cleanup(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.cleanup(ctx)
		}
	}
}

func (s *Server) cleanup(ctx context.Context) {
	s.st.CleanSessions(ctx)
	s.st.CleanOldJobs(ctx)
	if s.cfg.TrashDays > 0 {
		ids, err := s.st.TrashedBefore(ctx, time.Now().Add(-time.Duration(s.cfg.TrashDays)*24*time.Hour).Unix())
		if err == nil && len(ids) > 0 {
			logf("trash: purging %d items older than %d days", len(ids), s.cfg.TrashDays)
			s.purge(ctx, ids)
		}
	}
	// stale temp files (crashed uploads/renders)
	tmp := filepath.Join(s.cfg.DataDir, "tmp")
	entries, _ := os.ReadDir(tmp)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			os.RemoveAll(filepath.Join(tmp, e.Name()))
		}
	}
}

// recoverStuck re-queues ingest jobs for media that never finished (e.g. after a crash).
func (s *Server) recoverStuck(ctx context.Context) {
	ids, err := s.st.AllMediaIDs(ctx, "status='processing'")
	if err != nil {
		return
	}
	for _, id := range ids {
		if !s.st.HasPendingJob(ctx, "ingest", id) {
			s.st.EnqueueJob(ctx, "ingest", id, "{}", 0)
		}
	}
}

// purge deletes rows and any files no longer referenced.
func (s *Server) purge(ctx context.Context, ids []int64) error {
	refs, err := s.st.Purge(ctx, ids)
	if err != nil {
		return err
	}
	for _, r := range refs {
		os.Remove(s.origPath(r.SHA, r.Ext))
		os.RemoveAll(s.layout(r.SHA).Dir)
	}
	s.emb.remove(ids)
	s.broker.Publish("purged", map[string]any{"ids": ids})
	return nil
}
