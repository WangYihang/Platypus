# 其他语言的客户端

根据服务端的 API 描述，生成 Java、C#、Rust、PHP 或 Ruby 客户端。服务端需要 v2.14.0 或更新的版本。
Python、Go 和 TypeScript 有现成的 [SDK](sdk.md)。

[English](../other-languages.md)

- [准备](#准备)
- [生成和使用](#生成和使用)
- [使用自己证书的服务端](#使用自己证书的服务端)
- [客户端不提供的功能](#客户端不提供的功能)
- [Ansible 主机清单](#ansible-主机清单)

## 准备

需要 Java 11 或更新的版本、`curl` 和 `jq`。下载
[OpenAPI Generator](https://openapi-generator.tech)：

```sh
curl -fsSO https://repo1.maven.org/maven2/org/openapitools/openapi-generator-cli/7.28.0/openapi-generator-cli-7.28.0.jar
```

创建一个有 `projects:read` 和 `hosts:read` 权限的[令牌](api.md#令牌)，然后选择项目：

```sh
export PLATYPUS_SERVER=https://platypus.example.com
printf 'Token: '; read -rs PLATYPUS_TOKEN; echo          # not in the shell's history
export PLATYPUS_TOKEN
curl -fsS -H "Authorization: Bearer $PLATYPUS_TOKEN" "$PLATYPUS_SERVER/api/v1/projects" |
  jq -r '.projects[] | "\(.id) \(.name)"'
export PLATYPUS_PROJECT=...                              # one of those IDs
```

获取 API 描述。`jq` 删除其中的可选值列表：[随时可能出现新的值](api.md#哪些内容保持不变)，否则客户端会拒绝这些值。

```sh
curl -fsS "$PLATYPUS_SERVER/swagger/doc.json" |
  jq 'walk(if type == "object" and (.enum | type) == "array" then del(.enum) else . end)' > platypus.json
```

如果[服务端使用自己的证书](#使用自己证书的服务端)，`curl` 还需要 `--cacert "$PLATYPUS_CA"`。

## 生成和使用

每个程序都会输出所有主机的名称，以及主机是否在线。重新生成客户端之前，请先删除对应的文件夹，否则已移除的类型的文件会保留。

### Java

已在 Java 21 和 Maven 3.9 上测试。

```sh
java -jar openapi-generator-cli-7.28.0.jar generate -i platypus.json -g java -o java --library native \
  --invoker-package platypus --api-package platypus.api --model-package platypus.model \
  --additional-properties useSingleRequestParameter=true
mvn -q -f java compile dependency:copy-dependencies -DincludeScope=runtime
```

`ListHosts.java`:

```java
import platypus.ApiClient;
import platypus.api.HostsApi;
import platypus.model.HostResponse;

public class ListHosts {
    public static void main(String[] args) throws Exception {
        String token = System.getenv("PLATYPUS_TOKEN");
        ApiClient client = new ApiClient();
        client.updateBaseUri(System.getenv("PLATYPUS_SERVER"));
        client.setRequestInterceptor(request -> request.header("Authorization", "Bearer " + token));
        HostsApi hosts = new HostsApi(client);

        String cursor = null;
        do {
            var page = hosts.listHosts(HostsApi.APIListHostsRequest.newBuilder()
                    .pid(System.getenv("PLATYPUS_PROJECT")).limit(200L).cursor(cursor).build());
            for (HostResponse host : page.getHosts()) {
                System.out.println(host.getHostname() + (host.getOnline() ? " online" : " offline"));
            }
            cursor = page.getNextCursor();
        } while (cursor != null);
    }
}
```

```sh
java -cp 'java/target/classes:java/target/dependency/*' ListHosts.java
```

### C#

已在 .NET 10 上测试。

```sh
java -jar openapi-generator-cli-7.28.0.jar generate -i platypus.json -g csharp -o csharp --library httpclient \
  --package-name Platypus --model-name-mappings System=SystemInfo
```

`list_hosts.cs`:

```csharp
#:project csharp/src/Platypus
using Platypus.Api;
using Platypus.Client;

var config = new Configuration { BasePath = Environment.GetEnvironmentVariable("PLATYPUS_SERVER")! };
config.ApiKey["Authorization"] = Environment.GetEnvironmentVariable("PLATYPUS_TOKEN")!;
config.ApiKeyPrefix["Authorization"] = "Bearer";
var hosts = new HostsApi(config);

string? cursor = null;
do
{
    var page = hosts.ListHosts(Environment.GetEnvironmentVariable("PLATYPUS_PROJECT")!, limit: 200, cursor: cursor);
    foreach (var host in page.Hosts)
        Console.WriteLine($"{host.Hostname} {(host.Online ? "online" : "offline")}");
    cursor = page.NextCursor;
} while (cursor != null);
```

```sh
dotnet run list_hosts.cs
```

需要这项映射，因为名为 `System` 的类会遮蔽 .NET 的命名空间。

### Rust

已在 Rust 1.100 上测试。在 Linux 上需要 `pkg-config` 和 OpenSSL 的头文件（`libssl-dev`）。

```sh
java -jar openapi-generator-cli-7.28.0.jar generate -i platypus.json -g rust -o rust --package-name platypus \
  --additional-properties supportAsync=false
cargo new list-hosts
cargo add --manifest-path list-hosts/Cargo.toml --path rust
```

`list-hosts/src/main.rs`:

```rust
use platypus::apis::configuration::{ApiKey, Configuration};
use platypus::apis::hosts_api::list_hosts;
use std::env::var;

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let config = Configuration {
        base_path: var("PLATYPUS_SERVER")?,
        api_key: Some(ApiKey { prefix: Some("Bearer".into()), key: var("PLATYPUS_TOKEN")? }),
        ..Default::default()
    };
    let project = var("PLATYPUS_PROJECT")?;

    let mut cursor = None;
    loop {
        // project, tag, q, status, os, machine_type, agent, machine, place, sort, desc, limit, cursor
        let page = list_hosts(&config, &project, None, None, None, None, None, None, None, None, None, None, Some(200), cursor.as_deref())?;
        for host in page.hosts {
            println!("{} {}", host.hostname.unwrap_or_default(), if host.online { "online" } else { "offline" });
        }
        cursor = page.next_cursor;
        if cursor.is_none() {
            return Ok(());
        }
    }
}
```

```sh
cargo run --manifest-path list-hosts/Cargo.toml
```

### PHP

已在 PHP 8.3 和 Composer 2.8 上测试。

```sh
java -jar openapi-generator-cli-7.28.0.jar generate -i platypus.json -g php -o php --invoker-package Platypus
composer require -d php --update-no-dev guzzlehttp/guzzle:8.9.1
```

`list_hosts.php`:

```php
<?php
require 'php/vendor/autoload.php';

$config = (new Platypus\Configuration())
    ->setHost(getenv('PLATYPUS_SERVER'))
    ->setApiKey('Authorization', getenv('PLATYPUS_TOKEN'))
    ->setApiKeyPrefix('Authorization', 'Bearer');
$hosts = new Platypus\Api\HostsApi(new GuzzleHttp\Client(['verify' => getenv('PLATYPUS_CA') ?: true]), $config);

$cursor = null;
do {
    $page = $hosts->listHosts(getenv('PLATYPUS_PROJECT'), limit: 200, cursor: $cursor);
    foreach ($page->getHosts() as $host) {
        echo $host->getHostname(), $host->getOnline() ? " online\n" : " offline\n";
    }
    $cursor = $page->getNextCursor();
} while ($cursor !== null);
```

```sh
php list_hosts.php
```

### Ruby

已在 Ruby 3.3 上测试。需要 `libcurl`。

```sh
java -jar openapi-generator-cli-7.28.0.jar generate -i platypus.json -g ruby -o ruby \
  --additional-properties gemName=platypus,moduleName=Platypus --model-name-mappings Array=RaidArray
gem install typhoeus -v 1.4.1
```

`list_hosts.rb`:

```ruby
require "uri"
require "platypus"

server = URI(ENV.fetch("PLATYPUS_SERVER"))
config = Platypus::Configuration.new do |c|
  c.scheme = server.scheme
  c.host = "#{server.host}:#{server.port}"
  c.api_key["Authorization"] = ENV.fetch("PLATYPUS_TOKEN")
  c.api_key_prefix["Authorization"] = "Bearer"
  c.ssl_ca_cert = ENV["PLATYPUS_CA"]
end
hosts = Platypus::HostsApi.new(Platypus::ApiClient.new(config))

cursor = nil
loop do
  page = hosts.list_hosts(ENV.fetch("PLATYPUS_PROJECT"), limit: 200, cursor: cursor)
  page.hosts.each { |host| puts "#{host.hostname} #{host.online ? 'online' : 'offline'}" }
  break unless (cursor = page.next_cursor)
end
```

```sh
ruby -I ruby/lib list_hosts.rb
```

需要这项映射，因为名为 `Array` 的类会遮蔽 Ruby 自带的类。

## 使用自己证书的服务端

在**账号 → AI 客户端**下载 CA 证书，把文件路径写到 `PLATYPUS_CA`。PHP 和 Ruby 程序会读取这个变量。
对于 Linux 上的 C# 和 Rust，请先运行一次以完成构建，然后运行：

```sh
SSL_CERT_FILE="$PLATYPUS_CA" dotnet run list_hosts.cs
SSL_CERT_FILE="$PLATYPUS_CA" list-hosts/target/debug/list-hosts
```

对于 Java：

```sh
keytool -importcert -noprompt -alias platypus -file "$PLATYPUS_CA" -keystore platypus.p12 -storepass changeit
java -Djavax.net.ssl.trustStore=platypus.p12 -Djavax.net.ssl.trustStorePassword=changeit \
  -cp 'java/target/classes:java/target/dependency/*' ListHosts.java
```

## 客户端不提供的功能

| | 处理方法 |
|---|---|
| 分页 | 把 `next_cursor` 作为 `cursor` 发送，直到响应中没有 `next_cursor`，如上面的程序所示。 |
| 重试 | 查看错误响应中的 `code`。遇到 `rate_limited` 时，等待 `Retry-After` 给出的秒数。[错误表](api.md#错误)列出还有哪些调用可以重试。 |
| 等待任务 | [每两秒查询一次](api.md#耗时较长的任务)，直到 `state` 为 `finished`。请用所用语言的 HTTP 库启动任务，不要用客户端：带有 `"async": true` 时，响应的类型不同，大多数客户端会丢失任务的 ID。 |
| 上传 | 用 HTTP 库把文件作为请求体发送：客户端只接受文本。大文件可以[分段上传](https://platypus.overflow.host/zh/docs/api-reference/files/)。 |
| 终端和隧道 | 使用 WebSocket。请改用 [SDK](sdk.md) 或 [`platypus-cli`](command-line.md)。 |

用 `curl` 上传文件。令牌需要 `files:write` 权限，`AGENT` 是主机的 `agent_id`：

```sh
curl -fsS -H "Authorization: Bearer $PLATYPUS_TOKEN" -T app.conf \
  "$PLATYPUS_SERVER/api/v1/projects/$PLATYPUS_PROJECT/agents/$AGENT/fs/upload?path=/etc/app.conf"
```

目标位置已有文件时，会替换该文件。

## Ansible 主机清单

[platypus_inventory.py](../../examples/ansible/platypus_inventory.py) 向 Ansible 提供项目中已批准的主机，并为每个标签建立一个组：
`role=web` 对应 `tag_role_web`。脚本读取上面的环境变量。令牌也可以保存在只有你能读取的文件中：

```console
$ export PLATYPUS_TOKEN_FILE=~/.config/platypus-token
$ ansible-inventory -i platypus_inventory.py --graph
@all:
  |--@ungrouped:
  |--@platypus:
  |  |--db-1
  |  |--web-1
  |  |--web-2
  |--@tag_role_db:
  |  |--db-1
  |--@tag_role_web:
  |  |--web-1
  |  |--web-2
$ ansible tag_role_web -i platypus_inventory.py -m ping
```

- Ansible 按主机名称连接。使用 [`platypus-cli ssh setup`](ssh-tools.md#设置) 后，连接经过 Platypus，主机无需开放端口。
  如需直接连接，在 `group_vars/platypus.yml` 中设置 `ansible_host: "{{ platypus_address }}"`。
- 名称相同的主机不会列出，并显示警告。
- 每台主机还有变量 `platypus_id`、`platypus_online` 和 `platypus_os`。
