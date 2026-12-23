// The first screen: a globe with example hosts, drawn by the web UI's own
// host map, and the terminal of the host in its middle. All text is in the
// page already; this only shows it bit by bit.
import { MapEngine } from "@/components/hostmap/engine";
import { globeScale, radians, type View } from "@/components/hostmap/projection";
import { must } from "./util";

const FLIGHT = 1500, KEY = 55, READ = 4200;

export function start(stage: HTMLElement) {
    const $ = (s: string) => [...stage.querySelectorAll<HTMLElement>(s)];
    const one = <T extends HTMLElement>(s: string, of: HTMLElement = stage) => must(of.querySelector<T>(s), s);
    const frame = one(".globe"), canvas = one<HTMLCanvasElement>("canvas"), button = one<HTMLButtonElement>(".pause");
    const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
    const scenes = $(".scene"), titles = $(".title"), hosts = $(".host");
    const hostOf = (i: number) => must(hosts.find((h) => h.dataset.host === scenes[i]?.dataset.host), `the host of scene ${i}`);
    const at = (h: HTMLElement) => [radians(Number(h.dataset.lon)), radians(Number(h.dataset.lat))] as const;

    let now = 0;
    const engine = new MapEngine(canvas, still, () => {});
    const view = (i: number): View => {
        const [lon, lat] = at(hostOf(i));
        return { lon, lat, scale: globeScale(engine.size), globe: 1 };
    };
    new ResizeObserver(([entry]) => {
        if (!entry || entry.contentRect.width === 0) return;
        const { width, height } = entry.contentRect;
        engine.resize({ width, height });
        engine.show(view(now));
        stage.dataset.ready = "";
    }).observe(frame);
    for (const h of hosts) engine.add({ at: at(h), element: h, label: one(".name", h), size: 14, hosts: 1 });
    if (still) return;

    const pick = (i: number) => {
        now = i;
        scenes.forEach((s, n) => s.classList.toggle("on", n === i));
        titles.forEach((t, n) => t.classList.toggle("on", n === i));
        hosts.forEach((h) => h.classList.toggle("picked", h === hostOf(i)));
    };
    // Each yield is a wait in milliseconds.
    function* play(): Generator<number, never> {
        yield READ;
        for (;;) {
            const next = (now + 1) % scenes.length;
            stage.classList.add("away");
            yield 300;
            const lines = [...(scenes[next]?.children ?? [])].filter((l) => l instanceof HTMLElement && l.offsetParent !== null);
            for (const l of lines) l.classList.add("later");
            pick(next);
            engine.flyTo(view(next), FLIGHT);
            yield FLIGHT + 100;
            stage.classList.remove("away");
            yield 450;
            for (const line of lines) {
                line.classList.remove("later");
                const typed = line.querySelector<HTMLElement>(".typed");
                if (!typed) continue;
                const text = typed.textContent;
                line.classList.add("typing");
                for (let n = 0; n <= text.length; n++) {
                    typed.textContent = text.slice(0, n);
                    yield n === 0 ? 350 : KEY;
                }
                yield 250;
                line.classList.remove("typing");
            }
            yield READ;
        }
    }

    const steps = play();
    let paused = false, seen = false, running = false, timer = 0;
    // It does not stop on the way to a host, where no terminal is open.
    const run = () => {
        if (running || stage.classList.contains("away")) timer = window.setTimeout(run, steps.next().value);
    };
    const update = () => {
        const was = running;
        running = seen && !paused && !document.hidden;
        stage.classList.toggle("stopped", !running);
        if (!running || was) return;
        clearTimeout(timer);
        timer = window.setTimeout(run, 400);
    };
    new IntersectionObserver(([e]) => { seen = e?.isIntersecting ?? false; update(); }, { threshold: 0.2 }).observe(stage);
    document.addEventListener("visibilitychange", update);
    button.hidden = false;
    button.addEventListener("click", () => {
        paused = !paused;
        button.textContent = (paused ? button.dataset.play : button.dataset.pause) ?? "";
        update();
    });
}
