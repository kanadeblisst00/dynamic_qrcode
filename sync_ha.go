package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	syncDefaultPollInterval   = 25
	syncDefaultLeaseTTL       = 75
	syncMinLeaseTTL           = 30
	syncMaxLeaseTTL           = 300
	syncOfflineThreshold      = 180
	syncAutoCreateLeaseTTL    = 120
	syncMinAutoCreateLeaseTTL = 30
	syncMaxAutoCreateLeaseTTL = 300
	syncAssetGraceSeconds     = 1800
	syncLeasePruneAge         = 86400
	syncMaxPollTargets        = 200
	syncMaxPollSlugs          = 50
	syncMaxYieldItems         = 200
	syncMaxPenaltySeconds     = 86400
)

var syncWorkerIDRE = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{3,64}$`)

type syncWorkerMeta struct {
	Slugs       []string `json:"slugs,omitempty"`
	LastError   string   `json:"last_error,omitempty"`
	TargetCount int      `json:"target_count,omitempty"`
}

type syncWorkerRecord struct {
	WorkerID          string
	Name              string
	AccountHint       string
	Version           string
	KeyID             string
	IP                string
	Status            string
	RuleDigest        string
	LastSeenAt        int64
	OfflineNotifiedAt int64
	Meta              syncWorkerMeta
	Online            bool
}

type syncPollTarget struct {
	Slug        string `json:"Slug"`
	TargetID    string `json:"TargetID"`
	ExternalKey string `json:"ExternalKey"`
}

type syncPollScope struct {
	Slug      string `json:"Slug"`
	GroupName string `json:"GroupName"`
}

type syncPollInput struct {
	WorkerID         string           `json:"WorkerID"`
	Name             string           `json:"Name"`
	AccountHint      string           `json:"AccountHint"`
	Version          string           `json:"Version"`
	RuleDigest       string           `json:"RuleDigest"`
	LastError        string           `json:"LastError"`
	LeaseTTL         int              `json:"LeaseTTL"`
	ForceClaim       bool             `json:"ForceClaim"`
	Targets          []syncPollTarget `json:"Targets"`
	AutoCreateScopes []syncPollScope  `json:"AutoCreateScopes"`
}

type syncTargetSnapshot struct {
	TargetID        string `json:"TargetID"`
	ExternalKey     string `json:"ExternalKey"`
	Label           string `json:"Label"`
	Group           string `json:"Group"`
	Exists          bool   `json:"Exists"`
	Disabled        bool   `json:"Disabled"`
	AutoManaged     bool   `json:"AutoManaged"`
	MemberCount     int    `json:"MemberCount"`
	MemberLimit     int    `json:"MemberLimit"`
	MemberUpdatedAt int64  `json:"MemberUpdatedAt"`
	MemberSource    string `json:"MemberSource,omitempty"`
	SyncedBy        string `json:"SyncedBy,omitempty"`
	QRUpdatedAt     int64  `json:"QRUpdatedAt"`
	QRExpiresAt     int64  `json:"QRExpiresAt"`
	QRImageHash     string `json:"QRImageHash"`
	HasLiveAsset    bool   `json:"HasLiveAsset"`
}

type syncPollTargetResult struct {
	Slug         string             `json:"Slug"`
	TargetID     string             `json:"TargetID"`
	ExternalKey  string             `json:"ExternalKey"`
	ScopeKey     string             `json:"ScopeKey"`
	Role         string             `json:"Role"` // active | standby | penalized | invalid
	LeaseEpoch   int64              `json:"LeaseEpoch,omitempty"`
	LeaseToken   string             `json:"LeaseToken,omitempty"`
	ExpiresAt    int64              `json:"ExpiresAt,omitempty"`
	HolderID     string             `json:"HolderID,omitempty"`
	HolderName   string             `json:"HolderName,omitempty"`
	PenaltyUntil int64              `json:"PenaltyUntil,omitempty"`
	Error        string             `json:"Error,omitempty"`
	Target       syncTargetSnapshot `json:"Target"`
}

type syncAutoCreateSnapshot struct {
	Slug                string `json:"Slug"`
	GroupName           string `json:"GroupName"`
	NextIndex           int    `json:"NextIndex"`
	CreatedCount        int    `json:"CreatedCount"`
	LastAttemptAt       int64  `json:"LastAttemptAt"`
	LastCreatedAt       int64  `json:"LastCreatedAt"`
	LastCreatedRoomID   string `json:"LastCreatedRoomID"`
	LastCreatedTargetID string `json:"LastCreatedTargetID"`
	LastCreatedBy       string `json:"LastCreatedBy,omitempty"`
	InFlightWorker      string `json:"InFlightWorker,omitempty"`
	InFlightExpiresAt   int64  `json:"InFlightExpiresAt,omitempty"`
}

type syncProjectSnapshot struct {
	Slug             string                   `json:"Slug"`
	Title            string                   `json:"Title"`
	Disabled         bool                     `json:"Disabled"`
	Tabs             bool                     `json:"Tabs"`
	Targets          []syncTargetSnapshot     `json:"Targets"`
	AutoCreateStates []syncAutoCreateSnapshot `json:"AutoCreateStates"`
	OnlinePeerCount  int                      `json:"OnlinePeerCount"`
	ConfigDrift      bool                     `json:"ConfigDrift"`
}

type syncPeerInfo struct {
	WorkerID    string `json:"WorkerID"`
	Name        string `json:"Name"`
	AccountHint string `json:"AccountHint,omitempty"`
	Version     string `json:"Version,omitempty"`
	Status      string `json:"Status"`
	Online      bool   `json:"Online"`
	RuleDigest  string `json:"RuleDigest,omitempty"`
	LastSeenAt  int64  `json:"LastSeenAt"`
}

type syncPollResponse struct {
	ServerNow    int64                  `json:"ServerNow"`
	PollInterval int                    `json:"PollInterval"`
	LeaseTTL     int                    `json:"LeaseTTL"`
	Targets      []syncPollTargetResult `json:"Targets"`
	Projects     []syncProjectSnapshot  `json:"Projects"`
	Peers        []syncPeerInfo         `json:"Peers"`
	ConfigDrift  bool                   `json:"ConfigDrift"`
}

type syncYieldItem struct {
	Slug           string `json:"Slug"`
	ScopeKind      string `json:"ScopeKind"`
	ScopeKey       string `json:"ScopeKey"`
	PenaltySeconds int    `json:"PenaltySeconds"`
	Reason         string `json:"Reason"`
}

type syncYieldInput struct {
	WorkerID  string          `json:"WorkerID"`
	LeavesAll bool            `json:"LeavesAll"`
	Reason    string          `json:"Reason"`
	Items     []syncYieldItem `json:"Items"`
}

type autoCreateClaimInput struct {
	WorkerID         string `json:"WorkerID"`
	GroupName        string `json:"GroupName"`
	TriggerThreshold int    `json:"TriggerThreshold"`
	MaxAutoRooms     int    `json:"MaxAutoRooms"`
	CooldownMinutes  int    `json:"CooldownMinutes"`
	LocalNextIndex   int    `json:"LocalNextIndex"`
	LeaseTTL         int    `json:"LeaseTTL"`
}

type autoCreateReleaseInput struct {
	WorkerID        string `json:"WorkerID"`
	GroupName       string `json:"GroupName"`
	ClaimToken      string `json:"ClaimToken"`
	Outcome         string `json:"Outcome"`
	CooldownMinutes int    `json:"CooldownMinutes"`
	Error           string `json:"Error"`
}

type syncLeaseView struct {
	Slug       string `json:"Slug"`
	ScopeKind  string `json:"ScopeKind"`
	ScopeKey   string `json:"ScopeKey"`
	HolderID   string `json:"HolderID"`
	HolderName string `json:"HolderName"`
	Epoch      int64  `json:"Epoch"`
	ExpiresAt  int64  `json:"ExpiresAt"`
	Active     bool   `json:"Active"`
}

type syncWorkerStatusView struct {
	WorkerID     string   `json:"WorkerID"`
	Name         string   `json:"Name"`
	AccountHint  string   `json:"AccountHint,omitempty"`
	Version      string   `json:"Version,omitempty"`
	KeyID        string   `json:"KeyID,omitempty"`
	IP           string   `json:"IP,omitempty"`
	Status       string   `json:"Status"`
	Online       bool     `json:"Online"`
	RuleDigest   string   `json:"RuleDigest,omitempty"`
	LastSeenAt   int64    `json:"LastSeenAt"`
	Slugs        []string `json:"Slugs"`
	ActiveLeases int      `json:"ActiveLeases"`
	LastError    string   `json:"LastError,omitempty"`
}

type syncProjectStatusView struct {
	Slug             string                   `json:"Slug"`
	OnlineWorkers    int                      `json:"OnlineWorkers"`
	TotalWorkers     int                      `json:"TotalWorkers"`
	ConfigDrift      bool                     `json:"ConfigDrift"`
	Leases           []syncLeaseView          `json:"Leases"`
	AutoCreateStates []syncAutoCreateSnapshot `json:"AutoCreateStates"`
}

type verifiedAutoCreateClaim struct {
	active        bool
	groupName     string
	alreadyCommit bool
	curNext       int
	curCount      int
	inFlightIdx   int
}

func hasControlRune(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func validateSyncWorkerID(raw string) string {
	id := strings.TrimSpace(raw)
	require(syncWorkerIDRE.MatchString(id), "节点标识需为 3 至 64 位字母、数字、点、冒号、下划线或连字符")
	return id
}

func sanitizeSyncText(raw string, maxRunes int, msg string) string {
	s := strings.TrimSpace(raw)
	require(utf8.RuneCountInString(s) <= maxRunes && !hasControlRune(s), msg)
	return s
}

func validateExternalKey(raw string) string {
	key := strings.TrimSpace(raw)
	require(key != "" && len(key) <= 256 && !hasControlRune(key), "请提供有效的外部群标识 ExternalKey")
	return key
}

// inspectTargetBinding validates (TargetID, ExternalKey) consistency against project targets.
// ExternalKey is always the single canonical scope key for target leases.
func inspectTargetBinding(p Project, targetID, externalKey string) (idx int, errCode, errMsg string) {
	if externalKey == "" {
		return -1, "invalid_external_key", "请提供有效的外部群标识 ExternalKey"
	}
	extIdx := slices.IndexFunc(p.Targets, func(t Target) bool { return t.ExternalKey == externalKey })
	if targetID != "" {
		idIdx := slices.IndexFunc(p.Targets, func(t Target) bool { return t.ID == targetID })
		if idIdx < 0 {
			return -1, "target_not_found", "目标不存在"
		}
		if cur := p.Targets[idIdx].ExternalKey; cur != "" && cur != externalKey {
			return -1, "external_key_mismatch", "目标已绑定其他外部群标识"
		}
		if extIdx >= 0 && extIdx != idIdx {
			return -1, "duplicate_external_key", "该外部群标识已绑定至项目内的其他目标"
		}
		return idIdx, "", ""
	}
	return extIdx, "", ""
}

func makeSyncTargetSnapshot(t Target, liveAssets map[string]bool) syncTargetSnapshot {
	hasLive := false
	if mediaRE.MatchString(t.Image) {
		hasLive = liveAssets[strings.TrimPrefix(t.Image, "/media/")]
	}
	return syncTargetSnapshot{
		TargetID:        t.ID,
		ExternalKey:     t.ExternalKey,
		Label:           t.Label,
		Group:           t.Group,
		Exists:          t.ID != "",
		Disabled:        t.Disabled,
		AutoManaged:     t.AutoManaged,
		MemberCount:     t.MemberCount,
		MemberLimit:     t.MemberLimit,
		MemberUpdatedAt: t.MemberUpdatedAt,
		MemberSource:    t.MemberSource,
		SyncedBy:        t.SyncedBy,
		QRUpdatedAt:     t.QRUpdatedAt,
		QRExpiresAt:     t.QRExpiresAt,
		QRImageHash:     t.QRImageHash,
		HasLiveAsset:    hasLive,
	}
}

// loginSyncControl authenticates high-frequency sync coordinator requests (poll/yield)
// without consuming API key quota, locking the user row, or flooding api_audit.
func (q *request) loginSyncControl(scope string) {
	h := q.r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		fail(401, "请提供有效的 Bearer API 密钥")
	}
	rawKey := strings.TrimSpace(strings.TrimPrefix(h, "Bearer "))
	if rawKey == "" {
		fail(401, "请提供有效的 Bearer API 密钥")
	}
	hash := digest(rawKey)
	now := q.unix()
	clientIP := ipOf(q.r)

	var rawScopes, parentHash string
	var quota, used int64
	ok := found(q.row(`SELECT u.id,u.name,u.email,u.team,u.admin,u.disabled,u.expires,
		g.modules,g.quota,g.link_quota,g.max_visits,
		coalesce(array_to_string(t.scopes,','),''),
		coalesce(t.parent_hash,''), t.quota, t.used
		FROM users u JOIN teams g ON g.id=u.team JOIN tokens t ON t.owner=u.id
		WHERE t.kind='api' AND t.hash=$1
		  AND t.scopes IS NOT NULL
		  AND (t.expires=0 OR t.expires>$2)
		  AND (t.ip='' OR t.ip=$3)
		  AND NOT u.disabled
		  AND (u.expires=0 OR u.expires>$4)`, hash, now, clientIP, now).Scan(
		&q.user.ID, &q.user.Name, &q.user.Email, &q.user.Team, &q.user.Admin, &q.user.Disabled, &q.user.Expires,
		&q.user.Modules, &q.user.Quota, &q.user.LinkQuota, &q.user.MaxVisits,
		&rawScopes, &parentHash, &quota, &used,
	))
	if !ok || !q.user.can("api") {
		fail(401, "请重新登录或检查访问凭据")
	}
	if quota > 0 && used >= quota {
		fail(429, "密钥或上级密钥不可用或额度已用尽")
	}
	if parentHash != "" {
		var pQuota, pUsed int64
		if !found(q.row(`SELECT quota,used FROM tokens
			WHERE hash=$1 AND kind='api' AND owner=$2
			  AND (expires=0 OR expires>$3)
			  AND (ip='' OR ip=$4)`, parentHash, q.user.ID, now, clientIP).Scan(&pQuota, &pUsed)) {
			fail(401, "上级密钥已失效")
		}
		if pQuota > 0 && pUsed >= pQuota {
			fail(429, "密钥或上级密钥不可用或额度已用尽")
		}
	}
	q.apiKey = true
	q.keyHash = hash
	q.skipAudit = true
	if rawScopes != "" {
		q.scopes = strings.Split(rawScopes, ",")
	}
	allowed := q.user.grants()
	q.scopes = slices.DeleteFunc(q.scopes, func(s string) bool { return !slices.Contains(allowed, s) })
	q.allow("group")
	q.need(scope)
}

func (q *request) loadOwnerWorkers(now int64) []syncWorkerRecord {
	rs := q.rows(`SELECT worker_id,name,account_hint,version,key_id,ip,status,rule_digest,last_seen_at,offline_notified_at,meta
		FROM sync_workers WHERE owner=$1 ORDER BY last_seen_at DESC, worker_id ASC`, q.user.ID)
	defer rs.Close()
	out := []syncWorkerRecord{}
	for rs.Next() {
		var rec syncWorkerRecord
		var rawMeta string
		check(rs.Scan(&rec.WorkerID, &rec.Name, &rec.AccountHint, &rec.Version, &rec.KeyID, &rec.IP,
			&rec.Status, &rec.RuleDigest, &rec.LastSeenAt, &rec.OfflineNotifiedAt, &rawMeta))
		_ = json.Unmarshal([]byte(rawMeta), &rec.Meta)
		rec.Online = rec.Status != "offline" && now-rec.LastSeenAt < syncOfflineThreshold
		if !rec.Online {
			rec.Status = "offline"
		}
		out = append(out, rec)
	}
	check(rs.Err())
	return out
}

func otherHealthyPeersForSlug(workers []syncWorkerRecord, slug, selfID string, penalized map[string]int64) int {
	n := 0
	for _, w := range workers {
		if !w.Online || w.WorkerID == selfID {
			continue
		}
		if !slices.Contains(w.Meta.Slugs, slug) {
			continue
		}
		if penalized != nil && penalized[w.WorkerID] > 0 {
			continue
		}
		n++
	}
	return n
}

func detectConfigDrift(workers []syncWorkerRecord, slug string) (onlineCount int, drift bool) {
	firstDigest := ""
	for _, w := range workers {
		if !w.Online {
			continue
		}
		if slug != "" && !slices.Contains(w.Meta.Slugs, slug) {
			continue
		}
		onlineCount++
		if w.RuleDigest == "" {
			continue
		}
		if firstDigest == "" {
			firstDigest = w.RuleDigest
		} else if w.RuleDigest != firstDigest {
			drift = true
		}
	}
	return onlineCount, drift
}

// acquireOrReadTargetLease atomically claims/renews a target lease without writing
// MVCC dead tuples when another healthy peer already holds the lease.
func (q *request) acquireOrReadTargetLease(slug, scopeKey, workerID, workerName string, workerNames map[string]string, now, expiresAt int64, forceClaim bool) (role string, epoch int64, leaseTok string, leaseExp int64, holderID, holderName string) {
	for attempt := 0; attempt < 2; attempt++ {
		candidateToken := token(16)
		var stmt string
		if forceClaim {
			stmt = `INSERT INTO sync_leases(owner,slug,scope_kind,scope_key,holder_id,epoch,lease_token,acquired_at,renewed_at,expires_at)
				VALUES($1,$2,'target',$3,$4,1,$5,$6,$6,$7)
				ON CONFLICT (owner,slug,scope_kind,scope_key) DO UPDATE SET
					holder_id = EXCLUDED.holder_id,
					epoch = CASE
						WHEN sync_leases.holder_id = EXCLUDED.holder_id AND sync_leases.expires_at > $6 THEN sync_leases.epoch
						ELSE sync_leases.epoch + 1
					END,
					lease_token = CASE
						WHEN sync_leases.holder_id = EXCLUDED.holder_id AND sync_leases.expires_at > $6 THEN sync_leases.lease_token
						ELSE EXCLUDED.lease_token
					END,
					acquired_at = CASE
						WHEN sync_leases.holder_id = EXCLUDED.holder_id AND sync_leases.expires_at > $6 THEN sync_leases.acquired_at
						ELSE $6
					END,
					renewed_at = $6,
					expires_at = $7
				RETURNING holder_id,epoch,lease_token,expires_at`
		} else {
			stmt = `INSERT INTO sync_leases(owner,slug,scope_kind,scope_key,holder_id,epoch,lease_token,acquired_at,renewed_at,expires_at)
				VALUES($1,$2,'target',$3,$4,1,$5,$6,$6,$7)
				ON CONFLICT (owner,slug,scope_kind,scope_key) DO UPDATE SET
					holder_id = EXCLUDED.holder_id,
					epoch = CASE
						WHEN sync_leases.holder_id = EXCLUDED.holder_id AND sync_leases.expires_at > $6 THEN sync_leases.epoch
						ELSE sync_leases.epoch + 1
					END,
					lease_token = CASE
						WHEN sync_leases.holder_id = EXCLUDED.holder_id AND sync_leases.expires_at > $6 THEN sync_leases.lease_token
						ELSE EXCLUDED.lease_token
					END,
					acquired_at = CASE
						WHEN sync_leases.holder_id = EXCLUDED.holder_id AND sync_leases.expires_at > $6 THEN sync_leases.acquired_at
						ELSE $6
					END,
					renewed_at = $6,
					expires_at = $7
				WHERE sync_leases.holder_id = EXCLUDED.holder_id OR sync_leases.expires_at <= $6
				RETURNING holder_id,epoch,lease_token,expires_at`
		}
		if found(q.row(stmt, q.user.ID, slug, scopeKey, workerID, candidateToken, now, expiresAt).Scan(&holderID, &epoch, &leaseTok, &leaseExp)) {
			return "active", epoch, leaseTok, leaseExp, holderID, workerName
		}
		// Conflict with another live holder: read holder without modifying the row.
		if found(q.row(`SELECT holder_id,expires_at FROM sync_leases
			WHERE owner=$1 AND slug=$2 AND scope_kind='target' AND scope_key=$3`,
			q.user.ID, slug, scopeKey).Scan(&holderID, &leaseExp)) {
			if leaseExp <= now && attempt == 0 {
				continue
			}
			hName := workerNames[holderID]
			if hName == "" {
				hName = holderID
			}
			return "standby", 0, "", leaseExp, holderID, hName
		}
	}
	return "standby", 0, "", 0, "", ""
}

func (q *request) syncPoll() {
	q.loginSyncControl("group:update")
	var in syncPollInput
	decode(q.r, &in)

	workerID := validateSyncWorkerID(in.WorkerID)
	name := sanitizeSyncText(in.Name, 100, "节点名称不能超过 100 字且不含控制字符")
	if name == "" {
		name = workerID
	}
	accountHint := sanitizeSyncText(in.AccountHint, 64, "账号摘要格式无效")
	version := sanitizeSyncText(in.Version, 64, "插件版本格式无效")
	ruleDigest := sanitizeSyncText(in.RuleDigest, 128, "规则摘要格式无效")
	lastError := sanitizeSyncText(in.LastError, 500, "异常信息过长")
	require(len(in.Targets) <= syncMaxPollTargets, "单次心跳目标数不能超过 200")
	require(len(in.AutoCreateScopes) <= syncMaxPollSlugs, "单次心跳自动建群策略数不能超过 50")

	ttl := in.LeaseTTL
	if ttl <= 0 {
		ttl = syncDefaultLeaseTTL
	}
	if ttl < syncMinLeaseTTL {
		ttl = syncMinLeaseTTL
	} else if ttl > syncMaxLeaseTTL {
		ttl = syncMaxLeaseTTL
	}

	slugSet := map[string]bool{}
	requestedSlugs := make([]string, 0)
	addSlug := func(raw string) string {
		s := strings.TrimSpace(raw)
		if s != "" && !slugSet[s] {
			slugSet[s] = true
			requestedSlugs = append(requestedSlugs, s)
		}
		return s
	}
	for i := range in.Targets {
		in.Targets[i].Slug = addSlug(in.Targets[i].Slug)
		in.Targets[i].TargetID = strings.TrimSpace(in.Targets[i].TargetID)
		in.Targets[i].ExternalKey = strings.TrimSpace(in.Targets[i].ExternalKey)
		require(len(in.Targets[i].TargetID) <= 64 && len(in.Targets[i].ExternalKey) <= 256 && !hasControlRune(in.Targets[i].ExternalKey), "目标标识格式或长度无效")
	}
	for i := range in.AutoCreateScopes {
		in.AutoCreateScopes[i].Slug = addSlug(in.AutoCreateScopes[i].Slug)
		in.AutoCreateScopes[i].GroupName = sanitizeSyncText(in.AutoCreateScopes[i].GroupName, 40, "分组名称不能超过 40 字")
	}
	require(len(requestedSlugs) <= syncMaxPollSlugs, "单次心跳关联项目数不能超过 50")

	projectsBySlug := map[string]Project{}
	validSlugs := make([]string, 0, len(requestedSlugs))
	if len(requestedSlugs) > 0 {
		rs := q.rows(projectSelect+"WHERE owner=$1 AND kind='group' AND slug=ANY($2::text[])", q.user.ID, requestedSlugs)
		for rs.Next() {
			p := q.readProject(rs)
			projectsBySlug[p.Slug] = p
			validSlugs = append(validSlugs, p.Slug)
		}
		check(rs.Err())
		rs.Close()
		sort.Strings(validSlugs)
	}

	// Batch check live assets across all managed projects once.
	assetIDSet := map[string]bool{}
	for _, p := range projectsBySlug {
		for _, t := range p.Targets {
			if mediaRE.MatchString(t.Image) {
				assetIDSet[strings.TrimPrefix(t.Image, "/media/")] = true
			}
		}
	}
	liveAssets := map[string]bool{}
	if len(assetIDSet) > 0 {
		ids := make([]string, 0, len(assetIDSet))
		for id := range assetIDSet {
			ids = append(ids, id)
		}
		rs := q.rows("SELECT id FROM assets WHERE owner=$1 AND id=ANY($2::text[])", q.user.ID, ids)
		for rs.Next() {
			var id string
			check(rs.Scan(&id))
			liveAssets[id] = true
		}
		check(rs.Err())
		rs.Close()
	}

	now := q.unix()
	meta := syncWorkerMeta{
		Slugs:       validSlugs,
		LastError:   lastError,
		TargetCount: len(in.Targets),
	}
	keyID := ""
	if len(q.keyHash) >= 16 {
		keyID = q.keyHash[:16]
	}
	q.exec(`INSERT INTO sync_workers(owner,worker_id,name,account_hint,version,key_id,ip,status,rule_digest,last_seen_at,offline_notified_at,meta)
		VALUES($1,$2,$3,$4,$5,$6,$7,'online',$8,$9,0,$10)
		ON CONFLICT (owner,worker_id) DO UPDATE SET
			name=excluded.name,
			account_hint=excluded.account_hint,
			version=excluded.version,
			key_id=excluded.key_id,
			ip=excluded.ip,
			status='online',
			rule_digest=excluded.rule_digest,
			last_seen_at=excluded.last_seen_at,
			offline_notified_at=0,
			meta=excluded.meta`,
		q.user.ID, workerID, name, accountHint, version, keyID, ipOf(q.r), ruleDigest, now, encode(meta))

	workers := q.loadOwnerWorkers(now)
	workerNames := make(map[string]string, len(workers))
	for _, w := range workers {
		workerNames[w.WorkerID] = w.Name
	}

	// Load active target penalties for valid slugs.
	type leaseKey struct {
		slug     string
		scopeKey string
	}
	penalties := map[leaseKey]map[string]int64{}
	if len(validSlugs) > 0 {
		rs := q.rows(`SELECT slug,scope_key,worker_id,until_at FROM sync_penalties
			WHERE owner=$1 AND scope_kind='target' AND slug=ANY($2::text[]) AND until_at>$3`,
			q.user.ID, validSlugs, now)
		for rs.Next() {
			var slug, sk, wid string
			var until int64
			check(rs.Scan(&slug, &sk, &wid, &until))
			k := leaseKey{slug: slug, scopeKey: sk}
			if penalties[k] == nil {
				penalties[k] = map[string]int64{}
			}
			penalties[k][wid] = until
		}
		check(rs.Err())
		rs.Close()
	}

	// Validate each requested target binding, then deduplicate and sort lease keys
	// lexicographically to guarantee deadlock-free PostgreSQL lock ordering.
	type resolvedItem struct {
		key       leaseKey
		targetIdx int
		invalid   string
	}
	resolved := make([]resolvedItem, len(in.Targets))
	keyOrder := make([]leaseKey, 0, len(in.Targets))
	seenKey := map[leaseKey]bool{}
	for i, item := range in.Targets {
		p, ok := projectsBySlug[item.Slug]
		if !ok {
			resolved[i] = resolvedItem{targetIdx: -1, invalid: "项目不存在或非群活码"}
			continue
		}
		tIdx, _, errMsg := inspectTargetBinding(p, item.TargetID, item.ExternalKey)
		if errMsg != "" {
			resolved[i] = resolvedItem{targetIdx: -1, invalid: errMsg}
			continue
		}
		k := leaseKey{slug: item.Slug, scopeKey: item.ExternalKey}
		resolved[i] = resolvedItem{key: k, targetIdx: tIdx}
		if !seenKey[k] {
			seenKey[k] = true
			keyOrder = append(keyOrder, k)
		}
	}
	sort.Slice(keyOrder, func(i, j int) bool {
		if keyOrder[i].slug != keyOrder[j].slug {
			return keyOrder[i].slug < keyOrder[j].slug
		}
		return keyOrder[i].scopeKey < keyOrder[j].scopeKey
	})

	type leaseOutcome struct {
		role         string
		epoch        int64
		token        string
		expiresAt    int64
		holderID     string
		holderName   string
		penaltyUntil int64
	}
	outcomes := make(map[leaseKey]leaseOutcome, len(keyOrder))
	expiresAt := now + int64(ttl)

	for _, k := range keyOrder {
		penMap := penalties[k]
		myPenalty := int64(0)
		if penMap != nil {
			myPenalty = penMap[workerID]
		}
		if !in.ForceClaim && myPenalty > now && otherHealthyPeersForSlug(workers, k.slug, workerID, penMap) > 0 {
			var holderID string
			var exp int64
			if found(q.row(`SELECT holder_id,expires_at FROM sync_leases
				WHERE owner=$1 AND slug=$2 AND scope_kind='target' AND scope_key=$3 AND expires_at>$4`,
				q.user.ID, k.slug, k.scopeKey, now).Scan(&holderID, &exp)) {
				hName := workerNames[holderID]
				if hName == "" {
					hName = holderID
				}
				outcomes[k] = leaseOutcome{
					role:         "penalized",
					holderID:     holderID,
					holderName:   hName,
					expiresAt:    exp,
					penaltyUntil: myPenalty,
				}
			} else {
				outcomes[k] = leaseOutcome{
					role:         "penalized",
					penaltyUntil: myPenalty,
				}
			}
			continue
		}

		role, epoch, leaseTok, leaseExp, holderID, holderName := q.acquireOrReadTargetLease(
			k.slug, k.scopeKey, workerID, name, workerNames, now, expiresAt, in.ForceClaim,
		)
		if in.ForceClaim && role == "active" && myPenalty > now {
			q.exec(`DELETE FROM sync_penalties
				WHERE owner=$1 AND slug=$2 AND scope_kind='target' AND scope_key=$3 AND worker_id=$4`,
				q.user.ID, k.slug, k.scopeKey, workerID)
		}
		outcomes[k] = leaseOutcome{
			role:       role,
			epoch:      epoch,
			token:      leaseTok,
			expiresAt:  leaseExp,
			holderID:   holderID,
			holderName: holderName,
		}
	}

	targetResults := make([]syncPollTargetResult, len(in.Targets))
	for i, item := range in.Targets {
		resItem := resolved[i]
		if resItem.invalid != "" {
			targetResults[i] = syncPollTargetResult{
				Slug:        item.Slug,
				TargetID:    item.TargetID,
				ExternalKey: item.ExternalKey,
				Role:        "invalid",
				Error:       resItem.invalid,
			}
			continue
		}
		p := projectsBySlug[item.Slug]
		out := outcomes[resItem.key]
		var snap syncTargetSnapshot
		if resItem.targetIdx >= 0 {
			snap = makeSyncTargetSnapshot(p.Targets[resItem.targetIdx], liveAssets)
		} else {
			snap = syncTargetSnapshot{
				TargetID:    item.TargetID,
				ExternalKey: item.ExternalKey,
				Exists:      false,
			}
		}
		targetResults[i] = syncPollTargetResult{
			Slug:         item.Slug,
			TargetID:     item.TargetID,
			ExternalKey:  item.ExternalKey,
			ScopeKey:     resItem.key.scopeKey,
			Role:         out.role,
			LeaseEpoch:   out.epoch,
			LeaseToken:   out.token,
			ExpiresAt:    out.expiresAt,
			HolderID:     out.holderID,
			HolderName:   out.holderName,
			PenaltyUntil: out.penaltyUntil,
			Target:       snap,
		}
	}

	// Load auto-create state across managed slugs.
	acBySlug := map[string][]syncAutoCreateSnapshot{}
	if len(validSlugs) > 0 {
		rs := q.rows(`SELECT slug,group_name,next_index,created_count,last_attempt_at,last_created_at,
			last_created_room_id,last_created_target_id,last_created_by,in_flight_worker,in_flight_expires_at
			FROM sync_auto_create_state WHERE owner=$1 AND slug=ANY($2::text[]) ORDER BY slug,group_name`,
			q.user.ID, validSlugs)
		for rs.Next() {
			var s syncAutoCreateSnapshot
			check(rs.Scan(&s.Slug, &s.GroupName, &s.NextIndex, &s.CreatedCount, &s.LastAttemptAt, &s.LastCreatedAt,
				&s.LastCreatedRoomID, &s.LastCreatedTargetID, &s.LastCreatedBy, &s.InFlightWorker, &s.InFlightExpiresAt))
			if s.InFlightExpiresAt <= now {
				s.InFlightWorker = ""
				s.InFlightExpiresAt = 0
			}
			acBySlug[s.Slug] = append(acBySlug[s.Slug], s)
		}
		check(rs.Err())
		rs.Close()
	}

	projectSnapshots := make([]syncProjectSnapshot, 0, len(validSlugs))
	anyDrift := false
	for _, slug := range validSlugs {
		p := projectsBySlug[slug]
		snaps := make([]syncTargetSnapshot, len(p.Targets))
		for i, t := range p.Targets {
			snaps[i] = makeSyncTargetSnapshot(t, liveAssets)
		}
		acList := acBySlug[slug]
		if acList == nil {
			acList = []syncAutoCreateSnapshot{}
		}
		onlinePeers, drift := detectConfigDrift(workers, slug)
		if drift {
			anyDrift = true
		}
		projectSnapshots = append(projectSnapshots, syncProjectSnapshot{
			Slug:             p.Slug,
			Title:            p.Title,
			Disabled:         p.Disabled,
			Tabs:             p.Tabs,
			Targets:          snaps,
			AutoCreateStates: acList,
			OnlinePeerCount:  onlinePeers,
			ConfigDrift:      drift,
		})
	}

	peerViews := make([]syncPeerInfo, 0, len(workers))
	for _, w := range workers {
		relevant := len(validSlugs) == 0 || w.WorkerID == workerID
		if !relevant {
			for _, s := range validSlugs {
				if slices.Contains(w.Meta.Slugs, s) {
					relevant = true
					break
				}
			}
		}
		if !relevant {
			continue
		}
		peerViews = append(peerViews, syncPeerInfo{
			WorkerID:    w.WorkerID,
			Name:        w.Name,
			AccountHint: w.AccountHint,
			Version:     w.Version,
			Status:      w.Status,
			Online:      w.Online,
			RuleDigest:  w.RuleDigest,
			LastSeenAt:  w.LastSeenAt,
		})
	}

	q.send(syncPollResponse{
		ServerNow:    now,
		PollInterval: syncDefaultPollInterval,
		LeaseTTL:     ttl,
		Targets:      targetResults,
		Projects:     projectSnapshots,
		Peers:        peerViews,
		ConfigDrift:  anyDrift,
	})
}

func (q *request) syncYield() {
	q.loginSyncControl("group:update")
	var in syncYieldInput
	decode(q.r, &in)

	workerID := validateSyncWorkerID(in.WorkerID)
	reason := sanitizeSyncText(in.Reason, 500, "让权原因过长")
	require(len(in.Items) <= syncMaxYieldItems, "单次让权项不能超过 200")
	now := q.unix()

	var released, penalized int64
	if in.LeavesAll {
		var rawMeta string
		if found(q.row("SELECT meta FROM sync_workers WHERE owner=$1 AND worker_id=$2 FOR UPDATE", q.user.ID, workerID).Scan(&rawMeta)) {
			var meta syncWorkerMeta
			_ = json.Unmarshal([]byte(rawMeta), &meta)
			if reason != "" {
				meta.LastError = reason
			}
			q.exec("UPDATE sync_workers SET status='offline', last_seen_at=$3, offline_notified_at=$3, meta=$4 WHERE owner=$1 AND worker_id=$2",
				q.user.ID, workerID, now, encode(meta))
		}
		res := q.exec("DELETE FROM sync_leases WHERE owner=$1 AND holder_id=$2", q.user.ID, workerID)
		n, _ := res.RowsAffected()
		released += n
	}

	if len(in.Items) > 0 {
		slugSet := map[string]bool{}
		slugs := make([]string, 0, len(in.Items))
		for i := range in.Items {
			in.Items[i].Slug = strings.TrimSpace(in.Items[i].Slug)
			if in.Items[i].Slug != "" && !slugSet[in.Items[i].Slug] {
				slugSet[in.Items[i].Slug] = true
				slugs = append(slugs, in.Items[i].Slug)
			}
		}
		validSlug := map[string]bool{}
		if len(slugs) > 0 {
			rs := q.rows("SELECT slug FROM projects WHERE owner=$1 AND kind='group' AND slug=ANY($2::text[])", q.user.ID, slugs)
			for rs.Next() {
				var s string
				check(rs.Scan(&s))
				validSlug[s] = true
			}
			check(rs.Err())
			rs.Close()
		}
		for _, item := range in.Items {
			if !validSlug[item.Slug] {
				continue
			}
			scopeKind := strings.TrimSpace(item.ScopeKind)
			if scopeKind == "" {
				scopeKind = "target"
			}
			require(scopeKind == "target" || scopeKind == "auto_create", "无效的让权作用域类型")
			var scopeKey string
			if scopeKind == "target" {
				scopeKey = validateExternalKey(item.ScopeKey)
			} else {
				scopeKey = sanitizeSyncText(item.ScopeKey, 40, "分组名称不能超过 40 字")
			}
			itemReason := sanitizeSyncText(item.Reason, 500, "让权原因过长")
			if itemReason == "" {
				itemReason = reason
			}
			res := q.exec(`DELETE FROM sync_leases
				WHERE owner=$1 AND slug=$2 AND scope_kind=$3 AND scope_key=$4 AND holder_id=$5`,
				q.user.ID, item.Slug, scopeKind, scopeKey, workerID)
			n, _ := res.RowsAffected()
			released += n

			if item.PenaltySeconds > 0 {
				sec := item.PenaltySeconds
				if sec > syncMaxPenaltySeconds {
					sec = syncMaxPenaltySeconds
				}
				q.exec(`INSERT INTO sync_penalties(owner,slug,scope_kind,scope_key,worker_id,until_at,reason)
					VALUES($1,$2,$3,$4,$5,$6,$7)
					ON CONFLICT (owner,slug,scope_kind,scope_key,worker_id) DO UPDATE SET
						until_at=GREATEST(sync_penalties.until_at, excluded.until_at),
						reason=excluded.reason`,
					q.user.ID, item.Slug, scopeKind, scopeKey, workerID, now+int64(sec), itemReason)
				penalized++
			}
		}
	}

	q.send(object{
		"Released":  released,
		"Penalized": penalized,
		"ServerNow": now,
	})
}

func matchingAutoCreateTargets(p Project, groupName string) []Target {
	out := make([]Target, 0, len(p.Targets))
	for _, t := range p.Targets {
		if t.Disabled {
			continue
		}
		if groupName != "" && t.Group != groupName {
			continue
		}
		out = append(out, t)
	}
	return out
}

func (q *request) syncAutoCreateClaim() {
	q.login()
	p := q.owned(q.r.PathValue("slug"))
	require(p.Kind == "group", "仅群活码支持自动建群协调")
	q.need("group:update")

	var in autoCreateClaimInput
	decode(q.r, &in)

	workerID := validateSyncWorkerID(in.WorkerID)
	groupName := sanitizeSyncText(in.GroupName, 40, "分组名称不能超过 40 字")
	if p.Tabs {
		require(groupName != "", "开启分组标签页后，自动建群策略必须指定分组名称")
	}
	threshold := in.TriggerThreshold
	if threshold == 0 {
		threshold = 200
	}
	require(threshold > 0 && threshold <= 500, "触发建群人数阈值必须为 1 至 500")
	maxRooms := in.MaxAutoRooms
	if maxRooms == 0 {
		maxRooms = 10
	}
	require(maxRooms >= 1 && maxRooms <= 50, "最多自动建群数量必须为 1 至 50")
	cooldownMins := in.CooldownMinutes
	if cooldownMins == 0 {
		cooldownMins = 30
	}
	require(cooldownMins >= 1 && cooldownMins <= 10080, "自动建群冷却时间必须为 1 至 10080 分钟")
	localNext := in.LocalNextIndex
	if localNext <= 0 {
		localNext = 1
	}
	require(localNext <= 99999, "自动建群起始编号无效")
	leaseTTL := in.LeaseTTL
	if leaseTTL <= 0 {
		leaseTTL = syncAutoCreateLeaseTTL
	}
	if leaseTTL < syncMinAutoCreateLeaseTTL {
		leaseTTL = syncMinAutoCreateLeaseTTL
	} else if leaseTTL > syncMaxAutoCreateLeaseTTL {
		leaseTTL = syncMaxAutoCreateLeaseTTL
	}

	now := q.unix()
	q.auditTarget = p.Slug
	if groupName != "" {
		q.auditTarget += "/" + groupName
	}

	if p.Disabled || (p.Expires > 0 && p.Expires <= now) {
		q.send(object{"Granted": false, "Reason": "project_inactive", "ServerNow": now})
		return
	}

	matching := matchingAutoCreateTargets(p, groupName)
	if len(matching) == 0 {
		q.send(object{"Granted": false, "Reason": "no_enabled_targets", "ServerNow": now})
		return
	}
	if len(p.Targets) >= 100 {
		q.send(object{"Granted": false, "Reason": "project_target_limit", "ServerNow": now})
		return
	}
	available := []object{}
	for _, t := range matching {
		if t.MemberUpdatedAt <= 0 {
			q.send(object{"Granted": false, "Reason": "member_count_unknown", "TargetID": t.ID, "ServerNow": now})
			return
		}
		if t.MemberCount < threshold {
			available = append(available, object{
				"TargetID":    t.ID,
				"ExternalKey": t.ExternalKey,
				"Label":       t.Label,
				"MemberCount": t.MemberCount,
			})
		}
	}
	if len(available) > 0 {
		q.send(object{"Granted": false, "Reason": "target_not_full", "AvailableTargets": available, "ServerNow": now})
		return
	}

	// Ensure state row exists and lock it for this (owner, slug, groupName) scope.
	q.exec(`INSERT INTO sync_auto_create_state(owner,slug,group_name,next_index)
		VALUES($1,$2,$3,$4) ON CONFLICT (owner,slug,group_name) DO NOTHING`,
		q.user.ID, p.Slug, groupName, localNext)

	var nextIdx, createdCount, inFlightIdx int
	var lastAttemptAt, lastCreatedAt, inFlightExp int64
	var lastRoomID, lastTargetID, inFlightWorker, inFlightTok string
	check(q.row(`SELECT next_index,created_count,last_attempt_at,last_created_at,
		last_created_room_id,last_created_target_id,in_flight_worker,in_flight_token,in_flight_index,in_flight_expires_at
		FROM sync_auto_create_state WHERE owner=$1 AND slug=$2 AND group_name=$3 FOR UPDATE`,
		q.user.ID, p.Slug, groupName).Scan(
		&nextIdx, &createdCount, &lastAttemptAt, &lastCreatedAt,
		&lastRoomID, &lastTargetID, &inFlightWorker, &inFlightTok, &inFlightIdx, &inFlightExp,
	))

	// If a previous in-flight claim expired without commit/release, apply scope-wide cooldown
	// before allowing a new claim, while preserving in_flight_token during cooldown so the
	// original worker can still commit a real room recovered from pending_room_id.
	expiredInFlight := inFlightWorker != "" && inFlightExp > 0 && inFlightExp <= now
	effectiveAttempt := lastAttemptAt
	if expiredInFlight && inFlightExp > effectiveAttempt {
		effectiveAttempt = inFlightExp
	}

	if inFlightWorker != "" && inFlightExp > now {
		q.send(object{
			"Granted":           false,
			"Reason":            "in_flight",
			"InFlightWorker":    inFlightWorker,
			"InFlightExpiresAt": inFlightExp,
			"ServerNow":         now,
		})
		return
	}
	if createdCount >= maxRooms {
		q.send(object{
			"Granted":      false,
			"Reason":       "max_reached",
			"CreatedCount": createdCount,
			"MaxAutoRooms": maxRooms,
			"ServerNow":    now,
		})
		return
	}
	cooldownSecs := int64(cooldownMins) * 60
	lastTS := lastCreatedAt
	if effectiveAttempt > lastTS {
		lastTS = effectiveAttempt
	}
	if lastTS > 0 && now < lastTS+cooldownSecs {
		q.send(object{
			"Granted":           false,
			"Reason":            "cooldown",
			"RetryAfterSeconds": (lastTS + cooldownSecs) - now,
			"ServerNow":         now,
		})
		return
	}
	if expiredInFlight {
		inFlightWorker, inFlightTok, inFlightIdx, inFlightExp = "", "", 0, 0
		lastAttemptAt = effectiveAttempt
		q.exec(`UPDATE sync_auto_create_state
			SET last_attempt_at=$4, in_flight_worker='', in_flight_token='', in_flight_index=0, in_flight_expires_at=0
			WHERE owner=$1 AND slug=$2 AND group_name=$3`,
			q.user.ID, p.Slug, groupName, lastAttemptAt)
	}

	// Enforce per-worker penalty unconditionally for auto_create to avoid spamming create_room.
	var penaltyUntil int64
	if found(q.row(`SELECT until_at FROM sync_penalties
		WHERE owner=$1 AND slug=$2 AND scope_kind='auto_create' AND scope_key=$3 AND worker_id=$4 AND until_at>$5`,
		q.user.ID, p.Slug, groupName, workerID, now).Scan(&penaltyUntil)) {
		q.send(object{
			"Granted":           false,
			"Reason":            "worker_penalized",
			"RetryAfterSeconds": penaltyUntil - now,
			"ServerNow":         now,
		})
		return
	}

	allocated := nextIdx
	if localNext > allocated {
		allocated = localNext
	}
	if allocated < 1 {
		allocated = 1
	}
	claimToken := token(16)
	expiresAt := now + int64(leaseTTL)
	q.exec(`UPDATE sync_auto_create_state
		SET next_index=$4, in_flight_worker=$5, in_flight_token=$6, in_flight_index=$7, in_flight_expires_at=$8
		WHERE owner=$1 AND slug=$2 AND group_name=$3`,
		q.user.ID, p.Slug, groupName, allocated, workerID, claimToken, allocated, expiresAt)

	q.send(object{
		"Granted":        true,
		"ClaimToken":     claimToken,
		"AllocatedIndex": allocated,
		"CreatedCount":   createdCount,
		"ExpiresAt":      expiresAt,
		"ServerNow":      now,
	})
}

func (q *request) syncAutoCreateRelease() {
	q.login()
	p := q.owned(q.r.PathValue("slug"))
	require(p.Kind == "group", "仅群活码支持自动建群协调")
	q.need("group:update")

	var in autoCreateReleaseInput
	decode(q.r, &in)

	workerID := validateSyncWorkerID(in.WorkerID)
	groupName := sanitizeSyncText(in.GroupName, 40, "分组名称不能超过 40 字")
	claimToken := strings.TrimSpace(in.ClaimToken)
	require(claimToken != "" && len(claimToken) <= 64, "建群票据无效")
	outcome := strings.TrimSpace(in.Outcome)
	require(outcome == "failed_before_create" || outcome == "unknown_timeout", "释放结果必须为 failed_before_create 或 unknown_timeout")
	cooldownMins := in.CooldownMinutes
	if cooldownMins <= 0 {
		cooldownMins = 30
	}
	require(cooldownMins >= 1 && cooldownMins <= 10080, "冷却时间无效")
	errText := sanitizeSyncText(in.Error, 500, "错误信息过长")

	now := q.unix()
	q.auditTarget = p.Slug
	if groupName != "" {
		q.auditTarget += "/" + groupName
	}

	var curWorker, curToken string
	if !found(q.row(`SELECT in_flight_worker,in_flight_token FROM sync_auto_create_state
		WHERE owner=$1 AND slug=$2 AND group_name=$3 FOR UPDATE`,
		q.user.ID, p.Slug, groupName).Scan(&curWorker, &curToken)) {
		q.send(object{"Released": false, "ServerNow": now})
		return
	}
	if curWorker != workerID || curToken != claimToken {
		q.send(object{"Released": false, "ServerNow": now})
		return
	}

	if outcome == "unknown_timeout" {
		// Scope-wide cooldown to prevent another peer from double-creating when outcome is uncertain.
		q.exec(`UPDATE sync_auto_create_state
			SET last_attempt_at=$4, in_flight_worker='', in_flight_token='', in_flight_index=0, in_flight_expires_at=0
			WHERE owner=$1 AND slug=$2 AND group_name=$3`,
			q.user.ID, p.Slug, groupName, now)
	} else {
		// Definite failure before creating room: clear in-flight lock and penalize ONLY this worker
		// so any healthy peer can step in on its next poll.
		q.exec(`UPDATE sync_auto_create_state
			SET in_flight_worker='', in_flight_token='', in_flight_index=0, in_flight_expires_at=0
			WHERE owner=$1 AND slug=$2 AND group_name=$3`,
			q.user.ID, p.Slug, groupName)
		penaltySecs := int64(cooldownMins) * 60
		if penaltySecs > syncMaxPenaltySeconds {
			penaltySecs = syncMaxPenaltySeconds
		}
		q.exec(`INSERT INTO sync_penalties(owner,slug,scope_kind,scope_key,worker_id,until_at,reason)
			VALUES($1,$2,'auto_create',$3,$4,$5,$6)
			ON CONFLICT (owner,slug,scope_kind,scope_key,worker_id) DO UPDATE SET
				until_at=GREATEST(sync_penalties.until_at, excluded.until_at),
				reason=excluded.reason`,
			q.user.ID, p.Slug, groupName, workerID, now+penaltySecs, errText)
	}

	q.send(object{"Released": true, "Outcome": outcome, "ServerNow": now})
}

func (q *request) syncStatus() {
	q.login()
	q.allow("group")
	q.need("group:read")

	filterSlug := strings.TrimSpace(q.r.URL.Query().Get("slug"))
	existingGroupSlugs := map[string]bool{}
	if filterSlug != "" {
		p := q.owned(filterSlug)
		require(p.Kind == "group", "仅群活码支持查看同步节点")
		existingGroupSlugs[filterSlug] = true
	} else {
		rs := q.rows("SELECT slug FROM projects WHERE owner=$1 AND kind='group'", q.user.ID)
		for rs.Next() {
			var s string
			check(rs.Scan(&s))
			existingGroupSlugs[s] = true
		}
		check(rs.Err())
		rs.Close()
	}

	now := q.unix()
	workers := q.loadOwnerWorkers(now)
	workerNames := make(map[string]string, len(workers))
	for i := range workers {
		// Filter out deleted projects from stale offline worker metadata.
		filtered := make([]string, 0, len(workers[i].Meta.Slugs))
		for _, s := range workers[i].Meta.Slugs {
			if existingGroupSlugs[s] {
				filtered = append(filtered, s)
			}
		}
		workers[i].Meta.Slugs = filtered
		workerNames[workers[i].WorkerID] = workers[i].Name
	}

	leaseCounts := map[string]int{}
	leasesBySlug := map[string][]syncLeaseView{}
	func() {
		stmt := `SELECT slug,scope_kind,scope_key,holder_id,epoch,expires_at FROM sync_leases WHERE owner=$1`
		args := []any{q.user.ID}
		if filterSlug != "" {
			stmt += ` AND slug=$2`
			args = append(args, filterSlug)
		}
		stmt += ` ORDER BY slug,scope_kind,scope_key`
		rs := q.rows(stmt, args...)
		defer rs.Close()
		for rs.Next() {
			var lv syncLeaseView
			check(rs.Scan(&lv.Slug, &lv.ScopeKind, &lv.ScopeKey, &lv.HolderID, &lv.Epoch, &lv.ExpiresAt))
			lv.Active = lv.ExpiresAt > now
			lv.HolderName = workerNames[lv.HolderID]
			if lv.HolderName == "" {
				lv.HolderName = lv.HolderID
			}
			if lv.Active {
				leaseCounts[lv.HolderID]++
			}
			leasesBySlug[lv.Slug] = append(leasesBySlug[lv.Slug], lv)
		}
		check(rs.Err())
	}()

	acBySlug := map[string][]syncAutoCreateSnapshot{}
	func() {
		stmt := `SELECT slug,group_name,next_index,created_count,last_attempt_at,last_created_at,
			last_created_room_id,last_created_target_id,last_created_by,in_flight_worker,in_flight_expires_at
			FROM sync_auto_create_state WHERE owner=$1`
		args := []any{q.user.ID}
		if filterSlug != "" {
			stmt += ` AND slug=$2`
			args = append(args, filterSlug)
		}
		stmt += ` ORDER BY slug,group_name`
		rs := q.rows(stmt, args...)
		defer rs.Close()
		for rs.Next() {
			var s syncAutoCreateSnapshot
			check(rs.Scan(&s.Slug, &s.GroupName, &s.NextIndex, &s.CreatedCount, &s.LastAttemptAt, &s.LastCreatedAt,
				&s.LastCreatedRoomID, &s.LastCreatedTargetID, &s.LastCreatedBy, &s.InFlightWorker, &s.InFlightExpiresAt))
			if s.InFlightExpiresAt <= now {
				s.InFlightWorker = ""
				s.InFlightExpiresAt = 0
			}
			acBySlug[s.Slug] = append(acBySlug[s.Slug], s)
		}
		check(rs.Err())
	}()

	slugSet := map[string]bool{}
	if filterSlug != "" {
		slugSet[filterSlug] = true
	} else {
		for _, w := range workers {
			for _, s := range w.Meta.Slugs {
				slugSet[s] = true
			}
		}
		for s := range leasesBySlug {
			if existingGroupSlugs[s] {
				slugSet[s] = true
			}
		}
		for s := range acBySlug {
			if existingGroupSlugs[s] {
				slugSet[s] = true
			}
		}
	}

	workerViews := make([]syncWorkerStatusView, 0, len(workers))
	for _, w := range workers {
		if filterSlug != "" && !slices.Contains(w.Meta.Slugs, filterSlug) {
			continue
		}
		slugs := w.Meta.Slugs
		if slugs == nil {
			slugs = []string{}
		}
		workerViews = append(workerViews, syncWorkerStatusView{
			WorkerID:     w.WorkerID,
			Name:         w.Name,
			AccountHint:  w.AccountHint,
			Version:      w.Version,
			KeyID:        w.KeyID,
			IP:           w.IP,
			Status:       w.Status,
			Online:       w.Online,
			RuleDigest:   w.RuleDigest,
			LastSeenAt:   w.LastSeenAt,
			Slugs:        slugs,
			ActiveLeases: leaseCounts[w.WorkerID],
			LastError:    w.Meta.LastError,
		})
	}

	sortedSlugs := make([]string, 0, len(slugSet))
	for s := range slugSet {
		sortedSlugs = append(sortedSlugs, s)
	}
	sort.Strings(sortedSlugs)

	projectViews := make(map[string]syncProjectStatusView, len(sortedSlugs))
	for _, slug := range sortedSlugs {
		onlineCnt, drift := detectConfigDrift(workers, slug)
		totalCnt := 0
		for _, w := range workers {
			if slices.Contains(w.Meta.Slugs, slug) {
				totalCnt++
			}
		}
		leases := leasesBySlug[slug]
		if leases == nil {
			leases = []syncLeaseView{}
		}
		ac := acBySlug[slug]
		if ac == nil {
			ac = []syncAutoCreateSnapshot{}
		}
		projectViews[slug] = syncProjectStatusView{
			Slug:             slug,
			OnlineWorkers:    onlineCnt,
			TotalWorkers:     totalCnt,
			ConfigDrift:      drift,
			Leases:           leases,
			AutoCreateStates: ac,
		}
	}

	q.send(object{
		"ServerNow":        now,
		"PollInterval":     syncDefaultPollInterval,
		"LeaseTTL":         syncDefaultLeaseTTL,
		"OfflineThreshold": syncOfflineThreshold,
		"Workers":          workerViews,
		"Projects":         projectViews,
	})
}

func (q *request) deleteSyncWorker() {
	q.login()
	q.allow("group")
	q.need("group:update")
	workerID := validateSyncWorkerID(q.r.PathValue("id"))
	res := q.exec("DELETE FROM sync_workers WHERE owner=$1 AND worker_id=$2", q.user.ID, workerID)
	if n, _ := res.RowsAffected(); n == 0 {
		fail(404, "同步节点不存在")
	}
	q.exec("DELETE FROM sync_leases WHERE owner=$1 AND holder_id=$2", q.user.ID, workerID)
	q.exec("DELETE FROM sync_penalties WHERE owner=$1 AND worker_id=$2", q.user.ID, workerID)
	q.auditTarget = workerID
	q.send(object{"Deleted": workerID})
}

type syncOfflineAlert struct {
	Subject string
	Title   string
	Message string
}

// runSyncMaintenance cleans expired leases/penalties/retired assets and emits
// deduplicated offline alerts for workers whose heartbeat expired.
func (a *app) runSyncMaintenance(ctx context.Context) []syncOfflineAlert {
	if a == nil || a.db == nil {
		return nil
	}
	now := a.now().Unix()

	if _, err := a.db.ExecContext(ctx, "DELETE FROM sync_leases WHERE expires_at<=$1", now-syncLeasePruneAge); err != nil {
		log.Printf("cleanup sync_leases failed: %v", err)
	}
	if _, err := a.db.ExecContext(ctx, "DELETE FROM sync_penalties WHERE until_at<=$1", now); err != nil {
		log.Printf("cleanup sync_penalties failed: %v", err)
	}
	a.cleanupRetiredAssets(ctx, now)
	alerts := a.detectOfflineWorkers(ctx, now)
	for _, al := range alerts {
		notifySyncAlertAsync(al.Subject, al.Title, al.Message)
	}
	return alerts
}

func (a *app) cleanupRetiredAssets(ctx context.Context, now int64) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("cleanup retired_assets begin failed: %v", err)
		return
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, "SELECT asset_id, owner FROM retired_assets WHERE delete_at<=$1 LIMIT 200 FOR UPDATE SKIP LOCKED", now)
	if err != nil {
		log.Printf("cleanup retired_assets query failed: %v", err)
		return
	}
	type item struct {
		assetID string
		owner   int
	}
	var batch []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.assetID, &it.owner); err == nil {
			batch = append(batch, it)
		}
	}
	rows.Close()
	if len(batch) == 0 {
		return
	}

	for _, it := range batch {
		path := "/media/" + it.assetID
		var used bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE owner=$1 AND (
			data->>'Cover'=$2 OR EXISTS(
				SELECT 1 FROM jsonb_array_elements(COALESCE(data->'Targets','[]'::jsonb)) AS t WHERE t->>'Image'=$2
			)
		))`, it.owner, path).Scan(&used); err != nil {
			log.Printf("cleanup retired_assets ref check failed: %v", err)
			continue
		}
		if used {
			_, _ = tx.ExecContext(ctx, "DELETE FROM retired_assets WHERE asset_id=$1", it.assetID)
		} else {
			_, _ = tx.ExecContext(ctx, "DELETE FROM assets WHERE id=$1 AND owner=$2", it.assetID, it.owner)
		}
	}
	if err := tx.Commit(); err != nil {
		log.Printf("cleanup retired_assets commit failed: %v", err)
	}
}

