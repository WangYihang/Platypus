// The code of docs/sdk.md: node guide.ts web-1
// The token needs projects:read, hosts:read, hosts:exec, files:read and files:write.
import { Client, isCode } from "platypus-client";

const client = new Client();

const host = await client.host(process.argv[2] ?? ""); // its name, such as web-1
const { exitCode, stdout } = await host.exec("uname", "-r");
console.log(exitCode, stdout);

const task = await client.exec({ tags: ["role=web"] }, "uptime");
for await (const result of task.results()) {
    console.log(result.host, result.state, result.stdout);
}

await host.download("/etc/hosts", "hosts.txt", { replace: true });
await host.upload("hosts.txt", "/tmp/hosts-copy.txt", { replace: true });

try {
    console.log((await host.exec("df", "-h")).stdout);
} catch (e) {
    if (!isCode(e, "offline")) throw e;
    console.log(host.name, "is offline");
}
