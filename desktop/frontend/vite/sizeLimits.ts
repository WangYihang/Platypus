import { gzipSync } from "node:zlib";
import type { Plugin, Rollup } from "vite";

/** In kB as sent, compressed with gzip. */
export interface SizeLimits {
    /** What every page needs before it shows anything. */
    firstLoad: number;
    /** What a page, or a part of one that is loaded later, adds to that. */
    page: number;
    /** Those that may add more, by their file. */
    pages: Record<string, number>;
}

const LIMITS_FILE = "desktop/frontend/vite/sizeLimits.json";

/** Fails the build of the web UI when a page or the first load grew past
 *  its limit, which nobody would see otherwise. */
export function sizeLimits(limits: SizeLimits): Plugin {
    return {
        name: "size-limits",
        apply: "build",
        enforce: "post",
        generateBundle: {
            // After Vite wrote the names of all files into the entry.
            order: "post",
            handler(_, bundle) {
                const { firstLoad, problems } = checkSizes(bundle, limits);
                if (problems.length > 0) this.error(problems.join("\n\n"));
                this.info(`first load ${firstLoad.toFixed(1)} kB of ${limits.firstLoad} kB`);
            },
        },
    };
}

export function checkSizes(bundle: Rollup.OutputBundle, limits: SizeLimits) {
    const sizes = new Map<string, number>();
    const size = (file: string) => {
        const known = sizes.get(file);
        if (known !== undefined) return known;
        const out = bundle[file];
        const kB = out ? gzipSync(out.type === "chunk" ? out.code : out.source).length / 1000 : 0;
        sizes.set(file, kB);
        return kB;
    };
    const total = (files: Iterable<string>) => [...files].reduce((sum, f) => sum + size(f), 0);
    /** The files a chunk needs: itself, its styles, and those of its imports. */
    const needs = (file: string, files = new Set<string>()) => {
        const chunk = bundle[file];
        if (files.has(file) || chunk?.type !== "chunk") return files;
        files.add(file);
        for (const css of chunk.viteMetadata?.importedCss ?? []) files.add(css);
        for (const next of chunk.imports) needs(next, files);
        return files;
    };

    const problems: string[] = [];
    const check = (what: string, files: Iterable<string>, limit: number, name: string) => {
        const kB = total(files);
        if (kB <= limit) return;
        const largest = [...files].sort((a, b) => size(b) - size(a)).slice(0, 5);
        problems.push(
            [
                `${what} is ${kB.toFixed(1)} kB, over its limit of ${limit} kB (gzip). Its largest files:`,
                ...largest.map((f) => `  ${size(f).toFixed(1).padStart(6)} kB  ${f}`),
                "Load what is not needed at once with lazy(() => import(…)), or import less of a library.",
                `If it has to be this large, raise "${name}" in ${LIMITS_FILE} to about 5 % above its size and say why in the commit.`,
            ].join("\n"),
        );
    };

    const chunks = Object.values(bundle).filter((o) => o.type === "chunk");
    const first = new Set(chunks.filter((c) => c.isEntry).flatMap((c) => [...needs(c.fileName)]));
    check("The first load", first, limits.firstLoad, "firstLoad");
    const unknown = new Set(Object.keys(limits.pages));
    for (const c of chunks) {
        const page = c.facadeModuleId?.replaceAll("\\", "/").match(/\/(src\/.*)$/)?.[1];
        if (!c.isDynamicEntry || !page || c.facadeModuleId?.includes("node_modules")) continue;
        unknown.delete(page);
        const own = [...needs(c.fileName)].filter((f) => !first.has(f));
        check(page, own, limits.pages[page] ?? limits.page, page in limits.pages ? page : "page");
    }
    if (unknown.size > 0) problems.push(`No page loaded by itself has these files, listed in ${LIMITS_FILE}: ${[...unknown].join(", ")}`);
    return { firstLoad: total(first), problems };
}
