// The code of the API reference: node reference.ts web-1
//
// Each comment names an operation; its example ends at the next empty line. The
// website and the server show them (scripts/api_spec), in all languages the same.
import { Client } from "platypus-client";

const client = new Client();
const host = await client.host(process.argv[2] ?? "");

// operation: list_projects
console.log(await client.projects());

// operation: list_hosts
for await (const { name, os, address } of client.hosts({ tags: ["role=web"], status: "online" })) {
    console.log(name, os, address);
}

// operation: exec
const { exitCode, stdout } = await host.exec("uname", "-r");
console.log(exitCode, stdout);

// operation: bulk_exec
const task = await client.exec({ tags: ["role=web"] }, "systemctl", "is-active", "nginx");
console.log(task.id);

const id = task.id;

// operation: bulk_task_hosts
for await (const result of task.results()) {
    console.log(result.host, result.state, result.stdout);
}

// operation: bulk_task_get
const { title, finished, counts } = await client.task(id);
console.log(title, finished, counts);

// operation: bulk_task_list
for await (const { id, title, finished } of client.tasks()) {
    console.log(id, title, finished);
}

// operation: bulk_task_retry
const again = await task.retry();
console.log(again.id);

// operation: bulk_task_cancel
await task.cancel();

// operation: list_alerts
for await (const alert of client.alerts({ state: "open", severity: "critical,high" })) {
    console.log(alert.host, alert.title);
}

// operation: acknowledge_alerts
for await (const alert of client.alerts({ state: "open", host: host.name })) {
    await client.acknowledge(alert);
}

// operation: list_problems
for await (const problem of client.problems({ severity: "critical,high" })) {
    console.log(problem.host, problem.title, problem.remedy);
}

// operation: fs_list
for await (const { name, size, modified } of host.files("/etc")) {
    console.log(name, size, modified);
}

// operation: fs_download
await host.download("/etc/hosts", "hosts.txt");

// operation: fs_upload_start
await host.upload("hosts.txt", "/tmp/hosts.txt", { replace: true });

// operation: open_terminal
const terminal = await host.terminal(80, 24);
await terminal.write("exec uname -r\r");
for await (const text of terminal) process.stdout.write(text);
console.log(terminal.exitCode);

// operation: issue_install_artifact
console.log(await client.installCommand("linux"));
