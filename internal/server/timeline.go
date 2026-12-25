package server

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/QuiserDev/web-clipboard/internal/auth"
	"github.com/QuiserDev/web-clipboard/internal/protocol"
)

var filter = map[string]string{"": "", "text": " AND kind='text'", "image": " AND kind='image'", "file": " AND kind IN ('file','image')"}

func (s service) timeline(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 10
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 {
			fail(w, 400, "数量必须是正整数")
			return
		}
		limit = n
	}
	s.selectItems(w, r, q.Get("kind"), limit, nil)
}

func (s service) resolve(w http.ResponseWriter, r *http.Request) {
	var sel protocol.Selection
	if !decode(w, r, &sel) {
		return
	}
	if len(sel.Positions) == 0 || slices.Min(sel.Positions) < 1 {
		fail(w, 400, "序号必须是正整数")
		return
	}
	s.selectItems(w, r, sel.Kind, slices.Max(sel.Positions), sel.Positions)
}

// One SELECT gives the whole batch a single SQLite snapshot. An absent position
// has id zero, not a substitute item. Retrieve bodies separately by immutable id.
func (s service) selectItems(w http.ResponseWriter, r *http.Request, kind string, limit int, positions []int) {
	where, ok := filter[kind]
	if !ok {
		fail(w, 400, "类型无效")
		return
	}
	projection := "substr(content,1,80)"
	wanted := map[int][]int{}
	items := make([]protocol.Item, len(positions))
	if positions != nil {
		projection = "''"
		for i, p := range positions {
			wanted[p] = append(wanted[p], i)
		}
	}
	cols := strings.Replace(fields, "content", projection, 1)
	rows, err := s.db.QueryContext(r.Context(), `SELECT `+cols+` FROM items WHERE user_id=?`+where+order, auth.UserID(r), limit)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	for n := 1; rows.Next(); n++ {
		if positions != nil && len(wanted[n]) == 0 {
			continue
		}
		i, err := scan(rows)
		if err != nil {
			internal(w, err)
			return
		}
		if positions == nil {
			items = append(items, i)
		} else {
			for _, index := range wanted[n] {
				items[index] = i
			}
		}
	}
	if err := rows.Err(); err != nil {
		internal(w, err)
		return
	}
	reply(w, 200, protocol.Items{Items: items})
}