func (a *app) detectOfflineWorkers(ctx context.Context, now int64) []syncOfflineAlert {
	cutoff := now - syncOfflineThreshold
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("detect offline workers begin failed: %v", err)
		return nil
	}
	defer tx.Rollback()

	type offlineRow struct {
		owner    int
		workerID string
		name     string
		meta     syncWorkerMeta
	}
	rows, err := tx.QueryContext(ctx, `UPDATE sync_workers
		SET status='offline', offline_notified_at=$1
		WHERE status <> 'offline' AND last_seen_at <= $2 AND offline_notified_at = 0
		RETURNING owner, worker_id, name, meta`, now, cutoff)
	if err != nil {
		log.Printf("detect offline workers update failed: %v", err)
		return nil
	}
	var transitioned []offlineRow
	for rows.Next() {
		var r offlineRow
		var rawMeta string
		if err := rows.Scan(&r.owner, &r.workerID, &r.name, &rawMeta); err == nil {
			_ = json.Unmarshal([]byte(rawMeta), &r.meta)
			transitioned = append(transitioned, r)
		}
	}
	rows.Close()
	if len(transitioned) == 0 {
		return nil
	}

	alerts := make([]syncOfflineAlert, 0, len(transitioned))
	for _, r := range transitioned {
		if len(r.meta.Slugs) == 0 {
			continue
		}
		var remainingSlugs [][]string
		peerRows, err := tx.QueryContext(ctx, `SELECT meta FROM sync_workers
			WHERE owner=$1 AND status <> 'offline' AND last_seen_at > $2`, r.owner, cutoff)
		if err == nil {
			for peerRows.Next() {
				var raw string
				if peerRows.Scan(&raw) == nil {
					var m syncWorkerMeta
					_ = json.Unmarshal([]byte(raw), &m)
					remainingSlugs = append(remainingSlugs, m.Slugs)
				}
			}
			peerRows.Close()
		}

		projRows, err := tx.QueryContext(ctx, `SELECT slug, COALESCE(data->>'Title', slug)
			FROM projects
			WHERE owner=$1 AND kind='group' AND slug=ANY($2::text[])
			  AND COALESCE((data->>'Notify')::boolean, false)`, r.owner, r.meta.Slugs)
		if err != nil {
			continue
		}
		type projInfo struct {
			slug, title string
		}
		var notifiedProjs []projInfo
		for projRows.Next() {
			var pi projInfo
			if projRows.Scan(&pi.slug, &pi.title) == nil {
				notifiedProjs = append(notifiedProjs, pi)
			}
		}
		projRows.Close()

		displayName := r.name
		if displayName == "" {
			displayName = r.workerID
		}
		for _, pi := range notifiedProjs {
			rem := 0
			for _, slugs := range remainingSlugs {
				if slices.Contains(slugs, pi.slug) {
					rem++
				}
			}
			if rem == 0 {
				alerts = append(alerts, syncOfflineAlert{
					Subject: "码枢 · 同步节点全部离线",
					Title:   pi.title,
					Message: fmt.Sprintf("群活码「%s」的同步节点「%s」已离线，当前无可用在线节点，自动同步已中断，请及时检查。", pi.title, displayName),
				})
			} else {
				alerts = append(alerts, syncOfflineAlert{
					Subject: "码枢 · 同步节点离线告警",
					Title:   pi.title,
					Message: fmt.Sprintf("群活码「%s」的同步节点「%s」已离线，剩余 %d 个在线节点将继续自动接管同步。", pi.title, displayName, rem),
				})
			}
		}
	}

	if err := tx.Commit(); err != nil {
		log.Printf("detect offline workers commit failed: %v", err)
		return nil
	}
	return alerts
}

