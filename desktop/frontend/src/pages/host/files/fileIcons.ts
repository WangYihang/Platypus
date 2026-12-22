import {
    File,
    FileArchive,
    FileAudio,
    FileCode,
    FileImage,
    FileJson,
    FileSpreadsheet,
    FileSymlink,
    FileText,
    FileType,
    FileVideo,
    Folder,
    Terminal,
} from "lucide-react";
import type { ComponentType } from "react";

import type { FileEntryDTO } from "../../../platform/App.web";

// pickFileIcon picks the lucide icon + tint that best represents an
// entry. Folders, symlinks, and the generic "regular file" fallback
// stay aligned with the previous hard-coded triple — anything that
// matched a known extension before still does — but specific
// extensions now route to a tighter icon (PDF, DOCX, archive, code,
// image, …) so a typical directory becomes scannable at a glance.
//
// We accept an extension-keyed table rather than a MIME-keyed one
// because:
//   · the v2 wire shape includes MIME, but the desktop FileEntryDTO
//     does not always populate it for very old agents — extension is
//     the only universally available signal;
//   · the user's request specifically called out filename suffixes
//     (PDF / DOC), so an explicit ext map is the simplest to extend.

export interface FileIconSpec {
    Icon: ComponentType<{ className?: string }>;
    color: string;
}

const DIR_SPEC: FileIconSpec = { Icon: Folder, color: "text-hue-yellow" };
const SYMLINK_SPEC: FileIconSpec = { Icon: FileSymlink, color: "text-hue-cyan" };
const DEFAULT_FILE: FileIconSpec = { Icon: File, color: "text-muted-foreground" };

const ARCHIVE: FileIconSpec = { Icon: FileArchive, color: "text-hue-yellow" };
const IMAGE: FileIconSpec = { Icon: FileImage, color: "text-hue-violet" };
const VIDEO: FileIconSpec = { Icon: FileVideo, color: "text-hue-pink" };
const AUDIO: FileIconSpec = { Icon: FileAudio, color: "text-hue-pink" };
const SHELL: FileIconSpec = { Icon: Terminal, color: "text-hue-green" };

