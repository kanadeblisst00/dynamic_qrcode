package main

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
)

type Asset struct {
	ID, Name, URL, Path string
	Size                int
}

var validImageMIME = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".png":  "image/png",
}

func (q *request) assets() {
	q.login()
	q.need("assets:read")
	q.allow("assets")
	items := []Asset{}
	rs := q.rows("SELECT a.id,a.name,length(a.content) FROM assets a WHERE a.owner=$1 AND NOT EXISTS(SELECT 1 FROM retired_assets r WHERE r.asset_id=a.id) ORDER BY a.seq DESC", q.user.ID)
	defer rs.Close()
	for rs.Next() {
		var a Asset
		check(rs.Scan(&a.ID, &a.Name, &a.Size))
		a.Path = "/media/" + a.ID
		a.URL = q.imageURL(a.Path)
		items = append(items, a)
	}
	check(rs.Err())
	q.send(items)
}
func (q *request) upload() {
	q.login()
	q.need("assets:upload")
	q.allow("assets")
	reader, e := q.r.MultipartReader()
	require(e == nil, "请选择图片")
	items := []Asset{}
	for {
		part, e := reader.NextPart()
		if e == io.EOF {
			break
		}
		require(e == nil && len(items) < 20, "每次最多 20 张，总大小不超过 32 MB")
		name := part.FileName()
		b, e := io.ReadAll(io.LimitReader(part, (5<<20)+1))
		require(e == nil && len(b) <= 5<<20, "单张图片不能超过 5 MB")
		mime := http.DetectContentType(b)
		ext := strings.ToLower(filepath.Ext(name))
		require(validImageMIME[ext] == mime, "请选择真实的 JPG、PNG 或 GIF 图片")
		config, _, e := image.DecodeConfig(bytes.NewReader(b))
		require(e == nil && config.Width > 0 && config.Height > 0 && int64(config.Width)*int64(config.Height) <= 16000000, "图片损坏或分辨率过高")
		_, _, e = image.Decode(bytes.NewReader(b))
		require(e == nil, "图片内容不完整")
		id := token(16)
		path := "/media/" + id
		q.exec("INSERT INTO assets(id,owner,name,mime,content) VALUES($1,$2,$3,$4,$5)", id, q.user.ID, name, mime, b)
		items = append(items, Asset{id, name, q.imageURL(path), path, len(b)})
	}
	require(len(items) > 0, "请先选择图片")
	q.auditTarget = strconv.Itoa(len(items)) + " assets"
	q.send(items)
}
func (q *request) deleteAsset() {
	q.login()
	q.need("assets:delete")
	q.allow("assets")
	id := q.r.PathValue("id")
	path := "/media/" + id
	var used bool
	check(q.row(`SELECT EXISTS(SELECT 1 FROM projects WHERE owner=$1 AND
		(data->>'Cover'=$2 OR data->'Targets' @> jsonb_build_array(jsonb_build_object('Image',$2::text))))`, q.user.ID, path).Scan(&used))
	require(!used, "素材正在使用，请先移除项目中的引用")
	q.exec("DELETE FROM assets WHERE id=$1 AND owner=$2", id, q.user.ID)
	q.send(object{})
}
func (q *request) batchDeleteAssets() {
	q.login()
	q.need("assets:delete")
	q.allow("assets")
	var in struct{ IDs []string }
	decode(q.r, &in)
	ids := parseUniqueStrings(in.IDs, 100, "素材编号无效", "请选择 1 至 100 个素材")
	paths := make([]string, len(ids))
	for i, id := range ids {
		paths[i] = "/media/" + id
	}
	var used bool
	check(q.row(`SELECT EXISTS(SELECT 1 FROM projects WHERE owner=$1 AND (
		data->>'Cover'=ANY($2::text[]) OR EXISTS(
			SELECT 1 FROM jsonb_array_elements(COALESCE(data->'Targets','[]'::jsonb)) AS t WHERE t->>'Image'=ANY($2::text[])
		)
	))`, q.user.ID, paths).Scan(&used))
	require(!used, "部分素材正在使用，请先移除项目中的引用")
	res := q.exec("DELETE FROM assets WHERE owner=$1 AND id=ANY($2::text[])", q.user.ID, ids)
	n, _ := res.RowsAffected()
	q.auditTarget = strconv.FormatInt(n, 10) + " assets"
	q.send(object{"Deleted": n})
}
func (q *request) media() {
	id := q.r.PathValue("id")
	etag := `"asset-` + id + `"`
	var b []byte
	var mime string
	if !found(q.row("SELECT mime,content FROM assets WHERE id=$1", id).Scan(&mime, &b)) {
		fail(404, "图片不存在")
	}
	q.commit()
	q.w.Header().Set("ETag", etag)
	q.w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	if inm := q.r.Header.Get("If-None-Match"); inm != "" && strings.Contains(inm, etag) {
		q.w.WriteHeader(http.StatusNotModified)
		return
	}
	q.w.Header().Set("Content-Type", mime)
	_, _ = q.w.Write(b)
}