// verifySyncCoordination enforces that every targets/sync call holds either a valid
// target lease (normal sync) or a valid auto-create claim (new auto-created room commit).
// Locks follow global order: projects -> sync_workers -> sync_auto_create_state -> sync_leases.
func (q *request) verifySyncCoordination(p Project, in targetSyncInput, now int64) (workerDisplay string, claim verifiedAutoCreateClaim) {
	workerID := validateSyncWorkerID(in.WorkerID)
	var wName string
	if found(q.row("SELECT name FROM sync_workers WHERE owner=$1 AND worker_id=$2 FOR UPDATE", q.user.ID, workerID).Scan(&wName)) && wName != "" {
		workerDisplay = wName
	} else {
		workerDisplay = workerID
	}

	hasLease := in.LeaseToken != "" || in.LeaseEpoch != nil
	hasClaim := in.AutoCreateClaimToken != ""
	require(hasLease != hasClaim, "同步请求必须且仅能提供一种协调凭证：目标租约（LeaseEpoch+LeaseToken）或建群票据（AutoCreateClaimToken）")

	if hasClaim {
		require(in.CreateIfMissing && in.TargetID == "", "提交自动建群结果必须开启 CreateIfMissing 且留空 TargetID")
		acGroup := ""
		if in.AutoCreateGroupName != nil {
			acGroup = sanitizeSyncText(*in.AutoCreateGroupName, 40, "分组名称不能超过 40 字")
		} else if in.Group != nil {
			acGroup = sanitizeSyncText(*in.Group, 40, "分组名称不能超过 40 字")
		}
		var curNext, curCount, inFlightIdx int
		var lastRoomID, lastCreatedBy, lastClaimTok, inFlightWorker, inFlightTok string
		if !found(q.row(`SELECT next_index,created_count,last_created_room_id,last_created_by,last_claim_token,
			in_flight_worker,in_flight_token,in_flight_index
			FROM sync_auto_create_state WHERE owner=$1 AND slug=$2 AND group_name=$3 FOR UPDATE`,
			q.user.ID, p.Slug, acGroup).Scan(&curNext, &curCount, &lastRoomID, &lastCreatedBy, &lastClaimTok,
			&inFlightWorker, &inFlightTok, &inFlightIdx)) {
			failCode(409, "claim_invalid", "自动建群票据不存在或已失效")
		}
		if lastRoomID == in.ExternalKey && lastCreatedBy == workerID && lastClaimTok != "" && lastClaimTok == in.AutoCreateClaimToken {
			return workerDisplay, verifiedAutoCreateClaim{
				active:        true,
				groupName:     acGroup,
				alreadyCommit: true,
				curNext:       curNext,
				curCount:      curCount,
			}
		}
		if inFlightWorker != workerID || inFlightTok != in.AutoCreateClaimToken {
			failCode(409, "claim_invalid", "自动建群票据已失效或已被其他节点占用")
		}
		return workerDisplay, verifiedAutoCreateClaim{
			active:      true,
			groupName:   acGroup,
			curNext:     curNext,
			curCount:    curCount,
			inFlightIdx: inFlightIdx,
		}
	}

	require(in.LeaseToken != "" && in.LeaseEpoch != nil && *in.LeaseEpoch > 0, "租约校验参数不完整")
	var holderID, leaseTok string
	var epoch, expiresAt int64
	ok := found(q.row(`SELECT holder_id,epoch,lease_token,expires_at FROM sync_leases
		WHERE owner=$1 AND slug=$2 AND scope_kind='target' AND scope_key=$3 FOR UPDATE`,
		q.user.ID, p.Slug, in.ExternalKey).Scan(&holderID, &epoch, &leaseTok, &expiresAt))
	if !ok || holderID != workerID || leaseTok != in.LeaseToken || epoch != *in.LeaseEpoch || expiresAt <= now {
		failCode(409, "lease_lost", "同步租约已失效，该目标已由其他节点接管")
	}
	newExp := now + syncDefaultLeaseTTL
	if expiresAt > newExp {
		newExp = expiresAt
	}
	q.exec(`UPDATE sync_leases SET renewed_at=$4, expires_at=$5
		WHERE owner=$1 AND slug=$2 AND scope_kind='target' AND scope_key=$3`,
		q.user.ID, p.Slug, in.ExternalKey, now, newExp)
	q.exec(`UPDATE sync_workers SET last_seen_at=$3, status='online', offline_notified_at=0
		WHERE owner=$1 AND worker_id=$2`, q.user.ID, workerID, now)
	return workerDisplay, verifiedAutoCreateClaim{}
}

