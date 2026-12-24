// Lists the hosts of every project. The token needs projects:read and hosts:read.
import { Client } from "platypus-client";

const client = new Client(); // PLATYPUS_SERVER and PLATYPUS_TOKEN

for (const project of await client.projects()) {
    for await (const host of client.project(project).hosts()) {
        console.log(project, host.name, host.online ? "online" : "offline");
    }
}
