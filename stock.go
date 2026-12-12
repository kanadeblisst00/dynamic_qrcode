package main

import (
	"encoding/csv"
	"io"
	"slices"
	"strconv"
	"strings"
)

type Code struct {
	ID              int
	Value, Claimant string
	Claimed         int64
}

func (q *request) stock(p Project) []Code {
	items := []Code{}
	rs := q.rows("SELECT id,value,coalesce(claimant,''),coalesce(claimed,0) FROM stock WHERE slug=? ORDER BY id", p.Slug)
	for rs.Next() {
		var c Code
		check(rs.Scan(&c.ID, &c.Value, &c.Claimant, &c.Claimed))
		items = append(items, c)
	}
	check(rs.Err())
	return items
}
func (q *request) changeStock(p Project, data, value string, id int) {
	switch q.r.PathValue("op") {
	case "import":
		r := csv.NewReader(strings.NewReader(strings.TrimPrefix(data, "\ufeff")))
		r.FieldsPerRecord = -1
		count := 0
		for {
			row, err := r.Read()
			if err == io.EOF {
				break
			}
			require(err == nil && len(row) > 0, "CSV 文件格式错误")
			v := strings.TrimSpace(row[0])
			require(len(v) > 0 && len(v) <= 512, "每行第一列需要有效卡密")
			res := q.exec("INSERT OR IGNORE INTO stock(slug,value) VALUES(?,?)", p.Slug, v)
			n, _ := res.RowsAffected()
			count += int(n)
		}
		require(count > 0, "没有新卡密，请检查内容或重复项")
	case "edit-code":
		require(value != "" && len(value) <= 512, "卡密长度无效")
		r := q.exec("UPDATE OR IGNORE stock SET value=? WHERE slug=? AND id=? AND claimant IS NULL", value, p.Slug, id)
		n, _ := r.RowsAffected()
		require(n == 1, "卡密重复或已被领取")
	case "discard":
		q.exec("DELETE FROM stock WHERE slug=? AND id=? AND claimant IS NULL", p.Slug, id)
	case "clear-stock":
		q.exec("DELETE FROM stock WHERE slug=? AND claimant IS NULL", p.Slug)
	}
}
func (q *request) claim() {
	q.login(false)
	q.allocateCode("user:"+strconv.Itoa(q.user.ID), q.user.Name)
}
func (q *request) allocateCode(identity, user string) {
	p := q.load(q.r.PathValue("slug"))
	device, client := source(q.r.UserAgent())
	require(p.Kind == "codes" && q.restriction(p, device, client), "此项目无法领取")

	if slices.Contains(p.Blocked, user) {
		fail(403, "此用户不能领取")
	}
	var prev int64
	var value string
	if found(q.row("SELECT claimed,value FROM stock WHERE slug=? AND identity=? ORDER BY claimed DESC,id DESC LIMIT 1", p.Slug, identity).Scan(&prev, &value)) {
		if !p.Repeat || prev+int64(p.Interval) > q.unix() {
			q.send(object{"Value": value, "Existing": true})
			return
		}
	}
	if !found(q.row(`UPDATE stock SET identity=?,claimant=?,claimed=? WHERE id=(SELECT id FROM stock WHERE slug=? AND claimant IS NULL ORDER BY id LIMIT 1) RETURNING value`, identity, user, q.unix(), p.Slug).Scan(&value)) {
		fail(409, "卡密已领完")
	}
	q.send(object{"Value": value})
}
