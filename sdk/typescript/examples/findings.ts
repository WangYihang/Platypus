// Prints the open security findings. The token needs projects:read and hosts:read.
// They have no call of their own: client.api has every operation of the REST API.
import { Client, pages } from "platypus-client";

const client = new Client();
const project = await client.projectId();

for await (const page of pages((cursor) => client.api.listSecurityFindings(project, { limit: 200, cursor }))) {
    for (const finding of page.findings ?? []) console.log(finding.severity, finding.host_name, finding.title);
}
