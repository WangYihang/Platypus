// Names for the design tokens of style.css in inline styles; in new code prefer Tailwind
// utilities. They are CSS variables, not values: a canvas needs lib/cssValue.ts, and a tint
// is a -soft token or color-mix(), never a suffix.

export const palette = {
    // Surfaces, darkest first. Borders carry the structure, not shadows.
    rail: "var(--color-rail)",
    main: "var(--color-main)",
    surface: "var(--color-surface)",
    surfaceHover: "var(--color-surface-hover)",
    border: "var(--color-border)",
    borderStrong: "var(--color-border-strong)",
    overlay: "var(--color-overlay)",

    textPrimary: "var(--color-text-primary)",
    textSecondary: "var(--color-text-secondary)",
    textMuted: "var(--color-text-muted)",

    // Primary fill: near-white with dark text.
    accent: "var(--color-brand)",
    accentFg: "var(--color-brand-fg)",

    // Status: green healthy / online, amber warning, red failure or
    // destructive, blue link / focus / information. Offline is textMuted.
    // Plain for text, icons and lines; Solid for a fill under onSolid
    // text; Soft for a tint under text of the plain colour.
    success: "var(--color-success)",
    successSoft: "var(--color-success-soft)",
    warning: "var(--color-warning)",
    warningSoft: "var(--color-warning-soft)",
    danger: "var(--color-danger)",
    dangerSolid: "var(--color-danger-solid)",
    dangerSoft: "var(--color-danger-soft)",
    info: "var(--color-info)",
    infoSoft: "var(--color-info-soft)",
    onSolid: "var(--color-on-solid)",

    // The series of a chart, in this order: neighbours stay apart for the
    // colour-blind too.
    chart: [
        "var(--color-chart-1)",
        "var(--color-chart-2)",
        "var(--color-chart-3)",
        "var(--color-chart-4)",
    ],

    // How long a line of the topology takes: see topology/latency.ts.
    latency: ["var(--color-latency-1)", "var(--color-latency-2)", "var(--color-latency-3)", "var(--color-latency-4)"],

    // Tell servers apart (lib/servers.ts); accentFg goes on top.
    avatarBgs: [
        "var(--color-hue-blue)",
        "var(--color-hue-violet)",
        "var(--color-hue-pink)",
        "var(--color-hue-red)",
        "var(--color-hue-orange)",
        "var(--color-hue-yellow)",
        "var(--color-hue-green)",
        "var(--color-hue-teal)",
        "var(--color-hue-cyan)",
        "var(--color-hue-indigo)",
    ],
} as const;

export type Tone = "neutral" | "success" | "warning" | "danger" | "critical" | "info";

// tones is text (or an icon) on its own tint: badges, chips, severity.
export const tones: Record<Tone, { fg: string; bg: string }> = {
    neutral: { fg: palette.textSecondary, bg: palette.surfaceHover },
    success: { fg: palette.success, bg: palette.successSoft },
    warning: { fg: palette.warning, bg: palette.warningSoft },
    danger: { fg: palette.danger, bg: palette.dangerSoft },
    // One step above danger: critical findings.
    critical: { fg: palette.onSolid, bg: palette.dangerSolid },
    info: { fg: palette.info, bg: palette.infoSoft },
};

/** The colour of a tone where it is a dot or an icon of its own. */
export const markColor = (tone: Tone) => (tone === "critical" ? palette.dangerSolid : tones[tone].fg);

export const radius = {
    sm: "var(--radius-sm)",
    md: "var(--radius-md)",
    lg: "var(--radius-lg)",
    pill: "var(--radius-pill)",
} as const;

// Steps of --spacing, the unit Tailwind's p-2, gap-4, … count in.
const step = <N extends number>(n: N) => `calc(var(--spacing) * ${n})` as const;
export const space = {
    1: step(1),
    2: step(2),
    3: step(3),
    4: step(4),
    5: step(5),
    6: step(6),
    8: step(8),
} as const;

// mono is for machine values only: IPs, IDs, hashes, paths, commands,
// versions, logs, code and the terminal. Text is sans without asking.
export const font = {
    sans: "var(--font-sans)",
    mono: "var(--font-mono)",
    size: {
        xs: "var(--text-xs)",
        sm: "var(--text-sm)",
        base: "var(--text-base)",
        lg: "var(--text-lg)",
        xl: "var(--text-xl)",
    },
} as const;
