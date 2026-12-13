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

const stockPageSize = 100

func (q *request) stockPage(p Project) {
	after := 0
	if raw := q.r.URL.Query().Get("after"); raw != "" {
		n, err := strconv.Atoi(raw)
		require(err == nil && n >= 0, "库存游标无效")
		after = n
	}
	items := q.stock(p, after, stockPageSize+1)
	next := 0
	if len(items) > stockPageSize {
		items = items[:stockPageSize]
		next = items[len(items)-1].ID
	}
	var remaining int
	check(q.row("SELECT count(*) FROM stock WHERE slug=$1 AND claimant IS NULL", p.Slug).Scan(&remaining))
	q.send(object{"Stock": items, "Remaining": remaining, "Next": next, "Title": p.Title})
}

func (q *request) stock(p Project, after, limit int) []Code {
	items := []Code{}
	rs := q.rows("SELECT id,value,coalesce(claimant,''),coalesce(claimed,0) FROM stock WHERE slug=$1 AND id>$2 ORDER BY id LIMIT NULLIF($3::bigint,0)", p.Slug, after, limit)
	for rs.Next() {
		var c Code
		check(rs.Scan(&c.ID, &c.Value, &c.Claimant, &c.Claimed))
		items = append(items, c)
	}
	check(rs.Err())
	return items
}
func (q *request) changeStock(p Project) {
	switch q.r.PathValue("op") {
	case "import":
		var in struct{ CSV string }
		decode(q.r, &in)
		r := csv.NewReader(strings.NewReader(strings.TrimPrefix(in.CSV, "\ufeff")))
		r.FieldsPerRecord = -1
		var values []string
		for {
			row, err := r.Read()
			if err == io.EOF {
				break
			}
			require(err == nil && len(row) > 0, "CSV 文件格式错误")
			v := strings.TrimSpace(row[0])
			require(len(v) > 0 && len(v) <= 512, "每行第一列需要有效卡密")
			values = append(values, v)
		}
		res := q.exec(`INSERT INTO stock(slug,value)
			SELECT $1,code FROM unnest($2::text[]) WITH ORDINALITY AS input(code,pos)
			ORDER BY pos ON CONFLICT(slug,value) DO NOTHING`, p.Slug, values)
		count, err := res.RowsAffected()
		check(err)
		require(count > 0, "没有新卡密，请检查内容或重复项")
	case "edit-code":
		var in struct {
			ID    int
			Value string
		}
		decode(q.r, &in)
		value := strings.TrimSpace(in.Value)
		require(value != "" && len(value) <= 512, "卡密长度无效")
		r := q.exec("UPDATE stock SET value=$1 WHERE slug=$2 AND id=$3 AND claimant IS NULL", value, p.Slug, in.ID)
		n, _ := r.RowsAffected()
		require(n == 1, "卡密重复或已被领取")
	case "discard":
		var in struct{ ID int }
		decode(q.r, &in)
		require(in.ID > 0, "请指定卡密")
		res := q.exec("DELETE FROM stock WHERE slug=$1 AND id=$2 AND claimant IS NULL", p.Slug, in.ID)
		n, err := res.RowsAffected()
		check(err)
		if n != 1 {
			fail(409, "卡密已领取或不存在，请刷新库存")
		}
	case "clear-stock":
		decode(q.r, &struct{}{})
		q.exec("DELETE FROM stock WHERE slug=$1 AND claimant IS NULL", p.Slug)
	}
}
func (q *request) claim() {
	q.login()
	q.need("stock:claim")
	q.allocateCode("user:"+strconv.Itoa(q.user.ID), q.user.Name)
}
func (q *request) allocateCode(identity, user string) {
	p := q.lockProject(q.r.PathValue("slug"))
	device, client := source(q.r.UserAgent())
	require(p.Kind == "codes" && q.restriction(p, device, client), "此项目无法领取")

	if slices.Contains(p.Blocked, user) {
		fail(403, "此用户不能领取")
	}
	var prev int64
	var value string
	if found(q.row("SELECT claimed,value FROM stock WHERE slug=$1 AND identity=$2 ORDER BY claimed DESC,id DESC LIMIT 1", p.Slug, identity).Scan(&prev, &value)) {
		if !p.Repeat || prev+int64(p.Interval) > q.unix() {
			q.send(object{"Value": value, "Existing": true})
			return
		}
	}
	if !found(q.row(`UPDATE stock SET identity=$1,claimant=$2,claimed=$3 WHERE id=(SELECT id FROM stock WHERE slug=$4 AND claimant IS NULL ORDER BY id LIMIT 1 FOR UPDATE) RETURNING value`, identity, user, q.unix(), p.Slug).Scan(&value)) {
		fail(409, "卡密已领完")
	}
	q.send(object{"Value": value})
}
