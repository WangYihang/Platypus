# 使用 REST API

本文面向使用 Platypus 服务端的脚本和程序。网页界面使用同一套 API。AI 客户端请使用 [MCP](mcp.md)。
如需在事件发生时收到通知，见 [webhook](alert-webhook.md)。

* [第一次调用](#第一次调用)
* [令牌](#令牌)
* [错误](#错误)
* [列表和分页](#列表和分页)
* [限制](#限制)
* [耗时较长的任务](#耗时较长的任务)
* [哪些内容保持不变](#哪些内容保持不变)

[API 参考](https://platypus.overflow.host/zh/docs/api-reference/)（接口说明为英文）列出每个接口、示例、所需权限，以及访问令牌能否调用。供工具使用的同一份描述在
[swagger.yaml](../swagger.yaml) 中（也有 [JSON](../swagger.json) 版本）。运行中的服务端在 `/swagger/doc.json` 提供它，并在*帮助*中显示自己这个版本的 API 参考。

Python、Go 和 TypeScript 有现成的 [SDK](sdk.md)：对主机、命令、终端、文件和告警提供简便的调用，其余操作同样支持分页、重试和按代码区分的错误。

可以为 Java、C#、Rust、PHP 和 Ruby [生成客户端](other-languages.md)。每个接口都有一个 `operationId`，例如 `list_hosts`。它是这个操作的名称；如果有对应的 [MCP](mcp.md) 工具，
两者名称相同。它和接口本身一样[保持不变](#哪些内容保持不变)。

## 第一次调用

在网页界面的**账号 → 令牌**中创建一个令牌，权限选 `projects:read` 和 `hosts:read`；最后一个调用还需要 `hosts:exec`。

```sh
SERVER=https://platypus.example.com
printf 'Token: '; read -rs TOKEN; echo          # not in the shell's history
api() { curl -sS --fail-with-body -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' "$@"; }

api "$SERVER/api/v1/projects" | jq -r '.projects[] | "\(.id) \(.name)"'
PROJECT=...                                      # one of those ids

api "$SERVER/api/v1/projects/$PROJECT/hosts?limit=200" | jq -r '.hosts[] | "\(.agent_id) \(.hostname)"'
AGENT=...

api -X POST "$SERVER/api/v1/projects/$PROJECT/agents/$AGENT/exec" \
  -d '{"command":"uname","args":["-a"]}' | jq -r .stdout
```

如果服务端使用自己的证书颁发机构，还需要 `--cacert`。不要用 `curl -k`：那样中间人就能读到令牌。

命令以错误退出时，返回的状态码仍是 200：请看 `exit_code`。主机无法执行命令时，返回错误 `not_run`。
这里的输出是文本，批量命令的结果中则是 base64。

## 令牌

用 `Authorization: Bearer <token>` 发送令牌。脚本请使用**个人访问令牌**（`pat_…`），不要用密码：

* 它能做的事，必须在它的权限范围（*scopes*）内，**并且**你在那个项目中的角色也允许。只给脚本需要的权限，
  见[所有权限](permissions.md#内置角色)。
* 有效期是 90 天，可以另外选择，最长一年。令牌只显示一次。
* 它不能改动你的账号：不能改密码、不能结束你的会话，也不能创建令牌或吊销其他令牌。这样的调用返回 `session_required`。
* 它不能改动谁是[管理员](permissions.md)，也不能改动管理员的账号，这样的调用同样返回 `session_required`。
  脚本要添加管理员或设置密码，请用[服务端上的命令](hardening.md#通过脚本添加管理员)。
* 令牌可以吊销自身，便于脚本在结束时清理：`POST /api/v1/auth/logout`。
* 你随时可以在**账号 → 令牌**中吊销它。

也可以用 API 创建：`POST /api/v1/account/pat`，带上 `name`、`scopes` 和 `ttl_seconds`。这需要用户登录后的会话，并且用户要再次确认身份，以防他人用窃取的会话创建令牌：

1. 调用 `POST /api/v1/account/confirm`，带上 `account_password`；如果用户设置了[第二步验证](hardening.md#第二步验证)，还要带上 `code`。
   响应中的 `confirmation` 只对这个会话有效，有效期 5 分钟；密码或第二步验证变更后立即失效。`POST /api/v1/auth/login` 的响应中也有这个字段，所以刚登录时可以跳过这一步。
   加上 `for`（例如 `new_token`）后，活动记录会显示被拒绝的确认是为了什么操作。
2. 调用 `POST /api/v1/account/pat` 时，把它放在请求头 `X-Platypus-Confirmation` 中。

缺少时返回 403 `confirmation_required`。更换令牌的密钥、扩大令牌的权限（增加权限、项目或地址），获取下面的代码，[关闭账号和权限消息](alerts.md#账号和权限)，以及[向他人授予访问权限](permissions.md#需要确认身份的操作)（创建用户、邀请、设置密码、添加成员、改为权限更大的角色）时，也是如此。
同一个 `confirmation` 可用于多次调用。使用访问令牌的调用不需要它。

用户电脑上的程序也可以取得令牌，而不接触密码或会话：用户在网页界面打开**账号 → 命令行**，选择程序的权限，
然后复制代码。程序在一分钟内把代码发送到 `POST /api/v1/auth/cli-codes/exchange`，请求体是 `{"code": "…"}`，
不需要令牌；响应的 `token` 就是新令牌。每个代码只能用一次。程序可以打开已填好令牌名称的页面：
`/account/cli?name=backup%20on%20laptop`。要退出登录，用这个令牌调用 `POST /api/v1/auth/logout`，令牌随即被吊销。

### 只用于指定项目的令牌

令牌可以只在你的部分项目中有效：在*账号 → 令牌 → 创建令牌*中选择项目，或使用 API。这样的令牌看不到其他项目的任何内容，也没有针对整个服务端的权限，
例如 `admin:users` 或 `projects:create`，即使你自己有。使用 API 创建时，用一份 JSON 文档代替上面的字段；网页的 *JSON* 视图中是同样的内容：

```json
{
  "version": 1,
  "kind": "token",
  "name": "deploy-web",
  "projects": ["web", "shop"],
  "permissions": ["files:*", "hosts:read"],
  "expires_in_days": 90
}
```

* `projects` 填项目的标识（slug）。`"all"` 表示你所在的所有项目，包括以后加入的。
* `files:*` 表示目前所有的文件权限。保存时会展开成具体的权限，所以升级不会让令牌多出权限。
* 服务端不支持的字段会报错，不会被忽略。
* 如果令牌的项目全部被删除，它在任何地方都不再有效。
* 加上 `"addresses": ["203.0.113.0/24", "2001:db8::7"]`，令牌就只能从这些地址使用，最多 50 个地址和网段。
  从其他地址使用会返回 403，并写明服务端看到的地址。如果前面的代理不在 `--trusted-proxy` 中，服务端看到的是代理的地址，
  对所有人都一样。从 `--trusted-proxy` 中的地址连接的人，可以冒充任何其他地址，所以那里只填你的代理：
  Helm chart 默认信任所有私有地址，请[缩小范围](deploy-kubernetes.md#客户端地址)。
* 修改地址后，令牌从其他地址打开的终端、隧道和实时事件会在半分钟内中断；正在运行的任务会继续。如果令牌被盗，请吊销它。
* 有人用正确的令牌从其他地址尝试时，活动日志中会记下 `pat.wrong_address`，每个地址每小时一条。这可能说明令牌被盗。
* 令牌失效后，它创建的定时计划仍会继续。[计划和任务](../plugins/RESUMABLE_JOBS.md#schedules)（英文）属于你本人，
  计划每次启动任务时，按你自己的权限检查。计划列表会显示每个计划是谁创建的。

令牌的页面，以及 `GET /api/v1/account/pat/{id}` 返回的 `permission_use`，会显示每个权限最近一次使用的时间，
以及有多少次调用因为缺少权限而失败。从未使用的权限可以移除，但请考虑每年只运行一次的脚本。统计从 `since` 的日期开始；
有多个副本时，其他副本上的使用最多晚一分钟显示。旧版本的服务端不会记录使用，所以回退过版本后，请等一段时间再去掉权限。定时计划和可恢复任务用的是你自己的权限，不算创建它的令牌在使用。
安全扫描和配置审计除外：启动它们的令牌过期或被吊销后，扫描也会结束。

`POST /api/v1/access/check` 会指出文档中的问题，以及保存后会有哪些变化，但不会保存。
`GET /api/v1/access/schema.json` 是它的 JSON Schema，可以在编辑器中使用。

要修改令牌，先用 `GET /api/v1/account/pat/{id}` 读取，改好其中的 `document`，再用 `PUT` 发回。
密钥和到期时间不变。如果把读到的 `ETag` 放进 `If-Match`，而期间有人保存过，就会返回 `changed_meanwhile`。
[角色](permissions.md#用-json-描述角色)也一样。

### 更换令牌的密钥

令牌页面上的 *更换密钥*，或 `POST /api/v1/account/pat/{id}/secret`，会更换密钥，令牌的权限不变。
旧密钥默认在一天内仍然有效，便于逐个修改脚本。可以用 `old_secret_seconds` 选择最长 7 天，或者 0。页面会显示旧密钥最近一次使用的时间。

如果可能有人拿到了密钥，请让它立即失效，或者点 *让旧密钥失效*（`DELETE /api/v1/account/pat/{id}/old_secret`）。
用旧密钥打开的终端和隧道等也会中断，任务会继续。令牌到期前两周，页面会提醒你。要续期，请在更换密钥时重新设置到期时间，或者发送 `expires_in_days`（从现在起 1 到 365 天）；不设置则到期时间不变。没有权限的令牌不能重新设置到期时间。续期不会延长旧密钥的有效期。

滚动更新期间，旧密钥在旧版本服务端上已打开的连接（例如 `/notify`）会一直保持，直到那台服务端被替换。如果密钥泄露，请吊销令牌。

### 用链接填好表单

写教程时，可以用链接直接打开创建令牌的表单，并选好需要的权限。链接是 `/account/tokens/new#` 加上 URL 编码后的文档：

```sh
doc='{"version":1,"kind":"token","name":"backup","permissions":["files:read","hosts:read"]}'
echo "$SERVER/account/tokens/new#$(jq -rn --arg d "$doc" '$d|@uri')"
```

也可以在页面上点**复制填好表单的链接**。`#` 后面的内容不会发给服务端，所以不会出现在日志中。

* 链接不会选择项目，即使文档中写了也一样；它也不会创建令牌，要由人检查表单后自己创建。
* 链接也不会勾选针对整个服务端的权限，例如 `admin:users`。页面会列出链接要求了哪些，需要时由人自己勾选。
* 页面会说明表单由链接填写。请确认链接的来源后再继续。
* 如果文档中有服务端不支持的内容，表单不会填写任何内容。

## 错误

所有错误都是 JSON，一定有这两个字段：

```json
{"error": "agent web-1 not connected", "code": "offline"}
```

* **`code` 供程序使用。** 其值保持不变，请据此判断。
* **`error` 供用户阅读。** 可以显示或写入日志，但请勿用于判断：其内容可能在任何版本中修改。
* 一个代码总是对应同一个 HTTP 状态码。遇到未知的代码时，请按状态码处理，因为以后可能增加新的代码。
* 如果响应体不是这样的 JSON，它就不是 API 返回的，而是来自前面的代理。

| 代码 | 状态码 | 含义 | 是否可以重试 |
|---|---|---|---|
| `invalid_argument` | 400 | 请求的格式不对，或者有不允许的值。 | 否 |
| `manifest_not_signed` | 400 | 插件的签名没有包括 `plugin.yaml`。 | 重新给插件签名后 |
| `unauthenticated` | 401 | 没有有效的会话或访问令牌。 | 登录后 |
| `second_factor_required` | 401 | 用密码登录时：密码正确，但还需要[第二步验证](hardening.md#第二步验证)的验证码。`reason` 是 `missing`、`wrong`、`used` 或 `locked`。`methods` 为 `["passkey"]` 时，该用户没有设置验证器应用，但有 [passkey](passkeys.md)；`passkey_hosts` 是可以使用它的域名。 | 带上验证码，或使用 passkey；程序请使用访问令牌 |
| `forbidden` | 403 | 角色或令牌不允许这样做。`permission` 写明缺少哪个权限。 | 否 |
| `session_required` | 403 | 访问令牌不能执行此操作。涉及的操作有：修改令牌所有者的账号或第二步验证，修改必须使用第二步验证的用户范围，增减管理员，修改管理员的账号，备份服务端，以及创建[大屏](big-screen.md#墙上的大屏)的链接。 | 登录后 |
| `display_ended` | 403 | [大屏](big-screen.md#墙上的大屏)的链接无效，或者已经失效。 | 换用新链接后 |
| `confirmation_required` | 403 | 已登录的用户必须再次证明是本人：缺少 `account_password`（账号密码），或者密码不对。响应中有 `reason` 时，说的是 `code`，也就是第二步验证的验证码。[改动管理员](permissions.md)、改动自己的第二步验证和备份服务端之前都会要求。响应中有 `confirm_at` 时，表示请求头 `X-Platypus-Confirmation` 缺失或已过期：创建[访问令牌](#令牌)或[向他人授予访问权限](permissions.md#需要确认身份的操作)之前会出现。没有 `confirm_at` 时，这两个字段放在本次调用的请求体中；对于角色，请求体是 `{"document": …, "account_password": …, "code": …}`。在浏览器中可以用 `passkey` 代替这两个字段，内容是浏览器对 `POST /account/passkeys/confirm` 返回的选项给出的结果。 | 带上 `account_password`；响应中有 `reason` 时再带上 `code` |
| `second_factor_setup_required` | 403 | 服务端要求第二步验证，而登录的用户还没有设置。访问令牌不受影响。 | 在账号页面设置后 |
| `not_found` | 404 | 不存在，或者调用者无权知道它存在。 | 否 |
| `offline` | 404 | 主机的 agent 没有连接。 | 主机恢复在线后 |
| `canceled` | 408 | 有人取消了传输。 | 否 |
| `request_timeout` | 408 | 没有在规定时间内收到完整的请求体。 | 是 |
| `conflict` | 409 | 当前的状态不允许这样做。 | 否 |
| `changed_meanwhile` | 409 | 你读取之后有人保存过：`If-Match` 已经过期。 | 重新读取后 |
| `already_exists` | 409 | 名称已被使用。 | 否 |
| `already_running` | 409 | 已经有一个这样的任务在运行：`active_job_id`。 | 那个任务结束后 |
| `needs_agent_upgrade` | 409 | agent 版本过低，不支持此插件或任务：`missing`；或者不支持以角色指定的用户运行。 | 升级 agent 后 |
| `host_user_unavailable` | 409 | 主机无法以你的角色指定的用户运行，例如没有这个用户。命令没有运行。 | 修改主机或角色后 |
| `not_run` | 409 | 主机无法运行这条命令，例如没有这个程序。 | 修改命令后 |
| `unsupported_plugin` | 409 | 没有任何 agent 能运行这个插件：`missing`。 | 否 |
| `publisher_not_trusted` | 409 | 服务端不信任这个插件的发布者：`key_id`。 | 信任这个密钥后 |
| `publisher_key_conflict` | 409 | 服务端已经有这个 key id，但对应的是另一个密钥：`key_id`。 | 否 |
| `scope_change_needs_approval` | 409 | 插件要求的权限比以前多：`scope_change`。 | 带上批准 |
| `build_changed` | 409 | 插件市场现在给出的文件与批准时的不同（`build_sha256`）。 | 重新审核插件后 |
| `would_delete` | 409 | 容器创建时使用了 `--rm`：停止后就会被删除。 | 如果可以删除，带上 `delete` |
| `upload_position` | 409 | 上传的位置不对：`upload`。 | 从响应中给出的位置继续 |
| `gone` | 410 | 曾经存在，已经永久删除。 | 否 |
| `too_large` | 413 | 请求超过服务端允许的大小。 | 否 |
| `range_not_satisfiable` | 416 | 请求的字节范围超出了文件。 | 否 |
| `rate_limited` | 429 | 请求过多。 | 等待 `Retry-After` 指定的时间后 |
| `internal` | 500 | 服务端出错。原因记录在服务端日志中，不包含在响应中。 | 只有读取可以 |
| `unsupported` | 501 | agent 版本过低，或主机的系统不支持此操作。 | 升级 agent 后 |
| `upstream` | 502 | agent 或其他服务出错，或返回了错误。 | 只有读取可以：修改可能已经生效 |
| `plugin_not_installed` | 502 | 主机上没有安装做这件事的插件：`plugin_id`。 | 安装插件后 |
| `unavailable` | 503 | 服务端过载，或者正在停止。 | 是，请稍后重试 |
| `host_preparing` | 503 | 主机刚刚连接，它的插件还在安装，没有执行任何操作。返回这个错误之前，服务端最多会等待 8 秒。 | 是，等待几秒后 |
| `not_configured` | 503 | 服务端没有配置这个功能。 | 否，请联系服务端的运维人员 |
| `timeout` | 504 | 没有在规定时间内得到响应。 | 只有读取可以：修改可能已经生效 |
| `no_space` | 507 | 主机的磁盘空间不足。 | 释放空间后 |
| `cannot_save` | 507 | 服务端不能保存任何数据：磁盘已满，或者数据库不能写入。 | 服务端恢复保存后 |

有两种情况要特别注意：

* **不要重试 `not_configured`。** 很多 HTTP 库遇到 503 时会自动重试，请将其设置为先检查错误代码。在服务端的设置修改之前，结果不会改变。
* **遇到 `upstream` 或 `timeout` 后，先检查，再重复修改。** 请求可能已经到达主机。

```python
answer = requests.post(url, headers=headers, json=body)
if answer.ok:
    return answer.json()
code = answer.json().get("code") if "json" in answer.headers.get("Content-Type", "") else None
if code == "rate_limited":
    time.sleep(int(answer.headers.get("Retry-After", 1)))  # and try again
elif code == "offline":
    skip(host)
else:
    raise RuntimeError(f"{answer.status_code} {code}: {answer.text}")
```

一次对很多主机的调用，只要调用本身没有问题，就返回 200 或 202。每台主机有自己的结果，使用另一套代码
（见[批量操作](hosts.md#任务)）。

agent 的连接、安装脚本、健康检查和 `/api/v1/mcp` 有各自的格式。

## 列表和分页

会不断增长的列表默认一次返回 50 行，可以用 `?limit=` 指定，最多 200 行。如果还有更多，响应中有 `next_cursor`：
把它放进 `?cursor=`，其他筛选条件不变，再请求一次。没有 `next_cursor` 就是最后一页。

```sh
cursor=
while :; do
  page=$(api "$SERVER/api/v1/projects/$PROJECT/hosts?limit=200&cursor=$cursor") || break
  jq -r '.hosts[].hostname' <<<"$page"
  cursor=$(jq -r '.next_cursor // empty' <<<"$page")
  [ -n "$cursor" ] || break
done
```

不要解析 cursor 的内容，也不要自己构造或长期保存它。损坏的 cursor 会得到 400。少数列表的分页方式不同
（用 `offset`，或者 `limit` 可以更大），在 [swagger.yaml](../swagger.yaml) 中有说明。

## 限制

| 内容 | 限制 |
|---|---|
| 在主机上执行、或者一次读取很多数据的调用：命令、修改文件、批量调用、采集和导出主机资产 | 每个用户可以连续调用 30 次，之后每秒 10 次。同一个用户的所有令牌和 MCP 合在一起计算。 |
| 登录失败 | 每个用户名加地址每分钟 5 次。连续失败 10 次后，这个用户名会被锁定，开始是 30 秒，最长 15 分钟。同一个地址对所有用户名合计每分钟 60 次。输错命令行登录代码也这样计算，按地址计数。 |
| 无效的[邀请链接或设置新密码的链接](permissions.md#邀请链接和设置新密码的链接)，以及用邀请链接时填写已被占用的用户名 | 和登录失败一样计算，按地址计数。最多同时有 200 个未使用的链接。 |
| 修改密码时输错当前密码 | 每个会话每分钟 5 次 |
| 输错第二步验证的验证码 | 每个用户可以连续输错 5 次。之后验证码会被锁定，开始是 30 秒，最长 24 小时。锁定期间仍然可以使用恢复代码，用了就会解除锁定；修改密码不会解除锁定。 |
| 登录时使用无效的 passkey | 每个地址每分钟 60 次。不会锁定用户。 |
| [passkey](passkeys.md) | 每个用户最多 20 个 |
| 用[大屏](big-screen.md#墙上的大屏)的链接请求 `GET /api/v1/display` | 每个链接每分钟 30 次。每个项目最多 20 块大屏。 |
| 一次批量调用的主机数 | 500 |
| 新密码 | 字符数不少于 `GET /api/v1/auth/info` 返回的 `min_password_length`（新服务端为 12，v2.14.0 之前的服务端为 8），最多 72 字节，且不能是常见密码，否则返回 400 `invalid_argument` 和原因。以前设置的密码仍然可以使用。 |
| 请求体的大小 | 1 MiB，或运维人员用 `--max-request-size` 设置的值；登录是 16 KiB，插件是 96 MiB，写入主机的文件没有限制。超过时返回 413 `too_large`。 |
| 用户、项目、角色、令牌或预设的新名称，以及注册令牌的新描述 | 最多 255 个字符，否则返回 400 `invalid_argument`。以前更长的名称仍然可以使用。 |
| 请求中的文本 | UTF-8，不含 NUL。路径、查询参数或 JSON 请求体（`\u0000`）中有 NUL 时返回 400 `invalid_argument`。文件内容可以是任意字节。 |
| 发送请求体的时间 | 30 秒，插件和文件除外。超过时返回 408 `request_timeout`。 |
| 一条命令的运行时间 | 30 秒，可以用 `timeout_ms` 修改，最长 5 分钟 |
| 批量命令为每台主机保存的输出 | `stdout` 和 `stderr` 各 16 KiB |

超过前四项限制时，返回 429 `rate_limited`，`Retry-After` 中是需要等待的秒数。普通的读取没有限制。
不要过于频繁地请求列表；`GET .../hosts` 会返回 `ETag`，内容没有变化时，带 `If-None-Match` 的请求会得到 304。

## 耗时较长的任务

在多台主机上执行命令、运行[脚本](scripts.md)、[安装软件包更新](inventory/software.md#安装更新)、[添加和移除 SSH 公钥](inventory/access.md#添加和移除公钥)、升级 agent 和安装插件都是**任务**，生成[主机报告](host-report.md#api)也是。启动时加上 `"async": true`，会返回 202 和这个任务。
即使你的脚本或服务端停止，任务也会继续。

```sh
task=$(api -X POST "$SERVER/api/v1/projects/$PROJECT/agents/bulk/exec" \
  -d '{"agent_ids":["'"$AGENT"'"],"command":"uptime","async":true}' | jq -r .id)
tasks="$SERVER/api/v1/projects/$PROJECT/bulk_tasks"

while state=$(api "$tasks/$task") && [ "$(jq -r .state <<<"$state")" != finished ]; do sleep 2; done
api "$tasks/$task/hosts?state=failed,offline,unknown" | jq '.hosts'
```

`unknown` 表示服务端无法确定命令是否运行过。取消、重试和所有状态见[任务](hosts.md#任务)。

升级 agent（`agent_upgrades`）总是返回 202。

### 单台主机上的操作

以下调用在一台主机上启动操作，并在操作完成之前返回：

| 调用 | 响应 | 如何得知结束 |
|---|---|---|
| `POST .../hosts/{hid}/security-scan`、`.../config-audit` | 202 和一个*可续传的任务*。如果该主机上正在运行同类任务，返回 409 `already_running` 和 `active_job_id` | `GET .../resumable-jobs/{jid}`：`state` 为 `done`、`failed` 或 `cancelled`。用 `GET` 访问同一地址读取结果 |
| `POST .../hosts/{hid}/reports` | 202 和一个任务（见[主机报告](host-report.md#api)） | 查询该任务 |
| `POST .../agents/{agent_id}/fs/delete`、`.../fs/trash` | 202 和一个任务。`paths` 最多列出 1,000 个文件和文件夹；删除文件夹及其内容时，需要设置 `recursive` | 查询该任务：`items` 为已处理的数量；主机的 `removed` 为已删除的数量；单独读取该主机时，还会列出未能删除的文件 |
| `POST .../hosts/{hid}/.../refresh`、`.../package-audit/check-files` | 200 和结果；超过两秒时返回 202 和 `reading` | `GET .../hosts/{hid}/inventory/status`：不再有 `reading_since_unix`。`last_error` 说明是否失败。`waiting_task_id` 见下文 |
| 安装或升级插件，并设置 `"async": true` | 202 和一个任务 | 查询该任务 |

服务端最多同时执行 500 个采集和操作，其中采集最多 400 个。没有名额时，采集不会被拒绝，而是作为[任务](hosts.md#任务)等待。
此时同样返回 202，在开始之前，`reading` 和 `inventory/status` 中还会有 `waiting_task_id`。一直等到 `reading_since_unix` 消失的客户端无需修改。
如果此时的 `last_attempt_unix` 早于之前的 `reading_since_unix`，说明采集没有开始，原因见该任务。取消请调用 `POST .../bulk_tasks/{id}/cancel`。
服务和容器的启动、停止和重启不会这样等待：没有名额时，仍在十秒后失败。采集始终会为它们留出 100 个名额。

主机离线时，扫描会等待；服务端重启后，配置审计会继续，安全扫描会重新开始。启动扫描的令牌过期或被吊销后，扫描会报错并结束。启动扫描并读取结果的方法：

```sh
HOST=...                                         # an id from the list of hosts, not the agent_id
host="$SERVER/api/v1/projects/$PROJECT/hosts/$HOST"
jobs="$SERVER/api/v1/projects/$PROJECT/resumable-jobs"

job=$(api -X POST "$host/security-scan" | jq -r '.id // .active_job_id')
while now=$(api "$jobs/$job") && state=$(jq -r .state <<<"$now") && [[ $state =~ ^(running|waiting|paused)$ ]]; do sleep 2; done
[ "$state" = done ] && api "$host/security-scan" | jq .
```

查询可续传的任务时，令牌还需要 `hosts:read`；查询采集状态时，还需要 `inventory:read`。

**启动、停止和重启容器或服务的调用，仍在操作结束时返回。** 由 systemd 管理的服务较慢时，最长约需 70 秒；如果届时仍未完成，响应中会包含 `"still_working": true`。 程序断开后，操作会继续。在此期间，对同一个容器或服务的第二次操作会返回 409 `conflict`；
一次调用涉及多台主机上的服务时，只要其中一台正在执行，整个调用都会被拒绝。

### v2.9.0 之前编写的程序

| 调用 | 以前 | 从 v2.9.0 起 |
|---|---|---|
| `POST .../security-scan`、`.../config-audit` | 200 和结果 | 202 和可续传的任务，或 409 `already_running` |
| `POST .../hosts/{hid}/reports` | 201 和报告 | 202 和任务，任务的 ID 与报告相同 |
| 采集主机资产的 `POST .../refresh`、`.../check-files` | 200 和结果 | 同左，或 202 和 `reading` |
| `POST .../inventory/compare/read` | 每台主机的结果 | 尚未完成的主机带有 `reading` |
| 安装插件，且结果未知 | 202 | 200，`status` 为 `in_progress` |
| 启动、停止和重启容器或服务 | 可以同时执行 | 另一个操作正在执行时返回 409 `conflict` |

v2.9.0 的 [SDK](sdk.md#从-v280-升级到-v290) 包含新的类型。

## 哪些内容保持不变

API 的版本就是服务端的版本。**在版本 2 的早期，次版本（例如 2.4）可能会删除 API 的一部分内容。**
[更新日志](../../CHANGELOG.md)的 *Removed* 一节会逐项列出，升级前请先阅读。除其中列出的内容以外：

* 接口、它的 `operationId`、字段、查询参数和错误代码不会删除、改名或改变含义，错误代码对应的状态码也不变。
* 现在有效的请求以后仍然有效：新增的参数都是可选的。
* 随时可能**增加**：接口、字段、错误代码，以及 `state` 这类字段的取值。请忽略未知的内容。
* 修订版本（例如 2.4.1）不删除任何内容。

**不作保证的：** `error` 和其他给人看的文字、JSON 字段的顺序、cursor 的内容、各种限制和默认值、只供 agent 使用的接口，
以及 [swagger.yaml](../swagger.yaml) 中没有的任何内容。修复安全问题时，如果没有其他办法，也可能打破这些保证，更新日志中会说明。

**同样不作保证的：** [swagger.yaml](../swagger.yaml) 中带有 `x-web-ui: true` 的接口。它们只为网页界面的某个页面服务，
例如列表上方的统计数字或对话框中的预览，在任何版本中都可能改变或删除。
