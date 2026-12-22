package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSyncHAHelpersUnit(t *testing.T) {
	if got := validateSyncWorkerID("  node-01:wx_a.1 "); got != "node-01:wx_a.1" {
		t.Fatalf("unexpected worker id: %q", got)
	}
	p := Project{
		Slug: "grp1",
		Kind: "group",
		Targets: []Target{
			{ID: "t1", ExternalKey: "10001@chatroom", Group: "微信", MemberCount: 200, MemberUpdatedAt: 100},
			{ID: "t2", ExternalKey: "", Group: "微信", Disabled: true, MemberCount: 10, MemberUpdatedAt: 100},
			{ID: "t3", ExternalKey: "10003@chatroom", Group: "支付宝", MemberCount: 50, MemberUpdatedAt: 100},
		},
	}
	if got := canonicalTargetScopeKey(p, "t1", ""); got != "10001@chatroom" {
		t.Fatalf("canonicalTargetScopeKey via TargetID -> ExternalKey = %q, want 10001@chatroom", got)
	}
	if got := canonicalTargetScopeKey(p, "t2", ""); got != "target:t2" {
		t.Fatalf("canonicalTargetScopeKey fallback = %q, want target:t2", got)
	}
	if got := canonicalTargetScopeKey(p, "t2", "20002@chatroom"); got != "20002@chatroom" {
		t.Fatalf("canonicalTargetScopeKey explicit ExternalKey = %q, want 20002@chatroom", got)
	}
	matched := matchingAutoCreateTargets(p, "微信")
	if len(matched) != 1 || matched[0].ID != "t1" {
		t.Fatalf("matchingAutoCreateTargets(微信) = %+v, want [t1]", matched)
	}
	matchedAll := matchingAutoCreateTargets(p, "")
	if len(matchedAll) != 2 {
		t.Fatalf("matchingAutoCreateTargets(all) len = %d, want 2", len(matchedAll))
	}

	workers := []syncWorkerRecord{
		{WorkerID: "w1", Online: true, RuleDigest: "aaa", Meta: syncWorkerMeta{Slugs: []string{"grp1"}}},
		{WorkerID: "w2", Online: true, RuleDigest: "bbb", Meta: syncWorkerMeta{Slugs: []string{"grp1"}}},
		{WorkerID: "w3", Online: false, RuleDigest: "ccc", Meta: syncWorkerMeta{Slugs: []string{"grp1"}}},
	}
	online, drift := detectConfigDrift(workers, "grp1")
	if online != 2 || !drift {
		t.Fatalf("detectConfigDrift = (%d, %v), want (2, true)", online, drift)
	}
	if n := otherHealthyPeersForSlug(workers, "grp1", "w1", nil); n != 1 {
		t.Fatalf("otherHealthyPeersForSlug = %d, want 1", n)
	}
	if n := otherHealthyPeersForSlug(workers, "grp1", "w1", map[string]int64{"w2": 999}); n != 0 {
		t.Fatalf("otherHealthyPeersForSlug with w2 penalized = %d, want 0", n)
	}
}

func TestLandingTemplateHidesSyncWorkerMetadata(t *testing.T) {
	p := Project{
		Slug:            "vip-ha",
		Kind:            "group",
		Title:           "官方交流群",
		Mode:            "sequence",
		ShowMemberCount: true,
	}
	items := []Target{{
		ID:              "t1",
		Label:           "1群",
		Image:           "https://example.org/media/0123456789abcdef0123456789abcdef",
		MemberCount:     166,
		MemberLimit:     200,
		MemberUpdatedAt: 1760000000,
		MemberSource:    "memory",
		SyncedBy:        "secret-internal-node-01",
		ExternalKey:     "secret_room_ha@chatroom",
	}}
	w := httptest.NewRecorder()
	render(w, 200, object{"P": p, "Items": items, "Cover": items[0].Image, "Receipt": "r1", "Online": false})
	html := w.Body.String()
	for _, secret := range []string{"secret-internal-node-01", "secret_room_ha@chatroom"} {
		if strings.Contains(html, secret) {
			t.Fatalf("landing HTML leaked sync metadata %q", secret)
		}
	}
}

