import { t } from "@/i18n";

// A line as the server and the agent write it (FixedCommand.Line in
// internal/pluginbundle/commands.go): name, user, time limit, command.
const LINE = /^([a-z0-9-]+), as (?:user ([^\s,]+)|the user of the agent), up to (\d+) s: (.*)$/s;
const WORD = String.raw`(?:'[^']*'|"[^"]*"|[^\s'"()]+)`;
// Other places of the program come right after it; anything later is an argument.
const PROGRAM = new RegExp(`^(${WORD})((?: \\(or ${WORD}\\))+)(?= |$)`);

/** pluginCommand is such a line in the language of the page; any other text stays as it is. */
export function pluginCommand(line: string): string {
    const [, name = "", user, seconds = "", rest = ""] = LINE.exec(line) ?? [];
    if (!name) return line;
    const command = rest.replace(PROGRAM, (_all, first: string, others: string) =>
        first + others.replace(new RegExp(` \\(or (${WORD})\\)`, "g"), (_other, program: string) => ` ${t("plugins:command.or", { program })}`),
    );
    return user ? t("plugins:command.user", { name, user, seconds, command }) : t("plugins:command.agent", { name, seconds, command });
}
