import { readdirSync, writeFileSync } from "node:fs";
import * as path from "node:path";

import { SCREENSHOT_DIR } from "../fixtures/env";

// build-gallery scans docs/screenshots/*.png and emits a Markdown
// gallery README so visitors can preview the UI on GitHub without
// cloning. Filenames follow NN-name.png; numeric prefix orders them.
//
// Title map turns "01-login" → "Login". Anything missing falls back to
// title-cased filename.

const TITLES: Record<string, { title: string; caption: string; section: string }> = {
    "01-login": {
        title: "Login",
        caption: "JWT-gated entry point. Same flow on web and desktop.",
        section: "Auth",
    },
    "02-projects-landing": {
        title: "Projects landing",
        caption: "Tile grid of every project the user can see. Click to drill in.",
        section: "Auth",
    },
    "03-sidebar": {
        title: "Project sidebar",
        caption: "Linear-style flat nav: project switcher + 6 first-class destinations + user menu.",
        section: "Shell",
    },
    "04-project-overview": {
        title: "Project overview dashboard",
        caption: "4 KPIs · sessions over 24h · top hosts · recent activity. Primary actions live in the page header.",
        section: "Project pages",
    },
    "05-listeners-list": {
        title: "Listeners list",
        caption: "Always-visible \"+ New listener\" in the page header.",
        section: "Project pages",
    },
    "06-listener-detail": {
        title: "Listener detail",
        caption: "Definition list of endpoint metadata + Stop action.",
        section: "Project pages",
    },
    "07-listener-create-modal": {
        title: "Create-listener modal",
        caption: "Bind host + port; modal is reachable from header, empty state, or quick actions.",
        section: "Project pages",
    },
    "08-hosts-list": {
        title: "Hosts list",
        caption: "Cross-host list. One row per managed host; click into a row for the per-host terminal/files/tunnels view.",
        section: "Project pages",
    },
    "09-sessions-list": {
        title: "Sessions list",
        caption: "Cross-host live + historical sessions, with Live/All filter chips and a green StatusPill on every connected agent.",
        section: "Project pages",
    },
    "10-dispatch": {
        title: "Dispatch",
        caption: "Run a command across every flagged live session in the project.",
        section: "Project pages",
    },
    "11-members": {
        title: "Project members",
        caption: "ACL editor with role pills (admin / operator / viewer).",
        section: "Project pages",
    },
    "12-admin-users": {
        title: "Admin · users",
        caption: "Global user CRUD reachable from the user menu.",
        section: "Admin",
    },
    "13-project-switcher-open": {
        title: "Project switcher",
        caption: "Sidebar dropdown: jump between projects without leaving the current view category.",
        section: "Shell",
    },
    "14-projects-landing-multi": {
        title: "Projects landing (multi)",
        caption: "Same landing as above with two projects seeded.",
        section: "Shell",
    },
    "15-host-info": {
        title: "Host detail",
        caption: "Per-host page with five tabs (Terminal · Files · Tunnels · Sessions · Info). Header shows the live StatusDot + active-session count.",
        section: "Host pages",
    },
    "16-host-terminal": {
        title: "Host terminal",
        caption: "Live xterm session served over WebSocket against the connected agent. Streams stdout, accepts keystrokes back, resizes with the viewport.",
        section: "Host pages",
    },
    "17-host-files": {
        title: "Host files",
        caption: "Path-based file transfer panel: type a remote path, then Get size / Download / Upload acts on it via the agent.",
        section: "Host pages",
    },
    "18-host-tunnels": {
        title: "Host tunnels",
        caption: "Per-session tunnel manager. New tunnel modal supports inbound, outbound, dynamic SOCKS5, and an internet-side variant.",
        section: "Host pages",
    },
    "19-dispatch-live": {
        title: "Dispatch with live results",
        caption: "Run a command across every flagged live session. Each row is the per-session output (or a timeout error) — slow boxes don't block the rest.",
        section: "Project pages",
    },
    "20-multi-agent": {
        title: "Multiple agents on one host",
        caption: "Two agents on the same managed host show up as two distinct live sessions; the table groups by host and disambiguates by session hash.",
        section: "Host pages",
    },
    "24-host-environment": {
        title: "Host environment",
        caption: "Latest environment snapshot: summary, collection status, search, and the variables of the selected process or file.",
        section: "Host pages",
    },
    "25-host-history": {
        title: "Host command history",
        caption: "Recorded shell history, newest first, with user, shell and source file; searchable, with Collect now.",
        section: "Host pages",
    },
    "26-host-environment-empty": {
        title: "Host environment (empty)",
        caption: "No snapshot collected yet: the tab says so and offers Collect now.",
        section: "Edge cases",
    },
    "27-host-history-empty": {
        title: "Host command history (empty)",
        caption: "No history recorded yet.",
        section: "Edge cases",
    },
    "21-hosts-empty": {
        title: "Hosts (empty)",
        caption: "A fresh project with no listener and no agent. Empty-state CTA points to the listener page since hosts only appear after an agent connects.",
        section: "Edge cases",
    },
};

interface Shot {
    file: string;
    key: string;
    order: number;
    title: string;
    caption: string;
    section: string;
}

function loadShots(): Shot[] {
    const files = readdirSync(SCREENSHOT_DIR).filter((f) => f.endsWith(".png"));
    return files
        .map((file) => {
            const key = file.replace(/\.png$/, "");
            const m = file.match(/^(\d+)/);
            const order = m ? Number(m[1]) : 999;
            const meta = TITLES[key] ?? {
                title: key.replace(/^\d+-/, "").replace(/-/g, " "),
                caption: "",
                section: "Misc",
            };
            return { file, key, order, ...meta };
        })
        .sort((a, b) => a.order - b.order);
}

function build(): string {
    const shots = loadShots();
    const sections = new Map<string, Shot[]>();
    for (const s of shots) {
        const arr = sections.get(s.section) ?? [];
        arr.push(s);
        sections.set(s.section, arr);
    }

    const lines: string[] = [];
    lines.push("# Platypus UI screenshots");
    lines.push("");
    lines.push(
        "Auto-generated by the Playwright e2e suite — see " +
            "[`e2e/`](../../e2e/) " +
            "for the source. Re-run with `scripts/task e2e:screenshots` from the repo root.",
    );
    lines.push("");

    const order = ["Auth", "Shell", "Project pages", "Host pages", "Admin", "Edge cases", "Misc"];
    for (const sec of order) {
        const items = sections.get(sec);
        if (!items || items.length === 0) continue;
        lines.push(`## ${sec}`);
        lines.push("");
        for (const s of items) {
            lines.push(`### ${s.title}`);
            lines.push("");
            if (s.caption) {
                lines.push(s.caption);
                lines.push("");
            }
            lines.push(`<img src="${s.file}" alt="${s.title}" width="900">`);
            lines.push("");
        }
    }
    return lines.join("\n");
}

const out = build();
const outPath = path.join(SCREENSHOT_DIR, "README.md");
writeFileSync(outPath, out, "utf8");
console.log(`wrote ${outPath} (${out.split("\n").length} lines)`);
