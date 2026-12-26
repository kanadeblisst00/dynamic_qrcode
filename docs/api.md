# 开放 API 授权与接口参考

在「开放 API」选择创建密钥，逐模块勾选操作。保存后立即复制密钥，后续只能查看标识、权限、额度和限制。编辑沿用原密钥及已用次数。请求头为 `Authorization: Bearer <密钥>`，生产环境使用 HTTPS。每次请求取密钥授权与所属账号当前权限的交集，成员还需所在组开启「开放 API」。管理员密钥同样需要逐项授权，项目、素材、密钥和统计限定所属账号。

升级时自动为 PostgreSQL 的 tokens 增加权限与上级字段，旧密钥仅保留原短网址和渠道码权限，不含工作台统计。旧控制台创建请求省略 Scopes 时沿用旧范围。新界面默认不勾选，Bearer 创建与所有编辑必须显式传非空 Scopes，拒绝 null、重复项、越权和未知项。多实例需统一升级，旧服务无法识别新密钥的限制。

## 项目权限

权限格式为 `模块:操作`。模块为群活码 group、客服码 service、渠道码 channel、短网址 short。使用下方项目接口，Kind 即模块名。每种模块可独立选择以下操作。

| 操作 | 允许的行为 |
| --- | --- |
| read | 列表及详情，包括项目计数、访问来源和 IP。列表仅返回已获查看权的类型。 |
| create | 创建项目。批量创建需要 short:create。 |
| update | 完整更新项目及子目标。改变项目 Disabled 还需 status。 |
| status | 启停整个项目。 |
| reset | 清零项目或单个目标的统计。 |
| delete | 永久删除项目及关联记录。 |
| stats | GET /api/stats 仅汇总获此授权的模块，返回近 30 天趋势（Days）、今日 24 小时分布（Hours），以及设备、平台、省市、热门项目与汇总指标（Summary）。带 `lite=1` 时仅返回 Days 和 Hours。 |

如果只需查看群活码、启停群活码和查看短网址趋势时，授予 `["group:read","group:status","short:stats"]`。没有任一对应模块权限时，列表或工作台统计返回 403。GET /qr/{slug} 继续提供公开二维码。

## 其他接口

表内路径除特别标明外均以 `/api` 开头。JSON 字段沿用控制台格式。成员和用户组创建、修改共用路径，ID 为 0 表示创建，非 0 表示修改。管理员接口仅管理员可以签发。

| 接口 | 权限及输入 |
| --- | --- |
| GET /assets、POST /assets、DELETE /assets/{id}、POST /assets/batch-delete | assets:read、assets:upload、assets:delete。上传使用 multipart/form-data，可重复 image 字段。批量删除提交 `{"IDs":[...]}`（1 至 100 个）。 |
| GET /account | account:read，返回 User、可用 Domains、当前有效 Scopes。 |
| POST /auth/password | account:password，仍需 Current 和 Password。成功后撤销所有会话与密钥，不签发 Cookie。初始化、注册、登录、注销和找回密码使用原有身份流程。 |
| GET /stats | `<模块>:stats`（不指定 scope/user 仅统计自己。管理员传入 `scope=all` 或 `user={ID}` 时还需 `users:read`，且 `scope=all` 与 `user` 不能同时使用）。支持 `days=0\|1\|7\|30` 与 `lite=1`。 |
| GET /visits | `<模块>:read`（管理员传入 `scope=all` 或 `user={ID}` 时还需 `users:read`）。支持 `days`、`slug`、`ip`、`device`、`app`、`province`、`page`、`limit`（1 至 100）。 |
| GET /manage（管理员） | users:read 返回 Users 与 UserStats，groups:read 返回 Teams（含 Quota、LinkQuota、MaxVisits、Domains）。两者分别授权。 |
| GET /manage/user/{id}（管理员） | users:read，查看成员资料、团队名与素材数。名下 Projects、Visits 仅返回密钥拥有 `<模块>:read` 的类型，Stats 仅统计拥有 `<模块>:stats` 的类型。 |
| POST /manage/user、delete-user、users/batch-delete（管理员） | users:create、users:update 提交 User、Password，修改时可省略密码。users:delete 删除单个提交 User.ID，批量删除提交 `{"IDs":[...]}`（1 至 100 位，不能含自身或管理员）。修改成员会撤销其凭据。 |
| POST /manage/projects/batch-delete（管理员） | users:delete 且需具备所删项目对应模块的 `<模块>:delete`，提交 `{"Slugs":[...]}`（1 至 100 个），存在并流依赖时拒绝。 |
| POST /manage/team、delete-team（管理员） | groups:create、groups:update 提交 Team，含 Name、Modules（逗号分隔）、Quota、LinkQuota、MaxVisits、Domains。groups:delete 提交 Team.ID。 |
| GET /settings、POST /manage/settings（管理员） | settings:read、settings:write。写入提交 Settings 对象，含 Domains、ImageBase、AllowRegister。组域名授权由用户组接口维护。 |
| GET /keys | keys:read，列出直接子密钥，返回 ID、Parent、Name、IP、Quota、Used、Expires、Scopes，不含明文。 |
| POST /keys | keys:create，示例 `{"Name":"日报","Scopes":["short:stats"],"Quota":100,"IP":"","Expires":0}`。返回 ID 和一次性 Token。仅传 `{"ID":"子密钥标识"}` 为撤销，需要 keys:revoke。 |
| PUT /keys | keys:update，提交 ID 与完整创建字段。到期时间为 Unix 秒，0 表示长期有效，IP 为空表示不限制。 |
| GET /audit | keys:audit，最近 100 条本账号成功的 API / MCP 调用及控制台密钥变更。记录时间、IP、密钥标识、操作和目标，不记录请求正文、口令和密钥明文。 |

