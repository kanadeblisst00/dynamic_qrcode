package main

import (
	"slices"
	"strconv"
)

func (q *request) inspectUser() {
	q.admin()
	q.need("users:read")
	uid, err := strconv.Atoi(q.r.PathValue("id"))
	require(err == nil && uid > 0, "成员编号无效")
	var target User
	if !target.read(q.row(selectUsers+"WHERE u.id=$1", uid)) {
		fail(404, "成员不存在")
	}
	var teamName string
	check(q.row("SELECT name FROM teams WHERE id=$1", target.Team).Scan(&teamName))
	var assetCount int
	check(q.row("SELECT count(*) FROM assets a WHERE a.owner=$1 AND NOT EXISTS(SELECT 1 FROM retired_assets r WHERE r.asset_id=a.id)", uid).Scan(&assetCount))

	readKinds := q.allowedKinds("read")
	statsKinds := q.allowedKinds("stats")

	projects := []*Project{}
	visits := []VisitLog{}
	if len(readKinds) > 0 {
		func() {
			stmt := projectSelect + "WHERE owner=$1 AND kind=ANY($2::text[]) ORDER BY updated DESC,seq DESC"
			if q.apiKey {
				stmt += " FOR KEY SHARE"
			}
			rows := q.rows(stmt, uid, readKinds)
			defer rows.Close()
			for rows.Next() {
				p := q.readProject(rows)
				projects = append(projects, &p)
			}
			check(rows.Err())
		}()
		q.summaries(projects...)

		visits = q.scanVisitLogs(visitLogCols+`FROM hits h JOIN projects p ON p.slug=h.slug JOIN users u ON u.id=p.owner
		WHERE p.owner=$1 AND p.kind=ANY($2::text[]) ORDER BY h.at DESC, h.id DESC LIMIT 50`, uid, readKinds)
	}

	stats := q.buildStats(uid, false, statsKinds, 30, false)

	q.send(object{
		"User":     target,
		"TeamName": teamName,
		"Assets":   assetCount,
		"Projects": projects,
		"Stats":    stats,
		"Visits":   visits,
	})
}

func (q *request) adminBatchDeleteProjects() {
	q.admin()
	q.need("users:delete")
	var in struct{ Slugs []string }
	decode(q.r, &in)
	slugs := parseUniqueStrings(in.Slugs, 100, "短码不能为空", "请选择 1 至 100 个项目")
	var foundKinds []string
	func() {
		rs := q.rows("SELECT slug,kind FROM projects WHERE slug=ANY($1::text[]) FOR NO KEY UPDATE", slugs)
		defer rs.Close()
		for rs.Next() {
			var slug, kind string
			check(rs.Scan(&slug, &kind))
			foundKinds = append(foundKinds, kind)
		}
		check(rs.Err())
	}()
	require(len(foundKinds) == len(slugs), "部分项目不存在")
	for _, kind := range foundKinds {
		if slices.Contains(kinds, kind) {
			q.need(kind + ":delete")
		}
	}
	var merged int
	check(q.row("SELECT count(*) FROM projects WHERE data->>'Merge'=ANY($1::text[]) AND NOT (slug=ANY($1::text[]))", slugs).Scan(&merged))
	require(merged == 0, "请先解除其他群活码对所选项目的并流")
	res := q.exec("DELETE FROM projects WHERE slug=ANY($1::text[])", slugs)
	n, _ := res.RowsAffected()
	q.auditTarget = strconv.FormatInt(n, 10) + " projects"
	q.send(object{"Deleted": n})
}
