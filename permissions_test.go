package main

import (
	"strings"
	"testing"
)

func (f *fixture) scoped(scopes ...string) *fixture {
	f.t.Helper()
	api := *f
	api.key = parsed[map[string]string](f.t, f.call("POST", "/api/keys", Key{Name: "integration", Scopes: scopes}, 200))["Token"]
	api.auth = nil
	return &api
}

func TestProjectScopeMatrix(t *testing.T) {
	f := setup(t)
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			owner := *f
			owner.t = t
			creator := owner.scoped(kind + ":create")
			p := sample(kind)
			if kind == "codes" {
				p.Targets = nil
			}
			p = creator.create(p)
			path := "/api/projects/" + p.Slug
			creator.call("GET", path, nil, 403)
			reader := owner.scoped(kind + ":read")
			list := parsed[[]Project](t, reader.call("GET", "/api/projects", nil, 200))
			if len(list) != 1 || list[0].Kind != kind {
				t.Fatal("list scope")
			}
			reader.get(p.Slug)
			reader.call("POST", path+"/status", object{"Disabled": true}, 403)
			reader.call("POST", path+"/reset", object{}, 403)
			reader.call("DELETE", path, nil, 403)
			reader.call("PUT", path, p, 403)
			editor := owner.scoped(kind + ":update")
			p.Disabled = true
			editor.call("PUT", path, p, 403)
			p.Disabled = false
			p.Title = "已修改"
			editor.edit(p)
			ops := owner.scoped(kind+":status", kind+":reset", kind+":delete")
			ops.call("POST", path+"/status", object{"Disabled": true}, 200)
			ops.call("POST", path+"/reset", object{}, 200)
			ops.call("DELETE", path, nil, 200)
		})
	}
}

func TestScopedStockAndStats(t *testing.T) {
	f := setup(t)
	p := f.create(Project{Kind: "codes", Title: "stock"})
	path := "/api/projects/" + p.Slug
	writer := f.scoped("stock:import")
	writer.call("POST", path+"/import", object{"CSV": "private-code"}, 200)
	writer.call("POST", path+"/clear-stock", object{}, 403)
	reader := f.scoped("codes:read")
	if strings.Contains(reader.call("GET", path, nil, 200).Body.String(), "private-code") {
		t.Fatal("stock leaked")
	}
	reader.call("GET", path+"?view=stock", nil, 403)
	inventory := f.scoped("stock:read")
	if !strings.Contains(inventory.call("GET", path+"?view=stock", nil, 200).Body.String(), "private-code") {
		t.Fatal("stock missing")
	}
	inventory.call("GET", path, nil, 403)
	for _, k := range []string{"short", "channel"} {
		p := f.create(sample(k))
		f.call("GET", "/s/"+p.Slug, nil, 302)
	}
	reader.call("GET", "/api/stats", nil, 403)
	stats := parsed[struct{ Hours []int }](t, f.scoped("short:stats").call("GET", "/api/stats", nil, 200))
	total := 0
	for _, v := range stats.Hours {
		total += v
	}
	if total != 1 {
		t.Fatalf("cross-module stats: %d", total)
	}
}

func TestKeyDelegationAndAudit(t *testing.T) {
	f := setup(t)
	admin := f.scoped("keys:create", "keys:read", "keys:update", "keys:revoke", "short:read", "keys:audit")
	admin.call("POST", "/api/keys", Key{Name: "elevated", Scopes: []string{"short:delete"}}, 403)
	admin.call("POST", "/api/keys", Key{Name: "recursive", Scopes: []string{"keys:create"}}, 403)
	child := admin.scoped("short:read")
	child.call("GET", "/api/projects", nil, 200)
	child.call("GET", "/api/keys", nil, 403)
	keys := parsed[[]Key](t, admin.call("GET", "/api/keys", nil, 200))
	if len(keys) != 1 || keys[0].Used != 1 || keys[0].Parent != digest(admin.key)[:16] {
		t.Fatal("invalid child list")
	}
	admin.call("PUT", "/api/keys", Key{ID: keys[0].Parent, Name: "self", Scopes: []string{"short:read"}}, 404)
	admin.call("PUT", "/api/keys", Key{ID: keys[0].ID, Name: "edited", Scopes: []string{"settings:write"}}, 403)
	keys[0].Quota = 1
	admin.call("PUT", "/api/keys", keys[0], 200)
	child.call("GET", "/api/projects", nil, 429)
	log := admin.call("GET", "/api/audit", nil, 200).Body.String()
	if !strings.Contains(log, keys[0].ID) || strings.Contains(log, child.key) || strings.Contains(log, admin.key) {
		t.Fatal("audit")
	}
	f.call("POST", "/api/keys", Key{ID: keys[0].Parent}, 200)
	child.call("GET", "/api/projects", nil, 401)
}

