// Runs a command on the hosts with a tag: node run-command.ts env=prod uptime
// The token needs projects:read, hosts:read and hosts:exec.
import { Client } from "platypus-client";

const [tag = "", command = "", ...args] = process.argv.slice(2);
const task = await new Client().exec({ tags: [tag] }, command, ...args);

for await (const r of task.results()) {
    console.log(`== ${r.host}: ${r.state}`);
    process.stdout.write(r.stdout + r.stderr + r.error);
}