密钥只能委派本身拥有的非 keys 权限，不能修改自己、同级或上级密钥。子密钥同时受两级 IP、到期时间与额度约束，成功请求同时计入两级额度。编辑或撤销上级会撤销全部子密钥。仅控制台可管理所有本账号密钥。生产中按需授予成员管理、审计等敏感权限，并按本地数据保留要求管理 api_audit 表。认证失败为 401，未授权为 403，额度耗尽为 429。

## 项目与群活码同步接口

创建第一个项目可参考 [REST API 示例](../README.md#用-rest-api-创建短网址)。以下路径包含完整的 `/api` 前缀。

同步客户端先调用 `/api/sync/poll` 取得目标租约，再携带租约调用 `targets/sync` 写入二维码和人数。节点退出时调用 `/api/sync/yield` 释放租约。如果只需在工作台手动换图，可以跳过这些接口。

| 方法与路径 | 数据及行为 |
| --- | --- |
| `GET /api/projects` | 返回项目数组，含 `Slug`、`URL`、`Hits`、`Today` 和各目标计数。 |
| `POST /api/projects` | `Kind` 为上方四种活码模块之一，`Slug` 留空自动生成。`Mode` 可用 `sequence`、`round`、`random` 或 `device`。 |
| `POST /api/batch` | 提交 1 至 100 个短网址对象组成的数组，任一失败整批回滚。 |
| `GET /api/projects/{slug}` | 默认返回 `Project` 与 `Visits`（含 `IP`、`Province`、`City`、`Device`、`App`、`Campaign`、`Target`、`Count`、`Last`）。 |
| `PUT /api/projects/{slug}` | 提交修改后的完整 `Project`，保留 `ProjectID`、`Version` 和已有目标的 `ID`。版本冲突返回 409，应重新读取后合并修改。 |
| `POST /api/projects/{slug}/targets/sync` | 群活码单目标原子同步（需要 `group:update`，替换图片时另需 `assets:upload`）。统一要求携带 `WorkerID`、`ExternalKey`（租约唯一主键）以及下列两种凭证之一。可使用常规同步租约（`LeaseEpoch` + `LeaseToken`，失效返回 `409` 及 `code: "lease_lost"`）或使用自动建群票据（`AutoCreateClaimToken`，失效返回 `409` 及 `code: "claim_invalid"`）。同步群人数时必填 `MemberSource`（`memory` / `database`，防本地数据库回退覆盖近期满员状态）。替换二维码时旧未引用素材统一进入 30 分钟宽限延迟回收队列（`RetiredOldAsset`），保障访客不遇 404。 |
| `POST /api/sync/poll` | 多插件同级协同心跳与批量租约协调（需要 `group:update`，不消耗密钥额度、不写入 `api_audit`，密钥额度耗尽返回 `429`）。上报节点状态与规则摘要，按 `ExternalKey` 批量获取/续期粘性租约（可选 `ForceClaim: true` 用于人工手动触发同步时安全夺锁递增围栏号），返回服务端时间 `ServerNow`、目标新鲜度快照、托管项目全量目标（自动发现其他节点新建群）及同级节点规则一致性状态。默认心跳 25 秒、租约 TTL 75 秒。 |
| `POST /api/sync/yield` | 同步节点主动让权或优雅退场（需要 `group:update`，不消耗密钥额度）。支持停机时传 `LeavesAll: true` 立即释放名下全部租约，或对单目标连续失败项写入局部惩罚窗，由其他健康同级节点接管。 |
| `POST /api/projects/{slug}/sync/auto-create/claim`、`release` | 满员自动建群全局互斥票据申请与释放（需要 `group:update`）。服务端按 `(slug, group_name)` 校验项目有效、全部已启用目标满员、全局上限、冷却期与在途建群锁，唯一签发 `ClaimToken` 与递增编号 `AllocatedIndex`。明确建群失败释放仅冷却当前节点，超时未知结果施加作用域冷却以防重复拉群。 |
| `GET /api/sync/status`、`DELETE /api/sync/workers/{id}` | 查看账号下群活码协同同步节点状态、活跃租约、自动建群进度及规则漂移提示（`group:read`），或移除已退役节点记录（`group:update`）。节点离线超过 180 秒且项目开启通知时，复用 `NOTIFY_EMAIL` / `NOTIFY_WEBHOOK` 发送去重告警。 |
| `POST /api/projects/{slug}/status` | 发送 `{"Disabled":true}` 停用，发送 `{"Disabled":false}` 重新启用。缺少布尔值会返回 400。 |
| `POST /api/projects/{slug}/reset` | 发送 `{}` 清空项目访问统计，或发送 `{"Target":"目标 ID"}` 重置单个目标。无效目标、`null` 或其他操作的字段会返回 400。 |
| `DELETE /api/projects/{slug}` | 永久删除所属项目和关联数据。 |
| `POST /api/projects/batch-delete` | 提交 `{"Slugs":[...]}`（1 至 100 个所属项目），须具备每个项目对应模块的 `<模块>:delete` 权限，任一失败整批回滚。 |
