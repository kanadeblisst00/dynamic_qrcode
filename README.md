# 码枢（Mashu）· Go 版

Go 服务内嵌中文管理端、公开落地页和 PostgreSQL 建表脚本。账号、项目、图片和统计统一保存到 PostgreSQL。所有模块随二进制发布。

## 启动与验证

编译需要 Go 1.25 或更高版本。先准备独立的 PostgreSQL 数据库，已在 PostgreSQL 16 验证。应用账号须能在目标 schema 中建表和索引、读写数据及使用序列。请为应用单独配置数据库和权限，避免与其他系统共用同名表。

下面示例假设本机已创建数据库 `ylb`、角色 `ylb`，并配置了相应的本机认证。远程数据库请使用实际域名、受信任的证书与 `sslmode=verify-full`，通过部署环境安全地提供连接信息。

```sh
go mod download
export DATABASE_URL='postgresql://ylb@127.0.0.1:5432/ylb?sslmode=disable'
go run .
```

打开 [本机工作台](http://127.0.0.1:8080/)，创建第一个管理员。首次初始化仅允许本机回环地址。远程初始化须在服务端设置随机的 `SETUP_TOKEN`，在首次创建表单输入同一口令，初始化后可移除。没有预置密码。密码长度为 10 至 72 个 UTF-8 字节。管理员可在「成员权限」添加账号，或在「系统设置」中开启自助注册。

### Docker 启动（docker run）

项目提供多阶段构建的 `Dockerfile`（静态二进制、非 root 运行，不包含数据库容器），通过 `docker run` 启动并将 PostgreSQL 连接信息以环境变量 `DATABASE_URL` 传入：

```sh
docker build -t mashu:latest .

docker run -d \
  --name mashu \
  --restart unless-stopped \
  -p 8080:8080 \
  -e DATABASE_URL='postgresql://ylb:<密码>@<PostgreSQL主机>:5432/ylb?sslmode=verify-full' \
  -e PUBLIC_URL='https://your-domain.example' \
  -e SETUP_TOKEN='<随机初始化口令>' \
  mashu:latest
```

- 镜像默认设置 `ADDR=0.0.0.0:8080`。在 Docker 桥接网络中，请求来源不是容器回环地址，首次初始化管理员须设置 `SETUP_TOKEN`，完成初始化后可移除该环境变量并重建容器。
- 本机测试若连接宿主机上的 PostgreSQL，可加上 `--add-host=host.docker.internal:host-gateway`，并将 `DATABASE_URL` 中的主机改为 `host.docker.internal`（本地测试环境可按需使用 `sslmode=disable`）。
- 如需挂载自定义 `ip2region.xdb`，可添加 `-v /path/to/ip2region.xdb:/app/ip2region.xdb:ro`；其他可选配置（如 `TRUSTED_PROXY`、`SMTP_*`、`NOTIFY_*`）均可通过 `-e` 或 `--env-file` 传入，详见下方「配置与迁移」。

### 测试与构建

集成测试使用单独的环境变量 `TEST_DATABASE_URL`，请指向可创建 schema 的专用测试库。每个用例创建独立的随机 schema，结束后自动删除。未设置时依赖数据库的用例会跳过，请检查 `-v` 输出。

```sh
export TEST_DATABASE_URL='postgresql://ylb@127.0.0.1:5432/ylb_test?sslmode=disable'
go vet ./...
go test -count=1 -v -race -cover ./...
go build -trimpath -o ylb .
```

`-race` 需要操作系统支持及可用的 C 编译器。应用启动时在事务内自动建表，并通过 PostgreSQL 事务级咨询锁协调多个实例同时初始化。每个实例最多打开 16 个数据库连接。生产环境请为数据库配置备份和恢复演练。

## 部署提示

通过环境变量传入数据库连接信息和初始化口令。公开站点请将 `PUBLIC_URL` 设为实际的 HTTPS 地址。

反向代理应保留请求的主机名、路径和查询参数。请仅信任直接连接应用的代理。

## 模块与访问规则

| 模块 | 主要操作 |
| --- | --- |
| 工作台与统计 | 当日按小时、近 7 或 30 天访问曲线、访客设备、访问平台与省市分布、IP 访问日志筛选导出，以及实时全屏数据大屏。 |
| 用户组限额 | 用户组支持限制群活码数量、总链接创建上限和单链接最大访问次数。 |
| 超管审计与批删 | 超管可查看各成员名下项目、访问统计与 IP 日志；项目、素材和成员均支持批量删除。 |
| 群活码与客服码 | 上传子码、选择素材或从网址生成二维码，设置各目标阈值与启停，支持分组标签页切换、并流、客服在线时段、长按统计和七天去重。 |
| 渠道码与短网址 | 批量短链、可选自定义短码、顺序切换、轮询、随机、分设备、来源统计、IP 黑名单、备用地址与落地域名轮询。 |
| 素材、成员和配置 | 一次上传最多 20 张图片，每张 5 MiB、总计 32 MiB，最多 1600 万像素。用户组可限制模块、域名及群活码数量。 |
| 开放 API | 密钥仅展示一次，支持独立额度、单 IP 限制、过期时间和撤销。按模块及操作授权，支持受限委派和操作审计。 |

- 公开地址为 `/s/{短码}`，`/{短码}`、`/s/?key={短码}` 和 `/s/index.php?key={短码}` 也可解析同一短码。`/qr/{短码}` 提供分享 PNG。入口和落地域名是可选跳转步骤，只有最终到达才分配目标。渠道参数使用 `utm_source`。
- 阈值为 0 表示不限。顺序模式优先使用第一个可用目标。设备分流优先匹配专用目标，再使用通用目标。开启去重后，已分配访客可重复访问原目标且不重复计数，停用或删除目标后重新分配。计数基于 HTTP 访问，无法证明用户已入群或完成购买。
- 清零单个目标仅重置该目标的展示及去重记录，保留整页访问。清空项目访问数据会一并清除去重、展示、来源和交互记录。并流成功时原群和接收群各有一条记录。每次未去重的访问最多记录一次互动，包含长按、复制或点击。详情展示最近 500 组来源。

## 配置与迁移

| 环境变量 | 说明 |
| --- | --- |
| `ADDR` | 监听地址，默认 `127.0.0.1:8080`。 |
| `PUBLIC_URL` | 外部可访问的完整地址，包含协议，无路径。默认取监听地址并使用 HTTP。对外发布应明确设置 HTTPS 地址。 |
| `DATABASE_URL` | 必填，使用 `postgresql://` 或 `postgres://` 连接地址。连接失败或无权建表时服务会停止启动。 |
| `SETUP_TOKEN` | 首次远程初始化口令，由部署方提供。 |
| `TRUSTED_PROXY` | 只信任这个直接连接的代理 IP 提供的 `X-Real-IP`。代理必须覆盖用户传入的同名头。默认使用直连 IP。 |
| `SMTP_ADDR`、`SMTP_FROM`、`SMTP_USER`、`SMTP_PASSWORD` | 邮件主机与端口、发件人及认证。465 端口使用 TLS，其他端口要求 STARTTLS。重置链接有效期 15 分钟，重置后撤销全部旧会话和密钥。 |
| `NOTIFY_EMAIL`、`NOTIFY_WEBHOOK` | 到达阈值时尝试发送邮件、HTTP POST。`NOTIFY_FORMAT` 默认发送 JSON，也可用 `wecom`（群机器人）、`bark` 或 `serverchan`。通知失败写运行日志，没有持久化重试。 |
| `IP2REGION_XDB` | 可选，指向本地 `ip2region.xdb`（v2 IPv4 数据文件）路径，默认也尝试读取工作目录下的 `ip2region.xdb`；未配置时使用内置常用省市网段库。 |

将凭据留在服务端环境中。请限制数据库及备份的读取权限，数据库包含上传素材和访问 IP。按实际业务需要清理访问记录。多域名部署时所有授权域名应指向同一个实例，反向代理需保留 Host、路径和原始查询串。图片域名只需转发 `/media/`。请勿将源码目录直接设为静态站点根目录。

**旧系统升级前请先备份。** 这次升级采用独立的 PostgreSQL 数据模型，不会自动读取或转换旧系统的账户、素材和访问历史。已有短链可按原短码重新建项，核对公开入口后再切换域名。旧版写入接口需迁移至下方 Bearer API。公开地址中的 `index.php` 仅为 Go 路由兼容的历史路径。

## 开放 API 授权

在「开放 API」选择创建密钥，逐模块勾选操作。保存后立即复制密钥，后续只能查看标识、权限、额度和限制。编辑沿用原密钥及已用次数。请求头为 `Authorization: Bearer <密钥>`，生产环境使用 HTTPS。每次请求取密钥授权与所属账号当前权限的交集，成员还需所在组开启「开放 API」。管理员密钥同样需要逐项授权，项目、素材、密钥和统计限定所属账号。

升级时自动为 PostgreSQL 的 tokens 增加权限与上级字段，旧密钥仅保留原短网址和渠道码权限，不含工作台统计。旧控制台创建请求省略 Scopes 时沿用旧范围。新界面默认不勾选，Bearer 创建与所有编辑必须显式传非空 Scopes，拒绝 null、重复项、越权和未知项。多实例需统一升级，旧服务无法识别新密钥的限制。

### 项目权限

权限格式为 `模块:操作`。模块为群活码 group、客服码 service、渠道码 channel、短网址 short。使用下方项目接口，Kind 即模块名。每种模块可独立选择以下操作。

| 操作 | 允许的行为 |
| --- | --- |
| read | 列表及详情，包括项目计数、访问来源和 IP。列表仅返回已获查看权的类型。 |
| create | 创建项目。批量创建需要 short:create。 |
| update | 完整更新项目及子目标。改变项目 Disabled 还需 status。 |
| status | 启停整个项目。 |
| reset | 清零项目或单个目标的统计。 |
| delete | 永久删除项目及关联记录。 |
| stats | GET /api/stats 仅汇总获此授权的模块，返回近 30 天趋势（Days）、今日 24 小时分布（Hours），以及设备、平台、省市、热门项目与汇总指标（Summary）；带 `lite=1` 时仅返回 Days 和 Hours。 |

例：只需查看群活码、启停群活码和查看短网址趋势时，授予 `["group:read","group:status","short:stats"]`。没有任一对应模块权限时，列表或工作台统计返回 403。GET /qr/{slug} 继续提供公开二维码。

### 其他接口

表内路径除特别标明外均以 `/api` 开头。JSON 字段沿用控制台格式。成员和用户组创建、修改共用路径，ID 为 0 表示创建，非 0 表示修改。管理员接口仅管理员可以签发。

| 接口 | 权限及输入 |
| --- | --- |
| GET /assets、POST /assets、DELETE /assets/{id}、POST /assets/batch-delete | assets:read、assets:upload、assets:delete。上传使用 multipart/form-data，可重复 image 字段；批量删除提交 `{"IDs":[...]}`（1 至 100 个）。 |
| GET /account | account:read，返回 User、可用 Domains、当前有效 Scopes。 |
| POST /auth/password | account:password，仍需 Current 和 Password。成功后撤销所有会话与密钥，不签发 Cookie。初始化、注册、登录、注销和找回密码使用原有身份流程。 |
| GET /stats | `<模块>:stats`（不指定 scope/user 仅统计自己；管理员传入 `scope=all` 或 `user={ID}` 时还需 `users:read`，且 `scope=all` 与 `user` 不能同时使用）。支持 `days=0\|1\|7\|30` 与 `lite=1`。 |
| GET /visits | `<模块>:read`（管理员传入 `scope=all` 或 `user={ID}` 时还需 `users:read`）。支持 `days`、`slug`、`ip`、`device`、`app`、`province`、`page`、`limit`（1 至 100）。 |
| GET /manage（管理员） | users:read 返回 Users 与 UserStats，groups:read 返回 Teams（含 Quota、LinkQuota、MaxVisits、Domains）。两者分别授权。 |
| GET /manage/user/{id}（管理员） | users:read，查看成员资料、团队名与素材数；名下 Projects、Visits 仅返回密钥拥有 `<模块>:read` 的类型，Stats 仅统计拥有 `<模块>:stats` 的类型。 |
| POST /manage/user、delete-user、users/batch-delete（管理员） | users:create、users:update 提交 User、Password，修改时可省略密码。users:delete 删除单个提交 User.ID，批量删除提交 `{"IDs":[...]}`（1 至 100 位，不能含自身或管理员）。修改成员会撤销其凭据。 |
| POST /manage/projects/batch-delete（管理员） | users:delete 且需具备所删项目对应模块的 `<模块>:delete`，提交 `{"Slugs":[...]}`（1 至 100 个），存在并流依赖时拒绝。 |
| POST /manage/team、delete-team（管理员） | groups:create、groups:update 提交 Team，含 Name、Modules（逗号分隔）、Quota、LinkQuota、MaxVisits、Domains。groups:delete 提交 Team.ID。 |
| GET /settings、POST /manage/settings（管理员） | settings:read、settings:write。写入提交 Settings 对象，含 Domains、ImageBase、AllowRegister。组域名授权由用户组接口维护。 |
| GET /keys | keys:read，列出直接子密钥，返回 ID、Parent、Name、IP、Quota、Used、Expires、Scopes，不含明文。 |
| POST /keys | keys:create，示例 `{"Name":"日报","Scopes":["short:stats"],"Quota":100,"IP":"","Expires":0}`。返回 ID 和一次性 Token。仅传 `{"ID":"子密钥标识"}` 为撤销，需要 keys:revoke。 |
| PUT /keys | keys:update，提交 ID 与完整创建字段。到期时间为 Unix 秒，0 表示长期有效，IP 为空表示不限制。 |
| GET /audit | keys:audit，最近 100 条本账号成功的 API / MCP 调用及控制台密钥变更。记录时间、IP、密钥标识、操作和目标，不记录请求正文、口令和密钥明文。 |

密钥只能委派本身拥有的非 keys 权限，不能修改自己、同级或上级密钥。子密钥同时受两级 IP、到期时间与额度约束，成功请求同时计入两级额度。编辑或撤销上级会撤销全部子密钥。仅控制台可管理所有本账号密钥。生产中按需授予成员管理、审计等敏感权限，并按本地数据保留要求管理 api_audit 表。认证失败为 401，未授权为 403，额度耗尽为 429。

## API 示例

在「开放 API」创建具有 `short:create` 权限的密钥，放入当前终端私有环境变量 `YLB_KEY`。以下命令创建两个目标轮询的短链。

```sh
curl -fsS http://127.0.0.1:8080/api/projects \
  -H "Authorization: Bearer $YLB_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"Kind":"short","Title":"活动入口","Mode":"round","Targets":[{"URL":"https://example.org/a"},{"URL":"https://example.org/b"}]}'
```

| 方法与路径 | 数据及行为 |
| --- | --- |
| `GET /api/projects` | 返回项目数组，含 `Slug`、`URL`、`Hits`、`Today` 和各目标计数。 |
| `POST /api/projects` | `Kind` 为上方四种活码模块之一，`Slug` 留空自动生成。`Mode` 可用 `sequence`、`round`、`random` 或 `device`。 |
| `POST /api/batch` | 提交 1 至 100 个短网址对象组成的数组，任一失败整批回滚。 |
| `GET /api/projects/{slug}` | 返回 `Project` 与 `Visits`（含 `IP`、`Province`、`City`、`Device`、`App`、`Campaign`、`Target`、`Count`、`Last`）。 |
| `PUT /api/projects/{slug}` | 提交修改后的完整 `Project`，保留 `ProjectID`、`Version` 和已有目标的 `ID`。版本冲突返回 409，应重新读取后合并修改。 |
| `POST /api/projects/{slug}/targets/sync` | 群活码单目标原子同步（需要 `group:update`，替换图片时另需 `assets:upload`）。统一要求携带 `WorkerID`、`ExternalKey`（租约唯一主键）以及二者之一：常规同步租约（`LeaseEpoch` + `LeaseToken`，失效返回 `409` 及 `code: "lease_lost"`）或自动建群票据（`AutoCreateClaimToken`，失效返回 `409` 及 `code: "claim_invalid"`）。同步群人数时必填 `MemberSource`（`memory` / `database`，防本地数据库回退覆盖近期满员状态）；替换二维码时旧未引用素材统一进入 30 分钟宽限延迟回收队列（`RetiredOldAsset`），保障访客不遇 404。 |
| `POST /api/sync/poll` | 多插件同级协同心跳与批量租约协调（需要 `group:update`，不消耗密钥额度、不写入 `api_audit`，密钥额度耗尽返回 `429`）。上报节点状态与规则摘要，按 `ExternalKey` 批量获取/续期粘性租约（可选 `ForceClaim: true` 用于人工手动触发同步时安全夺锁递增围栏号），返回服务端时间 `ServerNow`、目标新鲜度快照、托管项目全量目标（自动发现其他节点新建群）及同级节点规则一致性状态。默认心跳 25 秒、租约 TTL 75 秒。 |
| `POST /api/sync/yield` | 同步节点主动让权或优雅退场（需要 `group:update`，不消耗密钥额度）。支持停机时传 `LeavesAll: true` 立即释放名下全部租约，或对单目标连续失败项写入局部惩罚窗，由其他健康同级节点接管。 |
| `POST /api/projects/{slug}/sync/auto-create/claim`、`release` | 满员自动建群全局互斥票据申请与释放（需要 `group:update`）。服务端按 `(slug, group_name)` 校验项目有效、全部已启用目标满员、全局上限、冷却期与在途建群锁，唯一签发 `ClaimToken` 与递增编号 `AllocatedIndex`；明确建群失败释放仅冷却当前节点，超时未知结果施加作用域冷却以防重复拉群。 |
| `GET /api/sync/status`、`DELETE /api/sync/workers/{id}` | 查看账号下群活码协同同步节点状态、活跃租约、自动建群进度及规则漂移提示（`group:read`），或移除已退役节点记录（`group:update`）。节点离线超过 180 秒且项目开启通知时，复用 `NOTIFY_EMAIL` / `NOTIFY_WEBHOOK` 发送去重告警。 |
| `POST /api/projects/{slug}/status` | 发送 `{"Disabled":true}` 停用，发送 `{"Disabled":false}` 重新启用。缺少布尔值会返回 400。 |
| `POST /api/projects/{slug}/reset` | 发送 `{}` 清空项目访问统计，或发送 `{"Target":"目标 ID"}` 重置单个目标。无效目标、`null` 或其他操作的字段会返回 400。 |
| `DELETE /api/projects/{slug}` | 永久删除所属项目和关联数据。 |
| `POST /api/projects/batch-delete` | 提交 `{"Slugs":[...]}`（1 至 100 个所属项目），须具备每个项目对应模块的 `<模块>:delete` 权限，任一失败整批回滚。 |

## MCP 服务

系统内置 MCP（Model Context Protocol）服务，支持 **Streamable HTTP** 与 **Stdio** 两种接入方式，均复用「开放 API」创建的 Bearer 密钥。

- **鉴权与安全边界**：MCP 请求与开放 API 共用同一套模块权限、API 密钥 `Scopes`、IP 白名单、有效期及父子密钥约束。`initialize`、`ping` 与 `tools/list` 不消耗密钥额度，只有实际调用 `tools/call` 时才会扣减额度并在 `api_audit` 记录以 `MCP <tool_name>` 命名的审计日志。
- **工具过滤**：`tools/list` 仅返回当前密钥与账号权限允许的工具（共 34 个工具覆盖账号、项目、群活码单目标同步、二维码、统计、访问日志、素材、子密钥、审计及管理员接口）。

### 1. Streamable HTTP 接入

服务端点为 `POST /mcp`（支持 `DELETE /mcp` 返回 204），在请求头携带 `Authorization: Bearer <密钥>`：

```json
{
  "mcpServers": {
    "mashu": {
      "url": "http://127.0.0.1:8080/mcp",
      "headers": {
        "Authorization": "Bearer <你的 API 密钥>"
      }
    }
  }
}
```

### 2. Stdio 接入

通过子命令 `mcp` 启动标准输入输出模式（日志输出至 `stderr`，`stdout` 仅输出单行 JSON-RPC 2.0 消息）：

```sh
export DATABASE_URL='postgresql://ylb@127.0.0.1:5432/ylb?sslmode=disable'
export MCP_API_KEY='<你的 API 密钥>'
./ylb mcp
```

也可通过 `-key` 参数传入密钥（`./ylb mcp -key <密钥>`）。

控制台在查看详情、启停、清零和删除时附带 `?project={ProjectID}&version={Version}`。服务端会拒绝与当前项目不符的请求并返回 409，避免旧页面修改已更新或同短码重建的项目。原有调用方可省略这两个参数。

登录控制台后，详情接口的 `view=visits` 只返回项目和来源数据。不指定视图时保留原有详情格式。

公开项目使用 302 临时重定向以便随时切换目标。API 失败返回对应 HTTP 状态码及 `error` 文本。额度按成功提交的请求计数，0 表示不限额。

界面使用 [Lucide 图标许可](LICENSE-Lucide) 下的部分图标。
