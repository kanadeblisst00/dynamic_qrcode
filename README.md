# 码枢 Mashu · 动态二维码与短网址

码枢是一个可以自己部署的动态二维码和短网址管理平台。假设你已经印好了一批活动海报，报名结束后想让扫码的人看到回放。只要海报上印的是码枢生成的**分享二维码**，你就可以在工作台把目标从报名页换成回放页，继续使用原来的海报。

二维码里保存的是你自己域名下的固定入口，例如 `https://go.example.com/s/event`。访客每次打开入口，码枢都会根据当前配置选择目标。**请持续保留印刷时使用的域名和项目短码**，并确保服务可访问。

| 项目类型 | 访客扫码后看到什么 | 适用场景 |
| --- | --- | --- |
| 群活码 | 显示群二维码的页面 | 群码过期后换图，或为多个群设置分配上限 |
| 客服码 | 带客服二维码、联系方式或在线时段的页面 | 轮询分配客服，按业务分组展示 |
| 渠道码 | 跳转到目标网址 | 区分不同投放来源，查看访问设备和渠道效果 |
| 短网址 | 跳转到目标网址 | 自定义短码、批量建链，让不同设备打开不同页面 |

服务端使用 Go 和 PostgreSQL。管理界面、访客页面和建表脚本都嵌入了可执行文件，无需单独部署前端。

## 快速开始

