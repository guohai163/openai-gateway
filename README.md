# AI 网关 / AI Gateway

[![CI & Container Image](https://github.com/guohai163/openai-gateway/actions/workflows/ci.yml/badge.svg)](https://github.com/guohai163/openai-gateway/actions/workflows/ci.yml)

源码：[guohai163/openai-gateway](https://github.com/guohai163/openai-gateway) · 镜像：`ghcr.io/guohai163/openai-gateway`

![AI Gateway project icon](web/public/openai-icon.png)

最新版本：[v1.35.0](https://github.com/guohai163/openai-gateway/releases/tag/v1.35.0) · [更新与升级说明](CHANGELOG.md)。固定版本部署可将 `.env` 中的 `GATEWAY_IMAGE` 设为 `ghcr.io/guohai163/openai-gateway:1.35.0`。

Go + PostgreSQL 实现的 OpenAI 兼容私有网关，带中英文管理后台。客户端只接触网关私有 Key；上游可选择 OpenAI 官方或阿里云百炼。

## 功能

- 直接添加 OpenAI 或阿里云百炼 API Key，自动同步并保存完整模型列表；共享全部可用上游密钥池。
- 独立的 ChatGPT OAuth 授权菜单：多账户接入、模型列表、Token 加密存储和自动续期；支持选择模型发送测试请求。
- 按可用模型轮询上游 Key，明确拒绝时最多尝试 3 个不同 Key。
- 多用户系统：管理员及普通用户；全员密码＋TOTP 登录，管理员创建账号并生成一次性展示的 14 位初始密码。
- 私有 Key 支持独立 IP 白名单、模型权限、到期与撤销。[轮换密钥](#私有密钥轮换)时可让新旧密钥同时生效，方便客户端分批更新。普通用户最多 3 个，只能使用有效定价模型、查看自己的密钥和调用情况。
- Chat Completions、Embeddings、Responses 和 SSE；Responses 资源归属及多轮上下文持久化绑定。
- 按上游 Key 记录额度阻断、认证错误与限流，支持定时小额探测自动恢复。
- AES-256-GCM 加密上游凭据、私有 Key 和 TOTP 密钥；私有 Key 另存 SHA-256 哈希用于认证，管理员或所属用户可回显；密码 bcrypt；服务端会话、CSRF、登录限速与 OTP 防重放。
- 调用记录展示输入/输出 Token 与估算费用、缓存命中与缓存用量；价格快照随记录保存。
- 中英文自动识别、手动切换并记住选择；亮色、暗色主题默认跟随系统，也可手动选择并记住。默认只记录调用元数据；配置 S3 后可按私钥选择存储输入/输出 JSON。
- 上游 Key、OAuth 账户、代理和私有 Key 均可填写可选备注，列表展示并支持编辑；私有 Key 备注遵循原有用户权限。备注最多 2000 字节，升级自动执行 `025_resource_notes.sql`。

## 异常请求日志

管理员在 **调用记录 → 异常请求** 查看 `/v1/` 鉴权阶段被拦截的请求：IP 不在白名单、密钥错误或缺失、密钥停用或过期、所属用户停用，以及来源 IP 无法验证。展示时间、来源 IP、HTTP 状态、拦截原因、关联密钥与用户、请求方法/路径、User-Agent 和请求 UUID，支持实时刷新及按原因、用户、密钥、时间筛选，也可搜索 IP 或凭据指纹。

“IP 不在白名单（密钥匹配）”说明请求持有正确密钥，可用于核对用户是否更换 IP，或排查密钥是否泄漏；错误密钥无法关联到具体用户。凭据指纹使用主密钥参与的 HMAC 摘要，同一凭据可关联重复尝试，不保存密钥原文、认证头、Cookie、查询参数或请求正文。缺失或超长凭据不生成指纹；来源 IP 解析失败时显示为空，不猜测地址。主密钥更换后指纹会变化。

异常日志仅管理员可见，保存在现有日志表中，不计入模型调用量、Token 用量和消费，也不创建 S3 正文归档。升级时自动执行 `021_anomalous_requests.sql`；仅记录升级后发生的异常请求。

## Google Gemini 上游

在管理后台的「上游密钥」中新建密钥，渠道选择 **Google Gemini**，粘贴在 [Google AI Studio](https://aistudio.google.com/api-keys) 创建的 API Key。保存后网关会同步模型目录。客户端使用网关私有 Key 和同步列表中的模型 ID，可通过原生接口调用文本生成及流式生成，具体能力取决于所选模型。

Gemini 下游使用原生协议。OpenAI 和百炼使用 `/v1`，Gemini 使用 `/v1beta`。两个入口各自提供模型目录并使用独立的上游渠道池。

```bash
curl 'https://你的域名/v1beta/models/你的Gemini模型ID:generateContent' \
  -H "X-Goog-Api-Key: $GATEWAY_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"contents":[{"parts":[{"text":"Hello"}]}]}'
```

Gemini 模型目录使用 `GET /v1beta/models`。流式请求使用 `:streamGenerateContent?alt=sse`。手动测试和恢复探测需选择支持文本对话的模型。在「模型定价」选择 Google Gemini 并点击「同步官方价格」，网关会拉取标准付费 Token 单价。同步采用当日生效的官方报价，官方价格切换后可重新同步。无法匹配的模型费用显示为未知。

## 上游密钥请求测试

**上游密钥 / Upstream keys** 列表的 **操作 / Actions** 中提供 **测试** 按钮。选择此密钥已同步列表中支持文本对话的模型，点击 **发送测试请求**，服务端会固定使用该密钥发送 `Hello word!`，展示模型响应、耗时、远程 HTTP 状态、请求 ID 及脱敏后的错误详情。没有模型时先刷新该密钥的模型列表。

管理员接口 `POST /<ADMIN_PATH_PREFIX>/admin/api/upstream_keys/{id}/test` 接受 `{"model":"模型 ID"}`，要求管理员会话及 CSRF。OpenAI 渠道请求 `/v1/responses`，百炼请求其 OpenAI 兼容 Chat Completions 接口，均以流式方式读取完成结果。Gemini 测试使用 Google 原生 generateContent 接口。后台校验模型确实属于所选密钥，不切换其他上游或重试失败请求。手动测试可用于诊断已停用或被阻断的密钥，不修改其启停、认证错误和额度恢复状态。

测试会产生所选上游的实际用量；密钥只在服务端解密，不回传浏览器，审计仅保存测试操作和密钥 ID。文本测试不适用于仅支持图片、音频或 Embeddings 的模型。

## 出站代理

管理员在侧边栏 **代理** 菜单新增、编辑或删除 HTTP、HTTPS、SOCKS5 代理，设置名称、主机、端口、可选用户名/密码、启停和可选到期时间。主机填写域名、IPv4 或 IPv6，不包含协议、路径或账号；端口范围为 `1`～`65535`。HTTP/HTTPS 支持代理认证及 HTTPS CONNECT 隧道，SOCKS5 支持用户名/密码认证并由代理解析目标域名。

保存后可在代理列表点击“测试”，网关会通过该代理访问 `https://ipconfig.io/json`，展示出口 IP、返回信息和耗时；失败时提示检查代理与网络。测试接口 `POST /<ADMIN_PATH_PREFIX>/admin/api/proxies/{ID}/test` 仅限管理员并要求 CSRF，不接受自定义目标地址。

- **上游密钥**：新增或编辑 OpenAI/百炼 Key 时，在“出站代理”选择对应代理。该 Key 的推理、图片、模型目录同步、百炼价格同步、恢复探测与请求测试均使用所选代理。创建密钥时先保存代理选择，再执行首次模型同步。未指定时沿用网关默认网络，包括部署环境已有的 HTTP(S) 代理变量。
- **OAuth 授权**：新增账户前选择代理；已有账户可在列表“代理”列编辑。服务端的授权码换 Token、身份验证/JWKS、Token 续期、模型同步和请求测试均使用该账户的代理。浏览器中的 ChatGPT 登录网页仍使用浏览器自身网络；OAuth 授权进行中不能修改账户代理。
- 代理停用、到期、认证失败或无法连接时，请求失败，**不会自动切换为默认网络**。修改代理主机或凭据后，新请求使用新配置；已放行的连接继续完成。可通过所绑定账户的“同步模型”或“测试”验证实际访问。
- 代理密码使用现有 `MASTER_KEY` 加密保存，不回传浏览器。编辑时留空保留原密码，也可显式清除；用户名留空时移除认证。被账户绑定的代理不能删除，需先改绑或取消绑定。所有代理配置仅管理员可访问，普通用户不能查看或修改。

管理接口：`GET/POST /<ADMIN_PATH_PREFIX>/admin/api/proxies`、`PATCH/DELETE /<ADMIN_PATH_PREFIX>/admin/api/proxies/{id}`。创建/编辑表单字段为 `name`、`protocol`（`http`/`https`/`socks5`）、`host`、`port`、`username`、可选 `password`、`enabled`、可选 RFC3339 `expires_at`（`null` 不过期）；编辑需提交名称、协议、主机、端口和用户名，省略密码保留，空字符串清除。上游密钥创建/编辑、OAuth 开始授权接口接受 `proxy_id`；已有 OAuth 账户通过 `PATCH /<ADMIN_PATH_PREFIX>/admin/api/oauth_accounts/{id}` 修改。`proxy_id` 为空字符串时取消指定，省略时保留原选择。

启动自动执行 `023_outbound_proxies.sql`；已有上游 Key 和 OAuth 账户保持默认网络。升级保留数据库卷及 `MASTER_KEY`，刷新管理页面后即可使用代理菜单。

## ChatGPT OAuth 接入

管理员侧边栏中的 **上游密钥** 继续管理 API Key，**OAuth 授权** 单独管理 ChatGPT 账户，提供账户接入、模型列表、Token 续期和手动请求测试。OAuth 账户不会进入现有上游密钥池，也不会改变 `/v1/models` 或推理路由。

1. 打开 **OAuth 授权**，填写账户或工作区备注，点击 **开始授权**，再点击 **Continue with ChatGPT** 在浏览器中完成登录与授权。
2. 直接运行二进制时，回调监听 `127.0.0.1:1455/auth/callback`。端口可通过 `OAUTH_CALLBACK_PORT` 调整；只绑定回环地址。Docker 或远程部署使用页面中的 **远程部署 / 粘贴回调地址**：浏览器跳回无法访问的本机地址后，将地址栏中的完整 URL 粘贴回管理页面，10 分钟内完成。通过 HTTPS 或 SSH 转发访问远程管理后台。
3. 授权完成后自动同步一次模型；可点击 **同步模型** 更新，再点击模型数量查看。只展示 OpenAI 返回的 `visibility=list` 模型，保留 `slug`、`display_name` 和服务端顺序。没有 ChatGPT 套餐使用权限的账户保留登录信息并提示重新授权。
4. 后台独立任务在启动时和每分钟检查续期，默认在到期前 5 分钟刷新，且不早于 OpenAI 返回的 `earliest_refresh_at`。临时故障按 1 分钟至 1 小时退避重试；失效、撤销或重用的刷新 Token 停止续期并提示重新授权。页面显示到期、下次刷新、上次刷新及错误状态；到期可手动重试刷新。

每次授权生成独立的 state、nonce 和 PKCE，回调只能使用一次；ID Token 通过 OpenAI 的 OIDC/JWKS 验证签名、issuer、audience、有效期和 nonce，重新授权还会检查原账户身份。稳定的主机 UUID 和每个账户的 issued client ID 保存在 PostgreSQL；Access/Refresh/ID Token 及待完成授权的秘密使用现有 `MASTER_KEY` 加密。Access/Refresh Token 不回传浏览器；保留的 ID Token 只作为 OpenAI 授权链接的 `id_token_hint` 使用。凭据不进入浏览器存储、日志或审计记录。续期持有账户行锁，避免多实例同时使用同一个轮换 Refresh Token。

首次使用动态客户端注册，无需配置 client secret 或 API Key。重新授权复用该账户已注册的 client ID 与主机标识。数据库与 `MASTER_KEY` 必须一同备份；部署重启后会继续续期。OpenAI 侧撤销授权后，需要管理员重新登录授权，自动刷新不能恢复被撤销的会话。

### OAuth 账户请求测试

账户操作中的 **测试** 可从该账户已同步的支持模型中选择一个，点击 **发送测试请求** 后由服务端使用该账户的 OAuth Access Token 请求 `POST https://api.openai.com/v1/responses`。请求内容固定为 `Hello word!`，使用数组形式的 `input`、`store=false` 和 `stream=true`；只有收到 `response.completed` 才显示成功。此测试会使用所选账户的 ChatGPT 套餐用量。

管理接口 `POST /<ADMIN_PATH_PREFIX>/admin/api/oauth_accounts/{id}/test` 接受 `{"model":"模型 slug"}`，仅允许已同步列表中的模型，并校验套餐使用权限与 Token 有效期。返回模型响应、耗时、远程 HTTP 状态、请求 ID 及脱敏后的错误诊断；流中途失败、未完成、断流分别显示。Access/Refresh/ID Token 始终保留在服务端；测试不会切换账号或使用 API Key 计费。接口受管理员会话及 CSRF 保护，不加入私有 Key 的调度池。

协议参考：[接入说明](https://developers.openai.com/siwc/token-sharing-open-source/sign-in)、[账户与续期](https://developers.openai.com/siwc/token-sharing-open-source/profiles-and-sessions)、[模型列表](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference)。

## 使用 CI 镜像运行（推荐）

服务器只需要 Docker Engine 和 Docker Compose v2，无须安装 Go 或 Node.js。镜像支持 Linux AMD64 和 ARM64。

### 1. 下载配置并生成部署密钥

```sh
git clone https://github.com/guohai163/openai-gateway.git
cd openai-gateway
cp .env.example .env
openssl rand -hex 24      # 将结果填入 .env 的 POSTGRES_PASSWORD
openssl rand -base64 32   # 将结果填入 .env 的 MASTER_KEY
openssl rand -hex 24      # 将结果填入 .env 的 ADMIN_PASSWORD
openssl rand -hex 16      # 将结果填入 .env 的 ADMIN_PATH_PREFIX
```

编辑 `.env`，替换所有 `replace-with-...` 示例值。`POSTGRES_PASSWORD` 使用上述十六进制字符串，避免数据库连接 URL 转义问题。`.env` 不会被提交或打包到镜像中。

| 变量 | 说明 |
| --- | --- |
| `GATEWAY_IMAGE` | 默认 `ghcr.io/guohai163/openai-gateway:latest`，也可指定版本或 SHA 标签 |
| `POSTGRES_USER` / `POSTGRES_DB` | 数据库用户和库名，默认均为 `openai`；已有数据库沿用原值 |
| `POSTGRES_PASSWORD` | PostgreSQL 密码；第一次初始化后保持不变 |
| `MASTER_KEY` | `openssl rand -base64 32` 生成的加密主密钥；必须随数据库备份妥善保存 |
| `ADMIN_USERNAME` | 管理员用户名，默认 `admin` |
| `ADMIN_PASSWORD` | 首次初始化的管理员密码，至少 12 个字符 |
| `ADMIN_PATH_PREFIX` | 后台入口的 32 位随机字符串，接受字母、数字、下划线和连字符。留空会关闭管理后台 |
| `COOKIE_SECURE` | HTTPS 正式部署设为 `true`；本地 HTTP 试用改为 `false` |
| `BIND_ADDRESS` | 默认 `127.0.0.1`，只向本机暴露网关 8080 端口 |
| `TRUSTED_PROXIES` | Go 服务实际看到的可信代理来源 CIDR，逗号分隔；无代理时留空 |
| `REQUEST_TIMEOUT_SECONDS` | 上游调用总超时，默认 600 秒，包含流式调用 |

### 2. 拉取并启动

运行文件是仓库根目录的 [docker-compose.yaml](docker-compose.yaml)，Docker Compose 会自动识别这个标准文件名。

```sh
docker compose pull
docker compose up -d
docker compose ps
curl --fail http://127.0.0.1:8080/healthz
```

健康检查返回 `{"status":"ok"}` 表示数据库和网关可用。本地试用时将 `COOKIE_SECURE=false`，通过 `http://127.0.0.1:8080/<ADMIN_PATH_PREFIX>/` 登录管理后台，账号取自 `.env`。远程服务器可以用 SSH 转发在本机试用：

```sh
ssh -L 8080:127.0.0.1:8080 user@your-server
```

生产环境使用 [deploy/nginx.conf](deploy/nginx.conf) 配置域名、证书和 HTTPS 反向代理，并保持 `COOKIE_SECURE=true`。不要将数据库端口暴露到公网。

如果拉取镜像时提示 `denied` 或 `unauthorized`，先在 GitHub 的包设置中确认该镜像的可见性。GHCR 首次发布的包可能是私有包：私有包需要在服务器用具有 `read:packages` 权限的 GitHub classic PAT 登录；公开包可以匿名拉取。

```sh
# 在终端环境中设置 GHCR_TOKEN，避免把实际令牌写入仓库或命令文本。
printf '%s' "$GHCR_TOKEN" | docker login ghcr.io -u guohai163 --password-stdin
docker compose pull
docker compose up -d
```

参考：[GHCR 身份认证和包可见性](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry)。

`TRUSTED_PROXIES` 必须配置为 Go 服务实际看到的反向代理来源 CIDR；Docker 转发后可能是 Docker 网桥地址。仅添加精确代理地址，并确保 8080 不能被其他来源绕过代理访问。留空时忽略转发头，以 TCP 来源 IP 校验白名单。Nginx 示例覆盖客户端自带的 `X-Forwarded-For`；可信代理链从右向左解析，遇到首个非可信地址即停止。

### 管理后台入口

升级时在现有 `.env` 中加入 `ADMIN_PATH_PREFIX`，填入 `openssl rand -hex 16` 生成的值。使用新版镜像和 Compose 配置后执行 `docker compose up -d gateway`，再访问 `https://你的域名/<ADMIN_PATH_PREFIX>/` 并重新登录。更换前缀也需要重新创建容器并更新后台书签。

后台页面、静态资源和管理 API 均位于前缀下。站点根路径和旧的 `/admin/api/` 路径返回 404。留空时模型 API 仍可使用。管理后台沿用登录、TOTP 和 CSRF 校验。访问日志可能记录请求路径，应限制这类日志的访问权限。

### 同一站点使用多个 API 域名

将两个域名的 DNS 都指向同一个反向代理，并将请求转发给同一个网关。以 `api.a.com` 和 `api.b.com` 为例，在 [deploy/nginx.conf](deploy/nginx.conf) 的 HTTP 和 HTTPS 配置块中都设置以下域名。

```nginx
server_name api.a.com api.b.com;
```

为 HTTPS 配置覆盖两个域名的证书，也可以为每个域名单独配置证书和 HTTPS 配置块。两个域名都转发到同一个网关实例时，`https://api.a.com/v1` 和 `https://api.b.com/v1` 可使用同一个私有 Key。模型权限、IP 白名单、有效期和用量限额按同一个 Key 校验。

```sh
for host in api.a.com api.b.com; do
  curl --fail "https://$host/v1/models" -H "Authorization: Bearer $OPENAI_KEY"
done
```

### Nginx 前面还有 PROXY protocol 负载均衡

对于 `listen 443 ssl proxy_protocol`，还需要让 Nginx 使用 PROXY protocol 的客户端地址替换 `$remote_addr`。完整示例见 [deploy/nginx-proxy-protocol.conf](deploy/nginx-proxy-protocol.conf)，使用示例域名 `openai.dev`，已包含 SSE 设置；部署时替换域名和证书路径。

```nginx
# 仅信任实际向 Nginx 发送 PROXY protocol 的负载均衡器地址，示例须替换。
set_real_ip_from 192.0.2.10/32;
real_ip_header proxy_protocol;

# 放在 location / 中。覆盖外部客户端自带的转发头。
proxy_set_header X-Real-IP $remote_addr;
proxy_set_header X-Forwarded-For $remote_addr;
proxy_set_header X-Forwarded-Proto $scheme;
proxy_buffering off;
proxy_read_timeout 660s;
```

网关 `.env` 的 `TRUSTED_PROXIES` 则配置 **Nginx 到网关这一跳的来源地址**，例如固定的 Nginx 容器地址 `172.30.0.2/32`（须替换为实际值），修改后重新创建网关容器。Nginx 必须启用 `http_realip_module`，其 443 端口仅允许可信负载均衡器访问。只有前置负载均衡器确实发送 PROXY protocol 时，才使用这个 `listen` 配置。参考：[Nginx Real IP 官方文档](https://nginx.org/en/docs/http/ngx_http_realip_module.html)。

Nginx 和网关在 Docker 中时须加入同一网络；示例 `openai-gateway:8080` 应能从 Nginx 容器解析，使用本仓库 Compose 的服务名时可改为 `gateway:8080`。网关从右向左解析可信链；没有 `X-Forwarded-For` 时，才接受可信来源的 `X-Real-IP`。不在 `TRUSTED_PROXIES` 中的请求会忽略这两个头。调用记录、IP 白名单和后台自动填入的来源 IP 共用同一解析逻辑。

`ADMIN_USERNAME` / `ADMIN_PASSWORD` 只用于空数据库的首次初始化，不会在重启时覆盖已有账号。重启、更新镜像时必须保留原来的 `MASTER_KEY` 和数据库卷。

### 3. 常用运行命令

```sh
# 查看状态和日志
docker compose ps
docker compose logs -f --tail=100 gateway

# 更新到 .env 指定的镜像版本
docker compose pull gateway
docker compose up -d gateway

# 重启服务
docker compose restart gateway

# 停止并移除容器，保留数据库卷
docker compose down
```

数据库持久化在 `postgres_data` 命名卷中。`docker compose down -v` 会删除数据库数据，不用于日常停止服务。升级前先执行文末备份步骤。需要回滚时，将 `.env` 中 `GATEWAY_IMAGE` 改为之前验证过的 SHA 或版本标签，再拉取、启动；涉及数据库变更时使用对应备份恢复。

### 初始配置顺序

1. 添加上游密钥，填写名称、渠道（OpenAI 官方或阿里云百炼）和对应 API Key。OpenAI 使用官方 `/v1/models`；百炼默认使用北京公共 OpenAI 兼容推理地址，并通过百炼 `/api/v1/models` 分页同步百炼支持的模型，不发送组织或项目头；成功后加入共享调度池。点击模型数量可以查看完整模型列表和原始响应。
2. 如需额度恢复探测，在该上游 Key 中填写可用且支持 Responses 的探测模型。留空不影响正常推理，但不会发起恢复探测。
3. 颁发私有 Key，名称仅支持小写字母、数字和连字符（`-`），最多 120 个字符；IP 白名单默认按当前请求者 IPv4 `/24` 或 IPv6 `/64` 自动填写，可手动修改。从全部已同步上游 Key 的模型去重列表中搜索、多选，或选择全部模型。有效期仅支持 30、90、120 天，默认 30 天，从创建或续期时计算。新密钥统一以 `gk-ai-` 开头，客户端 `base_url` 使用 `https://你的域名/v1`。

私有密钥操作栏的“密钥与用法”和新密钥弹窗的“如何使用”打开同一个用法弹层。弹层自动填入密钥和当前网关地址，根据当前私钥允许且可调度的模型提供文本生成、向量、内容审核、图片和音乐生成的 curl 示例。默认选择 `gpt-6-luna`，不可用时优先选择有示例的模型。没有适用模板的模型会显示提示。密钥默认隐藏，点击眼睛图标可在输入框和示例中查看，也可直接复制密钥或完整命令。请从 IP 白名单允许的设备执行命令。既有旧前缀密钥仍可正常认证。

要测试 [Gemini 音乐生成](https://ai.google.dev/gemini-api/docs/music-generation?generate-content=true)，请选择 `models/lyria-4` 等支持 `generateContent` 的 Lyria 模型，复制并运行 curl 命令。响应保存在当前目录的 `lyria.json` 中。收到 HTTP 200 后，点击“复制 MP3 提取命令”，在同一目录执行即可得到 `lyria.mp3`（需安装 `jq` 和 `base64`）。如请求失败，可查看 `lyria.json` 中的错误信息。

早期版本只保存了哈希的私有 Key 无法直接回显。下次通过认证及 IP 白名单检查时，网关会自动补存 AES-GCM 加密副本。也可在“密钥与用法”中粘贴原密钥并点击“验证并保存原密钥”。如果原密钥已经丢失且尚未过期，点击“重新生成密钥”会立即撤销原密钥，生成的新密钥沿用原到期时间。如需续期或分批切换，请使用“轮换密钥”。

`0.0.0.0/32` 只允许来源地址恰好为 `0.0.0.0` 的请求，并不表示全部地址。允许所有 IPv4 地址使用 `0.0.0.0/0`，所有 IPv6 地址使用 `::/0`，也可填写实际来源 IP 或网段；两种地址族分别匹配。认证成功但白名单拒绝时，错误响应的 `error.client_ip` 返回网关识别到的来源 IP，便于核对。

```sh
curl https://ai.example.com/v1/models \
  -H "Authorization: Bearer $OPENAI_KEY"

curl https://ai.example.com/v1/responses \
  -H "Authorization: Bearer $OPENAI_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"model":"你的可用模型ID","input":"你好","stream":true}'
```

不要将上游普通 Key 发给客户端。调用者自带的组织/项目认证头不会传给上游。

### 私有密钥轮换

**请在到期前轮换**，给客户端留出更新时间。已过期的密钥也可以轮换，只有新密钥能通过认证。

1. 在 **私有密钥 → 轮换密钥** 选择新密钥有效期（30、90、120 天）和旧密钥过渡期（立即停用、1 小时、24 小时、3 天或 7 天，默认 24 小时）。新密钥从轮换时开始计时。旧密钥在过渡期结束或原到期时间到达时失效，以较早者为准。例如旧密钥还剩 2 小时，选择 24 小时也只能并行使用 2 小时。
2. 确认后，在“密钥与用法”中复制新密钥，逐个更新客户端的 API Key，网关地址保持不变。列表会显示旧密钥前缀和实际截止时间。回显和复制只提供当前密钥，旧密钥仅保留认证哈希和过渡信息。
3. 验证所有客户端都已切换后，可点击 **停用旧密钥** 提前结束过渡。每条记录最多同时有两个有效密钥，过渡结束后才能再次轮换。

新旧密钥共用同一条记录，继承相同的 IP 白名单、模型权限、上游调度、预算、并发限制、历史用量与 Responses 归属。轮换不增加普通用户的密钥计数。停用整条记录、停用所属用户或删除记录会同时阻止两个密钥的新请求。

升级时自动执行 `029_gateway_key_rotation.sql`，已有密钥和到期时间保持不变。多实例部署请在所有实例升级后再首次轮换，旧版本只识别当前密钥。使用管理 API 续期的脚本需改用下方的 `POST /gateway_keys/{id}/rotate` 并将新密钥更新到客户端。

## API

| 接口 | 行为 |
| --- | --- |
| `GET /v1/models` | 私有权限与当前可调度模型交集 |
| `POST /v1/chat/completions` | JSON / SSE |
| `POST /v1/embeddings` | JSON |
| `POST /v1/moderations` | OpenAI 文本和图片内容审核，默认模型 `omni-moderation-latest` |
| `POST /v1/images/generations` | JSON / SSE，图片生成 |
| `POST /v1/images/edits` | JSON 图片引用或 multipart 文件上传 / SSE，图片编辑 |
| `POST /v1/responses` | JSON / SSE，支持 `previous_response_id` |
| `GET, DELETE /v1/responses/{id}` | 绑定原上游并校验私有 Key 归属 |
| `POST /v1/responses/{id}/cancel` | 取消后台响应 |
| `GET /v1/responses/{id}/input_items` | 查询输入项，支持分页查询参数 |
| `GET /healthz` | 数据库健康检查 |

文本接口请求及非流式响应上限 32 MiB，单 SSE 事件上限 8 MiB。Images 接口请求、非流式响应及单 SSE 事件上限分别为 **128 MiB**；此限制针对整个请求，不是每张图片，多个文件合计也需在限制内。图片上传使用权限为 `0600` 的临时文件缓冲，以便在上游明确拒绝后换 Key 重试，请求结束即删除；不会保存到 PostgreSQL。前置 Nginx 需设置 `client_max_body_size 128m`，参考 `deploy/` 示例。客户端断开会取消上游请求。代理不会解析并重写模型输出；仅旁读 ID、usage 和结构化错误。为保持最小权限，不开放 Files、Batch、Conversations 管理或 WebSocket。

### 内容审核

客户端使用网关私有 Key 调用 `POST /v1/moderations`。`omni-moderation-latest` 接受文本、文本数组或包含 `text` 和 `image_url` 的输入数组，网关原样返回上游的审核结果。模型需出现在已同步的 OpenAI 上游模型目录中，并对私有 Key 授权。普通用户的密钥仍要求定价已同步，可在「模型定价」中同步 OpenAI 官方价格以导入该免费模型。

```sh
curl https://ai.example.com/v1/moderations \
  -H "Authorization: Bearer $GATEWAY_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"model":"omni-moderation-latest","input":"A quiet garden"}'
```

### 图片生成与编辑

使用上游模型列表中已同步、且私有 Key 已授权的精确模型 ID，例如 `gpt-image-2.5-flare` 或 `gpt-image-2.5-sunburst`（不是 `gpt-images-2.5`）。两个接口都要求显式传入 `model`，避免上游默认模型变化绕过授权；模型是否可用仍取决于上游 Key 权限。参数、返回图片的 base64 和上游错误保持原样。

```bash
# 生成图片：返回 JSON；使用 stream:true 可接收原始 SSE 事件。
curl https://ai.example.com/v1/images/generations \
  -H "Authorization: Bearer $OPENAI_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"model":"gpt-image-2.5-flare","prompt":"一只坐在云上的水獭","size":"1024x1024","quality":"high"}'

# 上传参考图片编辑；可重复 image[]，也可添加 -F 'mask=@mask.png'。
curl https://ai.example.com/v1/images/edits \
  -H "Authorization: Bearer $OPENAI_KEY" \
  -F 'model=gpt-image-2.5-sunburst' \
  -F 'image[]=@input.png' \
  -F 'prompt=把背景改为星空' \
  -F 'quality=high'

# JSON 编辑支持 URL 或 data URL；网关不下载这些 URL。
curl https://ai.example.com/v1/images/edits \
  -H "Authorization: Bearer $OPENAI_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"model":"gpt-image-2.5-sunburst","images":[{"image_url":"https://example.com/input.png"}],"prompt":"把背景改为星空"}'
```

multipart 保留原始 boundary、重复图片字段、文件字节、mask 及其他参数；重复 `model` 字段会拒绝。请求按现有模型权限调度，明确的认证/额度/限流拒绝最多切换 3 个不同 Key；开始输出或结果不确定时不重放生成。`stream:true` 时转发 `image_generation.*` / `image_edit.*` 事件，记录完成事件中的用量。流式中断但上游未返回用量时显示未知，不按图片张数猜测 Token。

详见官方 [图片生成接口](https://developers.openai.com/api/reference/resources/images/methods/generate)、[图片编辑接口](https://developers.openai.com/api/reference/resources/images/methods/edit)。Images 的 `file_id` 依赖其上传时的上游 Key 范围；网关尚未代理 Files，也不跨 Key 管理这些 ID，推荐使用 multipart、URL 或 data URL。

Responses ID 只能由创建它的私有 Key 使用；后续轮次与资源操作绑定原上游，禁用、额度不足或模型不可用时返回 `503 no_available_upstream`，不会切换账户。只接受本网关生成并登记的 ID。保留上游 `store` 默认行为；使用 `store=false` 时上游可能不支持后续查询或续接，网关不会额外保存上下文。

控制台 API 位于 `/<ADMIN_PATH_PREFIX>/admin/api`。先 `POST /login` 验证邮箱（旧管理员可使用原用户名）和密码，取得短期验证 Cookie 与 `csrf`；再 `POST /mfa` 提交 `{"otp":"六位动态码"}` 并携带 `X-CSRF-Token`，通过后才取得正式会话。首次登录需先绑定身份验证器；仅密码不能进入系统。非 GET 操作均携带 CSRF Token。后台使用这些相同接口：

- `GET /session`、`POST /logout`、`GET /dashboard`、`GET /settings`。
- `GET /client_ip` 返回当前请求的 `client_ip` 和建议的 `default_cidr`（IPv4 `/24`、IPv6 `/64`）。新建私有 Key 时自动填入白名单，可手动修改；编辑已有 Key 保留原白名单。客户端 IP 沿用 `TRUSTED_PROXIES` 的可信代理解析，不信任任意转发头。
- `GET, POST /upstream_keys|gateway_keys`；`PATCH /{resource}/{id}` 修改名称、启停及对应权限。上游密钥明文不可修改，需要创建新资源进行轮换；新建上游 Key 支持 `platform` 为 `openai`（默认）、`bailian` 或 `gemini`，并需要填写对应渠道的 API Key。
- `POST /upstream_keys/{id}/refresh`、`POST /upstream_keys/{id}/reset_auth`、`POST /upstream_keys/{id}/probe`。
- `GET /upstream_keys/{id}/model_catalog` 返回最近一次成功同步的完整上游模型响应和同步时间；也可在上游密钥列表点击模型数量查看。
- 私有 Key 使用 `models` 数组设置模型权限。管理员的 `["*"]` 表示全部当前及未来可用模型，普通用户的 `["*"]` 仅表示全部当前及未来具有有效完整定价的模型。新建必须传入整数 `expires_in_days`（30、90、120），不接受任意 `expires_at`。编辑时保留现有到期时间，`PATCH` 传入 `expires_in_days` 会返回 `400 key_rotation_required`。
- `GET /logs|audit`；列表支持 `limit`（1–500）、`offset`。
- `POST /gateway_keys/{id}/reveal` 传入 `{}` 回显当前密钥，或用 `{"key":"原密钥"}` 验证补录尚未保存加密副本的当前密钥。列表返回 `can_reveal` 和前缀，不返回密钥、哈希或密文。
- `POST /gateway_keys/{id}/rotate` 传入 `{"current_prefix":"gk-ai-abcdefgh","expires_in_days":90,"grace_hours":24}`。请用列表中当前的 `prefix` 原值。有效期可选 30、90、120 天，过渡期为 0 到 168 的整数小时，0 表示立即撤销旧密钥。返回新密钥 `key`、`prefix`、`expires_at`，以及 `previous_prefix`、`previous_expires_at`。后两项也在列表中提供，无过渡时均为 `null`。过渡中再次轮换返回 `409 key_rotation_in_progress`。空对象 `{}` 仅用于重新生成未过期、没有加密副本的早期密钥，立即撤销旧密钥并保留原到期时间。
- `POST /gateway_keys/{id}/revoke_previous` 传入 `{"previous_prefix":"gk-ai-abcdefgh"}`，使用列表中的 `previous_prefix` 提前撤销过渡中的旧密钥。轮换或提前撤销时若前缀已变更，返回 `409 key_changed`，请刷新列表核对后再操作。
- `DELETE /gateway_keys/{id}` 删除私有密钥，撤销新旧凭据并清除加密副本，保留历史调用、用量与 Responses 归属。已删除密钥不可通过编辑重新启用。

以上私有密钥操作需要管理员或所属用户的有效会话，写操作及回显须通过 CSRF 校验。回显、补录、轮换与提前撤销均有审计记录，记录中不含密钥值。响应带 `Cache-Control: no-store`。

网关错误格式：`{"error":{"message":"model_not_allowed","type":"gateway_error","param":null,"code":"model_not_allowed"}}`。客户端应读取稳定的 `error.code`；后台将已知错误映射为所选语言。

## 多用户、权限与 TOTP

仅管理员可以在“用户管理”创建账号：输入邮箱，默认角色为普通用户，也可选择管理员。系统使用密码学随机数生成 14 位初始密码，仅在创建或重置后展示一次，不发送邮件、不保存明文。用户可自行修改密码，无需首次强制修改；修改时验证当前密码和一个尚未使用的 OTP，随后全部会话退出。

| 能力 | 管理员 | 普通用户 |
| --- | --- | --- |
| 用户、上游、价格同步、系统设置、管理审计 | 可管理 | 不可访问 |
| 私钥及调用记录 | 全部用户 | 仅自己，包括自己的历史调用 |
| 创建私钥 | 无三个限制 | 最多 3 个未删除私钥，禁用/过期仍计数，删除释放名额；并发安全 |
| IP 白名单 | 可配置 IPv4/IPv6/CIDR | 支持具体 IP 和限定 CIDR；禁止 `/0` 全网、`0.0.0.0`、`::` 及未指定地址网络 |
| 可用模型 | 按私钥权限选择已同步模型 | 同时要求当前有效完整价格；创建、列表及实际调用均校验 |
| 输入/输出正文存储 | 按私钥配置 | 不能查看或修改配置；接口不返回开关、存储路径或归档状态 |

普通用户默认只看到“私有密钥”“调用记录”“我的账号”，可回显、复制、修改、续期或删除自己的私钥，并展开自己的自然月模型消费。上游 ID、名称及配置信息不返回给普通用户。默认白名单按其当前连接来源填入具体 IP（IPv4 `/32`、IPv6 `/128`），管理员仍默认 `/24`、`/64`。可信代理解析规则沿用 `TRUSTED_PROXIES`。

“有价格”指 `model_pricing` 的 `price_status=ready`：精确模型、当前有效来源、已知上下文规则及必要的输入/输出分项价格。管理员同步价格后，普通用户模型列表自动更新；无价或失效价格不可通过已有私钥继续调用。普通用户调用仅支持已有 Standard/default 单价档位。管理员可为任一用户的私钥配置 S3 输入/输出记录，普通用户提交相关字段统一被拒绝，不能借助错误探测是否启用了存储。

首次登录会展示**本地生成**的绑定二维码和手动密钥，支持 Google Authenticator、Microsoft Authenticator 等 TOTP App。密钥仅用于本地二维码，不发送到第三方服务。使用 SHA-1、6 位码、30 秒周期，允许相邻时间窗口，校验成功后同一时间步不能再次使用；服务器和手机需保持时间同步。短期验证凭据 5 分钟过期、最多 5 次验证码尝试；IP 限速和账号失败锁定同时生效。TOTP 密钥使用 `MASTER_KEY` 加密入库，备份时一并保管主密钥。

管理员可停用用户、切换角色、重置密码和 OTP。相关操作会使目标用户的登录会话及尚未完成的验证凭据失效；**停用用户同时阻止其全部私钥的新请求**，重新启用后仍需重新登录。重置密码保留原 OTP，重置 OTP 后下次用原密码登录需重新绑定。不能停用或降级最后一名启用的管理员；管理员降级前，其未删除私钥必须不超过三个，白名单也必须符合普通用户规则。操作写入审计，密码、验证码和绑定密钥不进入日志。

新增接口（均需对应权限的正式会话与 CSRF）：

- `GET, POST /<ADMIN_PATH_PREFIX>/admin/api/users`：管理员列出或创建用户；`POST` 接收 `email`、可选 `role`（`user` / `admin`）。
- `PATCH /<ADMIN_PATH_PREFIX>/admin/api/users/{id}`：管理员设置 `role` 或 `enabled`。
- `POST /<ADMIN_PATH_PREFIX>/admin/api/users/{id}/reset_password`、`reset_otp`：管理员重置凭据；新密码仅此次响应可见。
- `GET /<ADMIN_PATH_PREFIX>/admin/api/account`、`POST /<ADMIN_PATH_PREFIX>/admin/api/account/password`：当前账号及修改密码；后者接收 `current_password`、`password`（12–72 字节）、`otp`。
- 普通用户对私钥列表、回显、编辑、删除、消费统计和调用记录接口始终按所属用户过滤；跨用户 ID 返回 `404`。

升级会自动执行 `011_users_and_mfa.sql`，保留原管理员用户名及密码哈希，已有私钥和历史记录归原管理员，**全部旧会话退出，原管理员下一次登录也必须绑定 OTP**。不需要重新颁发已有 API Key。迁移替换旧管理员表，回滚旧程序需要恢复升级前数据库备份。

丢失身份验证器时由另一名管理员重置 OTP。若唯一管理员无法登录，数据库维护者可在确认账号归属后，通过数据库事务清除该账号的 `totp_secret`、将 `totp_last_step=-1`、递增 `auth_version`，并删除对应 `sessions` 与 `login_challenges`；保留密码哈希，之后必须使用原密码重新绑定。不要通过关闭 OTP 校验恢复访问。

## 模型定价

管理菜单中的“模型定价”页面可选择 OpenAI、阿里云百炼或 Google Gemini，点击“同步官方价格”随时更新。OpenAI 从 [官方价格页的 Markdown](https://developers.openai.com/api/docs/pricing.md) 读取 **Standard 文本、向量和图像 Token**价格，无须提供 Admin Key。百炼使用官方[查询模型列表 API](https://help.aliyun.com/zh/model-studio/list-models) `GET /api/v1/models`，后端使用已保存、启用且未失效的百炼上游 API Key 分页获取 `output.models[].prices`，密钥不会返回浏览器。

Gemini 从 [Google 官方价格页](https://aistudio.google.com/docs/pricing) 同步标准付费 Token 价格（美元 / 百万 Token）。[原 Helium 模型文档](https://aistudio.google.com/docs/models/gemini-4-helium)已重定向到 [Gemini Helium](https://aistudio.google.com/docs/models/gemini-helium)，因此在官方未单独列价时，`gemini-4-helium` 使用 `gemini-helium` 的报价。其他模型仍按精确 ID 匹配。同步后，历史缺价的成功请求若用量和缓存信息完整、档位为标准且模型有统一单价，调用记录会显示“按现价估算”。参考金额随同步后的价格变化，不会写入历史费用、消费统计或预算。

- PostgreSQL 的 `model_pricing` 表以 `(platform, model)` 为联合主键，同名模型在不同平台的价格独立。普通用户可选择具有完整有效定价的 OpenAI 或百炼模型，实际路由仍按上游平台匹配价格。百炼模型是否可调用取决于 API Key 权限及模型支持的协议。
- 金额使用 `NUMERIC(24,10)`。OpenAI 为 USD / 百万 Token；当前百炼接入限定北京公共入口，按该地区 CNY / 百万 Token 原价保存，不隐含换汇。调用快照保留币种；月消费、模型统计和费用趋势按币种分别汇总，人民币和美元不会相加。图片模型在 `modality_prices` 中分别保存 `text` 和 `image` 的十进制单价，文本与图像费率互不替代，图片输出使用图像单价；非按张收费。分别保存输入、输出、缓存输入，以及长上下文输入、输出和缓存输入单价；向量模型没有输出计费时显示“不适用”。
- `long_context_policy` 区分无公开分档、已知分档和规则未知；`long_context_threshold` 保存实际输入 Token 阈值，`long_context_surcharge` 表示长上下文输入或输出单价是否更高。**200K 不是通用加价阈值，KB 也不是计价单位**：若官方标注超过 272K 后加价，就保存并显示 272000 输入 Token；普通价和长上下文价在同一价格格显示，窄窗口无需横向滚动查找。
- 上游模型同步成功时自动建立尚未匹配价格的记录。OpenAI 使用 `/v1/models`；百炼使用 `/api/v1/models` 并自动翻页。价格按精确模型 ID 匹配，不用名称前缀推断快照模型的价格；缺失价格、当前来源未再匹配或上下文规则无法确认的记录标红，支持筛选查看。
- 页面分别显示官方已公布价格和是否已在本机上游模型列表中发现。模型没有价格不会阻止正常转发，也不会被当作免费模型。
- 同步以事务更新，平台互不覆盖。网络失败、分页不完整、来源结构不再识别或出现相互冲突的价格时保留旧数据并显示错误；OpenAI 使用网页解析，百炼使用官方结构化 API。
- 百炼完整原始报价保存在 `source_prices`，页面可展开查看所有档位和原始计价单位。当前费用估算支持明确的默认 Token 单价或两个连续输入区间；三档及以上、思考模式差异、按张/分钟等报价保留供查看，但不会按基础 Token 单价估算，普通用户仍受完整有效定价限制。缓存价仅在 API 明确返回时写入，不自行套用折扣；Batch、Flex、Fast 等价格也不会混入 Standard 估算。不会对私有 Key 执行收费或扣减。
- 百炼普通调用分别使用 `input_token`、`output_token` 和隐式缓存 `input_token_cache`；同组的 Batch、显式缓存创建/读取报价保留展示，不会导致普通价格失效。支持 `输入<=256k`、`256k<输入<=1m` 等中文区间。显式缓存用量单独标记为暂不支持估算，避免误套隐式缓存单价。从 `v1.14.2` 起，启动时自动用当前解析器检查已保存、仍有效且标记为规则未知的百炼原始报价；能够完整识别的记录自动恢复计费，无须再次同步。此操作不访问上游，不改变官方同步时间；报价失效、缺少原始报价或仍有无法确认的规则时保留原状态，需要手动同步或核实。修复适用于后续请求，历史未知费用保持原始快照，不会按新价格自动重算。

管理接口包括 `GET /<ADMIN_PATH_PREFIX>/admin/api/pricing?platform=bailian&q=模型ID&missing=true&limit=100&offset=0` 和 `POST /<ADMIN_PATH_PREFIX>/admin/api/pricing/sync?platform=bailian`。`platform` 支持 `openai`（默认）、`bailian` 和 `gemini`。均需管理员会话，手动同步还需 CSRF Token。平台同步记录保存在 `model_pricing_sync` 表。升级自动执行 `014_bailian_pricing.sql`，为旧库增加 CNY 和原始报价字段。请保留原数据库卷和 `MASTER_KEY`。

本次迁移 `007_model_pricing.sql` 自动创建定价表并为已有模型建立待定价记录；网关项目管理接口和菜单已移除，旧项目资料归档为 `archived_gateway_projects`，上游请求完全使用密钥自身范围。历史迁移文件仍保留，保证从早期版本升级可重放迁移。升级保持原数据卷和 `MASTER_KEY`，无须重新导入密钥。

图片模型分项价格由 `009_modality_prices.sql` 增加到现有定价表，更新后手动同步即可补全。`gpt-image-2.5-flare` / `gpt-image-2.5-sunburst` 的文本、图像 Token 价格分行显示，缺失分项仍标红。直接 Images API 按 `usage.input_tokens_details.text_tokens`、`image_tokens` 和输出图像 Token 分别计算，快照保留分项价格和用量，计入现有自然月消费及模型统计。缺少或不一致的用量显示未知/部分费用。GPT Image 2 / 2.5 的缓存单价仅适用于 Responses API 的图片工具，直接 Images API 显示“缓存不适用”，参考[官方缓存输入价格说明](https://developers.openai.com/api/docs/guides/image-generation#cached-input-pricing)。Responses/Chat 中无法归属到具体图片模型的多模态用量仍不套用文本费用估算。

## 调用记录：费用与缓存

- 上游HTTP错误可点击失败状态查看已保存的错误代码、参数和说明（新请求才保存，旧记录不回填）。上游拒绝同时写入 `WARN upstream request rejected` 容器日志，包含 `request_uuid`、`model`、`upstream_key_id`、`status`、`error_code`、`error_param`、`error_message` 和实际缓存策略/时长；错误说明最多2000字符，参数最多256字符，不写入认证头、密钥或完整请求/响应正文。可用 `docker logs --since 10m openai-gateway` 查看。

- 管理员可在私钥新建/编辑页配置“提示词缓存”：`prompt_cache_mode=inherit`（默认跟随调用方）或 `first_system`（缓存首个完整前置system），`prompt_cache_ttl=30m|12h`。普通用户不能读取或修改私钥的缓存配置，实际请求仍执行管理员保存的策略。
- 平台缓存适用于GPT-5.6及以后模型的Chat Completions和Responses。平台强制显式缓存并覆盖原有缓存参数和消息/内容块上的断点，仅在第一条前置system消息末尾写入缓存；用户日志不设断点，不改变文本、消息顺序或工具定义。没有前置system（包括仅有Responses顶层instructions）时不添加断点、不缓存动态输入。未知或较旧模型保持原样。
- Chat当前自动使用30m，即便私钥选择12h；Responses按配置使用30m/12h。TTL只写入请求级 `prompt_cache_options.ttl`，内容块的 `prompt_cache_breakpoint` 仅写入 `mode=explicit` 并继承请求时长，兼容不支持断点内TTL的上游部署。实际策略和TTL见响应头 `X-Gateway-Prompt-Cache` / `X-Gateway-Prompt-Cache-TTL` 和 `pricing_snapshot.prompt_cache_policy` / `prompt_cache_ttl`，费用详情中显示实际时长。输入JSON存储保留请求者原文，不是注入后的请求正文。官方接口兼容性参考：[Chat参数](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create)、[缓存说明](https://developers.openai.com/api/docs/guides/prompt-caching)。
- GPT-5.6 及以后模型的 Chat / Responses 请求，优先使用上游提供的缓存写入有效期分项。分项完全缺失且用量一致时，根据实际发出的请求推定：请求级与所有断点均未配置 TTL 时按官方默认 `30m`；只有一种有效时长时按该时长计算。快照以 `cache_write_lifetime_source=api_default|request|gateway_policy` 和 `cache_write_ttl` 标记依据，界面显示默认或请求配置的来源。混合时长、分项矛盾、续接请求中不可见的历史断点、较旧或未知模型仍不推定；不修改请求正文和历史费用。新增迁移 `013_prompt_cache_policy.sql`，升级前备份数据库。

- 日志默认按表格可用宽度显示 3～8 个主要列。“显示列”可手动勾选并按账号保存在当前浏览器，至少保留一列；“恢复自动布局”重新跟随窗口尺寸。手动选择较多列时可在表格内横向滚动。

- 筛选/搜索默认折叠，点击入口展开；应用后自动收起，收起时显示已启用条件数量并可直接清空。筛选面板支持模型、所属用户、上游密钥、私有密钥、状态码、调用类型、时间范围和关键词。点击“应用筛选”查询全部有权查看的历史记录；筛选在分页前执行，总数为匹配记录数。普通用户不展示账号、上游和恢复探测条件。
- 开始时间包含在内，结束时间不包含在内，输入时间使用浏览器本地时区。`GET /<ADMIN_PATH_PREFIX>/admin/api/logs` 支持 `model`、`owner_id`、`upstream_key_id`、`gateway_key_id`、`status`（`success` / `failed` / HTTP 状态码）、`kind`、`start` / `end`（RFC3339）、`q`、`limit` / `offset`；返回 `data`、`total`、`options` 和分页参数。普通用户的查询和选项始终限定在自己的推理调用。

- 请求 IP 后提供“查询”按钮，点击才由服务端请求 `https://ipconfig.io/json?ip=日志IP`，在当前 IP 下展示 `country`、`city`、`asn`、`asn_org`。管理员可查询全部记录，普通用户仅可查询自己的记录；公网 IP 会发送给该第三方服务，结果作为归属参考，不保存到数据库、不自动批量查询。内网、本地及共享地址直接标记，不发送到外部。
- IP 查询接口为 `POST /<ADMIN_PATH_PREFIX>/admin/api/logs/{id}/ip_lookup`，请求体 `{}`，需要正式会话和 CSRF。服务端从有权访问的日志读取 IP，不接受调用者覆盖 IP 或目标 URL；不向第三方转发网关认证头或 Cookie。请求限时 8 秒、响应限 64 KiB，不跟随重定向；失败可手动重试，缺失字段显示 `—`。
- 输入 Token 使用绿色向下箭头、输出 Token 使用紫色向上箭头；展示各自金额及合计。点击费用旁的信息图标，展开本次调用的单位价格、缓存费用和长上下文档位。
- 价格按请求的 `(platform, model)` 精确匹配并保存快照；实际返回模型 ID 也会保留。金额使用 `NUMERIC(30,16)`，计算过程不使用浮点数。后续同步单价不会修改历史金额。
- 输入费用 = 普通输入 Token × 输入单价 + 缓存读取 Token × 缓存输入单价 + 各有效期缓存写入 Token × 对应写入单价，再除以一百万；输出费用按输出 Token 和对应档位输出单价计算。缓存 Token 包含在总输入中，不会重复计费。长上下文阈值使用总输入 Token（含缓存），超过阈值后输入和输出均使用长上下文单价。
- Responses 读取 `usage.input_tokens_details.cached_tokens`，Chat Completions 读取 `usage.prompt_tokens_details.cached_tokens`：大于零标记“缓存命中”并显示 Token 数；明确为零标记“未命中缓存”；未返回字段显示“缓存未知”。向量接口显示“缓存不适用”。这是 OpenAI 上游的提示词缓存；可选 S3 归档与提示词缓存独立。参考：[官方 Prompt Caching](https://developers.openai.com/api/docs/guides/prompt-caching)。
- 普通及 SSE 响应都会旁读用量。Chat Completions 流式请求应设置 `stream_options: {"include_usage": true}`；客户端断开或上游没有返回完整用量时，不推算缺失 Token、缓存命中或金额。接口转发内容保持原样。
- 缓存写入返回有效期明细时，分别计算 `ttl_30m_tokens` / `ttl_12h_tokens`；缺少明细且无法由上述默认值或单一时长确定、或缺少对应单价时，输入费用显示未知。Batch/Flex/Fast 等不支持的服务档位、多模态价格、工具调用费和协议中未返回的其他费用不混入文本估算；以 OpenAI 官方账单为准。
- 费用详情在展开时显示于相邻列内容上方。缺少缓存写入有效期分项与缺少对应单价会分别提示，旧快照也按已保存的分项显示具体原因；已知的输出费用和缓存读取费用仍独立展示。`prompt_cache_retention=24h` 不能代替新模型的 30 分钟 / 12 小时写入配置；仅有旧参数且没有新 TTL 时，按官方默认 30 分钟推定，不会当成 12 小时写入或自动回填历史账单。
- 重复查询、恢复流及同一 Response 的并发读取不会重复累计，页面标记“用量已计入原记录”。旧调用记录没有可靠的缓存字段及价格快照，保留原始 Token 计数，费用显示未知，不按今天的价格回填。

升级迁移 `008_request_costs_and_key_reveal.sql` 自动增加私有 Key 密文、缓存写入单价和调用价格快照字段。更新镜像后请到“模型定价”手动同步一次，补全新增写入单价；保留原 `MASTER_KEY` 和数据库卷。

## 调度、额度与统计

- 调用记录默认开启自动刷新，通过 SSE 接收新日志通知并按当前筛选条件、页码更新列表和总数；可用页面顶部开关暂停。短时间内的通知合并刷新，断线后自动重连并补查当前列表。普通用户仅接收自己私有 Key 的推理日志通知，管理员可接收全部日志。新增迁移 `020_request_log_notifications.sql`，使用 PostgreSQL `LISTEN/NOTIFY` 支持多个网关实例，每个实例在有订阅时共用一个独立监听连接；离开页面或暂停后释放订阅。反向代理需关闭响应缓冲，仓库 Nginx 示例已包含该配置。

- 管理员可在私钥新建/编辑页设置“上游调度”，默认负载轮询全部可用上游，也可勾选固定账号池（最多64个）。普通用户不能读取或修改上游账号池，但其请求会执行管理员保存的策略；私钥模型列表也限定在所选池内。
- 主备模式至少选择2个账号，可调整顺序；从保存模式/账号池变更时起，将24小时均分，2个每12小时、3个每8小时、4个每6小时切换计划主号。轮换锚点保存在数据库，重启或修改无关配置不会重置；停用账号不改变周期和顺序。主号不可用时按顺序选择下一个可用账号；主号恢复后同一时段可重新优先使用它。
- 上游列表“启用”开关直接控制调度资格，不清除凭据失效或欠费状态。响应明确报告凭据失效、账号停用或额度不足时，更新账号状态并遍历所选池尝试后续账号；不会跳到未选中的账号。网络超时、5xx 和已开始的流不重放。Responses 续接仍绑定原上游；原账号被移出池或不可用时返回错误。
- 管理接口 `POST/PATCH /<ADMIN_PATH_PREFIX>/admin/api/gateway_keys[/ID]` 支持管理员字段 `routing_mode`（`round_robin` / `primary_backup`）和有序 `upstream_key_ids` 数组；空数组表示全部上游，仅适用于轮询模式。普通编辑若省略这两个字段则保留原配置。新增迁移 `012_key_routing.sql`，升级前备份数据库并保留 `MASTER_KEY`。
- 独立请求默认按私钥和模型轮询符合条件的 Key。相同 OpenAI 项目/组织中的 Key 共享上游配额及限流，不会增加上游实际容量。
- 首次模型同步失败的 Key 不参与调度，后续同步失败保留旧列表和原始响应。每次成功同步事务保存完整模型响应（含模型元数据），可调度列表排除已下线模型。正常每 10 分钟同步，可手动刷新。
- 仅上游明确拒绝的认证、额度、限流及模型不存在错误可触发候选切换。网络超时、5xx 或流已开始均不自动重放，避免重复执行或收费。
- `credit_balance_exhausted`、组织/项目支出限制和 `insufficient_quota` 均只阻断返回错误的 Key，不影响其他 Key。限流按 Key + 模型冷却并遵守 `Retry-After`；没有上游组织归属信息时，不推断多个 Key 的共享额度。
- 恢复探测按受阻 Key 执行；失败后间隔为 5、10、20、40、60 分钟并封顶。探测模型由该 Key 配置，必须支持 Responses，并限制 `max_output_tokens=64`、`store=false`。探测会产生少量费用，记录为“恢复探测”；手动停用和凭据无效不自动恢复。
- 概览和调用记录仅统计本网关返回的 Token usage；流式接口缺少终态 usage 时不估算。Response 轮询及重复流按 Response ID 去重，Token 与费用记录在同一事务中提交。不查询余额或官方账单；页面费用为本地估算。

官方参考：[模型列表](https://developers.openai.com/api/reference/resources/models/methods/list)、[错误码](https://developers.openai.com/api/docs/guides/error-codes)。

## GitHub Actions 自动构建镜像

工作流位于 [.github/workflows/ci.yml](.github/workflows/ci.yml)，在 GitHub 的 [Actions 页面](https://github.com/guohai163/openai-gateway/actions/workflows/ci.yml) 查看日志、发布标签和镜像摘要。

1. PR、`main` 分支提交、`v*` 标签及手动触发都会执行前端测试与构建、PostgreSQL 集成与竞态测试、Go 静态分析、两种 Compose 配置校验和 Docker 镜像启动检查。
2. 检查通过后，`main` 分支和 `v*` 标签会构建 `linux/amd64`、`linux/arm64` 镜像，并推送到 GHCR；PR 只验证，不发布镜像。
3. 工作流使用 GitHub 自动提供的 `GITHUB_TOKEN`，镜像发布任务具有 `packages: write`，不需要配置 Docker Hub 账号或另存发布令牌。
4. 版本标签的镜像发布成功后，独立 Release 任务使用 `contents: write` 创建对应 GitHub Release。说明取自 `CHANGELOG.md` 的当前版本章节，并附镜像标签与摘要；发布前核对标签与前端版本一致。重新运行任务会更新同一 Release。

| 触发来源 | 镜像标签示例 |
| --- | --- |
| `main` 分支 | `latest`、`sha-<完整提交SHA>` |
| `v1.2.3` 标签 | `v1.2.3`、`1.2.3`、`1.2`、`sha-<完整提交SHA>` |
| Actions 手动执行（选择 `main`） | `latest`、`sha-<完整提交SHA>` |

`latest` 跟随通过检查的 `main` 分支。正式部署可以将 `GATEWAY_IMAGE` 固定为某个版本、`sha-...` 标签或 `ghcr.io/guohai163/openai-gateway@sha256:...` 摘要。首次构建需要等待 Actions 成功后再拉取。

发布新版本的示例（用实际版本号替换）：

先更新 `web/package.json`、`web/package-lock.json` 的应用版本和 `CHANGELOG.md`，提交并推送到 `main`，再创建对应标签。

```sh
git tag v1.2.3
git push origin v1.2.3
```

镜像关联到本仓库。若首次发布被 GitHub 的 Actions 或 Packages 策略限制，请在仓库设置中允许该工作流运行及写入包；具体失败原因见 Actions 日志。镜像首次发布后的可见性由 GHCR 包设置管理，工作流不会自动更改公开范围。

## 从源码构建 Docker 镜像

本地开发或不使用 GHCR 时，通过 [compose.build.yaml](compose.build.yaml) 覆盖网关镜像为 `openai-gateway:local` 并增加构建配置，PostgreSQL、环境变量和数据卷与默认部署保持一致：

```sh
# 先按前文准备 .env
docker compose -f docker-compose.yaml -f compose.build.yaml up -d --build
docker compose -f docker-compose.yaml -f compose.build.yaml logs -f gateway

# 后续本地更新仍使用相同的两个配置文件
docker compose -f docker-compose.yaml -f compose.build.yaml up -d --build gateway
```

单独构建镜像：

```sh
docker build -t openai-gateway:local .
```

## 开发与测试

需要 Go 1.26+、Node 24+、PostgreSQL 17+。

```sh
cd web
npm ci
npm test
npm run build
cd ..
export DATABASE_URL='postgresql://user:password@localhost:5432/openai?sslmode=disable'
export MASTER_KEY="$(openssl rand -base64 32)"
export ADMIN_PASSWORD='replace-with-a-unique-long-password'
export ADMIN_PATH_PREFIX="$(openssl rand -hex 16)"
export COOKIE_SECURE=false
go run ./cmd/gateway
```

开发热更新可在另一终端设置同一个 `ADMIN_PATH_PREFIX`（也可写入仓库根目录的 `.env` 供 Vite 读取），再执行 `cd web && npm run dev`。打开 `http://127.0.0.1:5173/<ADMIN_PATH_PREFIX>/`，Vite 会代理管理 API 到本地 8080。后端必须先构建 `web/dist`，以嵌入前端资源。

```sh
go test -race ./...
go vet ./...
# 使用隔离数据库；测试会自动创建并清理独立 schema，需要 CREATE 权限。
TEST_DATABASE_URL='postgresql://user:password@localhost:5432/testdb?sslmode=disable' \
  go test -race -count=1 ./internal/gateway/...
```

集成测试不调用 OpenAI，使用本地模拟 HTTP 上游。未设置 `TEST_DATABASE_URL` 时跳过数据库集成测试。生产入口不允许通过环境变量改写上游地址。

## 已部署旧版本的升级

项目命名统一为 `openai`，新数据库用户和库名默认均为 `openai`。已有 PostgreSQL 数据卷不会随环境变量自动改名；替换 Compose 文件前执行以下命令，将当前实际用户和库名保存在 `.env`，新配置会沿用它们：

```sh
docker compose exec -T postgres sh -c \
  'printf "\nPOSTGRES_USER=%s\nPOSTGRES_DB=%s\n" "$POSTGRES_USER" "$POSTGRES_DB"' >> .env
```

会话 Cookie 改名后需要重新登录，语言偏好需重新选择。已有私有 Key 按原值和哈希认证，无须重新生成；新密文使用新的认证标签，旧密文保留兼容读取，上游 Key 和 OTP 无须重新绑定。回滚前先恢复数据库备份，旧版本无法解密升级后新增的密文。

启动时自动执行数据库迁移，将旧组织/上游项目继承的启停、额度阻断、探测模型和冷却时间转存到各上游 Key。已有密钥密文、模型列表、私有 Key、调用记录、Responses 归属及独立网关项目均保留，无须重新导入。

组织、上游项目和官方费用历史表归档为 `archived_*`，不再提供管理入口或参与调度；旧 Admin Key 凭据字段移除。旧的组织管理、Admin Key 校验、官方费用与密钥发现接口已删除。

升级前先备份数据库和原 `MASTER_KEY`，然后执行 `docker compose pull gateway && docker compose up -d gateway`。不需要删除数据卷。新建上游 Key 选择渠道后填写对应 API Key。

## 备份与恢复

管理员在 **系统设置 → 站点备份与恢复 → 定时备份** 输入并确认一个至少 12 个字符的独立备份密码并保存，即可启用自动备份。默认每天报表时区（`REPORT_TIMEZONE`，默认上海时间）**03:00** 执行，**保留 7 天**；可改为每小时整点、每天指定时间或每周指定日期和时间，保留天数可设为 1～3650 天。定时任务需要配置 S3；密码使用原 `MASTER_KEY` 加密保存在数据库中，不会回传浏览器。可点击“立即备份到存储桶”验证配置，页面展示下次执行时间、最近 20 次执行记录、对象路径和失败原因。修改密码后，旧备份仍需使用旧密码。

站点备份上传到同一桶的 `backup-data/YYYY-MM/`，例如 `backup-data/2026-11/gateway-backup-2026-11-17_03-00-00-站点UUID-任务UUID.aigw`。年月和完整日期时间使用报表时区，UUID 防止同秒文件冲突并区分站点。**仅在新备份上传成功后**，清理当前站点生成且最后修改时间早于保留天数的备份；不会清理请求 JSON、其他站点的备份或目录内非本网关命名的文件。上传失败保留全部旧备份，清理失败会显示警告，之后再次尝试。存储桶自身的生命周期规则仍会生效，应与保留天数一致。

“手动下载备份”可使用单独密码即时生成 `.aigw` 文件；配置 S3 时也会上传到上述目录，未配置 S3 时仍支持下载。备份包含 PostgreSQL 数据库、原 `MASTER_KEY` 和运行/S3 连接设置；包含用户密码哈希、TOTP、私有/上游密钥、OAuth 账户、代理、模型、日志及费用数据。备份文件与密码应分开保管，备份密码无法找回。

备份采用固定参数 scrypt 派生密钥、XChaCha20-Poly1305 分块认证加密，文件截断、篡改和错误密码均会拒绝解包。数据库使用 PostgreSQL `pg_dump` 自定义格式的一致性快照；创建过程最多 15 分钟，同一数据库的多个网关实例共享备份租约，只允许一项备份，进程退出后的租约最多 20 分钟失效。调度器每分钟检查，启动时补做已到期的任务，失败后最迟约 15 分钟重试。临时文件位于私有目录并在完成或失败后清理。需要为数据库压缩转储、临时归档和加密文件预留足够磁盘空间。Docker 镜像内置 PostgreSQL 17 客户端；二进制部署需安装不低于源数据库大版本的 `pg_dump`。

**S3 桶内的请求正文、Nginx/域名配置和 HTTPS 证书不在备份包内，需另外备份。** 为防止恢复旧登录态和占用状态，排除登录会话、MFA 登录挑战、未完成 OAuth 授权、并发预留及备份租约数据。恢复后用原账号、密码和 TOTP 重新登录。

完整异地恢复命令见 [恢复说明](internal/gateway/backup_restore.md)，解包后的 `RESTORE.md` 也包含同一份说明。恢复流程：

1. 新服务器准备 Docker、Compose 和本项目 `docker-compose.yaml`，使用包含备份功能且不旧于源站点的网关镜像。
2. 安全输入并导出 `BACKUP_PASSWORD`，使用 `gateway backup-extract --file 备份文件.aigw --out restored` 解包。该命令不需要数据库、原 `.env` 或原 `MASTER_KEY`，输出目录必须不存在。Docker 调用示例见恢复说明。
3. 在新的空站点，将 `restored/.env.restore` 复制为 `.env`，检查代理来源、域名与 S3 等配置；原 `MASTER_KEY` 已自动包含，不要更换。新数据库及初始管理员环境密码会重新随机生成，恢复后的实际账号密码仍以原数据库为准。
4. 只启动 PostgreSQL（`docker compose up -d --wait postgres`），保持网关停止，导入后再启动网关：

```sh
docker compose stop gateway
docker compose exec -T postgres sh -c \
  'pg_restore -U "$POSTGRES_USER" -d "$POSTGRES_DB" --no-owner --no-privileges --exit-on-error --single-transaction' \
  < restored/database.dump
docker compose up -d gateway
curl --fail http://127.0.0.1:8080/healthz
```

5. 使用原账号和 TOTP 登录，核对密钥、代理及历史记录，再切换流量。迁移前下载最后备份并立即停止旧网关，避免新旧站点同时续期 OAuth；旧备份中的 Refresh Token 如已轮换或撤销，需要重新授权。S3 对象另行复制或继续连接原存储桶。

管理接口 `GET /<ADMIN_PATH_PREFIX>/admin/api/backups` 返回工具可用状态、定时配置和最近执行记录；`PATCH /<ADMIN_PATH_PREFIX>/admin/api/backups/settings` 保存 `enabled`、`frequency`（`hourly/daily/weekly`）、`run_time`（`HH:MM`）、`weekday`（0=周日）、`retention_days` 和可选 `password`（省略保留原密码）；`POST /<ADMIN_PATH_PREFIX>/admin/api/backups/run` 使用已保存密码立即上传；`POST /<ADMIN_PATH_PREFIX>/admin/api/backups` 接受 `{"password":"独立备份密码"}`，返回禁止缓存的加密附件，并在响应头 `X-Gateway-Backup-Object-Key` 中返回上传路径。所有接口要求管理员会话，写入要求 CSRF；操作只审计事件与管理员身份，不记录密码和文件正文。升级自动执行 `024_scheduled_backups.sql`。

原有手工数据库备份方式仍可使用：`docker compose exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc' > openai.dump`。这种单独的数据库转储不包含环境中的 `MASTER_KEY`，必须另存原 `.env` 或主密钥。恢复前备份目标站点，优先导入新的空数据库，不要直接覆盖已有数据卷。

迁移在启动时执行，使用版本表和数据库锁。日志和响应归属不自动删除，请按容量规划保留时间；删除归属记录会使对应响应无法续接。会话和过期冷却记录自动清理。

首版运行一个 Go 实例。轮询游标与登录限速在进程内；状态、额度、探测计划和会话在 PostgreSQL。需要多副本时应先增加共享调度、探测锁和分布式登录限速。

## 计费周期与按模型查询

上游 API Key 和 OAuth 账户均可独立设置 **每月计费起始日**（1–31 日，默认 1 日）。按统计时区零点开始，短月不足该日期时使用当月最后一天，次月仍按原设置日期计算。上游 Key 在新增/编辑表单设置；OAuth 账户在新增表单或列表“周期费用”下方编辑。列表显示当前周期开始以来的已知费用和起始日期；点击费用展开各模型的请求次数、输入/输出 Token、输入/输出费用及合计。明细默认使用当前周期，仍可独立查询任意日期范围（最多 366 天，包含结束日期），也可切回当前周期或上个自然月。修改周期不会删除历史记录。

OAuth 费用仅统计启用此功能后经本网关发起的 OAuth 测试请求，按已保存的 API 模型单价估算，不代表 ChatGPT 套餐账单，也不包含网关外用量。缺少用量或单价时显示费用未知；OAuth 测试不计入网关推理调用的总费用。概览、私有密钥及其预算继续按原有规则统计。

升级自动执行 `026_billing_cycles.sql`。上游 Key 的创建/编辑、OAuth 开始授权/账户编辑接口接受整数 `billing_cycle_day`；省略时沿用原设置（新建默认 1）。OAuth 费用明细接口为 `GET /<ADMIN_PATH_PREFIX>/admin/api/oauth_accounts/{id}/spending`，与上游费用明细一样支持 `from`、`to` 日期筛选，仅管理员可访问。

私有密钥的费用明细另提供每日 Token 与费用折线图，随日期范围同步更新。点击图例可分别显示或隐藏总 Token、输入 Token、输出 Token 和各币种费用曲线；悬停查看每日精确数值，也可聚焦图表后用方向键切换日期。Token 与费用使用独立纵轴，USD、CNY 等币种分别统计；无请求日期补零，未知费用不作为零费用绘制，并提示未定价请求数。每日统计遵循报表时区。

`REPORT_TIMEZONE=Asia/Shanghai` 决定自然月、查询日期和 S3 年月路径的时区。月初从该时区第一天 00:00 开始，下月第一天 00:00 结束。统计来自本网关已保存的单价快照，**不是 OpenAI 官方账单**；费用未知的请求单独显示数量，已知部分显示小计，不把缺失价格算成免费。恢复探测不计入客户消费，同一 Response 已去重的 Token 和费用不再次累计；同一请求的重试以请求 UUID 合并请求次数。

管理接口（均需要管理员会话）：

- `GET /<ADMIN_PATH_PREFIX>/admin/api/spending`：当前自然月总消费和模型明细。
- `GET /<ADMIN_PATH_PREFIX>/admin/api/upstream_keys/{id}/spending`：某个上游 Key 的消费明细。
- `GET /<ADMIN_PATH_PREFIX>/admin/api/gateway_keys/{id}/spending`：某个私有 Key 的消费明细。
- 以上接口支持 `?from=2026-10-01&to=2026-10-30`，结束日期包含当天；列表返回 `month_cost`、`month_requests` 和 `month_unknown`。

私有 Key 名称旁提供复制按钮，直接调用已有的受管理员会话和 CSRF 保护的回显接口，并将完整密钥写入剪贴板。旧版只有哈希的 Key 会打开补录页面，不会自动更换密钥。

## 私有 Key 日、周消费限额

管理员在新建或编辑私有 Key 时，可分别设置 USD、CNY 的日限额和周限额；列表展示各周期已消费金额与限额。普通用户可以查看自己密钥的限额，不能修改。已有密钥默认不限额，需由管理员设置；留空表示不限额，`0` 表示立即禁止新的推理请求。同时调用 OpenAI、百炼时，应设置两种币种；金额按原币种累计，不进行汇率换算。

- 按 `REPORT_TIMEZONE` 的自然日和自然周计算，每日 00:00、每周一 00:00 重置；修改名称、续期、轮换凭据或重启网关不会清空消费记录。启用限额时，当期已有消费也参与计算。
- 达到任一限额（包含相等）后，在请求发往上游前返回 HTTP 429，错误码为 `daily_spend_limit_exceeded` / `weekly_spend_limit_exceeded`，带币种、周期、`reset_at` 和 `Retry-After`。模型列表、已有 Response 的读取、取消和删除仍可使用。
- 启用任意限额后，默认同一私钥同时只放行一笔待结算的推理请求；管理员可在“并发限制”中修改。保留自动规则时，并行请求立即返回 `budget_request_in_progress`（429）。预留状态存入 PostgreSQL，跨进程共享；不同私钥独立。Chat 流式请求自动要求上游返回用量，费用沿用现有快照计价与 Responses 去重逻辑；失败后切换上游不重复创建预留。
- **单笔请求的费用在完成后才可确定，已放行的请求可能使累计金额超过限额，并发越高，可能超出的金额越多。** 此功能按本网关保存的估算费用拦截，不是上游官方账单的绝对硬封顶。预算密钥不支持 `background: true` 的 Responses（400，`budget_background_not_supported`）。
- 限额仅按已知消费金额累计；缺少完整价格或用量、连接/流中断等产生的未知费用单独显示数量，不作为零费用写入，也不会因此暂停后续调用。请求完成后释放并发预留，进程异常退出留下的预留在请求超时后失效；旧版本因未知费用保留至周期结束的预留会自动忽略，无须等到下周或清理数据库。正常上游 4xx 拒绝和已去重用量不消耗预算；恢复探测不参与预算。

`POST/PATCH /<ADMIN_PATH_PREFIX>/admin/api/gateway_keys[/ID]` 支持管理员字段 `spend_limits`，金额使用非负十进制**字符串**（最多 12 位整数、6 位小数）。省略字段保留原配置，传 `{}` 清除限额；传入对象替换整套限额。例：

```json
{"spend_limits":{"USD":{"daily":"5","weekly":"25"},"CNY":{"daily":"30","weekly":"150"}}}
```

列表返回 `spend_limits`、`budget_usage`（分币种的 `daily` / `weekly` 金额和未知费用数量）、`budget_timezone`、`budget_day_reset_at`、`budget_week_reset_at`。升级启动自动执行 `016_key_spend_limits.sql`，保留数据库卷与 `MASTER_KEY`。

## 私有 Key 并发限制

管理员在 **私有密钥 → 新增/编辑 → 并发限制** 设置每个密钥的 **最大并发请求数**，列表展示实际生效的上限。普通用户可以查看所属密钥的上限，不能修改。

- 填写 `1`～`1000` 设置并发上限，`0` 表示不限并发；留空为自动规则：有日/周消费限额时为 `1`，否则不限并发。已有密钥升级后保留原来的自动行为。
- 限制新发起的 Chat Completions、Responses、Embeddings、图片生成/编辑等推理 HTTP 请求。流式请求从放行到结束占用一个名额；同一请求的上游重试共用名额。模型列表、已有 Response 的读取/取消/删除不占名额；上游后台任务在 HTTP 返回后不继续占用名额。
- 达到显式设置的上限立即返回 HTTP 429，错误码 `concurrency_limit_exceeded`，错误对象包含 `max_concurrent_requests`、`active_requests`，并附 `Retry-After: 1`。上游平台自己的 429 限流仍然可能发生。
- 预留状态存入 PostgreSQL，多个进程共用每个密钥的名额。请求结束、失败或客户端断开后释放；进程异常退出留下的名额在请求超时加一分钟后失效。修改设置影响后续请求，不中断正在执行的请求；降低上限时等待已放行请求结束，之后恢复放行。从不限模式开启限制时，之前未受限的请求继续执行。
- 并发限制与消费限额分别检查；调高或取消并发限制不会清除已消费金额。多笔已放行请求可能在完成后共同超过剩余消费额度。

管理员接口 `POST/PATCH /<ADMIN_PATH_PREFIX>/admin/api/gateway_keys[/ID]` 接受 `max_concurrent_requests`：整数 `0`～`1000`，`null` 恢复自动规则，省略字段保留已有设置。例如 `{"max_concurrent_requests":5}`。列表返回配置值、`effective_max_concurrent_requests`（实际生效上限，`0` 为不限）及 `active_requests`（受控请求在查询时仍有效的名额数）。升级启动自动执行 `022_key_concurrency.sql`，保留正在执行请求的预留；升级时使用同一新版运行所有网关实例。

## 可选 S3 请求 JSON 存储

在 `.env` 设置以下变量，使用已创建的 S3 兼容存储桶；保留四个必填项为空即关闭功能。配置不完整时启动会报配置错误，避免误以为存储已经生效。

```dotenv
S3_ENDPOINT=https://s3.example.com
S3_REGION=us-east-1
S3_BUCKET=ai-gateway
S3_ACCESS_KEY_ID=replace-with-access-key
S3_SECRET_ACCESS_KEY=replace-with-secret-key
S3_SESSION_TOKEN=
S3_FORCE_PATH_STYLE=true
REPORT_TIMEZONE=Asia/Shanghai
```

支持 Amazon S3、MinIO 及提供兼容接口的对象存储。`S3_ENDPOINT` 使用 HTTP(S) 的服务根地址，不包含桶名、子路径、查询参数或嵌入的凭据；生产部署使用 HTTPS。需要时将 `S3_FORCE_PATH_STYLE=false` 切换为桶域名访问。修改环境后执行 `docker compose up -d gateway` 重新创建容器。

- **未配置 S3**：设置页没有 S3 区块，私钥没有 JSON 存储开关，保持只保存元数据。
- **配置 S3**：设置页展示服务地址、区域、桶名和 JSON/备份目录，隐藏访问密钥。点击“测试写入与读取”会向 `_gateway-tests/<UUID>.json` 写入测试 JSON、读回比对并尝试删除测试对象；测试接口 `POST /<ADMIN_PATH_PREFIX>/admin/api/storage/test` 要求管理员会话及 CSRF。JSON 读写需要 PutObject、GetObject，清理需要 DeleteObject；备份保留清理还需要 ListBucket，历史 JSON 迁移需要源对象读取和目标对象写入权限（CopyObject/HeadObject），较大备份需允许分段上传。桶需预先创建。
- 在新建或编辑私有 Key 时，“请求 JSON 存储”分别控制 `store_input`、`store_output`，默认都关闭。配置 S3 **不会自动启用任何私钥的正文存储**。在这里开启后，请求正文会发送到你配置的存储桶。
- 路径为 `key-json-data/私钥name/YYYY-MM/请求UUID-in.json`、`key-json-data/私钥name/YYYY-MM/请求UUID-out.json`。年月按请求开始时间及 `REPORT_TIMEZONE` 计算，重命名私钥后，历史文件保留旧名称；名称中不适合作为单一路径段的字符会替换为连字符。
- 升级后后台每分钟分批迁移数据库中引用的旧 JSON 对象：先复制到 `key-json-data/` 并校验，再更新日志引用，最后删除旧对象。中断或权限错误会保留原对象并重试，不移动未被数据库引用的其他文件。恢复较旧备份时，旧日志路径仍可回退读取已迁移的对象，并继续完成路径更新。
- `X-Gateway-Request-ID` 响应头、调用记录 `request_uuid` 和 S3 对象文件名一致。每条新的调用记录 `id` 也使用 UUID；多个上游重试记录共用一个 `request_uuid`，归档保留客户端输入及最终响应。
- 调用记录的“显示列”可勾选“UA（User-Agent）”，查看客户端请求携带的 User-Agent，悬停可查看完整内容。管理员及普通用户均可查看其有权限访问的日志；历史记录或未携带 User-Agent 的请求显示“—”。
- 普通有效 JSON 保留原始正文。SSE 输出保存为 JSON 包装：`{"format":"sse","data":"原始 SSE 文本","complete":true,"status":200,"request_uuid":"..."}`；中断时 `complete=false`，不会改变向客户端传输的 SSE 字节。无 JSON 正文的请求/响应使用同类包装。认证头、Cookie 和其它 HTTP 头不会写入对象。
- 图片编辑的 multipart 输入保存为 `{"format":"multipart","encoding":"base64","content_type":"multipart/form-data; boundary=...","data":"原始请求体的 base64","request_uuid":"..."}`，文件、mask、重复字段及边界均可无损还原。图片接口的 S3 捕获仍受单方向 32 MiB 限制，较大的图片请求/响应可正常转发，但归档状态会显示超限。
- 单方向最多捕获 32 MiB；超限不上传截断内容，记录状态“超过 32 MiB，未存储”。S3 失败不重放模型调用，也不修改客户端响应；归档在响应刷出后进行有超时的尽力写入，进程中断或失败不会自动重试。调用记录展示输入/输出对象路径及各自状态（待写入、已存储、失败等）。
- 存储测试只验证小型测试对象的读写；业务对象仍可能因存储空间、路径权限或大小限制失败。业务上传失败时，服务日志提供脱敏的错误类别和 HTTP 状态，不记录正文或访问凭据；HTTP 507 可检查对象存储服务的实际数据盘剩余空间。
- 管理员可点击请求日志中“输入：已存储”或“输出：已存储”，在弹层中查看格式化、语法高亮的 JSON 并复制全文；SSE 等归档显示保存时的 JSON 包装。较大内容仅预览前 256K 个字符。读取接口为 `GET /<ADMIN_PATH_PREFIX>/admin/api/logs/{日志ID}/archive/input` 或 `output`，按日志中的已存储路径读取，不接受客户端指定对象路径；普通用户不可访问，响应禁止缓存。

迁移 `010_storage_and_spend.sql` 增加开关、请求 UUID、对象路径/状态与消费查询索引；PostgreSQL 不保存对话正文。旧记录不回填 UUID 或 S3 文件。删除私钥保留历史调用与 S3 对象，JSON 存储期限由桶生命周期策略管理，与站点备份的保留天数独立；数据库备份不包含 S3 对象。
