// The tables of systems, processors and versions on /platforms/. What there is
// a program for comes from .goreleaser.yaml and the build of the desktop app,
// what was tested from data/results.json. No list here is written by hand.
import { z } from "astro/zod";
import { short } from "../../scripts/plugins.ts";
import type { Line } from "./cells.ts";
import { type Run, readRelease, readYaml, targetsOf } from "./data.ts";
import { at, must, unique } from "./util.ts";
import { recorded } from "./matrix.ts";
import { type Words, fill } from "./words.ts";

type PageWords = Words<"compatibility">;
export type Program = keyof PageWords["whats"];
type Mark = keyof PageWords["marks"];
/** What the box says and which mark it is under. */
interface ProgramCell { status: Mark; lines: Line[] }

const release = readRelease();
const files = new Set(release.files.map((f) => f.name.replace(/\.exe$/, "")));

const builtFor = (id: string) => targetsOf(id).map((t) => t.replace("_", "/"));
// What the machines are that build the desktop app; each builds for itself.
const RUNNERS: Record<string, string> = { "ubuntu-latest": "linux/amd64", "windows-latest": "windows/amd64", "macos-latest": "darwin/arm64" };
const Workflow = z.object({ jobs: z.object({ build: z.object({ strategy: z.object({ matrix: z.object({ os: z.array(z.string()) }) }) }) }) });
const desktop = readYaml(Workflow, ".github/workflows/desktop.yaml").jobs.build.strategy.matrix.os.map((os) => {
    const target = RUNNERS[os];
    if (!target) throw new Error(`desktop.yaml builds on ${os}: say in src/lib/compatibility.ts what that is`);
    return target;
});

/** What each program is built for, as "linux/amd64". */
export const built: Record<Program, string[]> = { agent: builtFor("platypus-agent"), server: builtFor("platypus-server"), cli: builtFor("platypus-cli"), desktop };
const runOf = (what: Program, target: string) => (what === "agent" ? recorded.agents[target] : recorded.programs[`${what}/${target}`]);
/** The system and the processor of "linux/amd64". */
export const split = (target: string) => {
    const [os, arch] = target.split("/");
    return { os: must(os, `the system of ${target}`), arch: must(arch, `the processor of ${target}`) };
};
export const parts = { os: unique(built.agent.map((t) => split(t).os)), arch: unique(built.agent.map((t) => split(t).arch)), programs: unique([...built.server, ...built.cli, ...desktop]) };
/** The versions of the version table: the releases, newest first, after "main". */
export const versions = unique(recorded.versions.flatMap((v) => [v.agent, v.server])).sort((a, b) => Number(b === "main") - Number(a === "main") || b.localeCompare(a, "en", { numeric: true }));

const isPlugin = (key: string) => key.startsWith("com.platypus.");
const nameOf = (key: string, t: PageWords) => (isPlugin(key) ? short(key) : (at(t.checks, key.replace("core.", "")) ?? key));

// A line without a text is left out.
type Draft = [name: string, text: string | undefined];
const kept = (lines: Draft[]) => lines.flatMap(([name, text]): Line[] => (text ? [[name, text]] : []));

// What a run says: which checks passed, which did not, and what it cost.
function told(run: Run, t: PageWords): Draft[] {
    const all = Object.entries(run.results), core = all.filter(([k]) => !isPlugin(k)), plugins = all.filter(([k, r]) => isPlugin(k) && r.result !== "skip");
    const those = (list: typeof all, result: string) => list.filter(([, r]) => r.result === result);
    const names = (list: typeof all, result: string) => those(list, result).map(([k]) => nameOf(k, t)).join(t.comma);
    return [
        [t.lines.test, fill(t.says.on, { ...run, environment: t.environments[run.environment] })],
        [t.lines.did, names(core, "pass")],
        [t.lines.plugins, plugins.length ? fill(t.says.answered, { n: those(plugins, "pass").length, all: plugins.length }) : undefined],
        [t.lines.cost, run.collection && fill(run.emulated ? t.says.costEmulated : t.says.cost, { seconds: Math.round(run.collection.seconds), mb: run.collection.peak_mb })],
        [t.lines.failed, names(all, "fail")],
        [t.lines.skipped, names(all, "skip")],
    ];
}
// Without the link and its plugins an agent is of no use.
const outcome = ({ results }: Run) => ((results["core.link"] ?? results.link)?.result === "fail" ? "fails" : Object.values(results).some((r) => r.result === "fail") ? "limited" : "tested");

/** A program on a system and processor: the mark and the lines of its box. */
export function programCell(what: Program, target: string, t: PageWords): ProgramCell {
    const { os, arch } = split(target), run = runOf(what, target), its = { what: t.whats[what] };
    const status = !built[what].includes(target) ? "none" : !run ? "expected" : outcome(run) === "tested" && run.emulated ? "emulated" : outcome(run);
    if (status === "none") return { status, lines: [[t.lines.means, fill(t.says.none, its)]] };
    const file = `platypus-${what}_${os}_${arch}`, says = status === "emulated" && run?.environment === "vm" ? "machine" : status;
    return { status, lines: kept([
        [t.lines.means, fill(t.says[says], its)],
        [t.lines.processor, at(t.processors, arch)],
        ...(run ? told(run, t) : []),
        [t.lines.limits, what === "agent" ? at(t.limits, os) : undefined],
        [t.lines.file, fill(files.has(file) ? t.says.file : t.says.noFile, { file, tag: release.tag })],
    ]) };
}

/** An agent of one version with a server of another. */
export function versionCell(agent: string, server: string, t: PageWords): ProgramCell {
    const run = recorded.versions.find((v) => v.agent === agent && v.server === server);
    if (!run) return { status: "expected", lines: [[t.lines.means, t.says.pairNone]] };
    const status = outcome(run);
    return { status, lines: kept([[t.lines.means, t.says.pairs[status]], ...told(run, t), [t.lines.limits, at(t.limits, `${agent}/${server}`)]]) };
}
