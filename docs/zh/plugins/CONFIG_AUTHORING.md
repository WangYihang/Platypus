# 编写插件的配置

这份指南写给**插件作者**：如果插件需要在部署时填写配置，例如连接地址、阈值、凭据或允许的名单，就读这一篇。
配置的结构在 `plugin.yaml` 里声明，网页界面按它生成表单。

> **目前还没有全部接通。** `plugin.yaml` 的格式已经确定，但今天只有系统插件能从服务端得到配置：安装其他插件的接口不带配置。
> 添加主机的向导也还不显示系统插件的配置表单。
> 服务端在下发配置时，也还不会用 schema 检查它、合并默认值、替换机密信息或比较 `schema_version`，这些代码已经写好，但还没有使用。
> 所以插件要能处理没有配置的情况，并在自己的代码里写好默认值。下文说明的是设计好的行为，与现状不同的地方会注明。

如果插件的所有参数都在 RPC 调用时传入，没有“安装时设好、以后一直使用”的选项，就不用读这篇。
安装时不会出现配置表单，插件读取配置（`platypus_config`）时得到的是空。

## 概要

```yaml
# plugin.yaml
config:
  schema_version: 1
  schema:
    type: object
    required: [destination]
    properties:
      destination:
        type: string
        format: uri
        description: "syslog target, e.g. udp://10.0.0.1:514"
      tls: {type: boolean, default: true}
      auth_token:
        type: string
        description: "API key for the destination"
  secret_fields:
    - "/auth_token"
  defaults:
    tls: true
```

这样就行了。管理员会看到一个表单，字段有 destination、tls（复选框）和 auth_token（因为标记为机密信息，要从已保存的里选择）。
有 `description` 的字段，显示的名称就是它的内容。插件用 `config::get("platypus_config")` 读取配置，得到一段与 schema 结构完全相同的 JSON；
没有配置时得到 `None`。`platypus-cli plugin new --with-config` 生成的项目里有例子。

## schema 就是 JSON Schema

