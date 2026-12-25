// Package auth provides account routes and persistent bearer sessions.
package auth

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf16"

	"golang.org/x/crypto/bcrypt"
)

type Service struct {
	db *sql.DB
}

func New(db *sql.DB) *Service { return &Service{db: db} }

func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/register", s.register)
	mux.HandleFunc("POST /api/auth/login", s.login("web"))
	mux.HandleFunc("POST /api/cli/login", s.login("cli"))
	mux.HandleFunc("GET /api/auth/me", s.Require(me))
	mux.HandleFunc("POST /api/auth/logout", s.Require(s.logout))
	mux.HandleFunc("POST /api/auth/change-password", s.Require(s.changePassword))
}

type user struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func respond(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func message(w http.ResponseWriter, status int, text string) {
	respond(w, status, map[string]string{"message": text})
}

func serverError(w http.ResponseWriter) { message(w, 500, "服务器内部错误") }

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 100<<10))
	if err == nil {
		err = json.Unmarshal(body, dst)
	}
	if err == nil {
		return true
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		message(w, 413, "请求内容无效")
	} else if _, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		message(w, 400, "请填写所有字段")
	} else {
		message(w, 400, "请求内容无效")
	}
	return false
}

// The original web API measures input lengths in JavaScript UTF-16 units.
func jsLength(value string) int {
	n := 0
	for _, r := range value {
		n += utf16.RuneLen(r)
	}
	return n
}

func hashPassword(w http.ResponseWriter, password string) string {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if errors.Is(err, bcrypt.ErrPasswordTooLong) {
		message(w, 400, "密码不能超过72字节")
	} else if err != nil {
		serverError(w)
	}
	return string(hash)
}

var emailPattern = regexp.MustCompile(`^[^\s\p{Z}\x0b\x{FEFF}@]+@[^\s\p{Z}\x0b\x{FEFF}@]+\.[^\s\p{Z}\x0b\x{FEFF}@]+$`)

func (s *Service) register(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	switch {
	case input.Email == "" || input.Password == "" || strings.TrimSpace(input.Name) == "":
		message(w, 400, "请填写所有字段")
		return
	case !emailPattern.MatchString(input.Email):
		message(w, 400, "邮箱格式不正确")
		return
	case jsLength(input.Name) > 50:
		message(w, 400, "姓名不能超过50个字符")
		return
	case jsLength(input.Password) < 6:
		message(w, 400, "密码长度至少6位")
		return
	}
	hash := hashPassword(w, input.Password)
	if hash == "" {
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		serverError(w)
		return
	}
	defer tx.Rollback()
	u := user{Name: input.Name, Email: input.Email}
	err = tx.QueryRowContext(ctx, `INSERT INTO users (email, password, name) VALUES (?, ?, ?)
		ON CONFLICT(email) DO NOTHING RETURNING id`, u.Email, hash, u.Name).Scan(&u.ID)
	if errors.Is(err, sql.ErrNoRows) {
		message(w, 400, "邮箱已被注册")
		return
	}
	if err != nil {
		serverError(w)
		return
	}
	session, err := issueSession(ctx, tx, u, hash, "web")
	if err != nil || tx.Commit() != nil {
		serverError(w)
		return
	}
	respond(w, 200, session)
}

func (s *Service) login(client string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if !readJSON(w, r, &input) {
			return
		}
		if input.Email == "" || input.Password == "" {
			message(w, 400, "请填写所有字段")
			return
		}
		ctx := r.Context()
		var u user
		var hash string
		err := s.db.QueryRowContext(ctx, `SELECT id, email, name, password FROM users WHERE email = ?`,
			input.Email).Scan(&u.ID, &u.Email, &u.Name, &hash)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			serverError(w)
			return
		}
		if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password)) != nil {
			message(w, 400, "邮箱或密码错误")
			return
		}
		session, err := issueSession(ctx, s.db, u, hash, client)
		if errors.Is(err, sql.ErrNoRows) {
			message(w, 400, "邮箱或密码错误")
			return
		}
		if err != nil {
			serverError(w)
			return
		}
		// Bound housekeeping per login. Authentication never depends on cleanup.
		_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash IN
			(SELECT token_hash FROM sessions WHERE expires_at <= unixepoch() LIMIT 100)`)
		respond(w, 200, session)
	}
}

func (s *Service) changePassword(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Current string `json:"currentPassword"`
		New     string `json:"newPassword"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if input.Current == "" || input.New == "" {
		message(w, 400, "请填写所有字段")
		return
	}
	if jsLength(input.New) < 6 {
		message(w, 400, "新密码长度至少6位")
		return
	}
	ctx := r.Context()
	current := principalFrom(r)
	var oldHash string
	err := s.db.QueryRowContext(ctx, `SELECT password FROM users WHERE id = ?`, current.User.ID).Scan(&oldHash)
	if errors.Is(err, sql.ErrNoRows) {
		message(w, 401, "用户不存在")
		return
	}
	if err != nil {
		serverError(w)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(oldHash), []byte(input.Current)) != nil {
		message(w, 400, "当前密码错误")
		return
	}
	newHash := hashPassword(w, input.New)
	if newHash == "" {
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		serverError(w)
		return
	}
	defer tx.Rollback()
	// Recheck both credentials after bcrypt, without holding a connection during it.
	var id int64
	err = tx.QueryRowContext(ctx, `UPDATE users SET password = ? WHERE id = ? AND password = ?
		AND EXISTS (SELECT 1 FROM sessions WHERE token_hash = ? AND user_id = users.id AND expires_at > unixepoch())
		RETURNING id`, newHash, current.User.ID, oldHash, current.Hash[:]).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		message(w, 409, "密码已变更，请重试")
		return
	}
	if err != nil {
		serverError(w)
		return
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, id); err != nil || tx.Commit() != nil {
		serverError(w)
		return
	}
	message(w, 200, "密码修改成功")
}
