import type * as api from "@/lib/api/schema.gen";

import { texts } from "../texts";
import { hostByID, projectOf } from "../world/world";
import type { Call } from "./server";

type Field = api.HostPreview["fields"][number];

// filled knows the fields below and an if without another in it, which is enough
// to try a template out.
function filled(template: string, values: Partial<Record<Field, string>>): string {
    const chosen = template.replace(/\{\{if \.(\w+)\}\}((?:(?!\{\{(?:if|end)).)*?)(?:\{\{else\}\}((?:(?!\{\{(?:if|end)).)*?))?\{\{end\}\}/gs, (_, field: Field, then: string, otherwise = "") => (values[field] ? then : otherwise));
    return chosen.replace(/\{\{\.(\w+)\}\}/g, (all, field: Field) => values[field] ?? all).trim();
}

function unknownField(part: "title" | "text", template: string, values: object): api.TemplateProblem | undefined {
    const found = [...template.matchAll(/\{\{(?:if )?(\.(\w+))\}\}/g)].find(([, , name]) => !(name! in values));
    return found && { part, line: template.slice(0, found.index).split("\n").length, reason: "unknown_field", what: found[1]! };
}

export async function previewHostMessage({ at, json }: Call): Promise<api.HostPreview> {
    const { host_id, host_template, language, online, addresses, note } = await json<api.PreviewHostMessageFields>();
    const said = texts(language).hostMessage;
    const host = hostByID(host_id);
    const project = host?.project ?? projectOf(at.project);
    const values: Partial<Record<Field, string>> = {
        Host: host?.facts.name ?? "web-01",
        Project: project.name,
        Online: online ? "true" : "",
        Bad: said.bad,
        LastSeenText: "13:02 (UTC+8)",
        DiskSummary: "/var 96%",
        MemorySummary: "61% · 4.9 / 8.0 GiB",
        ...(addresses && { PrimaryIP: "10.0.3.21" }),
        ...(note && { Note: said.note }),
    };
    const builtIn = { title: said.title, text: said.text };
    const { title, text } = host_template ?? builtIn;
    const problem = unknownField("title", title, values) ?? unknownField("text", text, values);
    return {
        title: problem ? "" : filled(title || said.title, values),
        top: project.name,
        ...(!problem && (host_template ? { text: filled(text, values) } : said.parts)),
        buttons: said.buttons,
        problem,
        fields: Object.keys(values).sort() as Field[],
        default: builtIn,
    };
}