func TestSyncHAPollStickyLeaseFailoverAndFencing(t *testing.T) {
	f := setup(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.FixedZone("CST", 8*3600))
	f.app.now = func() time.Time { return now }

	img1 := makeTestPNG(t, 20)
	img2 := makeTestPNG(t, 180)
	b64_1 := base64.StdEncoding.EncodeToString(img1)
	b64_2 := base64.StdEncoding.EncodeToString(img2)

	p := f.create(Project{
		Kind:   "group",
		Title:  "高可用交流群",
		Mode:   "sequence",
		Notify: true,
		Targets: []Target{
			{Label: "1群", URL: "https://example.org/r1", ExternalKey: "10001@chatroom", MemberLimit: 200},
			{Label: "2群", URL: "https://example.org/r2", ExternalKey: "10002@chatroom", MemberLimit: 200},
		},
	})
	t1, t2 := p.Targets[0].ID, p.Targets[1].ID

	// Create two API keys (one with strict quota to prove poll/yield do not spend quota).
	keyARes := parsed[map[string]string](t, f.call("POST", "/api/keys", Key{
		Name:   "node-a-key",
		Quota:  20,
		Scopes: []string{"group:read", "group:update", "assets:upload"},
	}, 200))
	keyA := *f
	keyA.auth = nil
	keyA.key = keyARes["Token"]

	keyB := f.scoped("group:read", "group:update", "assets:upload")

	pollPayload := func(workerID, name, digest string) object {
		return object{
			"WorkerID":    workerID,
			"Name":        name,
			"AccountHint": "wxid_" + workerID,
			"Version":     "4.1.16",
			"RuleDigest":  digest,
			"Targets": []object{
				{"Slug": p.Slug, "TargetID": t1, "ExternalKey": "10001@chatroom"},
				{"Slug": p.Slug, "TargetID": t2, "ExternalKey": "10002@chatroom"},
			},
		}
	}

	// 1. Worker A polls and acquires active leases for both targets.
	pollA1 := parsed[syncPollResponse](t, keyA.call("POST", "/api/sync/poll", pollPayload("worker-a", "节点A", "digest-v1"), 200))
	if pollA1.ServerNow != now.Unix() || pollA1.PollInterval != syncDefaultPollInterval || pollA1.LeaseTTL != syncDefaultLeaseTTL {
		t.Fatalf("unexpected pollA1 metadata: %+v", pollA1)
	}
	if len(pollA1.Targets) != 2 || pollA1.Targets[0].Role != "active" || pollA1.Targets[1].Role != "active" {
		t.Fatalf("expected worker-a active on both targets: %+v", pollA1.Targets)
	}
	if pollA1.Targets[0].LeaseEpoch != 1 || pollA1.Targets[0].LeaseToken == "" {
		t.Fatalf("expected epoch=1 and non-empty token: %+v", pollA1.Targets[0])
	}
	origToken1 := pollA1.Targets[0].LeaseToken

	// Verify poll did NOT consume key quota or write api_audit.
	for _, k := range parsed[[]Key](t, f.call("GET", "/api/keys", nil, 200)) {
		if k.ID == keyARes["ID"] && k.Used != 0 {
			t.Fatalf("sync poll consumed API key quota: used=%d", k.Used)
		}
	}
	auditBefore := parsed[[]AuditEntry](t, f.call("GET", "/api/audit", nil, 200))
	for _, entry := range auditBefore {
		if strings.Contains(entry.Operation, "/api/sync/poll") {
			t.Fatalf("sync poll should not spam api_audit: %+v", entry)
		}
	}

	// 2. Equal peer Worker B polls with identical rules -> becomes standby, does NOT get lease token.
	pollB1 := parsed[syncPollResponse](t, keyB.call("POST", "/api/sync/poll", pollPayload("worker-b", "节点B", "digest-v1"), 200))
	if pollB1.ConfigDrift {
		t.Fatalf("expected no config drift when rule digests match")
	}
	for _, item := range pollB1.Targets {
		if item.Role != "standby" || item.HolderID != "worker-a" || item.LeaseToken != "" {
			t.Fatalf("expected standby without token for worker-b: %+v", item)
		}
	}

	// 3. Worker A renews before expiry -> keeps same epoch & token.
	now = now.Add(25 * time.Second)
	pollA2 := parsed[syncPollResponse](t, keyA.call("POST", "/api/sync/poll", pollPayload("worker-a", "节点A", "digest-v1"), 200))
	if pollA2.Targets[0].Role != "active" || pollA2.Targets[0].LeaseEpoch != 1 || pollA2.Targets[0].LeaseToken != origToken1 {
		t.Fatalf("renewal should preserve epoch & token: %+v", pollA2.Targets[0])
	}

	// 4. Worker A syncs t1 with fencing token + AssetGraceSeconds=1800 (twice to test retired_assets).
	syncA1 := parsed[struct {
		Target          Target
		ImageChanged    bool
		RetiredOldAsset string
	}](t, keyA.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"TargetID":          t1,
		"ExternalKey":       "10001@chatroom",
		"MemberCount":       120,
		"MemberLimit":       200,
		"MemberSource":      "memory",
		"QRImageBase64":     b64_1,
		"WorkerID":          "worker-a",
		"LeaseEpoch":        1,
		"LeaseToken":        origToken1,
		"AssetGraceSeconds": 1800,
	}, 200))
	if !syncA1.ImageChanged || syncA1.Target.SyncedBy != "节点A" || syncA1.Target.MemberSource != "memory" {
		t.Fatalf("unexpected syncA1: %+v", syncA1)
	}
	asset1ID := strings.TrimPrefix(syncA1.Target.Image, "/media/")

	syncA2 := parsed[struct {
		Target          Target
		ImageChanged    bool
		DeletedOldAsset string
		RetiredOldAsset string
	}](t, keyA.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"TargetID":          t1,
		"ExternalKey":       "10001@chatroom",
		"MemberCount":       150,
		"MemberSource":      "memory",
		"QRImageBase64":     b64_2,
		"WorkerID":          "worker-a",
		"LeaseEpoch":        1,
		"LeaseToken":        origToken1,
		"AssetGraceSeconds": 1800,
	}, 200))
	if !syncA2.ImageChanged || syncA2.DeletedOldAsset != "" || syncA2.RetiredOldAsset != asset1ID {
		t.Fatalf("expected old asset retired instead of immediately deleted: %+v", syncA2)
	}
	// Old asset remains readable during grace period, yet hidden from user asset gallery.
	f.call("GET", "/media/"+asset1ID, nil, 200)
	for _, a := range parsed[[]Asset](t, f.call("GET", "/api/assets", nil, 200)) {
		if a.ID == asset1ID {
			t.Fatalf("retired asset %s should be hidden from /api/assets list", asset1ID)
		}
	}

	// 5. Simulate Worker A hard crash (advance beyond 75s TTL): Worker B takes over with Epoch 2.
	now = now.Add(80 * time.Second)
	pollB2 := parsed[syncPollResponse](t, keyB.call("POST", "/api/sync/poll", pollPayload("worker-b", "节点B", "digest-v1"), 200))
	if pollB2.Targets[0].Role != "active" || pollB2.Targets[0].LeaseEpoch != 2 || pollB2.Targets[0].LeaseToken == "" {
		t.Fatalf("expected worker-b takeover at epoch 2: %+v", pollB2.Targets[0])
	}
	if !pollB2.Targets[0].Target.HasLiveAsset || pollB2.Targets[0].Target.QRUpdatedAt == 0 || pollB2.Targets[0].Target.MemberCount != 150 {
		t.Fatalf("expected server freshness snapshot on takeover: %+v", pollB2.Targets[0].Target)
	}
	tokenB := pollB2.Targets[0].LeaseToken

	// 6. Stale Worker A wakes up and attempts write with old Epoch 1 -> rejected with 409 lease_lost.
	staleResp := keyA.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"TargetID":    t1,
		"ExternalKey": "10001@chatroom",
		"MemberCount": 110,
		"WorkerID":    "worker-a",
		"LeaseEpoch":  1,
		"LeaseToken":  origToken1,
	}, 409)
	var errObj map[string]string
	_ = json.Unmarshal(staleResp.Body.Bytes(), &errObj)
	if errObj["code"] != "lease_lost" {
		t.Fatalf("expected lease_lost code on stale write, got %+v", errObj)
	}

	// 7. Worker B syncs full group (200 via memory), then stale database fallback (192) is ignored.
	keyB.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"TargetID":     t1,
		"ExternalKey":  "10001@chatroom",
		"MemberCount":  200,
		"MemberSource": "memory",
		"WorkerID":     "worker-b",
		"LeaseEpoch":   2,
		"LeaseToken":   tokenB,
	}, 200)

	dbFallback := parsed[struct {
		MemberCountIgnored bool
		Warning            string
		Target             Target
	}](t, keyB.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"TargetID":     t1,
		"ExternalKey":  "10001@chatroom",
		"MemberCount":  192,
		"MemberSource": "database",
		"WorkerID":     "worker-b",
		"LeaseEpoch":   2,
		"LeaseToken":   tokenB,
	}, 200))
	if !dbFallback.MemberCountIgnored || dbFallback.Target.MemberCount != 200 || dbFallback.Warning == "" {
		t.Fatalf("expected stale database downgrade ignored: %+v", dbFallback)
	}

	// 8. Partial room failure yield: Worker B yields only 10002@chatroom with penalty.
	// Bring Worker A back online first so Worker B has a healthy peer to hand off to.
	keyA.call("POST", "/api/sync/poll", pollPayload("worker-a", "节点A", "digest-v2"), 200) // also tests ConfigDrift!
	yieldRes := parsed[struct{ Released, Penalized int }](t, keyB.call("POST", "/api/sync/yield", object{
		"WorkerID": "worker-b",
		"Items": []object{{
			"Slug":           p.Slug,
			"ScopeKind":      "target",
			"ScopeKey":       "10002@chatroom",
			"PenaltySeconds": 300,
			"Reason":         "已不在该群聊中",
		}},
	}, 200))
	if yieldRes.Released != 1 || yieldRes.Penalized != 1 {
		t.Fatalf("unexpected partial yield result: %+v", yieldRes)
	}
	pollB3 := parsed[syncPollResponse](t, keyB.call("POST", "/api/sync/poll", pollPayload("worker-b", "节点B", "digest-v1"), 200))
	if !pollB3.ConfigDrift {
		t.Fatalf("expected ConfigDrift=true when worker-a has digest-v2 and worker-b has digest-v1")
	}
	if pollB3.Targets[0].Role != "active" || pollB3.Targets[1].Role != "penalized" {
		t.Fatalf("expected worker-b active on r1 and penalized on r2: %+v", pollB3.Targets)
	}
	pollA3 := parsed[syncPollResponse](t, keyA.call("POST", "/api/sync/poll", pollPayload("worker-a", "节点A", "digest-v1"), 200))
	if pollA3.Targets[0].Role != "standby" || pollA3.Targets[1].Role != "active" {
		t.Fatalf("expected worker-a standby on r1 and active on r2: %+v", pollA3.Targets)
	}

	// 9. Graceful leave releases remaining leases immediately (0s wait).
	keyB.call("POST", "/api/sync/yield", object{"WorkerID": "worker-b", "LeavesAll": true, "Reason": "停机维护"}, 200)
	pollA4 := parsed[syncPollResponse](t, keyA.call("POST", "/api/sync/poll", pollPayload("worker-a", "节点A", "digest-v1"), 200))
	if pollA4.Targets[0].Role != "active" || pollA4.Targets[1].Role != "active" {
		t.Fatalf("expected worker-a immediately reclaims r1 after worker-b leaves: %+v", pollA4.Targets)
	}

	// 10. Quota-exhausted key gets 429 on /api/sync/poll so it cannot hold leases.
	exhaustedKeyRes := parsed[map[string]string](t, f.call("POST", "/api/keys", Key{
		Name:   "quota-1-sync",
		Quota:  1,
		Scopes: []string{"group:read", "group:update"},
	}, 200))
	exhausted := *f
	exhausted.auth = nil
	exhausted.key = exhaustedKeyRes["Token"]
	exhausted.call("GET", "/api/projects", nil, 200) // uses the 1 allowed call
	exhausted.call("POST", "/api/sync/poll", pollPayload("worker-c", "节点C", "digest-v1"), 429)
}

