# A client in another language

Generate a client for Java, C#, Rust, PHP or Ruby from the API description of your
server, v2.14.0 or newer. For Python, Go and TypeScript there are [SDKs](sdk.md).

[中文](zh/other-languages.md)

- [Prepare](#prepare)
- [Generate and use](#generate-and-use)
- [A server with a certificate of its own](#a-server-with-a-certificate-of-its-own)
- [What the client does not do](#what-the-client-does-not-do)
- [Ansible inventory](#ansible-inventory)

## Prepare

You need Java 11 or newer, `curl` and `jq`. Download
[OpenAPI Generator](https://openapi-generator.tech):

```sh
curl -fsSO https://repo1.maven.org/maven2/org/openapitools/openapi-generator-cli/7.28.0/openapi-generator-cli-7.28.0.jar
```

Make a [token](api.md#tokens) with the permissions `projects:read` and `hosts:read`, and choose the project:

```sh
export PLATYPUS_SERVER=https://platypus.example.com
printf 'Token: '; read -rs PLATYPUS_TOKEN; echo          # not in the shell's history
export PLATYPUS_TOKEN
curl -fsS -H "Authorization: Bearer $PLATYPUS_TOKEN" "$PLATYPUS_SERVER/api/v1/projects" |
  jq -r '.projects[] | "\(.id) \(.name)"'
export PLATYPUS_PROJECT=...                              # one of those IDs
```

Get the API description. `jq` takes out the lists of allowed values, because [new values may come](api.md#what-stays-stable)
at any time and the client would refuse them:

```sh
curl -fsS "$PLATYPUS_SERVER/swagger/doc.json" |
  jq 'walk(if type == "object" and (.enum | type) == "array" then del(.enum) else . end)' > platypus.json
```

If the server [has a certificate of its own](#a-server-with-a-certificate-of-its-own), `curl` needs `--cacert "$PLATYPUS_CA"`.

## Generate and use

Each program prints the names of all hosts and whether they are online. Before you generate a client again, delete its
folder: files of types that are gone would stay.

### Java

Tested with Java 21 and Maven 3.9.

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

Tested with .NET 10.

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

The mapping is there because a class `System` would hide the namespace of .NET.

### Rust

Tested with Rust 1.100. On Linux it needs `pkg-config` and the headers of OpenSSL (`libssl-dev`).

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

Tested with PHP 8.3 and Composer 2.8.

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

Tested with Ruby 3.3. Needs `libcurl`.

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

The mapping is there because a class `Array` would hide that of Ruby.

## A server with a certificate of its own

Download its CA certificate under **Account → AI agents** and put the path of the file into `PLATYPUS_CA`. The programs in PHP and
Ruby read it. For C# and Rust on Linux, after a first run that has built the program:

```sh
SSL_CERT_FILE="$PLATYPUS_CA" dotnet run list_hosts.cs
SSL_CERT_FILE="$PLATYPUS_CA" list-hosts/target/debug/list-hosts
```

For Java:

```sh
keytool -importcert -noprompt -alias platypus -file "$PLATYPUS_CA" -keystore platypus.p12 -storepass changeit
java -Djavax.net.ssl.trustStore=platypus.p12 -Djavax.net.ssl.trustStorePassword=changeit \
  -cp 'java/target/classes:java/target/dependency/*' ListHosts.java
```

## What the client does not do

| | What to do |
|---|---|
| Pages | Send `next_cursor` as `cursor` until there is none, as the programs above do. |
| Retries | Look at `code` in the body of the error. After `rate_limited` wait for the seconds in `Retry-After`. The [table](api.md#errors) says what else you may repeat. |
| Waiting for tasks | [Ask every two seconds](api.md#tasks-that-take-long) until `state` is `finished`. Start the task with an HTTP library of your language, not with the client: with `"async": true` the answer has another type, and most of the clients lose the ID of the task. |
| Uploads | Send the file as the body with an HTTP library: the client takes only text. Large files can go [in parts](https://platypus.overflow.host/docs/api-reference/files/). |
| Terminals and tunnels | These are WebSockets. Use an [SDK](sdk.md) or [`platypus-cli`](command-line.md). |

An upload with `curl`; the token needs `files:write`, and `AGENT` is the `agent_id` of the host:

```sh
curl -fsS -H "Authorization: Bearer $PLATYPUS_TOKEN" -T app.conf \
  "$PLATYPUS_SERVER/api/v1/projects/$PLATYPUS_PROJECT/agents/$AGENT/fs/upload?path=/etc/app.conf"
```

It replaces a file that is there already.

## Ansible inventory

[platypus_inventory.py](../examples/ansible/platypus_inventory.py) gives Ansible the approved hosts of a project, with a
group for each tag: `role=web` is `tag_role_web`. It reads the variables from above. The token can also be in
a file that only you can read:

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

- Ansible connects to the names of the hosts. With [`platypus-cli ssh setup`](ssh-tools.md#set-it-up) this goes through
  Platypus, without an open port on the hosts. To connect directly, set `ansible_host: "{{ platypus_address }}"` in `group_vars/platypus.yml`.
- Hosts that share a name are left out, with a warning.
- Every host also has the variables `platypus_id`, `platypus_online` and `platypus_os`.
