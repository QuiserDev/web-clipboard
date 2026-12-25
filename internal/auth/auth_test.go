package auth

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuiserDev/web-clipboard/internal/storage"
)

const (
	registerBody = `{"email":"a@example.test","password":"password","name":" 测试 "}`
	loginBody    = `{"email":"a@example.test","password":"password","clientType":"cli","expiresIn":99999999}`
	changeBody   = `{"currentPassword":"password","newPassword":"changed"}`
)

func setup(t *testing.T, dir string) (*sql.DB, *http.ServeMux) {
	t.Helper()
	db, err := storage.Open(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := New(db)
	mux := http.NewServeMux()
	s.Register(mux)
	mux.HandleFunc("GET /protected", s.Require(func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, user{ID: UserID(r)})
	}))
	return db, mux
}

func request(t *testing.T, mux http.Handler, path, body, token string, status int, dst any) {
	t.Helper()
	method := http.MethodPost
	if path == "/api/auth/me" || path == "/protected" {
		method = http.MethodGet
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "bEaReR "+token)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != status || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("%s: got %d %s, want %d JSON", path, w.Code, w.Header().Get("Content-Type"), status)
	}
	dec := json.NewDecoder(w.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func expectMessage(t *testing.T, mux http.Handler, path, body, token string, status int, want string) {
	t.Helper()
	var result struct{ Message string }
	request(t, mux, path, body, token, status, &result)
	if result.Message != want {
		t.Fatalf("%s: got %q, want %q", path, result.Message, want)
	}
}

func signIn(t *testing.T, mux http.Handler, path, body string) sessionResponse {
	t.Helper()
	var result sessionResponse
	request(t, mux, path, body, "", 200, &result)
	if result.Token == "" || result.User.ID == 0 || result.User.Name == "" || result.User.Email == "" || !result.ExpiresAt.After(time.Now()) {
		t.Fatalf("%s: incomplete or expired login response", path)
	}
	return result
}

func TestSessionPersistenceAndExpiry(t *testing.T) {
	dir := t.TempDir()
	db, mux := setup(t, dir)
	registered := signIn(t, mux, "/api/auth/register", registerBody)
	web := signIn(t, mux, "/api/auth/login", loginBody)
	cli := signIn(t, mux, "/api/cli/login", loginBody)
	if registered.Token == web.Token || web.Token == cli.Token || registered.User != web.User || web.User != cli.User || web.User.Name != " 测试 " {
		t.Fatal("expected distinct sessions for the original account")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, mux = setup(t, dir)
	for _, test := range []struct {
		session sessionResponse
		client  string
		days    int64
	}{{registered, "web", 1}, {web, "web", 1}, {cli, "cli", 30}} {
		var me struct{ User user }
		request(t, mux, "/api/auth/me", "", test.session.Token, 200, &me)
		var protected user
		request(t, mux, "/protected", "", test.session.Token, 200, &protected)
		if me.User != registered.User || protected.ID != registered.User.ID {
			t.Fatal("wrong account after restart")
		}
		digest := sha256.Sum256([]byte(test.session.Token))
		var client string
		var created, expires int64
		if err := db.QueryRow(`SELECT client_type, created_at, expires_at FROM sessions
			WHERE token_hash = ? AND user_id = ?`, digest[:], me.User.ID).Scan(&client, &created, &expires); err != nil {
			t.Fatal(err)
		}
		if client != test.client || expires-created != 86400*test.days || expires != test.session.ExpiresAt.Unix() || test.session.ExpiresAt.Location() != time.UTC {
			t.Fatalf("incorrect fixed lifetime for %s", test.client)
		}
	}
	expectMessage(t, mux, "/api/auth/logout", "", web.Token, 200, "退出登录成功")
	expectMessage(t, mux, "/api/auth/me", "", web.Token, 403, "令牌无效")
	request(t, mux, "/protected", "", cli.Token, 200, &user{})
	if _, err := db.Exec(`UPDATE sessions SET expires_at = unixepoch()`); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{registered.Token, cli.Token, "old.jwt.token"} {
		expectMessage(t, mux, "/api/auth/me", "", token, 403, "令牌无效")
	}
	expectMessage(t, mux, "/api/auth/me", "", "", 401, "访问令牌缺失")
	signIn(t, mux, "/api/auth/login", loginBody)
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM sessions`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected one live session after cleanup, got %d (%v)", count, err)
	}
}

func TestChangePasswordRevokesOnlyThisAccount(t *testing.T) {
	db, mux := setup(t, t.TempDir())
	web := signIn(t, mux, "/api/auth/register", registerBody)
	cli := signIn(t, mux, "/api/cli/login", loginBody)
	other := signIn(t, mux, "/api/auth/register", strings.Replace(registerBody, "a@", "b@", 1))
	// Deterministically interleave a login paused just after password validation
	// with a password change, without relying on scheduler or bcrypt timing.
	var oldHash string
	if err := db.QueryRow(`SELECT password FROM users WHERE id = ?`, web.User.ID).Scan(&oldHash); err != nil {
		t.Fatal(err)
	}
	expectMessage(t, mux, "/api/auth/change-password", changeBody, web.Token, 200, "密码修改成功")
	if _, err := issueSession(t.Context(), db, web.User, oldHash, "cli"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stale password check should not issue a session, got %v", err)
	}
	for _, token := range []string{web.Token, cli.Token} {
		expectMessage(t, mux, "/api/auth/me", "", token, 403, "令牌无效")
	}
	request(t, mux, "/protected", "", other.Token, 200, &user{})
	expectMessage(t, mux, "/api/auth/login", loginBody, "", 400, "邮箱或密码错误")
	signIn(t, mux, "/api/cli/login", `{"email":"a@example.test","password":"changed"}`)
}

func TestPasswordChangeRollsBackOnRevocationFailure(t *testing.T) {
	db, mux := setup(t, t.TempDir())
	web := signIn(t, mux, "/api/auth/register", registerBody)
	if _, err := db.Exec(`CREATE TRIGGER fail_revoke BEFORE DELETE ON sessions
		BEGIN SELECT RAISE(ABORT, 'forced failure'); END`); err != nil {
		t.Fatal(err)
	}
	expectMessage(t, mux, "/api/auth/change-password", changeBody, web.Token, 500, "服务器内部错误")
	request(t, mux, "/protected", "", web.Token, 200, &user{})
	signIn(t, mux, "/api/auth/login", loginBody)
}

func TestRegistrationRollsBackOnSessionFailure(t *testing.T) {
	db, mux := setup(t, t.TempDir())
	if _, err := db.Exec(`CREATE TRIGGER fail_session BEFORE INSERT ON sessions
		BEGIN SELECT RAISE(ABORT, 'forced failure'); END`); err != nil {
		t.Fatal(err)
	}
	expectMessage(t, mux, "/api/auth/register", registerBody, "", 500, "服务器内部错误")
	if _, err := db.Exec(`DROP TRIGGER fail_session`); err != nil {
		t.Fatal(err)
	}
	signIn(t, mux, "/api/auth/register", registerBody)
}

func TestLegacyBcryptJS(t *testing.T) {
	db, mux := setup(t, t.TempDir())
	// Fixed fixtures generated with the old server's bcryptjs, including a
	// password over bcrypt's 72-byte limit that the old server accepted.
	for _, test := range []struct{ email, password, hash string }{
		{"old@example.test", "迁移用户密码", "$2a$04$L1iJRXhXA75FUTTN.0S6XusOHal/mlcAD.Jpb5rS.k56WH8dpfiMi"},
		{"long@example.test", strings.Repeat("🔑", 20), "$2a$04$mg1iWBysNkBeVgmsqXwSJuMSQrC2hyAXdIU4JRgu02cCgMsq1YBTS"},
	} {
		if _, err := db.Exec(`INSERT INTO users(email, name, password) VALUES (?, '旧用户', ?)`, test.email, test.hash); err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(map[string]string{"email": test.email, "password": test.password})
		if err != nil {
			t.Fatal(err)
		}
		signIn(t, mux, "/api/auth/login", string(body))
	}
}

func TestValidation(t *testing.T) {
	_, mux := setup(t, t.TempDir())
	web := signIn(t, mux, "/api/auth/register", registerBody)
	for _, test := range []struct{ route, body, want string }{
		{"register", registerBody, "邮箱已被注册"},
		{"register", `{"email":true}`, "请填写所有字段"},
		{"register", strings.Replace(registerBody, "测试", "  ", 1), "请填写所有字段"},
		{"register", strings.Replace(registerBody, "测试", strings.Repeat("🔑", 25), 1), "姓名不能超过50个字符"},
		{"register", strings.Replace(registerBody, "a@", "a @", 1), "邮箱格式不正确"},
		{"register", strings.Replace(registerBody, `:"password"`, `:"12345"`, 1), "密码长度至少6位"},
		{"login", `{}`, "请填写所有字段"},
		{"login", `{} {}`, "请求内容无效"},
		{"login", strings.Replace(loginBody, "a@", "x@", 1), "邮箱或密码错误"},
		{"change-password", `{}`, "请填写所有字段"},
		{"change-password", strings.Replace(changeBody, "changed", "short", 1), "新密码长度至少6位"},
		{"change-password", strings.Replace(changeBody, "password", "wrong", 1), "当前密码错误"},
	} {
		expectMessage(t, mux, "/api/auth/"+test.route, test.body, web.Token, 400, test.want)
	}
}