func TestSyncHAAutoCreateMutualExclusionAndRecovery(t *testing.T) {
	f := setup(t)
	now := time.Date(2026, 12, 22, 13, 0, 0, 0, time.FixedZone("CST", 8*3600))
	f.app.now = func() time.Time { return now }

	p := f.create(Project{
		Kind:  "group",
		Title: "自动建群项目",
		Mode:  "sequence",
		Targets: []Target{
			{Label: "交流群1", URL: "https://example.org/g1", ExternalKey: "10001@chatroom", MemberLimit: 200},
		},
	})
	t1 := p.Targets[0].ID

	keyA := f.scoped("group:read", "group:update", "assets:upload")
	keyB := f.scoped("group:read", "group:update", "assets:upload")

	// Before member count is reported, claim rejects with member_count_unknown.
	resUnknown := parsed[struct {
		Granted bool
		Reason  string
	}](t, keyA.call("POST", "/api/projects/"+p.Slug+"/sync/auto-create/claim", object{
		"WorkerID":         "worker-a",
		"TriggerThreshold": 200,
		"MaxAutoRooms":     5,
		"CooldownMinutes":  30,
		"LocalNextIndex":   2,
	}, 200))
	if resUnknown.Granted || resUnknown.Reason != "member_count_unknown" {
		t.Fatalf("expected member_count_unknown, got %+v", resUnknown)
	}

	// Sync to 150 (< 200) -> claim rejects with target_not_full.
	keyA.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"TargetID":    t1,
		"ExternalKey": "10001@chatroom",
		"MemberCount": 150,
	}, 200)
	resNotFull := parsed[struct {
		Granted bool
		Reason  string
	}](t, keyA.call("POST", "/api/projects/"+p.Slug+"/sync/auto-create/claim", object{
		"WorkerID":         "worker-a",
		"TriggerThreshold": 200,
		"MaxAutoRooms":     5,
		"CooldownMinutes":  30,
		"LocalNextIndex":   2,
	}, 200))
	if resNotFull.Granted || resNotFull.Reason != "target_not_full" {
		t.Fatalf("expected target_not_full, got %+v", resNotFull)
	}

	// Sync to 200 (full!) -> concurrent claims from worker-a and worker-b: EXACTLY ONE wins!
	keyA.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"TargetID":    t1,
		"ExternalKey": "10001@chatroom",
		"MemberCount": 200,
	}, 200)

	type claimResp struct {
		Granted        bool
		Reason         string
		ClaimToken     string
		AllocatedIndex int
	}
	results := make([]claimResp, 2)
	var wg sync.WaitGroup
	for i, spec := range []struct {
		client   *fixture
		workerID string
	}{{keyA, "worker-a"}, {keyB, "worker-b"}} {
		wg.Add(1)
		go func(idx int, c *fixture, wid string) {
			defer wg.Done()
			w := c.call("POST", "/api/projects/"+p.Slug+"/sync/auto-create/claim", object{
				"WorkerID":         wid,
				"TriggerThreshold": 200,
				"MaxAutoRooms":     5,
				"CooldownMinutes":  30,
				"LocalNextIndex":   2,
			}, 200)
			_ = json.Unmarshal(w.Body.Bytes(), &results[idx])
		}(i, spec.client, spec.workerID)
	}
	wg.Wait()

	grantedIdx := -1
	for i, r := range results {
		if r.Granted {
			if grantedIdx >= 0 {
				t.Fatalf("two workers both granted auto-create claim: %+v", results)
			}
			grantedIdx = i
		} else if r.Reason != "in_flight" {
			t.Fatalf("expected losing worker reason=in_flight, got %+v", r)
		}
	}
	if grantedIdx < 0 || results[grantedIdx].AllocatedIndex != 2 || results[grantedIdx].ClaimToken == "" {
		t.Fatalf("expected exactly one winner with AllocatedIndex=2: %+v", results)
	}
	winnerClient, winnerID := keyA, "worker-a"
	loserClient, loserID := keyB, "worker-b"
	if grantedIdx == 1 {
		winnerClient, winnerID = keyB, "worker-b"
		loserClient, loserID = keyA, "worker-a"
	}

	// Even if in_flight lease expires while winner is recovering pending_room_id (during cooldown),
	// loser gets cooldown and winner's claim_token is preserved so commit still succeeds!
	now = now.Add(150 * time.Second)
	loserCooldown := parsed[claimResp](t, loserClient.call("POST", "/api/projects/"+p.Slug+"/sync/auto-create/claim", object{
		"WorkerID":         loserID,
		"TriggerThreshold": 200,
		"MaxAutoRooms":     5,
		"CooldownMinutes":  30,
		"LocalNextIndex":   2,
	}, 200))
	if loserCooldown.Granted || loserCooldown.Reason != "cooldown" {
		t.Fatalf("expected loser blocked by cooldown after expired in_flight: %+v", loserCooldown)
	}

	// Winner commits newly created room 20001@chatroom atomically via targets/sync.
	commitRes := parsed[struct {
		Created             bool
		AutoCreateCommitted bool
		AutoCreateNextIndex int
		AutoCreateCount     int
		Target              Target
	}](t, winnerClient.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"ExternalKey":          "20001@chatroom",
		"CreateIfMissing":      true,
		"Label":                "交流群2",
		"MemberCount":          3,
		"MemberLimit":          200,
		"QRURL":                "https://weixin.qq.com/g/room2",
		"WorkerID":             winnerID,
		"AutoCreateClaimToken": results[grantedIdx].ClaimToken,
	}, 200))
	if !commitRes.Created || !commitRes.AutoCreateCommitted || commitRes.AutoCreateNextIndex != 3 || commitRes.AutoCreateCount != 1 {
		t.Fatalf("unexpected auto-create commit result: %+v", commitRes)
	}

	// Idempotent retry of the exact same room commit does not double-count.
	commitRetry := parsed[struct {
		Created             bool
		AutoCreateCommitted bool
		AutoCreateNextIndex int
		AutoCreateCount     int
	}](t, winnerClient.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"ExternalKey":          "20001@chatroom",
		"CreateIfMissing":      true,
		"Label":                "交流群2",
		"MemberCount":          3,
		"MemberLimit":          200,
		"QRURL":                "https://weixin.qq.com/g/room2",
		"WorkerID":             winnerID,
		"AutoCreateClaimToken": results[grantedIdx].ClaimToken,
	}, 200))
	if commitRetry.Created || !commitRetry.AutoCreateCommitted || commitRetry.AutoCreateNextIndex != 3 || commitRetry.AutoCreateCount != 1 {
		t.Fatalf("idempotent commit retry double-counted: %+v", commitRetry)
	}

	// Loser polls and automatically discovers newly created 20001@chatroom & NextIndex=3.
	pollLoser := parsed[syncPollResponse](t, loserClient.call("POST", "/api/sync/poll", object{
		"WorkerID": loserID,
		"Name":     "备机",
		"Targets": []object{
			{"Slug": p.Slug, "TargetID": t1, "ExternalKey": "10001@chatroom"},
		},
		"AutoCreateScopes": []object{{"Slug": p.Slug, "GroupName": ""}},
	}, 200))
	if len(pollLoser.Projects) != 1 || len(pollLoser.Projects[0].Targets) != 2 || pollLoser.Projects[0].Targets[1].ExternalKey != "20001@chatroom" {
		t.Fatalf("expected peer to discover auto-created 20001@chatroom: %+v", pollLoser.Projects)
	}
	if len(pollLoser.Projects[0].AutoCreateStates) != 1 || pollLoser.Projects[0].AutoCreateStates[0].NextIndex != 3 {
		t.Fatalf("expected peer to see NextIndex=3: %+v", pollLoser.Projects[0].AutoCreateStates)
	}

	// Fill 20001@chatroom to 200 and advance past cooldown; test failed_before_create hands off to peer!
	now = now.Add(35 * time.Minute)
	winnerClient.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"ExternalKey": "20001@chatroom",
		"MemberCount": 200,
	}, 200)
	claim2 := parsed[claimResp](t, winnerClient.call("POST", "/api/projects/"+p.Slug+"/sync/auto-create/claim", object{
		"WorkerID":         winnerID,
		"TriggerThreshold": 200,
		"MaxAutoRooms":     5,
		"CooldownMinutes":  30,
		"LocalNextIndex":   2, // stale local index must be ignored in favor of server NextIndex=3
	}, 200))
	if !claim2.Granted || claim2.AllocatedIndex != 3 {
		t.Fatalf("expected AllocatedIndex=3 from server state, got %+v", claim2)
	}
	winnerClient.call("POST", "/api/projects/"+p.Slug+"/sync/auto-create/release", object{
		"WorkerID":        winnerID,
		"ClaimToken":      claim2.ClaimToken,
		"Outcome":         "failed_before_create",
		"CooldownMinutes": 30,
		"Error":           "好友风控限制",
	}, 200)

	// Failed worker is penalized, while healthy peer can claim immediately!
	retryFailed := parsed[claimResp](t, winnerClient.call("POST", "/api/projects/"+p.Slug+"/sync/auto-create/claim", object{
		"WorkerID":         winnerID,
		"TriggerThreshold": 200,
		"MaxAutoRooms":     5,
		"CooldownMinutes":  30,
		"LocalNextIndex":   3,
	}, 200))
	if retryFailed.Granted || retryFailed.Reason != "worker_penalized" {
		t.Fatalf("expected failed worker penalized, got %+v", retryFailed)
	}
	peerClaim := parsed[claimResp](t, loserClient.call("POST", "/api/projects/"+p.Slug+"/sync/auto-create/claim", object{
		"WorkerID":         loserID,
		"TriggerThreshold": 200,
		"MaxAutoRooms":     5,
		"CooldownMinutes":  30,
		"LocalNextIndex":   2,
	}, 200))
	if !peerClaim.Granted || peerClaim.AllocatedIndex != 3 {
		t.Fatalf("expected healthy peer to take over claim at index 3, got %+v", peerClaim)
	}

	// Unknown timeout applies scope-wide cooldown blocking all peers.
	loserClient.call("POST", "/api/projects/"+p.Slug+"/sync/auto-create/release", object{
		"WorkerID":   loserID,
		"ClaimToken": peerClaim.ClaimToken,
		"Outcome":    "unknown_timeout",
		"Error":      "create_room timeout",
	}, 200)
	afterTimeout := parsed[claimResp](t, loserClient.call("POST", "/api/projects/"+p.Slug+"/sync/auto-create/claim", object{
		"WorkerID":         "worker-c",
		"TriggerThreshold": 200,
		"MaxAutoRooms":     5,
		"CooldownMinutes":  30,
		"LocalNextIndex":   3,
	}, 200))
	if afterTimeout.Granted || afterTimeout.Reason != "cooldown" {
		t.Fatalf("expected scope-wide cooldown after unknown_timeout, got %+v", afterTimeout)
	}
}

