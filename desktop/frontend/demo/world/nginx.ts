// The configuration of nginx on a host as `nginx -t` judges it: what is unknown, open or not there.

import type { Host } from "./host";
import { parentOf, textOf } from "./files";

export interface Directive {
    name: string;
    args: string[];
    block: Directive[];
    place: string;
}
/** What is wrong first, in the words of nginx, and in which line. */
export interface Problem {
    text: string;
    place?: string;
}
type Token = { text: string; line: number; quoted?: boolean };

export const NGINX = "/etc/nginx/nginx.conf";
const BLOCKS = new Set("events http server location upstream if map geo types limit_except stream mail split_clients".split(" "));
/** These take one argument, so that a forgotten ";" is seen in the next line. */
const SINGLE = new Set("client_max_body_size proxy_pass root alias ssl_certificate ssl_certificate_key include default_type sendfile keepalive_timeout pid worker_processes worker_connections proxy_read_timeout proxy_connect_timeout proxy_send_timeout proxy_http_version proxy_buffering gzip server_tokens charset tcp_nopush tcp_nodelay autoindex resolver_timeout ssl_session_timeout ssl_prefer_server_ciphers".split(" "));
const OTHERS = new Set("user load_module error_log access_log log_format listen server_name index try_files return rewrite set add_header expires allow deny auth_basic auth_basic_user_file proxy_set_header proxy_hide_header proxy_pass_header proxy_redirect proxy_cache proxy_cache_path proxy_cache_key proxy_cache_valid proxy_buffers proxy_buffer_size proxy_next_upstream proxy_ssl_verify proxy_ssl_server_name proxy_intercept_errors proxy_request_buffering proxy_cookie_path fastcgi_pass fastcgi_param fastcgi_index uwsgi_pass grpc_pass gzip_types gzip_vary gzip_min_length gzip_comp_level gzip_proxied ssl_protocols ssl_ciphers ssl_session_cache ssl_session_tickets ssl_dhparam ssl_stapling ssl_stapling_verify ssl_trusted_certificate ssl_client_certificate ssl_verify_client http2 http3 limit_req limit_req_zone limit_conn limit_conn_zone limit_rate error_page internal client_body_timeout client_header_timeout client_body_buffer_size client_header_buffer_size large_client_header_buffers send_timeout keepalive_requests keepalive resolver real_ip_header set_real_ip_from real_ip_recursive least_conn ip_hash hash zone default hostnames multi_accept use worker_rlimit_nofile types_hash_max_size server_names_hash_bucket_size server_names_hash_max_size stub_status satisfy auth_request auth_request_set mirror sub_filter sub_filter_once etag if_modified_since open_file_cache merge_slashes absolute_redirect port_in_redirect server_name_in_redirect break daemon master_process env".split(" "));
/** Their lines are values and no directives. */
const LISTS = new Set(["map", "geo", "types", "split_clients"]);

