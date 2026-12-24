// Lists the hosts of a project. The token needs projects:read and hosts:read.
import { Client } from "platypus-client";

const client = new Client(); // PLATYPUS_SERVER and PLATYPUS_TOKEN

for await (const host of client.hosts()) {
    console.log(host.name, host.online ? "online" : "offline");
}