func TestSyncHAMaintenanceRetiredAssetsAndOfflineAlerts(t *testing.T) {
	f := setup(t)
	now := time.Date(2026, 12, 22, 14, 0, 0, 0, time.FixedZone("CST", 8*3600))
	f.app.now = func() time.Time { return now }

	p := f.create(Project{
		Kind:   "group",
		Title:  "核心群活码",
		Mode:   "sequence",
		Notify: true,
		Targets: []Target{
			{Label: "1群", URL: "https://example.org/init", ExternalKey: "10001@chatroom", MemberLimit: 200},
		},
	})
	t1 := p.Targets[0].ID
	key := f.scoped("group:read", "group:update", "assets:upload")

	// Register two equal peers.
	for _, id := range []string{"peer-1", "peer-2"} {
		key.call("POST", "/api/sync/poll", object{
			"WorkerID": id,
			"Name":     "机器-" + id,
			"Targets":  []object{{"Slug": p.Slug, "TargetID": t1, "ExternalKey": "10001@chatroom"}},
		}, 200)
	}

	// Upload img1 then replace with img2 using 600s grace period.
	b64_1 := base64.StdEncoding.EncodeToString(makeTestPNG(t, 30))
	b64_2 := base64.StdEncoding.EncodeToString(makeTestPNG(t, 210))
	r1 := parsed[struct{ Target Target }](t, key.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"TargetID":          t1,
		"QRImageBase64":     b64_1,
		"AssetGraceSeconds": 600,
	}, 200))
	oldAssetID := strings.TrimPrefix(r1.Target.Image, "/media/")
	key.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"TargetID":          t1,
		"QRImageBase64":     b64_2,
		"AssetGraceSeconds": 600,
	}, 200)

	// Console status check shows 2 online peers.
	st := parsed[struct {
		Workers  []syncWorkerStatusView
		Projects map[string]syncProjectStatusView
	}](t, f.call("GET", "/api/sync/status?slug="+p.Slug, nil, 200))
	if len(st.Workers) != 2 || st.Projects[p.Slug].OnlineWorkers != 2 || st.Projects[p.Slug].TotalWorkers != 2 {
		t.Fatalf("unexpected initial sync status: %+v", st)
	}

	// Keep peer-2 alive while peer-1 goes silent for > 180s -> degraded alert (1 remaining).
	now = now.Add(100 * time.Second)
	key.call("POST", "/api/sync/poll", object{
		"WorkerID": "peer-2",
		"Name":     "机器-peer-2",
		"Targets":  []object{{"Slug": p.Slug, "TargetID": t1, "ExternalKey": "10001@chatroom"}},
	}, 200)
	now = now.Add(90 * time.Second) // t = +190s: peer-1 offline (>180s), peer-2 online (90s ago)
	alerts1 := f.app.runSyncMaintenance(context.Background())
	if len(alerts1) != 1 || !strings.Contains(alerts1[0].Message, "机器-peer-1") || !strings.Contains(alerts1[0].Message, "剩余 1 个在线节点") {
		t.Fatalf("expected 1 degraded alert for peer-1, got %+v", alerts1)
	}
	// Retired asset still alive before 600s.
	f.call("GET", "/media/"+oldAssetID, nil, 200)

	// Running maintenance again immediately does NOT emit duplicate alert.
	if dup := f.app.runSyncMaintenance(context.Background()); len(dup) != 0 {
		t.Fatalf("expected no duplicate alert, got %+v", dup)
	}

	// Advance past 600s: peer-2 also goes offline (all offline alert) AND retired asset is purged!
	now = now.Add(500 * time.Second)
	alerts2 := f.app.runSyncMaintenance(context.Background())
	if len(alerts2) != 1 || !strings.Contains(alerts2[0].Subject, "全部离线") || !strings.Contains(alerts2[0].Message, "机器-peer-2") {
		t.Fatalf("expected all-offline alert for peer-2, got %+v", alerts2)
	}
	f.call("GET", "/media/"+oldAssetID, nil, 404)

	// Admin deletes retired worker record cleanly.
	f.call("DELETE", "/api/sync/workers/peer-1", nil, 200)
	f.call("DELETE", "/api/sync/workers/peer-1", nil, 404)
	stAfter := parsed[struct{ Workers []syncWorkerStatusView }](t, f.call("GET", "/api/sync/status", nil, 200))
	if len(stAfter.Workers) != 1 || stAfter.Workers[0].WorkerID != "peer-2" {
		t.Fatalf("unexpected workers after delete: %+v", stAfter.Workers)
	}
}
