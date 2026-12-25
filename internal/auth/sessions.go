package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
)

type sessionResponse struct {
	Token     string    `json:"token"`
	User      user      `json:"user"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type queryRower interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func issueSession(ctx context.Context, db queryRower, u user, passwordHash, client string) (sessionResponse, error) {
	lifetime := 24 * time.Hour
	if client == "cli" {
		lifetime *= 30
	}
	var random [32]byte
	rand.Read(random[:])
	token := base64.RawURLEncoding.EncodeToString(random[:])
	digest := sha256.Sum256([]byte(token))
	now := time.Now().UTC().Truncate(time.Second)
	expires := now.Add(lifetime)
	// SQLite serializes writes. If a password change wins the race with login,
	// this INSERT no longer matches; otherwise that change deletes this session.
	err := db.QueryRowContext(ctx, `INSERT INTO sessions (token_hash, user_id, client_type, created_at, expires_at)
		SELECT ?, id, ?, ?, ? FROM users WHERE id = ? AND password = ? RETURNING user_id`,
		digest[:], client, now.Unix(), expires.Unix(), u.ID, passwordHash).Scan(&u.ID)
	if err != nil {
		return sessionResponse{}, err
	}
	return sessionResponse{Token: token, User: u, ExpiresAt: expires}, nil
}

type principal struct {
	User user
	Hash [sha256.Size]byte
}

type principalKey struct{}

func principalFrom(r *http.Request) principal {
	p, _ := r.Context().Value(principalKey{}).(principal)
	return p
}

// UserID returns the authenticated account ID inside a Require handler.
func UserID(r *http.Request) int64 { return principalFrom(r).User.ID }

func (s *Service) Require(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsFunc(token, unicode.IsSpace) {
			message(w, 401, "访问令牌缺失")
			return
		}
		p := principal{Hash: sha256.Sum256([]byte(token))}
		err := s.db.QueryRowContext(r.Context(), `SELECT u.id, u.name, u.email FROM sessions s
			JOIN users u ON u.id = s.user_id WHERE s.token_hash = ? AND s.expires_at > unixepoch()`,
			p.Hash[:]).Scan(&p.User.ID, &p.User.Name, &p.User.Email)
		if errors.Is(err, sql.ErrNoRows) {
			message(w, 403, "令牌无效")
			return
		}
		if err != nil {
			serverError(w)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
	}
}

func me(w http.ResponseWriter, r *http.Request) {
	respond(w, 200, map[string]user{"user": principalFrom(r).User})
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_hash = ? AND user_id = ?`,
		p.Hash[:], p.User.ID); err != nil {
		serverError(w)
		return
	}
	message(w, 200, "退出登录成功")
}
