package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// An omitted field is accepted for older console clients. Explicit null never
// opts a key into the legacy permissions.
type ScopeList []string

func (s *ScopeList) UnmarshalJSON(b []byte) error {
	var list []string
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	if len(list) == 0 {
		return errors.New("权限不能为空")
	}
	*s = list
	return nil
}

// The console renders exactly the grants the account can issue.
func (u User) grants() []string {
	var out []string
	add := func(module, actions string) {
		for _, action := range strings.Fields(actions) {
			out = append(out, module+":"+action)
		}
	}
	for _, k := range kinds {
		if u.can(k) {
			add(k, "read create update status reset delete stats")
		}
	}
	if u.can("codes") {
		add("stock", "read import edit discard clear claim")
	}
	if u.can("assets") {
		add("assets", "read upload delete")
	}
	add("keys", "read create update revoke audit")
	add("account", "read password")
	if u.Admin {
		add("users", "read invite create update delete")
		add("groups", "read create update delete")
		add("settings", "read write")
		add("external", "scheme")
	}
	return out
}
func legacyScopes(u User) []string {
	var scopes []string
	for _, k := range []string{"short", "channel"} {
		if u.can(k) {
			for _, op := range strings.Fields("read create update status reset delete") {
				scopes = append(scopes, k+":"+op)
			}
		}
	}
	return scopes
}
func (q *request) permitted(scope string) bool {
	return !q.apiKey || slices.Contains(q.scopes, scope)
}
func (q *request) need(scope string) {
	if !q.permitted(scope) {
		fail(403, "密钥未获授权："+scope)
	}
}
func (q *request) projectKinds(action string) []string {
	var allowed []string
	for _, k := range kinds {
		if q.user.can(k) && q.permitted(k+":"+action) {
			allowed = append(allowed, k)
		}
	}
	if q.apiKey && len(allowed) == 0 {
		fail(403, "密钥未获授权此项目操作")
	}
	return allowed
}

func (q *request) useKey(hash string) {
	// Read permissions under the same row lock used to consume quota. A child
	// also spends its parent's budget. Lock parent first, as in revocation.
	var parent, raw string
	if !found(q.row("SELECT coalesce(parent_hash,'') FROM tokens WHERE hash=$1", hash).Scan(&parent)) {
		fail(401, "密钥已撤销")
	}
	for _, h := range []string{parent, hash} {
		if h == "" {
			continue
		}
		if !found(q.row(`UPDATE tokens SET used=used+1 WHERE hash=$1 AND kind='api' AND owner=$2
    AND (quota=0 OR used<quota) AND (expires=0 OR expires>$3) AND (ip='' OR ip=$4)
    RETURNING coalesce(array_to_string(scopes,','),'legacy')`, h, q.user.ID, q.unix(), ipOf(q.r)).Scan(&raw)) {
			fail(429, "密钥或上级密钥不可用或额度已用尽")
		}
	}
	q.keyHash = hash
	q.scopes = strings.Split(raw, ",")
	if raw == "legacy" {
		q.scopes = legacyScopes(q.user)
	}
	current := q.user.grants()
	q.scopes = slices.DeleteFunc(q.scopes, func(s string) bool { return !slices.Contains(current, s) })
}

type AuditEntry struct {
	ID, At                       int64
	KeyID, IP, Operation, Target string
}

func (q *request) audit() {
	q.login()
	q.allow("api")
	q.need("keys:audit")
	entries := []AuditEntry{}
	rs := q.rows("SELECT id,at,key_id,ip,operation,target FROM api_audit WHERE owner=$1 ORDER BY id DESC LIMIT 100", q.user.ID)
	defer rs.Close()
	for rs.Next() {
		var e AuditEntry
		check(rs.Scan(&e.ID, &e.At, &e.KeyID, &e.IP, &e.Operation, &e.Target))
		entries = append(entries, e)
	}
	check(rs.Err())
	q.send(entries)
}
