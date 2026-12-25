package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"

	"github.com/QuiserDev/web-clipboard/internal/auth"
	"github.com/QuiserDev/web-clipboard/internal/protocol"
)

// New ids follow all legacy ids; old web links remain scoped by kind.
const fields = `COALESCE(legacy_id,id),kind,created_at,COALESCE(content,''),COALESCE(filename,''),COALESCE(original_name,''),COALESCE(size,0),COALESCE(mime_type,'')`
const nowSQL = `strftime('%Y-%m-%dT%H:%M:%fZ','now')`
const order = ` ORDER BY created_at DESC,id DESC LIMIT ?`

func scan(row interface{ Scan(...any) error }) (protocol.Item, error) {
	var i protocol.Item
	err := row.Scan(&i.ID, &i.Kind, &i.CreatedAt, &i.Content, &i.Filename, &i.OriginalName, &i.Size, &i.MimeType)
	if i.Filename != "" {
		i.URL = "/uploads/" + url.PathEscape(i.Filename)
	}
	return i, err
}

func (s service) list(w http.ResponseWriter, r *http.Request) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit < 1 {
		limit = -1
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT `+fields+` FROM items WHERE user_id=? AND kind=?`+order, auth.UserID(r), r.PathValue("kind"), limit)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	items := []protocol.Item{}
	for rows.Next() {
		i, err := scan(rows)
		if err != nil {
			internal(w, err)
			return
		}
		items = append(items, i)
	}
	if err := rows.Err(); err != nil {
		internal(w, err)
		return
	}
	reply(w, 200, protocol.Items{Items: items})
}

func (s service) text(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Content string `json:"content"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := protocol.ValidateText(in.Content); err != nil {
		fail(w, 400, err.Error())
		return
	}
	i, err := scan(s.db.QueryRowContext(r.Context(), `INSERT INTO items(user_id,kind,content,created_at) VALUES(?,'text',?,`+nowSQL+`) RETURNING `+fields, auth.UserID(r), in.Content))
	if err != nil {
		internal(w, err)
		return
	}
	reply(w, 200, map[string]protocol.Item{"item": i})
}

func (s service) delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		var in struct {
			ID json.Number `json:"id"`
		}
		if !decode(w, r, &in) {
			return
		}
		id = in.ID.String()
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n < 1 {
		fail(w, 400, "无效的项目ID")
		return
	}
	var name string
	err = s.db.QueryRowContext(r.Context(), `DELETE FROM items WHERE user_id=? AND kind=? AND COALESCE(legacy_id,id)=? RETURNING COALESCE(filename,'')`, auth.UserID(r), r.PathValue("kind"), n).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "项目不存在或无权删除")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	if safeName(name) {
		if err := os.Remove(filepath.Join(s.uploads, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("文件清理失败: %v", err)
		}
	}
	reply(w, 200, map[string]bool{"success": true})
}

func (s service) readText(w http.ResponseWriter, r *http.Request) {
	var text string
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		fail(w, 400, "无效的项目ID")
		return
	}
	err = s.db.QueryRowContext(r.Context(), `SELECT content FROM items WHERE user_id=? AND kind='text' AND COALESCE(legacy_id,id)=?`, auth.UserID(r), id).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "文字不存在")
		return
	}
	if err != nil {
		internal(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, text)
}
