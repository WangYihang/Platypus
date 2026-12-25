// The part of the language of a shell that people type at a prompt: quotes, variables,
// patterns, pipes, redirections and lists. No loops, functions or substitution.

export interface Part {
    text: string;
    quote: "" | "'" | '"';
}
export type Word = Part[];

export interface Redirect {
    from: 0 | 1 | 2;
    append: boolean;
    /** Where to, or the other stream. */
    to: Word | 1 | 2;
}

export interface Simple {
    words: Word[];
    redirects: Redirect[];
}

export interface Pipeline {
    commands: Simple[];
    /** How it hangs on the one before. */
    after: ";" | "&&" | "||";
}

export class SyntaxFault extends Error {}

type Token = Word | { operator: string };

const OPERATOR = /^(?:[012]?>&[12]|&>|[012]?>>|[012]?>|0?<|&&|\|\||[|;&\n])/;
const isWord = (t: Token | undefined): t is Word => Array.isArray(t);

/** One part of a word from the start of text, and what is left. */
function part(text: string): [Part, string] {
    const quote = text[0];
    if (quote === "'") {
        const end = text.indexOf("'", 1);
        if (end < 0) throw new SyntaxFault("unexpected end of line while looking for matching `''");
        return [{ text: text.slice(1, end), quote }, text.slice(end + 1)];
    }
    if (quote === '"') {
        const inside = /^"((?:[^"\\]|\\[^])*)"/.exec(text);
        if (!inside) throw new SyntaxFault("unexpected end of line while looking for matching `\"'");
        return [{ text: inside[1]!.replace(/\\(["\\`])/g, "$1"), quote }, text.slice(inside[0].length)];
    }
    if (quote === "\\") return [{ text: text[1] ?? "", quote: "'" }, text.slice(2)];
    const plain = /^[^\s'"\\|;&<>]+/.exec(text)![0];
    if (/`|\$\(/.test(plain)) throw new SyntaxFault("command substitution is not part of the demo");
    return [{ text: plain, quote: "" }, text.slice(plain.length)];
}

function tokens(line: string): Token[] {
    const all: Token[] = [];
    let rest = line.trimStart();
    while (rest) {
        const operator = OPERATOR.exec(rest)?.[0];
        if (operator) {
            all.push({ operator });
            rest = rest.slice(operator.length);
        } else if (rest.startsWith("#")) {
            rest = rest.replace(/^[^\n]*/, "");
        } else {
            const word: Word = [];
            while (rest && !/^[\s|;&<>]/.test(rest)) {
                const [next, left] = part(rest);
                word.push(next);
                rest = left;
            }
            all.push(word);
        }
        rest = rest.replace(/^[^\S\n]+/, "");
    }
    return all;
}

function redirect(operator: string, target: Token | undefined): Redirect[] {
    const from = (/^\d/.test(operator) ? Number(operator[0]) : operator.includes("<") ? 0 : 1) as Redirect["from"];
    const stream = /&([12])$/.exec(operator);
    if (stream) return [{ from, append: true, to: Number(stream[1]) as 1 | 2 }];
    if (!isWord(target)) throw new SyntaxFault(`syntax error near unexpected token \`${target?.operator.trim() || "newline"}'`);
    const to: Redirect = { from, append: operator.endsWith(">>"), to: target };
    return operator === "&>" ? [to, { from: 2, append: true, to: 1 }] : [to];
}

const JOINS = new Set(["&&", "||", ";", "\n"]);

export function parse(line: string): Pipeline[] {
    const pipelines: Pipeline[] = [];
    let command: Simple = { words: [], redirects: [] };
    let commands = [command];
    let after: Pipeline["after"] = ";";
    const isEmpty = (c: Simple) => c.words.length + c.redirects.length === 0;
    const all = tokens(line);

    const close = (operator: string) => {
        if (isEmpty(command)) {
            const harmless = commands.length === 1 && (operator === "\n" || (operator === "" && after === ";"));
            if (!harmless) throw new SyntaxFault(`syntax error near unexpected token \`${operator.trim() || "newline"}'`);
            return;
        }
        pipelines.push({ commands, after });
    };
    const next = () => {
        command = { words: [], redirects: [] };
    };

    for (let i = 0; i < all.length; i++) {
        const token = all[i]!;
        if (isWord(token)) {
            command.words.push(token);
        } else if (token.operator === "|") {
            if (isEmpty(command)) throw new SyntaxFault("syntax error near unexpected token `|'");
            next();
            commands.push(command);
        } else if (JOINS.has(token.operator)) {
            close(token.operator);
            next();
            commands = [command];
            after = token.operator === "\n" ? ";" : (token.operator as Pipeline["after"]);
        } else if (token.operator === "&") {
            throw new SyntaxFault("jobs in the background are not part of the demo");
        } else {
            command.redirects.push(...redirect(token.operator, all[i + 1]));
            if (!token.operator.includes(">&")) i++;
        }
    }
    close("");
    return pipelines;
}