[本地试用](#用-docker-在本机试用) · [源码运行](#从源码运行) · [创建第一个项目](#创建第一个项目) · [正式部署](#正式部署) · [API 与 MCP](#api-与-mcp) · [开发与测试](#开发与测试)

先获取源码。以下命令以 Bash 为例。

```bash
git clone https://github.com/kanadeblisst00/dynamic_qrcode.git
cd dynamic_qrcode
```

### 用 Docker 在本机试用

准备 Docker 和 OpenSSL。以下命令使用独立的 Docker 网络，数据库不映射宿主机端口，工作台只允许本机访问。请在同一个终端里依次执行。

**1. 构建应用并启动数据库。** 首次运行会生成随机数据库密码。请妥善保存密码，后续重建容器并连接已有数据卷时仍需使用它。

```bash
docker build -t mashu:local .
docker network create mashu-net
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"
docker run -d --name mashu-db --network mashu-net \
  -e POSTGRES_DB=mashu -e POSTGRES_PASSWORD \
  -v mashu-data:/var/lib/postgresql/data postgres:16

docker exec mashu-db pg_isready -h 127.0.0.1 -U postgres -d mashu
```

等待最后一条命令显示 `accepting connections`。若数据库仍在初始化，稍后只需重新执行这条检查命令。

**2. 启动工作台。** 按提示设置一个随机的初始化口令，首次创建管理员时还会用到它。

```bash
export DATABASE_URL="postgresql://postgres:$POSTGRES_PASSWORD@mashu-db:5432/mashu?sslmode=disable"
export PUBLIC_URL=http://127.0.0.1:8080
read -rsp '请设置初始化口令：' SETUP_TOKEN
echo
export SETUP_TOKEN
docker run -d --name mashu --network mashu-net \
  -p 127.0.0.1:8080:8080 \
  -e DATABASE_URL -e PUBLIC_URL -e SETUP_TOKEN mashu:local
```

打开 [工作台](http://127.0.0.1:8080/)。如启动失败，运行 `docker logs mashu` 查看原因。数据库和上传的素材保存在 `mashu-data` 卷中。停止试用可执行 `docker stop mashu mashu-db`。再次使用时先执行 `docker start mashu-db`，等数据库就绪后再执行 `docker start mashu`。

### 从源码运行

已有 PostgreSQL 时，可以直接使用 Go 1.25.0 或更高版本。先创建一个空数据库，确保连接账号能在目标 schema 中创建和修改表。首次启动会自动执行 [schema.sql](schema.sql)。

```bash
read -rsp '请输入 PostgreSQL 连接地址：' DATABASE_URL
echo
export DATABASE_URL
export PUBLIC_URL=http://127.0.0.1:8080
go run .
```

连接地址格式为 `postgresql://用户:密码@主机:端口/数据库`，用户名和密码中的特殊字符需要做 URL 编码。从本机直接打开 [工作台](http://127.0.0.1:8080/) 即可初始化。如需独立程序，在仓库根目录运行 `go build -o mashu .`，然后运行 `./mashu`。

## 创建第一个项目

1. **创建管理员。** 在首次打开的页面填写账号、邮箱和密码（10 至 72 字节）。配置了 `SETUP_TOKEN` 时，还需要输入初始化口令。点击「创建并进入工作台」。
2. **创建短网址。** 选择「新建项目」→「短网址」。填写标题「活动报名」，自定义短码填 `event`。在「分流目标」里将目标网址设为 `https://example.com/`，点击「创建项目」。
3. **验证跳转。** 在分享窗口复制链接，在本机浏览器打开 `http://127.0.0.1:8080/s/event`。确认浏览器跳转到目标站点。也可以在项目列表点击「分享」→「下载二维码」获取 PNG 图片。
4. **换目标再试。** 在项目列表中点击「编辑」，将目标网址改成 `https://example.org/`，保存后重新打开同一个 `/s/event` 链接。回到「访问统计」查看结果。

> **手机扫码打不开本机示例？** 手机会把 `127.0.0.1` 当作手机自身。对外使用前，请按下节配置手机能访问的地址，重新下载分享二维码并用手机实测，再印刷或投放。

### 多个目标如何分配

- **顺序分配**优先使用第一个可用目标，达到上限后再切换。需要平均分配时选择「轮询均分」，也可以选择「随机分配」或「按设备匹配」。按设备匹配时，建议保留一个通用目标。
- **群活码**可在「分流目标」选择「上传/选图」手动更新群码。自动同步需要另行接入同步客户端，在收到二维码或目标链接前，待同步目标不会展示给访客。访问次数和实际群人数分别计量。
- **访客去重**可通过「7 天内同一浏览器固定目标」开启。只要原分配仍然有效，重复访问会沿用原目标，不重复计数。访问次数和长按、复制、点击等互动只能反映页面行为，无法确认入群或成交。
- **渠道追踪**可在推广链接上附加 `?utm_source=poster` 等来源标记，在项目「访问详情」中查看。统计按 `Asia/Shanghai` 时区计算。

## 正式部署

将应用放在支持 HTTPS 的反向代理后面，把域名解析到代理，并将站点根路径转发给应用。保留原始 Host、路径和查询参数。配置多个域名时，先让它们都能访问同一服务，再到「系统设置」添加授权域名，在「成员权限」中分配给用户组。

启动前向服务进程或容器注入环境变量。应用直接读取环境变量，不会自动加载 `.env` 文件。

| 变量 | 用途 |
| --- | --- |
| `DATABASE_URL` | 必填。以 `postgresql://` 或 `postgres://` 开头的数据库地址。生产环境应使用专用账号和受保护的连接，避免沿用本地示例的超级用户与 `sslmode=disable`。 |
| `ADDR` | 进程监听地址。源码运行默认 `127.0.0.1:8080`，容器内默认 `0.0.0.0:8080`。 |
| `PUBLIC_URL` | 用户可访问的站点地址，如 `https://go.example.com`。含协议，可带端口，不含子路径、查询参数或片段。默认按 `http://` 加 `ADDR` 生成。用于默认分享地址、素材和密码重置链接。 |
| `SETUP_TOKEN` | 首次远程初始化所需口令。请在对外开放前设置，完成初始化后可从部署配置移除。未设置时，仅允许本机回环地址且端口匹配的请求初始化。 |
| `TRUSTED_PROXY` | 可选。仅信任这一个直连代理 IP 提供的 `X-Real-IP`。代理需覆盖客户端传入的同名头。未配置时记录直连 IP。 |
| `SMTP_ADDR`、`SMTP_FROM`、`SMTP_USER`、`SMTP_PASSWORD` | 邮件服务器的主机和端口、发件人和认证信息。用于找回密码和邮件通知。465 端口使用 TLS，其他端口要求 STARTTLS。 |
| `NOTIFY_EMAIL`、`NOTIFY_WEBHOOK`、`NOTIFY_FORMAT` | 告警收件人和 Webhook。默认发送 JSON，也支持 `wecom`、`bark` 和 `serverchan`。 |
| `IP2REGION_XDB` | 可选的本地 IPv4 地域数据库路径。未指定时会尝试读取工作目录下的 `ip2region.xdb`。 |

**上线检查**

- 访问 `GET /healthz`，应用能连通数据库时返回 HTTP 200 和 `{"status":"ok"}`。再用手机访问实际推广链接，确认域名、证书、页面和跳转均正常。
- 备份 PostgreSQL 并限制备份访问权限。库中包含账号、上传图片、访问 IP 和来源记录。按业务需要清理访问记录，限制可查看明细的账号和密钥。
- 升级前先备份。程序会维护自身的表结构，不会自动导入其他短链系统的数据。迁移旧链接时，按原短码重建项目，逐一验证入口后再切换域名。

## API 与 MCP

在工作台「开放 API」→「创建密钥」按模块勾选操作，保存后立即复制密钥。可设置过期时间、额度和来源 IP。密钥权限受所属账号当前权限限制，成员还需要所在用户组开放 API 模块。请将密钥存入密钥管理工具，避免写入源码、公开配置和浏览器脚本。

### 用 REST API 创建短网址

下面的示例需要 `short:create`。在本地试用时执行以下命令，远程使用时将 `BASE_URL` 换成实际的 HTTPS 地址。

```bash
BASE_URL=http://127.0.0.1:8080
read -rsp '请输入 API 密钥：' API_KEY
echo
printf 'Authorization: Bearer %s\n' "$API_KEY" | \
  curl -fsS "$BASE_URL/api/projects" -H @- \
  -H 'Content-Type: application/json' \
  -d '{"Kind":"short","Title":"产品手册","Slug":"guide","Targets":[{"URL":"https://example.com/"}]}'
unset API_KEY
```

成功后响应中的 `URL` 是推广链接，`/qr/guide` 提供对应的 PNG 图片。短码需为 3 至 48 位英文字母、数字、下划线或连字符，且不能使用保留名称。重复创建相同短码会返回 HTTP 409，省略 `Slug` 可让服务自动生成。

### 常用接口与授权

项目模块 `kind` 可取 `group`、`service`、`channel` 或 `short`。例如，查询短网址详情需要 `short:read`，仅查询短网址汇总统计可单独授予 `short:stats`。

| 请求 | 权限与说明 |
| --- | --- |
| `GET /api/projects`、`GET /api/projects/{slug}` | `kind:read`。详情含访问来源和 IP。添加 `?view=project` 只返回项目数据。 |
| `POST /api/projects`、`POST /api/batch` | `kind:create`。批量接口仅接受 1 至 100 个短网址组成的 JSON 数组。 |
| `PUT /api/projects/{slug}` | `kind:update`。先读取详情，再修改并提交完整的 `Project` 对象，保留 `Version`、`ProjectID` 和已有目标 ID。版本冲突时重新读取。 |
| `POST /api/projects/{slug}/status` | `kind:status`。提交 `{"Disabled":true}` 暂停，改为 `false` 恢复。通过 PUT 改变启停状态也需要该权限。 |
| `GET /api/stats`、`GET /api/visits` | 汇总需要 `kind:stats`，明细需要 `kind:read`。可用 `days=1`、`7`、`30` 或 `0`（全部）选择时间范围。 |
| `GET /api/assets`、`POST /api/assets` | `assets:read`、`assets:upload`。上传使用 `multipart/form-data`，可重复提交 `image` 文件字段。每次最多 20 张 JPG、PNG 或 GIF，单张最多 5 MiB，请求总大小不超过 32 MiB。 |
| `GET /api/account`、`GET /api/audit` | `account:read` 查看账号与权限，`keys:audit` 查看操作记录。 |

批量操作、子密钥授权、管理员接口和群活码同步流程详见[开放 API 参考](docs/api.md)。如遇 HTTP 401，请检查密钥、到期时间和来源 IP。HTTP 403 通常表示缺少模块或操作权限，HTTP 429 请检查调用额度或频率限制。

### 接入 MCP 客户端

- 使用 **Streamable HTTP** 时，将客户端指向 `https://go.example.com/mcp`，替换为你的实际域名，并由客户端安全注入 `Authorization: Bearer <密钥>`。
- 使用 **Stdio** 时，按[从源码运行](#从源码运行)一节编译程序，在客户端配置可执行文件的绝对路径和参数 `mcp`。为子进程传入 `DATABASE_URL`、`PUBLIC_URL` 和 `MCP_API_KEY`。该模式直接访问 PostgreSQL，适用于可以安全连接数据库的主机。

两种方式与 REST API 共用密钥授权、额度和审计机制。为只读助手单独创建密钥，只勾选所需模块的查看或统计权限。

## 开发与测试

准备 Bash、Go、支持竞态检测的 C 编译器，以及一个允许创建和删除 schema 的**独立测试数据库**。请勿使用生产数据库。

```bash
read -rsp '请输入测试数据库连接地址：' TEST_DATABASE_URL
echo
export TEST_DATABASE_URL
bash scripts/run_go_tests.sh
python3 -B -m unittest discover -s tests -p 'test_*.py' -v
```

[Go 测试脚本](scripts/run_go_tests.sh) 执行 `go vet` 和带竞态检测的 Go 测试。最后一条命令使用 Python 3 检查镜像发布辅助脚本。已有本地应用镜像、Dockerfile 所用的 Go 基础镜像和 Python 3 时，也可运行 `bash scripts/test_in_docker.sh mashu:local`，脚本会创建独立的 PostgreSQL 容器并执行集成测试和启动检查。

### 在 Gitea 上自动构建

仓库保留了 Gitea Actions 的[代码回归检查](.gitea/workflows/tests.yml)和[多架构镜像发布](.gitea/workflows/docker-release.yml)。分支推送和同仓库拉取请求会运行回归检查。推送形如 `v1.2.3` 的标签或手动触发发布时，工作流分别在原生 amd64 和 arm64 环境构建、测试、上传并校验镜像，最后合并多架构清单。

- 为可信 Runner 配置 `ubuntu-24.04-amd64` 和 `ubuntu-24.04-arm64` 标签，预先准备 [Dockerfile](Dockerfile) 指定的对应架构 Go 基础镜像。工作流需要 Docker、Buildx、Bash 和 Python 3。
- 检出代码使用 Gitea 提供的 `GITEA_TOKEN`。在 Gitea Actions 的 Secrets 中设置具备包读写权限的 `REGISTRY_TOKEN`，登录账号使用仓库所有者。
- 默认使用 Gitea 站点的主机和端口，镜像路径取小写的 `所有者/仓库名`。若镜像仓库使用独立地址，请设置 Actions 变量 `CONTAINER_REGISTRY`，例如 `registry.example.com:5000`。不要在仓库中写入凭据。

## 许可证

项目采用 [MIT 许可证](LICENSE)。Lucide 图标的授权条款见 [LICENSE-Lucide](LICENSE-Lucide)。