func TestScopedAdministration(t *testing.T) {
	f := setup(t)
	m := f.member("restricted")
	m.call("POST", "/api/keys", Key{Name: "bad", Scopes: []string{"users:create"}}, 403)
	a := f.scoped("groups:read", "assets:read", "settings:read")
	data := parsed[object](t, a.call("GET", "/api/manage", nil, 200))
	if data["Users"] != nil || data["Teams"] == nil {
		t.Fatal("mixed admin data")
	}
	a.call("GET", "/api/assets", nil, 200)
	a.call("DELETE", "/api/assets/anything", nil, 403)
	a.call("GET", "/api/settings", nil, 200)
	a.call("POST", "/api/manage/settings", object{"Settings": Settings{}}, 403)
	a.call("POST", "/api/manage/invite", object{}, 403)
	a.call("POST", "/api/external/scheme", object{}, 403)
	a.call("POST", "/api/auth/password", object{}, 403)
	key := m.scoped("group:read", "short:read", "assets:read")
	f.call("POST", "/api/manage/team", object{"Team": Team{ID: 1, Name: "reduced", Modules: "api,short"}}, 200)
	key.call("GET", "/api/assets", nil, 403)
	key.call("GET", "/api/projects", nil, 200)
	key.call("POST", "/api/batch", []Project{sample("short")}, 403)
}

func TestLegacyKeyAndInvalidGrants(t *testing.T) {
	f := setup(t)
	for _, scopes := range []any{nil, []string{}, []string{"short:read", "short:read"}} {
		f.call("POST", "/api/keys", object{"Name": "invalid", "Scopes": scopes}, 400)
	}
	legacy := *f
	legacy.auth = nil
	legacy.key = token(32)
	_, err := f.db.Exec("INSERT INTO tokens(kind,hash,owner,expires) SELECT 'api',$1,id,0 FROM users WHERE admin", digest(legacy.key))
	if err != nil {
		t.Fatal(err)
	}
	legacy.create(sample("channel"))
	legacy.call("GET", "/api/projects", nil, 200)
	legacy.call("GET", "/api/stats", nil, 403)
	legacy.call("POST", "/api/projects", sample("group"), 403)
	legacy.call("GET", "/api/audit", nil, 403)
	legacy.call("GET", "/api/keys", nil, 403)
	legacy.call("POST", "/api/auth/logout", object{}, 403)
}

func TestPrivilegedKeyLifecycle(t *testing.T) {
	f := setup(t)
	a := f.scoped("users:create", "groups:create", "users:delete", "groups:delete", "users:invite", "settings:write", "settings:read", "account:read", "account:password")
	id := func(path string, body object) int {
		return parsed[struct{ ID int }](t, a.call("POST", "/api/manage/"+path, body, 200)).ID
	}
	team := id("team", object{"Team": Team{Name: "API", Modules: "short"}})
	u := User{Name: "integrator", Email: "test@example.org", Team: team}
	u.ID = id("user", object{"User": u, "Password": pass})
	if team == 0 || u.ID == 0 {
		t.Fatal("expected generated IDs")
	}
	a.call("POST", "/api/manage/user", object{"User": u}, 403)
	id("delete-user", object{"User": u})
	id("delete-team", object{"Team": Team{ID: team}})
	a.call("POST", "/api/manage/invite", object{}, 200)
	a.call("POST", "/api/manage/settings", object{"Settings": Settings{Domains: []string{"https://test.example.org"}}}, 200)
	a.call("GET", "/api/account", nil, 200)
	a.call("POST", "/api/auth/password", object{"Current": "wrong", "Password": pass}, 400)
	res := a.call("POST", "/api/auth/password", object{"Current": pass, "Password": pass + "2"}, 200)
	if len(res.Result().Cookies()) != 0 {
		t.Fatal("Bearer got a session")
	}
	a.call("GET", "/api/account", nil, 401)
}

func TestParentBudgetAndEdit(t *testing.T) {
	f := setup(t)
	k := Key{Name: "parent", Scopes: []string{"keys:create", "short:read"}, Quota: 2}
	parent := *f
	parent.key = parsed[map[string]string](t, f.call("POST", "/api/keys", k, 200))["Token"]
	child := parent.scoped("short:read")
	child.call("GET", "/api/projects", nil, 200)
	child.call("GET", "/api/projects", nil, 429)
	k.ID = digest(parent.key)[:16]
	k.Quota = 0
	k.Scopes = []string{"keys:create"}
	f.call("PUT", "/api/keys", k, 200)
	child.call("GET", "/api/projects", nil, 401)
	parent.call("GET", "/api/projects", nil, 403)
}