const ICON_BY_EXT: Record<string, FileIconSpec> = {
    // Documents
    pdf: { Icon: FileText, color: "text-hue-red" },
    doc: { Icon: FileText, color: "text-hue-blue" },
    docx: { Icon: FileText, color: "text-hue-blue" },
    rtf: { Icon: FileText, color: "text-hue-blue" },
    odt: { Icon: FileText, color: "text-hue-blue" },
    pages: { Icon: FileText, color: "text-hue-blue" },
    epub: { Icon: FileText, color: "text-hue-green" },
    mobi: { Icon: FileText, color: "text-hue-green" },

    // Spreadsheets
    xls: { Icon: FileSpreadsheet, color: "text-hue-green" },
    xlsx: { Icon: FileSpreadsheet, color: "text-hue-green" },
    ods: { Icon: FileSpreadsheet, color: "text-hue-green" },
    csv: { Icon: FileSpreadsheet, color: "text-hue-green" },
    tsv: { Icon: FileSpreadsheet, color: "text-hue-green" },
    numbers: { Icon: FileSpreadsheet, color: "text-hue-green" },

    // Slides
    ppt: { Icon: FileType, color: "text-hue-orange" },
    pptx: { Icon: FileType, color: "text-hue-orange" },
    odp: { Icon: FileType, color: "text-hue-orange" },
    key: { Icon: FileType, color: "text-hue-orange" },

    // Plain text / docs
    md: { Icon: FileText, color: "text-hue-cyan" },
    markdown: { Icon: FileText, color: "text-hue-cyan" },
    txt: { Icon: FileText, color: "text-muted-foreground" },
    log: { Icon: FileText, color: "text-muted-foreground" },
    rst: { Icon: FileText, color: "text-muted-foreground" },

    // Code — JS / TS family
    js: { Icon: FileCode, color: "text-hue-yellow" },
    mjs: { Icon: FileCode, color: "text-hue-yellow" },
    cjs: { Icon: FileCode, color: "text-hue-yellow" },
    jsx: { Icon: FileCode, color: "text-hue-cyan" },
    ts: { Icon: FileCode, color: "text-hue-blue" },
    tsx: { Icon: FileCode, color: "text-hue-cyan" },

    // Code — other languages
    py: { Icon: FileCode, color: "text-hue-blue" },
    rb: { Icon: FileCode, color: "text-hue-red" },
    go: { Icon: FileCode, color: "text-hue-cyan" },
    rs: { Icon: FileCode, color: "text-hue-orange" },
    c: { Icon: FileCode, color: "text-hue-blue" },
    h: { Icon: FileCode, color: "text-hue-blue" },
    cc: { Icon: FileCode, color: "text-hue-blue" },
    cpp: { Icon: FileCode, color: "text-hue-blue" },
    hpp: { Icon: FileCode, color: "text-hue-blue" },
    hh: { Icon: FileCode, color: "text-hue-blue" },
    java: { Icon: FileCode, color: "text-hue-orange" },
    kt: { Icon: FileCode, color: "text-hue-violet" },
    swift: { Icon: FileCode, color: "text-hue-orange" },
    php: { Icon: FileCode, color: "text-hue-indigo" },
    cs: { Icon: FileCode, color: "text-hue-violet" },
    lua: { Icon: FileCode, color: "text-hue-blue" },
    pl: { Icon: FileCode, color: "text-hue-violet" },
    r: { Icon: FileCode, color: "text-hue-blue" },
    scala: { Icon: FileCode, color: "text-hue-red" },
    dart: { Icon: FileCode, color: "text-hue-cyan" },
    ex: { Icon: FileCode, color: "text-hue-violet" },
    exs: { Icon: FileCode, color: "text-hue-violet" },
    erl: { Icon: FileCode, color: "text-hue-red" },
    hs: { Icon: FileCode, color: "text-hue-violet" },
    clj: { Icon: FileCode, color: "text-hue-green" },
    nim: { Icon: FileCode, color: "text-hue-yellow" },
    zig: { Icon: FileCode, color: "text-hue-yellow" },

    // Shell / scripts
    sh: SHELL,
    bash: SHELL,
    zsh: SHELL,
    fish: SHELL,
    ksh: SHELL,
    ps1: { Icon: Terminal, color: "text-hue-blue" },
    bat: SHELL,
    cmd: SHELL,

    // Web
    html: { Icon: FileCode, color: "text-hue-orange" },
    htm: { Icon: FileCode, color: "text-hue-orange" },
    css: { Icon: FileCode, color: "text-hue-blue" },
    scss: { Icon: FileCode, color: "text-hue-pink" },
    sass: { Icon: FileCode, color: "text-hue-pink" },
    less: { Icon: FileCode, color: "text-hue-blue" },
    vue: { Icon: FileCode, color: "text-hue-green" },
    svelte: { Icon: FileCode, color: "text-hue-orange" },

    // Data / config
    json: { Icon: FileJson, color: "text-hue-yellow" },
    json5: { Icon: FileJson, color: "text-hue-yellow" },
    jsonc: { Icon: FileJson, color: "text-hue-yellow" },
    yaml: { Icon: FileCode, color: "text-hue-red" },
    yml: { Icon: FileCode, color: "text-hue-red" },
    toml: { Icon: FileCode, color: "text-hue-yellow" },
    ini: { Icon: FileCode, color: "text-muted-foreground" },
    conf: { Icon: FileCode, color: "text-muted-foreground" },
    cfg: { Icon: FileCode, color: "text-muted-foreground" },
    env: { Icon: FileCode, color: "text-hue-green" },
    xml: { Icon: FileCode, color: "text-hue-orange" },
    sql: { Icon: FileCode, color: "text-hue-violet" },
    proto: { Icon: FileCode, color: "text-hue-blue" },
    graphql: { Icon: FileCode, color: "text-hue-pink" },
    gql: { Icon: FileCode, color: "text-hue-pink" },

    // Archives
    zip: ARCHIVE,
    tar: ARCHIVE,
    gz: ARCHIVE,
    tgz: ARCHIVE,
    bz2: ARCHIVE,
    xz: ARCHIVE,
    "7z": ARCHIVE,
    rar: ARCHIVE,
    iso: ARCHIVE,
    dmg: ARCHIVE,
    "tar.gz": ARCHIVE,
    "tar.bz2": ARCHIVE,
    "tar.xz": ARCHIVE,

    // Images
    png: IMAGE,
    jpg: IMAGE,
    jpeg: IMAGE,
    gif: IMAGE,
    webp: IMAGE,
    svg: IMAGE,
    bmp: IMAGE,
    ico: IMAGE,
    tif: IMAGE,
    tiff: IMAGE,
    avif: IMAGE,
    heic: IMAGE,
    psd: IMAGE,
    ai: IMAGE,
    sketch: IMAGE,

    // Video
    mp4: VIDEO,
    m4v: VIDEO,
    mov: VIDEO,
    webm: VIDEO,
    mkv: VIDEO,
    avi: VIDEO,
    flv: VIDEO,
    wmv: VIDEO,
    mpg: VIDEO,
    mpeg: VIDEO,

    // Audio
    mp3: AUDIO,
    wav: AUDIO,
    ogg: AUDIO,
    oga: AUDIO,
    flac: AUDIO,
    m4a: AUDIO,
    aac: AUDIO,
    opus: AUDIO,
    wma: AUDIO,

    // Binary / executable
    exe: { Icon: FileCode, color: "text-text-muted" },
    dll: { Icon: FileCode, color: "text-text-muted" },
    so: { Icon: FileCode, color: "text-text-muted" },
    dylib: { Icon: FileCode, color: "text-text-muted" },
    deb: ARCHIVE,
    rpm: ARCHIVE,
    apk: ARCHIVE,
};

// Compound suffixes need a longest-match probe so ".tar.gz" doesn't
// degrade to plain ".gz". Order matters; check the longer suffix first.
const COMPOUND_EXTS = ["tar.gz", "tar.bz2", "tar.xz"];

export function extKeyOf(name: string): string {
    const lower = name.toLowerCase();
    for (const compound of COMPOUND_EXTS) {
        if (lower.endsWith("." + compound)) return compound;
    }
    const i = lower.lastIndexOf(".");
    // Skip dotfiles (".bashrc" → ext "") and trailing-dot names.
    if (i <= 0 || i === lower.length - 1) return "";
    return lower.slice(i + 1);
}

export function pickFileIcon(entry: FileEntryDTO): FileIconSpec {
    if (entry.isDir) return DIR_SPEC;
    if (entry.isSymlink) return SYMLINK_SPEC;
    const ext = extKeyOf(entry.name);
    return ICON_BY_EXT[ext] ?? DEFAULT_FILE;
}

// isHiddenEntry treats Unix-style dotfiles as hidden. The file
// browser uses this to (a) dim the row/tile and (b) honour the
// "show hidden" toggle in the toolbar.
export function isHiddenEntry(entry: FileEntryDTO): boolean {
    return entry.name.startsWith(".");
}
