# 引流宝 · Go 版

基于 [liKeYun_ylb](https://github.com/likeyun/liKeYun_ylb/tree/ab486636f6e1fa2fc0296d18ce369a1b6e5feed8) 重写。Go 服务内嵌中文管理端、公开落地页和 PostgreSQL 建表脚本。账号、项目、图片、库存和统计统一保存到 PostgreSQL。所有模块随二进制发布。

## 启动与验证

编译需要 Go 1.25 或更高版本。先准备独立的 PostgreSQL 数据库，已在 PostgreSQL 16 验证。应用账号须能在目标 schema 中建表和索引、读写数据及使用序列。请为应用单独配置数据库和权限，避免与其他系统共用同名表。

下面示例假设本机已创建数据库 `ylb`、角色 `ylb`，并配置了相应的本机认证。远程数据库请使用实际域名、受信任的证书与 `sslmode=verify-full`，通过部署环境安全地提供连接信息。

```sh
go mod download
export DATABASE_URL='postgresql://ylb@127.0.0.1:5432/ylb?sslmode=disable'
go run .
```

打开 [本机工作台](http://127.0.0.1:8080/)，创建第一个管理员。首次初始化仅允许本机回环地址。远程初始化须在服务端设置随机的 `SETUP_TOKEN`，在首次创建表单输入同一口令，初始化后可移除。没有预置密码。密码长度为 10 至 72 个 UTF-8 字节。管理员可在「成员权限」添加账号，或发放七天内单次有效的邀请码。

### 测试与构建

集成测试使用单独的环境变量 `TEST_DATABASE_URL`，请指向可创建 schema 的专用测试库。每个用例创建独立的随机 schema，结束后自动删除。未设置时依赖数据库的用例会跳过，请检查 `-v` 输出。

```sh
export TEST_DATABASE_URL='postgresql://ylb@127.0.0.1:5432/ylb_test?sslmode=disable'
go vet ./...
go test -count=1 -v -race -cover ./...
go build -trimpath -o ylb .
```

`-race` 需要操作系统支持及可用的 C 编译器。应用启动时在事务内自动建表，并通过 PostgreSQL 事务级咨询锁协调多个实例同时初始化。每个实例最多打开 16 个数据库连接。生产环境请为数据库配置备份和恢复演练。

## 内置推广功能

在「推广内容」中直接创建项目。管理员可以在「成员权限」分配这些模块。无需安装、加载或更新额外插件。

| 上游目录 | 内置入口 | 使用方法 |
| --- | --- | --- |
| `jumpWX` | 微信外链 | 填入微信、抖音应用链接、普通网址或小程序码，设置封面与分享说明。配置小程序凭据后，管理员可在目标下展开「生成微信小程序链接」，输入已发布的页面路径和可选参数，生成后保存。外部应用是否能打开取决于客户端和平台权限。 |
| `FrameProxy` | 嵌入页面 | 「嵌入网页」使用受限 iframe，保留原站入口。网站禁止嵌入时可选「引导访问」，展示说明、目标域名、复制链接和打开原站按钮，遵守网站访问策略。 |
| `pluginSDK` | 图文合集 | 将示例中的标题、图片、链接和访问限制直接作为项目字段使用。可编辑多段正文、设置复制内容、调整目标顺序、切换列表或轮播，并查看各目标互动。 |

## 模块与访问规则

| 模块 | 主要操作 |
| --- | --- |
| 工作台 | 当日按小时、近 7 或 30 天访问曲线，今日独立 IP、累计访问和运行项目。统计按北京时间，管理员与成员各自查看名下项目。 |
| 群活码与客服码 | 上传子码、选择素材或从网址生成二维码，设置各目标阈值与启停，支持并流、客服在线时段、长按统计和七天去重。 |
| 渠道码与短网址 | 批量短链、可选自定义短码、顺序切换、轮询、随机、分设备、来源统计、IP 黑名单、备用地址与落地域名轮询。 |
| 淘宝客与图文合集 | 从文案提取商品信息并人工核对，设置封面、原价、优惠价、淘口令、商品网址，多目标可选列表或轮播。 |
| 微信分享、微信外链、嵌入页面 | 支持 Open Graph、系统分享、微信 JS-SDK、已取得的应用链接或小程序码、受限 iframe 与原站链接。目标网站可自行禁止嵌入。 |
| 卡密 | 按项目批量导入、去重、修改、清理未领库存，查看领取记录，按账号或小程序身份限制重复和间隔。 |
| 素材、成员和配置 | 一次上传最多 20 张图片，每张 5 MiB、总计 32 MiB，最多 1600 万像素。用户组可限制模块、域名及群活码数量。 |
| 开放 API | 密钥仅展示一次，支持独立额度、单 IP 限制、过期时间和撤销。按模块及操作授权，支持受限委派和操作审计。 |

- 公开地址为 `/s/{短码}`，`/{短码}`、`/s/?key={短码}` 和 `/s/index.php?key={短码}` 也可解析同一短码。`/qr/{短码}` 提供分享 PNG。入口和落地域名是可选跳转步骤，只有最终到达才分配目标。渠道参数使用 `utm_source`。
- 阈值为 0 表示不限。顺序模式优先使用第一个可用目标。设备分流优先匹配专用目标，再使用通用目标。开启去重后，已分配访客可重复访问原目标且不重复计数，停用或删除目标后重新分配。计数基于 HTTP 访问，无法证明用户已入群或完成购买。
- 清零单个目标仅重置该目标的展示及去重记录，保留整页访问。清空项目访问数据会一并清除去重、展示、来源和交互记录。并流成功时原群和接收群各有一条记录。每次未去重的访问最多记录一次互动，包含长按、复制或点击。详情展示最近 500 组来源。
- 卡密 CSV 用 UTF-8，首列每行一条，无表头。网页领取需登录。小程序可将 `wx.login` 返回的一次性登录凭证放入 JSON 字段 `Code`，POST 至 `/api/mini/{短码}` 并附加 `X-YLB: 1`。服务端换取身份后用摘要标记领取人，可按记录中的 `wx_` 标识禁领。网页和小程序使用独立身份。

## 配置与迁移

| 环境变量 | 说明 |
| --- | --- |
| `ADDR` | 监听地址，默认 `127.0.0.1:8080`。 |
| `PUBLIC_URL` | 外部可访问的完整地址，包含协议，无路径。默认取监听地址并使用 HTTP。对外发布应明确设置 HTTPS 地址。 |
| `DATABASE_URL` | 必填，使用 `postgresql://` 或 `postgres://` 连接地址。连接失败或无权建表时服务会停止启动。 |
| `SETUP_TOKEN` | 首次远程初始化口令，由部署方提供。 |
| `TRUSTED_PROXY` | 只信任这个直接连接的代理 IP 提供的 `X-Real-IP`。代理必须覆盖用户传入的同名头。默认使用直连 IP。 |
| `SMTP_ADDR`、`SMTP_FROM`、`SMTP_USER`、`SMTP_PASSWORD` | 邮件主机与端口、发件人及认证。465 端口使用 TLS，其他端口要求 STARTTLS。重置链接有效期 15 分钟，重置后撤销全部旧会话和密钥。 |
| `WX_APP_ID`、`WX_SECRET` | 公众号凭据。请在微信侧配置 JS 接口安全域名和服务器 IP 白名单。按浏览器完整 URL 签名，保留查询顺序并去掉片段。 |
| `MINI_APP_ID`、`MINI_SECRET` | 微信小程序卡密领取与管理员生成小程序链接所用的应用凭据。 |
| `NOTIFY_EMAIL`、`NOTIFY_WEBHOOK` | 到达阈值时尝试发送邮件、HTTP POST。`NOTIFY_FORMAT` 默认发送 JSON，也可用 `wecom`（群机器人）、`bark` 或 `serverchan`。通知失败写运行日志，没有持久化重试。 |

将凭据留在服务端环境中。请限制数据库及备份的读取权限，数据库包含库存明文、上传素材和访问 IP。按实际业务需要清理访问记录。多域名部署时所有授权域名应指向同一个实例，反向代理需保留 Host、路径和原始查询串。图片域名只需转发 `/media/`。请勿将源码目录直接设为静态站点根目录。

**旧系统升级前请先备份。** 这次升级采用独立的 PostgreSQL 数据模型，不会自动读取或转换旧系统的账户、素材、库存和访问历史。已有短链可按原短码重新建项，核对公开入口后再切换域名。旧版写入接口需迁移至下方 Bearer API。公开地址中的 `index.php` 仅为 Go 路由兼容的历史路径。

## 开放 API 授权

在「开放 API」选择创建密钥，逐模块勾选操作。保存后立即复制密钥，后续只能查看标识、权限、额度和限制。编辑沿用原密钥及已用次数。请求头为 `Authorization: Bearer <密钥>`，生产环境使用 HTTPS。每次请求取密钥授权与所属账号当前权限的交集，成员还需所在组开启「开放 API」。管理员密钥同样需要逐项授权，项目、素材、密钥和统计限定所属账号。

升级时自动为 PostgreSQL 的 tokens 增加权限与上级字段，旧密钥仅保留原短网址和渠道码权限，不含工作台统计。旧控制台创建请求省略 Scopes 时沿用旧范围。新界面默认不勾选，Bearer 创建与所有编辑必须显式传非空 Scopes，拒绝 null、重复项、越权和未知项。多实例需统一升级，旧服务无法识别新密钥的限制。

### 项目权限

权限格式为 `模块:操作`。模块为群活码 group、客服码 service、渠道码 channel、短网址 short、淘宝客 shop、分享卡片 share、微信外链 external、嵌入页面 frame、图文合集 collection、卡密项目 codes。使用下方项目接口，Kind 即模块名。每种模块可独立选择以下操作。

| 操作 | 允许的行为 |
| --- | --- |
| read | 列表及详情，包括项目计数、访问来源和 IP。列表仅返回已获查看权的类型。卡密项目不附带库存明文。 |
| create | 创建项目。批量创建需要 short:create。 |
| update | 完整更新项目及子目标。改变项目 Disabled 还需 status。 |
| status | 启停整个项目。 |
| reset | 清零项目或单个目标的统计。 |
| delete | 永久删除项目及关联记录，包含库存。 |
| stats | GET /api/stats 仅汇总获此授权的模块，返回 Days 和 Hours。 |

例：只需查看群活码、启停群活码和查看短网址趋势时，授予 `["group:read","group:status","short:stats"]`。没有任一对应模块权限时，列表或工作台统计返回 403。GET /qr/{slug} 继续提供公开二维码。

### 其他接口

表内路径除特别标明外均以 `/api` 开头。JSON 字段沿用控制台格式。成员和用户组创建、修改共用路径，ID 为 0 表示创建，非 0 表示修改。管理员接口仅管理员可以签发。

| 接口 | 权限及输入 |
| --- | --- |
| GET /projects/{slug}?view=stock&after=0 | stock:read，含明文和领取记录，每次最多 100 条。使用 Next 翻页，0 结束。 |
| POST /projects/{slug}/import、edit-code | 分别为 stock:import（CSV 字符串）、stock:edit（ID、Value）。 |
| POST /projects/{slug}/discard、clear-stock | 分别为 stock:discard（ID）、stock:clear（空对象），仅处理未领取卡密。 |
| POST /claim/{slug}（不加 /api） | stock:claim，以密钥所属账号领取，遵守原领取规则。 |
| GET /assets、POST /assets、DELETE /assets/{id} | assets:read、assets:upload、assets:delete。上传使用 multipart/form-data，可重复 image 字段。 |
| GET /account | account:read，返回 User、可用 Domains、当前有效 Scopes。 |
| POST /auth/password | account:password，仍需 Current 和 Password。成功后撤销所有会话与密钥，不签发 Cookie。初始化、注册、登录、注销和找回密码使用原有身份流程。 |
| GET /manage（管理员） | users:read 返回 Users，groups:read 返回 Teams。两者分别授权。 |
| POST /manage/invite、user、delete-user（管理员） | users:invite 返回一次性邀请码。users:create、users:update 提交 User、Password，修改时可省略密码。users:delete 提交 User.ID。修改成员会撤销其凭据。 |
| POST /manage/team、delete-team（管理员） | groups:create、groups:update 提交 Team，含 Name、Modules（逗号分隔）、Quota、Domains。groups:delete 提交 Team.ID。 |
| GET /settings、POST /manage/settings（管理员） | settings:read、settings:write。写入提交 Settings 对象，含 Domains、ImageBase、BuyURL。组域名授权由用户组接口维护。 |
| POST /external/scheme（管理员） | external:scheme，提交 Path 和 Query，需已配置小程序。 |
| GET /keys | keys:read，列出直接子密钥，返回 ID、Parent、Name、IP、Quota、Used、Expires、Scopes，不含明文。 |
| POST /keys | keys:create，示例 `{"Name":"日报","Scopes":["short:stats"],"Quota":100,"IP":"","Expires":0}`。返回 ID 和一次性 Token。仅传 `{"ID":"子密钥标识"}` 为撤销，需要 keys:revoke。 |
| PUT /keys | keys:update，提交 ID 与完整创建字段。到期时间为 Unix 秒，0 表示长期有效，IP 为空表示不限制。 |
| GET /audit | keys:audit，最近 100 条本账号成功的密钥调用及控制台密钥变更。记录时间、IP、密钥标识、操作和目标，不记录请求正文、口令和密钥明文。 |

密钥只能委派本身拥有的非 keys 权限，不能修改自己、同级或上级密钥。子密钥同时受两级 IP、到期时间与额度约束，成功请求同时计入两级额度。编辑或撤销上级会撤销全部子密钥。仅控制台可管理所有本账号密钥。生产中按需授予库存、成员管理、审计等敏感权限，并按本地数据保留要求管理 api_audit 表。认证失败为 401，未授权为 403，额度耗尽为 429。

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
| `POST /api/projects` | `Kind` 为上方十种项目模块之一，`Slug` 留空自动生成。`Mode` 可用 `sequence`、`round`、`random` 或 `device`。 |
| `POST /api/batch` | 提交 1 至 100 个短网址对象组成的数组，任一失败整批回滚。 |
| `GET /api/projects/{slug}` | 返回 `Project` 与 `Visits`。 |
| `PUT /api/projects/{slug}` | 提交修改后的完整 `Project`，保留 `ProjectID`、`Version` 和已有目标的 `ID`。版本冲突返回 409，应重新读取后合并修改。 |
| `POST /api/projects/{slug}/status` | 发送 `{"Disabled":true}` 停用，发送 `{"Disabled":false}` 重新启用。缺少布尔值会返回 400。 |
| `POST /api/projects/{slug}/reset` | 发送 `{}` 清空项目访问统计，或发送 `{"Target":"目标 ID"}` 重置单个目标。无效目标、`null` 或其他操作的字段会返回 400。 |
| `DELETE /api/projects/{slug}` | 永久删除所属项目和关联数据。 |

控制台在查看详情、启停、清零、删除和操作库存时附带 `?project={ProjectID}&version={Version}`。服务端会拒绝与当前项目不符的请求并返回 409，避免旧页面修改已更新或同短码重建的项目。原有调用方可省略这两个参数。

登录控制台后，详情接口的 `view=visits` 只返回项目和来源数据。卡密项目用 `view=stock` 单独读取库存，每页最多 100 条，返回 `Stock`、`Remaining`、`Title` 和 `Next`。下一页传 `after={Next}`，`Next` 为 0 时结束。不指定视图时保留原有详情格式。

公开项目使用 302 临时重定向以便随时切换目标。API 失败返回对应 HTTP 状态码及 `error` 文本。额度按成功提交的请求计数，0 表示不限额。

保留 [原项目 MIT 许可](LICENSE-MIT)。界面使用 [Lucide 图标许可](LICENSE-Lucide) 下的部分图标。
