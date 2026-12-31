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
