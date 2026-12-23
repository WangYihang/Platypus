// The tables of systems, processors and versions on /platforms/. What there is
// a program for comes from .goreleaser.yaml and the build of the desktop app,
// what was tested from data/results.json. No list here is written by hand.
import { readFileSync } from "node:fs";
import path from "node:path";
import { load } from "js-yaml";
import { recorded, short } from "./matrix.mjs";

const read = (f) => load(readFileSync(path.resolve(process.cwd(), "..", f), "utf8"));
const release = JSON.parse(readFileSync(path.join(process.cwd(), ".release.json"), "utf8"));
const files = new Set(release.files.map((f) => f.name.replace(/\.exe$/, "")));

const { builds } = read(".goreleaser.yaml");
const targetsOf = (id) => {
    const { goos, goarch, ignore = [] } = builds.find((b) => b.id === id);
    return goos.flatMap((os) => goarch.map(String).filter((arch) => !ignore.some((i) => i.goos === os && String(i.goarch) === arch)).map((arch) => `${os}/${arch}`));
};
// What the machines are that build the desktop app; each builds for itself.
const RUNNERS = { "ubuntu-latest": "linux/amd64", "windows-latest": "windows/amd64", "macos-latest": "darwin/arm64" };
const desktop = read(".github/workflows/desktop.yaml").jobs.build.strategy.matrix.os.map((os) => {
    if (!RUNNERS[os]) throw new Error(`desktop.yaml builds on ${os}: say in src/lib/compatibility.mjs what that is`);
    return RUNNERS[os];
});

/** What each program is built for, as "linux/amd64". */
export const built = { agent: targetsOf("platypus-agent"), server: targetsOf("platypus-server"), cli: targetsOf("platypus-cli"), desktop };
export const runOf = (what, target) => (what === "agent" ? recorded.agents?.[target] : recorded.programs?.[`${what}/${target}`]);
const unique = (list) => [...new Set(list)];
export const parts = { os: unique(built.agent.map((t) => t.split("/")[0])), arch: builds.find((b) => b.id === "platypus-agent").goarch.map(String), programs: unique([...built.server, ...built.cli, ...desktop]) };
/** The versions of the version table: the releases, newest first, after "main". */
export const versions = unique((recorded.versions ?? []).flatMap((v) => [v.agent, v.server])).sort((a, b) => (b === "main") - (a === "main") || b.localeCompare(a, "en", { numeric: true }));

// Between a Latin and a Chinese word there is a space.
const fill = (text, values) => text.replace(/\{(\w+)\}/g, (_, k) => values[k]).replace(/(\w)(?=[\u4e00-\u9fff])|([\u4e00-\u9fff])(?=\w)/g, "$& ");
const isPlugin = (key) => key.startsWith("com.platypus.");
const nameOf = (key, t) => (isPlugin(key) ? short(key) : (t.checks[key.replace("core.", "")] ?? key));

// What a run says: which checks passed, which did not, and what it cost.
function told(run, t) {
    const all = Object.entries(run.results), core = all.filter(([k]) => !isPlugin(k)), plugins = all.filter(([k, r]) => isPlugin(k) && r.result !== "skip");
    const those = (list, result) => list.filter(([, r]) => r.result === result);
    const names = (list, result) => those(list, result).map(([k]) => nameOf(k, t)).join(t.comma);
    return [
        [t.lines.test, fill(t.says.on, { ...run, environment: t.environments[run.environment] })],
        [t.lines.did, names(core, "pass")],
        plugins.length && [t.lines.plugins, fill(t.says.answered, { n: those(plugins, "pass").length, all: plugins.length })],
        run.collection && [t.lines.cost, fill(run.emulated ? t.says.costEmulated : t.says.cost, { seconds: Math.round(run.collection.seconds), mb: run.collection.peak_mb })],
        [t.lines.failed, names(all, "fail")],
        [t.lines.skipped, names(all, "skip")],
    ];
}
const kept = (lines) => lines.filter((l) => l && l[1]);
// Without the link and its plugins an agent is of no use.
const outcome = ({ results }) => ((results["core.link"] ?? results.link)?.result === "fail" ? "fails" : Object.values(results).some((r) => r.result === "fail") ? "limited" : "tested");

/** A program on a system and processor: the mark and the lines of its box. */
export function programCell(what, target, t) {
    const [os, arch] = target.split("/"), run = runOf(what, target), its = { what: t.whats[what] };
    const status = !built[what].includes(target) ? "none" : !run ? "expected" : outcome(run) === "tested" && run.emulated ? "emulated" : outcome(run);
    if (status === "none") return { status, lines: [[t.lines.means, fill(t.says.none, its)]] };
    const file = `platypus-${what}_${os}_${arch}`, says = status === "emulated" && run.environment === "vm" ? "machine" : status;
    return { status, lines: kept([
        [t.lines.means, fill(t.says[says], its)],
        [t.lines.processor, t.processors[arch]],
        ...(run ? told(run, t) : []),
        what === "agent" && [t.lines.limits, t.limits[os]],
        [t.lines.file, fill(files.has(file) ? t.says.file : t.says.noFile, { file, tag: release.tag })],
    ]) };
}

/** An agent of one version with a server of another. */
export function versionCell(agent, server, t) {
    const run = recorded.versions.find((v) => v.agent === agent && v.server === server);
    if (!run) return { status: "expected", lines: [[t.lines.means, t.says.pairNone]] };
    const status = outcome(run);
    return { status, lines: kept([[t.lines.means, t.says.pairs[status]], ...told(run, t), [t.lines.limits, t.limits[`${agent}/${server}`]]]) };
}
