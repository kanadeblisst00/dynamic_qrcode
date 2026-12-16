package main

import (
	"strconv"
	"strings"
	"time"
)

type StatItem struct {
	Name            string
	Count, Visitors int
}

type CityStat struct {
	Province, City  string
	Count, Visitors int
}

type TopProject struct {
	Slug, Title, Kind, OwnerName string
	Hits, Today, Actions         int
}

type VisitLog struct {
	ID, At                                                   int64
	Slug, Title, Kind, OwnerName, IP, Province, City, Device string
	App, Campaign, Action, Target                            string
}

const visitLogCols = `SELECT h.id,h.at,h.slug,coalesce(p.data->>'Title',''),p.kind,u.name,h.ip,h.province,h.city,h.device,h.app,h.campaign,h.action,h.target `

func (q *request) scanVisitLogs(stmt string, args ...any) []VisitLog {
	items := []VisitLog{}
	rs := q.rows(stmt, args...)
	defer rs.Close()
	for rs.Next() {
		var v VisitLog
		check(rs.Scan(&v.ID, &v.At, &v.Slug, &v.Title, &v.Kind, &v.OwnerName, &v.IP, &v.Province, &v.City, &v.Device, &v.App, &v.Campaign, &v.Action, &v.Target))
		items = append(items, v)
	}
	check(rs.Err())
	return items
}

func (q *request) parseRangeDays(fallback int) int {
	raw := q.r.URL.Query().Get("days")
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	require(err == nil && (n == 0 || n == 1 || n == 7 || n == 30), "统计时间范围无效")
	return n
}

func (q *request) rangeCutoff(days int) string {
	if days == 0 {
		return "1970-01-01"
	}
	return q.nowTime.AddDate(0, 0, -(days - 1)).Format(time.DateOnly)
}

func (q *request) analyticsScope(action string) (int, bool, []string) {
	modules := q.projectKinds(action)
	scope := q.r.URL.Query().Get("scope")
	userParam := q.r.URL.Query().Get("user")
	if scope == "" && userParam == "" {
		return q.user.ID, false, modules
	}
	if !q.user.Admin {
		fail(403, "需要管理员权限")
	}
	q.need("users:read")
	if scope == "all" {
		require(userParam == "", "scope=all 不能与 user 同时使用")
		return 0, true, modules
	}
	require(scope == "", "统计范围参数无效")
	uid, err := strconv.Atoi(userParam)
	require(err == nil && uid > 0, "成员编号无效")
	var exists bool
	check(q.row("SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)", uid).Scan(&exists))
	if !exists {
		fail(404, "成员不存在")
	}
	return uid, false, modules
}

