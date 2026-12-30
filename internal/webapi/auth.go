package webapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"SigxorOperations/internal/storage"
)

const (
	adminCtxKey   ctxKey = 1
	appCtxKey     ctxKey = 2
	apiKeyCtxKey  ctxKey = 3
	hostCtxKey    ctxKey = 4
	sessionCookie        = "sxo_token"
)

type ctxKey int

type claims struct {
	AdminID  uint   `json:"aid"`
	Username string `json:"usr"`
	jwt.RegisteredClaims
}

type tokenManager struct {
	secret []byte
	ttl    time.Duration
}

func newTokenManager(secret string, ttl time.Duration) *tokenManager {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &tokenManager{secret: []byte(secret), ttl: ttl}
}

func (t *tokenManager) issue(adminID uint, username string) (string, error) {
	now := time.Now()
	c := claims{
		AdminID:  adminID,
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(t.ttl)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(t.secret)
}

func (t *tokenManager) parse(raw string) (*claims, error) {
	c := &claims{}
	_, err := jwt.ParseWithClaims(raw, c, func(tok *jwt.Token) (any, error) {
		return t.secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil {
		return nil, err
	}
	if c.AdminID == 0 {
		return nil, errors.New("invalid claims")
	}
	return c, nil
}

// --- login ---

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	ip := clientIP(r)
	if locked, retry := s.loginGuard.check(req.Username, ip); locked {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		writeError(w, http.StatusTooManyRequests,
			"失败次数过多，账号已锁定 "+strconv.Itoa(retry)+" 秒")
		return
	}
	u, err := s.cfg.Users.Authenticate(req.Username, req.Password)
	if err != nil {
		s.loginGuard.recordFailure(req.Username, ip)
		writeError(w, http.StatusUnauthorized, "用户名或密码错误")
		return
	}
	s.loginGuard.reset(req.Username, ip)
	tok, err := s.tokens.issue(u.ID, u.Username)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法生成会话")
		return
	}
	s.setSessionCookie(w, r, tok)
	writeJSON(w, http.StatusOK, map[string]any{
		"token": tok,
		"user":  adminJSON(u),
	})
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, tok string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   r.TLS != nil,
		MaxAge:   int(s.tokens.ttl.Seconds()),
	})
}

type desktopLoginRequest struct {
	Secret string `json:"secret"`
}

// desktopLogin issues an admin session for the desktop WebView without a
// password form. The caller must present the per-launch secret embedded in the
// desktop splash page, so other local callers and the agent SSH tunnel cannot
// open a session through this endpoint.
func (s *Server) desktopLogin(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.Desktop || s.cfg.DesktopSecret == "" {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	var req desktopLoginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.Secret), []byte(s.cfg.DesktopSecret)) != 1 {
		writeError(w, http.StatusUnauthorized, "桌面会话校验失败")
		return
	}
	u, err := s.cfg.Users.FirstActive()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "未找到管理员账号")
		return
	}
	tok, err := s.tokens.issue(u.ID, u.Username)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "无法生成会话")
		return
	}
	s.setSessionCookie(w, r, tok)
	writeJSON(w, http.StatusOK, map[string]any{
		"token": tok,
		"user":  adminJSON(u),
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, adminJSON(currentAdmin(r)))
}

type updateMeRequest struct {
	DisplayName     *string `json:"displayName"`
	CurrentPassword string  `json:"currentPassword"`
	NewPassword     string  `json:"newPassword"`
}

func (s *Server) updateMe(w http.ResponseWriter, r *http.Request) {
	u := currentAdmin(r)
	var req updateMeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体格式错误")
		return
	}
	if req.NewPassword != "" {
		if len(req.NewPassword) < 8 {
			writeError(w, http.StatusBadRequest, "新密码至少 8 位")
			return
		}
		if err := s.cfg.Users.VerifyPassword(u.ID, req.CurrentPassword); err != nil {
			writeError(w, http.StatusBadRequest, "当前密码错误")
			return
		}
		if err := s.cfg.Users.SetPassword(u.ID, req.NewPassword); err != nil {
			writeError(w, statusFor(err), "修改密码失败")
			return
		}
	}
	if req.DisplayName != nil {
		if err := s.cfg.Users.UpdateProfile(u.ID, *req.DisplayName); err != nil {
			writeError(w, http.StatusInternalServerError, "保存资料失败")
			return
		}
	}
	if fresh, err := s.cfg.Users.GetByID(u.ID); err == nil {
		writeJSON(w, http.StatusOK, adminJSON(fresh))
		return
	}
	writeJSON(w, http.StatusOK, adminJSON(u))
}

func adminJSON(u *storage.AdminUser) map[string]any {
	return map[string]any{
		"id":          u.ID,
		"username":    u.Username,
		"displayName": u.DisplayName,
		"lastLoginAt": u.LastLoginAt,
	}
}

// --- auth middleware ---

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := s.adminFromBearer(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), adminCtxKey, u)))
	}
}

// requireAuthOrCookie is used for browser-initiated requests that cannot set
// an Authorization header: download links and the WebSocket SSH terminal.
// Mutating endpoints stay Bearer-only to avoid CSRF.
func (s *Server) requireAuthOrCookie(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := s.adminFromBearer(r)
		if err != nil {
			if c, cerr := r.Cookie(sessionCookie); cerr == nil {
				u, err = s.adminFromToken(c.Value)
			}
		}
		if err != nil {
			writeError(w, http.StatusUnauthorized, "未登录或会话已过期")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), adminCtxKey, u)))
	}
}

func (s *Server) adminFromBearer(r *http.Request) (*storage.AdminUser, error) {
	auth := r.Header.Get("Authorization")
	if len(auth) < 8 || auth[:7] != "Bearer " {
		return nil, errors.New("missing bearer token")
	}
	return s.adminFromToken(auth[7:])
}

func (s *Server) adminFromToken(raw string) (*storage.AdminUser, error) {
	c, err := s.tokens.parse(raw)
	if err != nil {
		return nil, err
	}
	return s.cfg.Users.GetByID(c.AdminID)
}

func currentAdmin(r *http.Request) *storage.AdminUser {
	u, _ := r.Context().Value(adminCtxKey).(*storage.AdminUser)
	return u
}

func (s *Server) requireAPIKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := r.Header.Get("X-API-Key")
		if raw == "" {
			raw = r.URL.Query().Get("api_key")
		}
		if raw == "" {
			writeError(w, http.StatusUnauthorized, "缺少 X-API-Key")
			return
		}
		app, key, err := s.cfg.Keys.Authenticate(raw)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "API Key 无效或已吊销")
			return
		}
		ctx := context.WithValue(r.Context(), appCtxKey, app)
		ctx = context.WithValue(ctx, apiKeyCtxKey, key)
		next(w, r.WithContext(ctx))
	}
}

func currentApp(r *http.Request) *storage.App {
	a, _ := r.Context().Value(appCtxKey).(*storage.App)
	return a
}