// finalizeAutoCreateClaim commits verified auto-create state and grants initial lease on the new room.
func (q *request) finalizeAutoCreateClaim(p Project, in targetSyncInput, targetID string, claim verifiedAutoCreateClaim, now int64) (nextIndex, createdCount int, leaseEpoch int64, leaseToken string, leaseExp int64) {
	if !claim.active {
		return 0, 0, 0, "", 0
	}
	if claim.alreadyCommit {
		found(q.row(`SELECT epoch,lease_token,expires_at FROM sync_leases
			WHERE owner=$1 AND slug=$2 AND scope_kind='target' AND scope_key=$3 AND holder_id=$4 AND expires_at>$5`,
			q.user.ID, p.Slug, in.ExternalKey, in.WorkerID, now).Scan(&leaseEpoch, &leaseToken, &leaseExp))
		return claim.curNext, claim.curCount, leaseEpoch, leaseToken, leaseExp
	}

	nextIdx := claim.curNext
	if claim.inFlightIdx+1 > nextIdx {
		nextIdx = claim.inFlightIdx + 1
	}
	if nextIdx < 2 {
		nextIdx = 2
	}
	newCount := claim.curCount + 1
	q.exec(`UPDATE sync_auto_create_state
		SET next_index=$4, created_count=$5, last_attempt_at=$6, last_created_at=$6,
			last_created_room_id=$7, last_created_target_id=$8, last_created_by=$9, last_claim_token=$10,
			in_flight_worker='', in_flight_token='', in_flight_index=0, in_flight_expires_at=0
		WHERE owner=$1 AND slug=$2 AND group_name=$3`,
		q.user.ID, p.Slug, claim.groupName, nextIdx, newCount, now, in.ExternalKey, targetID, in.WorkerID, in.AutoCreateClaimToken)
	q.exec(`UPDATE sync_workers SET last_seen_at=$3, status='online', offline_notified_at=0
		WHERE owner=$1 AND worker_id=$2`, q.user.ID, in.WorkerID, now)

	initTok := token(16)
	initExp := now + syncDefaultLeaseTTL
	found(q.row(`INSERT INTO sync_leases(owner,slug,scope_kind,scope_key,holder_id,epoch,lease_token,acquired_at,renewed_at,expires_at)
		VALUES($1,$2,'target',$3,$4,1,$5,$6,$6,$7)
		ON CONFLICT (owner,slug,scope_kind,scope_key) DO UPDATE SET
			holder_id=EXCLUDED.holder_id,
			epoch=sync_leases.epoch+1,
			lease_token=EXCLUDED.lease_token,
			acquired_at=$6,
			renewed_at=$6,
			expires_at=$7
		WHERE sync_leases.expires_at <= $6 OR sync_leases.holder_id = EXCLUDED.holder_id
		RETURNING epoch,lease_token,expires_at`,
		q.user.ID, p.Slug, in.ExternalKey, in.WorkerID, initTok, now, initExp).Scan(&leaseEpoch, &leaseToken, &leaseExp))
	return nextIdx, newCount, leaseEpoch, leaseToken, leaseExp
}