func (q *request) buildStats(targetOwner int, allUsers bool, modules []string, rangeDays int, lite bool) object {
	type Day struct {
		Date                    string
		Hits, Visitors, Actions int
	}
	days := make([]Day, 30)
	dayIdx := make(map[string]int, 30)
	hours := [24]int{}
	for i := range days {
		date := q.nowTime.AddDate(0, 0, i-29).Format(time.DateOnly)
		days[i].Date = date
		dayIdx[date] = i
	}
	if len(modules) == 0 {
		if lite {
			return object{"Days": days, "Hours": hours}
		}
		totalUsers := 0
		if allUsers {
			check(q.row("SELECT count(*) FROM users").Scan(&totalUsers))
		}
		return object{
			"Days":        days,
			"Hours":       hours,
			"Devices":     []StatItem{},
			"Platforms":   []StatItem{},
			"Provinces":   []StatItem{},
			"Cities":      []CityStat{},
			"TopProjects": []TopProject{},
			"Summary": object{
				"TotalHits":      0,
				"TodayHits":      0,
				"TodayVisitors":  0,
				"TotalActions":   0,
				"RangeHits":      0,
				"RangeVisitors":  0,
				"TotalProjects":  0,
				"ActiveProjects": 0,
				"TotalUsers":     totalUsers,
			},
		}
	}
	baseFilter := ` FROM hits h JOIN projects p ON p.slug=h.slug WHERE ($1::boolean OR p.owner=$2) AND p.kind=ANY($3::text[]) `

	func() {
		rs := q.rows("SELECT to_char(h.day,'YYYY-MM-DD'),count(*),count(DISTINCT h.ip),count(*) FILTER(WHERE h.action<>'')"+baseFilter+"AND h.day>=$4 GROUP BY h.day", allUsers, targetOwner, modules, days[0].Date)
		defer rs.Close()
		for rs.Next() {
			var d Day
			check(rs.Scan(&d.Date, &d.Hits, &d.Visitors, &d.Actions))
			if idx, ok := dayIdx[d.Date]; ok {
				days[idx] = d
			}
		}
		check(rs.Err())
	}()

	func() {
		rs := q.rows("SELECT h.hour,count(*)"+baseFilter+"AND h.day=$4 GROUP BY h.hour", allUsers, targetOwner, modules, days[29].Date)
		defer rs.Close()
		for rs.Next() {
			var h, n int
			check(rs.Scan(&h, &n))
			hours[h] = n
		}
		check(rs.Err())
	}()

	if lite {
		return object{"Days": days, "Hours": hours}
	}

	cutoff := q.rangeCutoff(rangeDays)

	queryItems := func(expr string, limit int) []StatItem {
		stmt := "SELECT " + expr + ",count(*),count(DISTINCT h.ip)" + baseFilter + "AND h.day>=$4 GROUP BY 1 ORDER BY 2 DESC, 1"
		if limit > 0 {
			stmt += " LIMIT " + strconv.Itoa(limit)
		}
		rows := q.rows(stmt, allUsers, targetOwner, modules, cutoff)
		defer rows.Close()
		out := []StatItem{}
		for rows.Next() {
			var it StatItem
			check(rows.Scan(&it.Name, &it.Count, &it.Visitors))
			out = append(out, it)
		}
		check(rows.Err())
		return out
	}

	devices := queryItems("coalesce(nullif(h.device,''),'Other')", 0)
	platforms := queryItems("coalesce(nullif(h.app,''),'Browser')", 0)
	provinces := queryItems("coalesce(nullif(h.province,''),'未知')", 40)

	cities := []CityStat{}
	func() {
		rs := q.rows("SELECT coalesce(nullif(h.province,''),'未知'),coalesce(nullif(h.city,''),'未知'),count(*),count(DISTINCT h.ip)"+baseFilter+"AND h.day>=$4 GROUP BY 1,2 ORDER BY 3 DESC, 1, 2 LIMIT 20", allUsers, targetOwner, modules, cutoff)
		defer rs.Close()
		for rs.Next() {
			var c CityStat
			check(rs.Scan(&c.Province, &c.City, &c.Count, &c.Visitors))
			cities = append(cities, c)
		}
		check(rs.Err())
	}()

	topProjects := []TopProject{}
	func() {
		rs := q.rows(`SELECT p.slug, coalesce(p.data->>'Title',''), p.kind, u.name, count(h.id), count(h.id) FILTER (WHERE h.day=$4), count(h.id) FILTER (WHERE h.action<>'')
		FROM projects p JOIN users u ON u.id=p.owner LEFT JOIN hits h ON h.slug=p.slug
		WHERE ($1::boolean OR p.owner=$2) AND p.kind=ANY($3::text[])
		GROUP BY p.slug, p.data->>'Title', p.kind, u.name
		ORDER BY count(h.id) DESC, p.updated DESC LIMIT 10`, allUsers, targetOwner, modules, days[29].Date)
		defer rs.Close()
		for rs.Next() {
			var tp TopProject
			check(rs.Scan(&tp.Slug, &tp.Title, &tp.Kind, &tp.OwnerName, &tp.Hits, &tp.Today, &tp.Actions))
			topProjects = append(topProjects, tp)
		}
		check(rs.Err())
	}()

	var totalHits, todayHits, todayVisitors, totalActions, rangeHits, rangeVisitors, totalProjects, activeProjects, totalUsers int
	check(q.row(`SELECT count(*), count(*) FILTER (WHERE h.day=$4), count(DISTINCT h.ip) FILTER (WHERE h.day=$4), count(*) FILTER (WHERE h.action<>''),
		count(*) FILTER (WHERE h.day>=$5), count(DISTINCT h.ip) FILTER (WHERE h.day>=$5)`+baseFilter, allUsers, targetOwner, modules, days[29].Date, cutoff).
		Scan(&totalHits, &todayHits, &todayVisitors, &totalActions, &rangeHits, &rangeVisitors))
	check(q.row(`SELECT count(*), count(*) FILTER (WHERE `+activeProjectSQL("p.", "$4")+`)
		FROM projects p WHERE ($1::boolean OR p.owner=$2) AND p.kind=ANY($3::text[])`, allUsers, targetOwner, modules, q.unix()).Scan(&totalProjects, &activeProjects))
	if allUsers {
		check(q.row("SELECT count(*) FROM users").Scan(&totalUsers))
	}

	return object{
		"Days":        days,
		"Hours":       hours,
		"Devices":     devices,
		"Platforms":   platforms,
		"Provinces":   provinces,
		"Cities":      cities,
		"TopProjects": topProjects,
		"Summary": object{
			"TotalHits":      totalHits,
			"TodayHits":      todayHits,
			"TodayVisitors":  todayVisitors,
			"TotalActions":   totalActions,
			"RangeHits":      rangeHits,
			"RangeVisitors":  rangeVisitors,
			"TotalProjects":  totalProjects,
			"ActiveProjects": activeProjects,
			"TotalUsers":     totalUsers,
		},
	}
}