function tokens(text: string): Token[] {
    const found: Token[] = [];
    let line = 1;
    for (const [word] of text.matchAll(/#[^\n]*|"(?:\\[\s\S]|[^"\\])*"|'(?:\\[\s\S]|[^'\\])*'|[{};]|(?:\$\{[^}]*\}|\\[\s\S]|[^\s{};])+|\s+/g)) {
        if (!/^[#\s]/.test(word)) found.push(/^["']/.test(word) ? { text: word.slice(1, -1), line, quoted: true } : { text: word, line });
        line += word.split("\n").length - 1;
    }
    return found;
}

/** The files of a pattern: only its last part may have a star, as in all that the demo has. */
function filesOf(h: Host, path: string): string[] {
    if (!path.includes("*")) return [path];
    const dir = h.files.find(parentOf(path));
    const pattern = new RegExp(`^${path.split("/").pop()!.replace(/[.+^${}()|[\]\\]/g, "\\$&").replaceAll("*", ".*")}$`);
    return dir?.kind === "dir" ? [...dir.entries.keys()].filter((n) => pattern.test(n) && !n.startsWith(".")).sort().map((n) => `${parentOf(path)}/${n}`) : [];
}

export const absolute = (path: string) => (path.startsWith("/") ? path : `${parentOf(NGINX)}/${path}`);

/** What nginx has against a directive that ends with ";" or opens a block. */
function mistake({ name, args }: Pick<Directive, "name" | "args">, opens: boolean): string | undefined {
    if (!BLOCKS.has(name) && !SINGLE.has(name) && !OTHERS.has(name)) return `unknown directive "${name}"`;
    if (opens && !BLOCKS.has(name)) return `directive "${name}" is not terminated by ";"`;
    // "server" is also a line of an upstream.
    if (!opens && BLOCKS.has(name) && name !== "server") return `directive "${name}" has no opening "{"`;
    if (SINGLE.has(name) ? args.length !== 1 : name === "listen" && args.length === 0) return `invalid number of arguments in "${name}" directive`;
    if (name === "client_max_body_size" && !/^\d+[kmg]?$/i.test(args[0]!)) return '"client_max_body_size" directive invalid value';
    if (name === "listen" && Number(/(?:^|:)(\d+)$/.exec(args[0]!)?.[1]) > 65_535) return `invalid port in "${args[0]}" of the "listen" directive`;
}

/** Reads on after a mistake as the plugin does, which still names the sites. */
class Reader {
    problem?: Problem;

    constructor(private readonly host: Host) {}

    wrong(text: string | undefined, place?: string) {
        if (text) this.problem ??= { text, place };
    }

    read(path: string, depth = 0): Directive[] {
        const node = this.host.files.find(path);
        if (node?.kind !== "file" || depth > 10) {
            this.wrong(`open() "${path}" failed (2: No such file or directory)`);
            return [];
        }
        const text = textOf(node);
        const all = tokens(text);
        const found: Directive[] = [];
        while (all.length > 0) found.push(...this.block(all, path, depth, true, false));
        if (this.open) this.wrong(this.open, `${path}:${text.split("\n").length}`);
        return found;
    }

    /** Why the end of a file came too early. */
    private open = "";

    private block(all: Token[], path: string, depth: number, outer: boolean, list: boolean): Directive[] {
        const out: Directive[] = [];
        let words: string[] = [];
        for (let token = all.shift(); token; token = all.shift()) {
            const at = `${path}:${token.line}`;
            if (token.quoted || !/^[{};]$/.test(token.text)) {
                words.push(token.text);
                continue;
            }
            if (token.text === "}") {
                if (outer || words.length > 0) this.wrong('unexpected "}"', at);
                return out;
            }
            const [name, ...args] = words;
            words = [];
            if (name === undefined) {
                this.wrong(`unexpected "${token.text}"`, at);
                continue;
            }
            const directive: Directive = { name, args, block: [], place: at };
            const opens = token.text === "{";
            if (!list) this.wrong(mistake(directive, opens), at);
            if (opens) directive.block = this.block(all, path, depth, false, LISTS.has(name));
            if (name === "include" && !list) out.push(...filesOf(this.host, absolute(args[0] ?? "")).flatMap((f) => this.read(f, depth + 1)));
            else out.push(directive);
        }
        this.open ||= words.length > 0 ? 'unexpected end of file, expecting ";" or "}"' : outer ? "" : 'unexpected end of file, expecting "}"';
        return out;
    }
}

/** What is in the block http, and the first mistake. */
export function nginxOf(h: Host): { http: Directive[]; problem?: Problem } {
    const reader = new Reader(h);
    const http = reader.read(NGINX).filter((d) => d.name === "http").flatMap((d) => d.block);
    const files = http.flatMap((d) => [d, ...d.block]).filter((d) => /^ssl_certificate(_key)?$/.test(d.name)).map((d) => absolute(d.args[0] ?? ""));
    const missing = files.find((f) => !h.files.find(f));
    if (missing) reader.wrong(`cannot load certificate "${missing}": BIO_new_file() failed (SSL: error:80000002:system library::No such file or directory:calling fopen(${missing}, r) error:10000080:BIO routines::no such file)`);
    const has = (block: Directive[], name: string) => block.some((d) => d.name === name);
    // As when the ";" before it is forgotten, which makes it a name of the server.
    const bare = http.find((d) => d.name === "server" && d.block.some((l) => l.name === "listen" && l.args.includes("ssl")) && !has(d.block, "ssl_certificate") && !has(http, "ssl_certificate"));
    reader.wrong(bare && 'no "ssl_certificate" is defined for the "listen ... ssl" directive', bare?.place);
    return { http, problem: reader.problem };
}

export const complaint = ({ text, place }: Problem) => `nginx: [emerg] ${text}${place ? ` in ${place}` : ""}\n`;
