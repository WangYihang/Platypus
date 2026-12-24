/** Finds C0, DEL and C1. */
export function hasControlChar(s: string): boolean {
    for (let i = 0; i < s.length; i++) {
        const c = s.charCodeAt(i);
        if (c < 0x20 || (c >= 0x7f && c <= 0x9f)) return true;
    }
    return false;
}

/** s between quotes, for a POSIX shell. */
export const shellQuoted = (s: string) => `'${s.replace(/'/g, "'\\''")}'`;

/** text, a command, with value as one word of the shell in each place. Without
 *  a value that can be typed, the place stays. The plugins do the same with
 *  plugins/shared/shell. */
export function withWord(text: string, place: string, value = ""): string {
    if (!value || hasControlChar(value)) return text;
    const word = shellWord(value);
    return text.replaceAll(place, () => word);
}

const shellWord = (s: string) => (/^[\w/.+:@-]+$/.test(s) ? s : shellQuoted(s));

/** A program and its arguments as a line for a POSIX shell. Without any the
 *  program may itself be a line, which stays as it is. */
export const shellLine = (program: string, args: string[]) =>
    args.length ? [program, ...args].map(shellWord).join(" ") : program;