func (q *request) stats() {
	q.login()
	rangeDays := q.parseRangeDays(30)
	lite := q.r.URL.Query().Get("lite") == "1"
	targetOwner, allUsers, modules := q.analyticsScope("stats")
	q.send(q.buildStats(targetOwner, allUsers, modules, rangeDays, lite))
}

func (q *request) visits() {
	q.login()
	targetOwner, allUsers, modules := q.analyticsScope("read")
	query := q.r.URL.Query()
	days := q.parseRangeDays(30)
	cutoff := q.rangeCutoff(days)
	slug := strings.TrimSpace(query.Get("slug"))
	ipFilter := strings.TrimSpace(query.Get("ip"))
	device := strings.TrimSpace(query.Get("device"))
	appFilter := strings.TrimSpace(query.Get("app"))
	province := strings.TrimSpace(query.Get("province"))

	page := 1
	if raw := query.Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		require(err == nil && n >= 1, "页码无效")
		page = n
	}
	limit := 30
	if raw := query.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		require(err == nil && n >= 1 && n <= 100, "每页条数须在 1 至 100 之间")
		limit = n
	}

	where := ` FROM hits h JOIN projects p ON p.slug=h.slug JOIN users u ON u.id=p.owner
		WHERE ($1::boolean OR p.owner=$2) AND p.kind=ANY($3::text[]) AND h.day>=$4
		AND ($5='' OR h.slug=$5)
		AND ($6='' OR strpos(h.ip, $6)>0)
		AND ($7='' OR h.device=$7)
		AND ($8='' OR h.app=$8)
		AND ($9='' OR strpos(h.province || ' ' || h.city, $9)>0) `

	var total int
	check(q.row("SELECT count(*)"+where, allUsers, targetOwner, modules, cutoff, slug, ipFilter, device, appFilter, province).Scan(&total))

	pages := 1
	if total > 0 {
		pages = (total + limit - 1) / limit
	}
	if page > pages {
		page = pages
	}
	offset := (page - 1) * limit

	items := []VisitLog{}
	if total > 0 {
		items = q.scanVisitLogs(visitLogCols+where+`ORDER BY h.at DESC, h.id DESC LIMIT $10 OFFSET $11`,
			allUsers, targetOwner, modules, cutoff, slug, ipFilter, device, appFilter, province, limit, offset)
	}

	q.send(object{
		"Items": items,
		"Total": total,
		"Page":  page,
		"Pages": pages,
		"Limit": limit,
	})
}
