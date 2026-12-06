package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"gallery/internal/store"
)

const cookieName = "gsid"
const sessionTTL = 30 * 24 * 3600

type ctxKey int

const userKey ctxKey = 1

func userFrom(r *http.Request) *store.User {
	u, _ := r.Context().Value(userKey).(*store.User)
	return u
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func newToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// authenticate resolves the session cookie.
func (s *Server) authenticate(r *http.Request) *store.User {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	u, err := s.st.SessionUser(r.Context(), hashToken(c.Value))
	if err != nil {
		return nil
	}
	return u
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := s.authenticate(r)
		if u == nil {
			writeJSON(w, 401, map[string]any{"error": "unauthorized"})
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey, u)))
	})
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := userFrom(r); u == nil || !u.IsAdmin {
			writeJSON(w, 403, map[string]any{"error": "admin only"})
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// sameOrigin blocks cross-site state-changing requests (defence in depth on top of SameSite=Lax).
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
			if o := r.Header.Get("Origin"); o != "" {
				u := strings.TrimPrefix(strings.TrimPrefix(o, "https://"), "http://")
				if u != r.Host {
					writeJSON(w, 403, map[string]any{"error": "cross-origin request blocked"})
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ---- login throttling -------------------------------------------------------

type limiter struct {
	mu    sync.Mutex
	fails map[string][]time.Time
}

func newLimiter() *limiter { return &limiter{fails: map[string][]time.Time{}} }

func (l *limiter) blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := time.Now().Add(-15 * time.Minute)
	var keep []time.Time
	for _, t := range l.fails[key] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	l.fails[key] = keep
	return len(keep) >= 8
}

func (l *limiter) fail(key string) {
	l.mu.Lock()
	l.fails[key] = append(l.fails[key], time.Now())
	l.mu.Unlock()
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	delete(l.fails, key)
	l.mu.Unlock()
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = r.RemoteAddr
	}
	// X-Real-IP is only believed when it comes from a reverse proxy on this machine or private network;
	// from anyone else it is client-supplied and would let an attacker dodge the login throttle.
	if ip := net.ParseIP(h); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		if x := strings.TrimSpace(r.Header.Get("X-Real-IP")); x != "" {
			return x
		}
	}
	return h
}

// ---- handlers -------------------------------------------------------------

func (s *Server) hLogin(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Username, Password string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	key := clientIP(r) + "|" + strings.ToLower(in.Username)
	if s.limit.blocked(key) {
		return httpErr(429, "too many attempts, try again later")
	}
	u, err := s.st.UserByName(r.Context(), strings.TrimSpace(in.Username))
	// constant-ish time: always run bcrypt
	hash := "$2a$10$7EqJtq98hPqEX7fNZaFWoOhi5BQ0aV9BwT3qZ9kq1g6vO1sQy1mC6"
	if err == nil {
		hash = u.PassHash
	}
	ok := bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) == nil
	if err != nil || !ok {
		s.limit.fail(key)
		return httpErr(401, "invalid username or password")
	}
	s.limit.reset(key)
	return s.startSession(w, r, u)
}

// startSession stores a new session for u, sets the cookie and answers with the user.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, u *store.User) error {
	tok := newToken()
	if err := s.st.CreateSession(r.Context(), hashToken(tok), u.ID, sessionTTL); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true, Secure: s.cfg.SecureCookies,
		SameSite: http.SameSiteLaxMode, MaxAge: sessionTTL})
	writeJSON(w, 200, map[string]any{"user": u})
	return nil
}

func (s *Server) hLogout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(cookieName); err == nil {
		s.st.DeleteSession(r.Context(), hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) hMe(w http.ResponseWriter, r *http.Request) error {
	u := s.authenticate(r)
	if u == nil {
		return httpErr(401, "unauthorized")
	}
	writeJSON(w, 200, map[string]any{"user": u, "ai": s.ai.Enabled()})
	return nil
}

func (s *Server) hChangePassword(w http.ResponseWriter, r *http.Request) error {
	u := userFrom(r)
	var in struct{ Current, New string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	full, err := s.st.UserByID(r.Context(), u.ID)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(full.PassHash), []byte(in.Current)) != nil {
		return httpErr(403, "current password is incorrect")
	}
	if len(in.New) < 8 {
		return httpErr(400, "new password must be at least 8 characters")
	}
	h, _ := bcrypt.GenerateFromPassword([]byte(in.New), 12)
	if err := s.st.SetPassword(r.Context(), u.ID, string(h)); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

func (s *Server) hListUsers(w http.ResponseWriter, r *http.Request) error {
	us, err := s.st.ListUsers(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"users": us})
	return nil
}

func (s *Server) hCreateUser(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username, Password string
		IsAdmin            bool `json:"is_admin"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Username = strings.TrimSpace(in.Username)
	if in.Username == "" || len(in.Username) > 64 || len(in.Password) < 8 {
		return httpErr(400, "username required and password must be at least 8 characters")
	}
	h, _ := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
	id, err := s.st.CreateUser(r.Context(), in.Username, string(h), in.IsAdmin)
	if err != nil {
		return httpErr(409, "username already exists")
	}
	writeJSON(w, 201, map[string]any{"id": id})
	return nil
}

func (s *Server) hDeleteUser(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if id == userFrom(r).ID {
		return httpErr(400, "you cannot delete yourself")
	}
	if err := s.st.DeleteUser(r.Context(), id); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"ok": true})
	return nil
}

// bootstrapAdmin creates the first user only when the operator supplied GALLERY_ADMIN_PASS (unattended installs, tests).
// Otherwise the library starts with no users and the web UI asks for the first account (see hSetup).
func (s *Server) bootstrapAdmin(ctx context.Context) error {
	n, err := s.st.UserCount(ctx)
	if err != nil || n > 0 {
		return err
	}
	if s.cfg.AdminPass == "" {
		logf("No users yet: open the web UI to create the first account.")
		return nil
	}
	h, err := bcrypt.GenerateFromPassword([]byte(s.cfg.AdminPass), 12)
	if err != nil {
		return err
	}
	if _, err := s.st.CreateUser(ctx, s.cfg.AdminUser, string(h), true); err != nil {
		return err
	}
	logf("Created admin user %q from GALLERY_ADMIN_PASS", s.cfg.AdminUser)
	return nil
}

// hSetupStatus tells the browser whether the first-run "create your account" screen is needed.
func (s *Server) hSetupStatus(w http.ResponseWriter, r *http.Request) error {
	n, err := s.st.UserCount(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"needed": n == 0})
	return nil
}

// hSetup creates the first (admin) account and signs it in. It works only while the library has no users.
func (s *Server) hSetup(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Username, Password string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Username = strings.TrimSpace(in.Username)
	if in.Username == "" || len(in.Username) > 64 {
		return httpErr(400, "choose a username (up to 64 characters)")
	}
	if len(in.Password) < 8 {
		return httpErr(400, "the password must be at least 8 characters")
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	n, err := s.st.UserCount(r.Context())
	if err != nil {
		return err
	}
	if n > 0 {
		return httpErr(409, "setup is already done, sign in instead")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
	if err != nil {
		return err
	}
	id, err := s.st.CreateUser(r.Context(), in.Username, string(h), true)
	if err != nil {
		return err
	}
	u, err := s.st.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	logf("Created the first account %q through the web UI", u.Username)
	return s.startSession(w, r, u)
}