我们直接使用 **JSON Schema draft 2020-12**，没有自己的语言，也没有自定义的关键字。<https://json-schema.org/> 上说明的内容都能写。
Go 这边用 [santhosh-tekuri/jsonschema](https://github.com/santhosh-tekuri/jsonschema) 检查。网页界面的表单是自己实现的
（`desktop/frontend/src/components/SchemaForm.tsx`），没有使用 [ajv](https://ajv.js.org/) 或
[react-jsonschema-form](https://rjsf-team.github.io/react-jsonschema-form/)，只支持 schema 的一部分：顶层的字符串、数字、整数、布尔值、
`enum`，以及由这些值组成的数组。schema 里有其他结构时，整个配置显示为一个 JSON 文本框。

可以使用标准的 schema 功能：

- **类型**：`string`、`number`、`integer`、`boolean`、`object`、`array`。
- **约束**：`minLength`、`maxLength`、`minimum`、`maximum`、`pattern`、`enum`、`minItems`、`uniqueItems`。
- **格式**：`format: uri`、`format: email`、`format: ipv4`、`format: hostname`。表单里目前都是普通的文本框。
- **组合**：`oneOf`、`anyOf`、`allOf`、`if/then/else`、`$ref`、`$defs`。使用 `oneOf`、`anyOf`、`allOf` 或 `$ref` 时，显示为 JSON 文本框。

## 嵌套还是平铺：选嵌套

schema 的**顶层必须是对象**。把相关的字段放进嵌套的对象，不要用带点的名称平铺在顶层：

```yaml
# YES — nested grouping
schema:
  type: object
  properties:
    database:
      type: object
      required: [host]
      properties:
        host: {type: string}
        port: {type: integer, default: 5432, minimum: 1, maximum: 65535}
        tls:  {type: boolean, default: true}
    retry:
      type: object
      properties:
        max_attempts: {type: integer, default: 3, minimum: 1}
        backoff_ms:   {type: integer, default: 250}
```

```yaml
# NO — dot-flattened keys
schema:
  type: object
  properties:
    database.host: {type: string}    # invalid JSON Schema; loses
    database.port: {type: integer}   # arrays-of-objects entirely
```

选择嵌套的原因：

1. **对象数组可以自然地表达**，这正是“配置 N 个目标”“监视 N 个路径”的标准写法。平铺的键值只能写成
   `destinations.0.url`、`destinations.0.tls`、`destinations.1.url`……，增加或删除一项都要重新编号。
2. **标准的 JSON Schema 功能（oneOf、$ref、有条件的 `required`）需要结构。** 平铺的写法大多表达不了。
3. **插件里解码很自然。** 你的代码得到 `{database: {host: "x", port: 5432}}`，解码到
   `type Config struct { Database DatabaseConfig }` 就完成了。
4. **按设计，嵌套的对象在表单里显示为可以折叠的部分**，所以多一层不会更难填写。按现在的表单代码，它们显示为 JSON 文本框。
   请多写 `description:`，它会显示给填写的人。

**建议**：普通的配置**最多嵌套 2 层**。如果第三层确实让结构更清楚，就用；如果只是层层套着，就减少层数。

## 默认值

可以使用 JSON Schema 的 `default:` 关键字，没有修改的字段使用默认值。**保存的配置只包含与默认值不同的部分**，
所以新版本的插件改了默认值，已有的部署会自动使用新的默认值。目前由插件自己的代码补上默认值，因为服务端还不会合并它们。

如果默认值涉及多个字段，不方便写在各个属性的 `default:` 里，可以用顶层的 `defaults:`：

```yaml
config:
  defaults:
    retry:
      max_attempts: 5
      backoff_ms: 500
```

两者会合并；都有值时，以 `defaults:` 为准。

## 机密信息

在 `secret_fields` 里用 **JSON Pointer** 路径标记敏感的字段：

```yaml
config:
  schema:
    type: object
    properties:
      api:
        type: object
        properties:
          base_url: {type: string, format: uri}
          token:    {type: string, description: "API bearer token"}
  secret_fields:
    - "/api/token"
```

按设计，`secret_fields` 里的字段会自动得到三种处理：

1. **在网页界面里选择已保存的机密信息**，而不是在输入框里填写明文。管理员从项目里以前创建的 `ProjectSecret` 中选择，
   也可以当场新建一个。目前只对顶层字段有效，而且整个配置显示为 JSON 文本框时没有这个控件。
2. **保存的是引用**，不是明文。保存的 PluginSpec 里是 `{"$secret":"sec_xyz"}`，而不是真正的令牌；
   值用服务端的 KEK 加密，保存在 `project_secrets` 表里。
3. **agent 得到替换后的明文。** 替换在服务端进行，时间是安装时。插件读到的配置与 schema 完全一致，令牌字段是普通的字符串。
   agent 从不会看到机密信息的 ID，也不需要“获取这项机密信息”的 RPC。目前这一步还没有接通：下发的仍是引用。

JSON Pointer 的规则：

- `"/foo"` 是顶层字段 `foo`。
- `"/foo/bar"` 是 `foo` 里的 `bar`。
- `"/items/0/key"` 可以用于数组，但通常想标记的是数组的*每一个*元素。这时写数组自己的路径（`"/destinations"`），
  其中符合 schema 里“这是机密信息”条件的每个末端字段，都会当作机密信息。（实际的建议：如果对象数组的每个元素都有自己的机密信息，
  请标记 items 里末端字段的路径，而不是数组本身。）
- 转义：`/` 写成 `~1`，`~` 写成 `~0`。字段名里最好不要用这两个字符。

项目里的机密信息被吊销以后（同样是设计好的行为）：

- 如果管理员选择的预设引用了已吊销的机密信息，插件**会安装失败**，不会在缺少它的情况下继续。错误消息写明出问题的字段的
  JSON Pointer 和 secret_id，所以管理员知道该修改哪个预设。
- 更换机密信息要由管理员明确操作：吊销旧的，创建新的（可以使用相同的名称，因为唯一索引只针对没有吊销的），
  然后重新保存相关的预设，让它们指向新的 ID。

## schema 的版本

每个 PluginSpec 都带有编写它时的 `schema_version`。在插件的新版本里提高 `config.schema_version` 以后，
**针对旧版本保存的配置会被拒绝**（目前服务端下发时还不做这项检查）：

```
plugin "com.example.x" config schema_version mismatch:
spec has 1, manifest declares 2 (re-author the config against
the current schema)
```

这是有意的。schema 从 v1 改到 v2，可能增加了必填的字段。悄悄在 v1 的配置里写入 `null`，轻则是 bug，重则降低安全性。
例如，v1 里没有某个字段，以前被忽略的默认值 `allow_unsigned: false` 就可能变成 `allow_unsigned: true`。
要求管理员重新填写配置更安全。

如果两个版本之间需要迁移，请在插件的发布说明里写清楚，由管理员更新保存的预设。Platypus 以后的版本可能会支持声明式的迁移规则，
目前需要人来处理。

## 什么时候不要用配置

如果插件的参数是下面这样，就不要放进配置：

- **每次调用都不同**（随每次 RPC 调用变化的参数）：放在 protobuf 的 RPC schema 里，不要放在 `config` 里。
  配置是安装时确定的、与部署有关的设置；RPC 参数属于每一次请求。
- **完全可以从 agent 的状态得到**（主机指纹、操作系统、IP）：在运行时由 agent SDK 取得，不要让管理员输入 agent 已经知道的值。
- **非常简单**（只有一个布尔值）：想一想是不是真的需要能配置，还是一个合理的默认值就够了。

## 发布前的检查清单

- [ ] schema 符合 draft 2020-12（用 `ajv compile` 或类似的工具检查清单）。
- [ ] 每个必填字段都有 `description:` 说明该填什么，或者名称本身已经很清楚。
- [ ] 每个标记为机密信息的路径，末端的类型都是 `string`。
- [ ] 已经在测试项目里安装过插件，并确认向导里的表单显示正常。表单太长，就分组；名称不清楚，就加上 `description:`。
- [ ] `schema_version` 与更新日志里的某个版本对应，这样管理员遇到“这个预设加载不了”时，能找到是哪次改动。

## 参考：schema 示例

最简单的“发送到多个目标”：

```yaml
config:
  schema_version: 1
  schema:
    type: object
    properties:
      destinations:
        type: array
        minItems: 1
        items:
          type: object
          required: [name, url]
          properties:
            name: {type: string, minLength: 1}
            url:  {type: string, format: uri}
            auth_token:
              type: string
              description: "Bearer token for this destination"
            tls: {type: boolean, default: true}
  secret_fields:
    - "/destinations/items/auth_token"
```

用 `enum` 和条件实现“三种模式选一种”：

```yaml
config:
  schema_version: 1
  schema:
    type: object
    required: [mode]
    properties:
      mode: {type: string, enum: [s3, gcs, local]}
    allOf:
      - if:   {properties: {mode: {const: s3}}}
        then:
          required: [s3_bucket, s3_region]
          properties:
            s3_bucket: {type: string}
            s3_region: {type: string}
            s3_access_key: {type: string}
      - if:   {properties: {mode: {const: gcs}}}
        then:
          required: [gcs_bucket, gcs_credentials]
          properties:
            gcs_bucket: {type: string}
            gcs_credentials: {type: string}
      - if:   {properties: {mode: {const: local}}}
        then:
          required: [local_path]
          properties:
            local_path: {type: string, format: uri}
  secret_fields:
    - "/s3_access_key"
    - "/gcs_credentials"
```

这两个 schema 都是有效的。按现在的表单代码，它们都显示为 JSON 文本框，因为一个有对象数组，另一个用了 `allOf`。
