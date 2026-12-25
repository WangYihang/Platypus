//! Nginx. Its own test of a configuration creates what is missing, so it is
//! only run when nothing is: see `would_change`.

use crate::logs::{Format, Log, COMBINED};
use crate::nginx_conf::{absolute, all, Directive, Reader};
use crate::summary::{when_running, words, Found, Server, Site};
use collector::host::{ExecOutput, Host, HostError};
use collector::sockets;
use collector::text::clean;
use report::{not_run, note, processes, FixedCommands, Note};
use std::collections::{BTreeMap, BTreeSet};

const MAX_LOGS: usize = 50;

pub fn find(host: &dyn Host, commands: &dyn FixedCommands) -> Option<Found> {
    let mut found = Found::default();
    found.server.server = "nginx";
    let processes = processes(host);
    found.server.running = processes.runs(&["nginx"]);
    let about = match commands.command("nginx-version") {
        Err(HostError::NotFound) => return None,
        // Without it nobody knows where the configuration is.
        Err(e) => {
            found.server.configuration = "not_tested";
            found.server.level = "warning";
            found.notes.push(note("nginx", not_run(&e)));
            return Some(found);
        }
        Ok(out) => out.stderr,
    };
    let built = Built { about: &about };
    let conf = built.path("conf-path", "conf/nginx.conf");
    let dir = conf.rsplit_once('/').map_or("", |(dir, _)| dir).to_string();
    let mut reader = Reader {
        host,
        dir,
        files: 0,
        paths: BTreeSet::new(),
        notes: Vec::new(),
    };
    let tree = reader.read(&conf, 0);
    let dir = std::mem::take(&mut reader.dir);
    let files = std::mem::take(&mut reader.paths);
    found.notes.append(&mut reader.notes);

    let http: Vec<&Directive> = tree
        .iter()
        .filter(|d| d.name == "http")
        .flat_map(|d| all(&d.block))
        .collect();
    for server in http.iter().filter(|d| d.name == "server") {
        found.sites.push(site(server));
    }
    certificates(&http, &dir, &mut found.certificates);
    found.logs = logs(&http, &built);

    found.server.version = version(&about);
    let obstacle = match found.server.running {
        Some(true) => not_of_root(host, &files).or_else(|| would_change(host, &all(&tree), &built)),
        Some(false) => Some(note("nginx -t", "test_needs_nginx_running")),
        None => processes.hidden.map(|why| note("nginx", why)),
    };
    match obstacle {
        Some(why) => {
            found.server.configuration = "not_tested";
            found.server.level = when_running(found.server.running);
            found.notes.push(why);
        }
        None => match commands.command("nginx-test") {
            Ok(out) => found.notes.extend(judge(&out, &mut found.server)),
            Err(e) => {
                found.server.configuration = "not_tested";
                found.notes.push(note("nginx -t", not_run(&e)));
            }
        },
    }
    Some(found)
}

/// What nginx was built with: `--name=value` in the answer to -V.
struct Built<'a> {
    about: &'a str,
}

impl Built<'_> {
    fn get(&self, name: &str) -> Option<&str> {
        self.about
            .split_whitespace()
            .find_map(|w| w.strip_prefix("--")?.strip_prefix(name)?.strip_prefix('='))
    }

    /// path is relative to the prefix, as all paths of nginx but those of
    /// included files and certificates.
    fn path(&self, name: &str, otherwise: &str) -> String {
        self.absolute(self.get(name).unwrap_or(otherwise))
    }

    fn absolute(&self, path: &str) -> String {
        absolute(self.get("prefix").unwrap_or("/usr/local/nginx"), path)
    }
}

fn version(about: &str) -> String {
    let version = about.split_once("nginx/").map_or("", |(_, v)| v);
    clean(version.split_whitespace().next().unwrap_or(""), 32)
}

fn site(server: &Directive) -> Site {
    let of = |name: &'static str| server.block.iter().filter(move |d| d.name == name);
    let names = words(of("server_name").flat_map(|d| &d.args).map(String::as_str));
    let mut addresses: Vec<String> = Vec::new();
    for listen in of("listen") {
        let tls = if listen.args.iter().any(|a| a == "ssl") {
            " (TLS)"
        } else {
            ""
        };
        addresses.push(format!("{}{tls}", clean(listen.first(), 100)));
    }
    if addresses.is_empty() {
        addresses.push("80".into());
    }
    Site {
        server: "nginx",
        names,
        addresses,
    }
}

/// certificates finds each file, with the names of the servers that use it.
/// Relative ones belong to the directory of the configuration.
fn certificates(http: &[&Directive], dir: &str, out: &mut BTreeMap<String, Vec<String>>) {
    let mut add = |d: &Directive, names: Vec<String>| {
        let file = d.first();
        // A variable is only known with a request, and the others are no file.
        if d.name == "ssl_certificate" && !file.contains('$') && !file.starts_with("engine:") {
            out.entry(absolute(dir, file)).or_default().extend(names);
        }
    };
    for d in http {
        add(d, Vec::new());
        if d.name == "server" {
            d.block.iter().for_each(|inner| add(inner, site(d).names));
        }
    }
    out.values_mut().for_each(|names| {
        let unique: BTreeSet<String> = names.drain(..).filter(|n| n != "_").collect();
        names.extend(unique);
    });
}

fn logs(http: &[&Directive], built: &Built) -> Vec<Log> {
    let formats: BTreeMap<&str, String> = http
        .iter()
        .filter(|d| d.name == "log_format")
        .map(|d| {
            (
                d.first(),
                d.args
                    .iter()
                    .skip(1)
                    .filter(|a| !a.starts_with("escape="))
                    .cloned()
                    .collect(),
            )
        })
        .collect();
    let mut out: Vec<Log> = Vec::new();
    for d in http.iter().filter(|d| d.name == "access_log") {
        let Some(path) = file_of(d) else { continue };
        let name = d
            .args
            .get(1)
            .filter(|a| !a.contains('='))
            .map_or("combined", String::as_str);
        let format = formats.get(name).map_or(COMBINED, String::as_str);
        let log = Log {
            path: built.absolute(path),
            format: Format::Nginx(format.into()),
        };
        if !out.iter().any(|l| l.path == log.path) && out.len() < MAX_LOGS {
            out.push(log);
        }
    }
    if !http.iter().any(|d| d.name == "access_log") {
        let path = built.path("http-log-path", "logs/access.log");
        out.push(Log {
            path,
            format: Format::Nginx(COMBINED.into()),
        });
    }
    out
}

/// file_of is the file a log directive names, if it is one and always the same.
fn file_of(d: &Directive) -> Option<&str> {
    let path = d.first();
    let other = ["off", "stderr", ""].contains(&path) || path.contains('$');
    let other = other
        || path.starts_with("syslog:")
        || path.starts_with("memory:")
        || path.starts_with("/dev/");
    (!other).then_some(path)
}

/// not_of_root finds a file of the configuration that others than root may
/// change. The agent is root, and the test loads the modules it names, so it
/// would run their code. Its directory counts too: a new file is included.
fn not_of_root(host: &dyn Host, files: &BTreeSet<String>) -> Option<Note> {
    let dirs = files.iter().filter_map(|f| Some(f.rsplit_once('/')?.0));
    let paths: BTreeSet<&str> = files.iter().map(String::as_str).chain(dirs).collect();
    let safe = |p: &&str| matches!(host.stat(p), Ok(s) if s.uid == Some(0) && s.mode & 0o022 == 0);
    let path = paths.into_iter().find(|p| !safe(p))?;
    Some(note(path, "test_not_of_root"))
}

/// would_change says what `nginx -t` would create or open now: files of logs,
/// directories of temporary files and caches, the pid file, and ports.
fn would_change(host: &dyn Host, conf: &[&Directive], built: &Built) -> Option<Note> {
    let mut paths: BTreeSet<String> = BTreeSet::new();
    let mut ports: BTreeSet<u16> = BTreeSet::new();
    for d in conf {
        match d.name.as_str() {
            "access_log" | "error_log" => paths.extend(file_of(d).map(|p| built.absolute(p))),
            "pid" => paths.extend([built.absolute(d.first())]),
            n if n.ends_with("_temp_path") || n.ends_with("_cache_path") => {
                paths.extend([built.absolute(d.first())])
            }
            "listen" => ports.extend(port(d.first())),
            _ => {}
        }
    }
    // Those it was built with are only used where the configuration says nothing.
    let names = |end: &str| conf.iter().any(|d| d.name.ends_with(end));
    for (option, directive) in [
        ("pid-path", "pid"),
        ("error-log-path", "error_log"),
        ("http-client-body-temp-path", "client_body_temp_path"),
        ("http-proxy-temp-path", "proxy_temp_path"),
        ("http-fastcgi-temp-path", "fastcgi_temp_path"),
        ("http-uwsgi-temp-path", "uwsgi_temp_path"),
        ("http-scgi-temp-path", "scgi_temp_path"),
    ] {
        if let (Some(path), false) = (built.get(option), names(directive)) {
            paths.insert(built.absolute(path));
        }
    }
    for path in paths {
        match host.stat(&path) {
            Ok(_) => {}
            Err(HostError::NotFound) => return Some(note(&path, "test_would_create")),
            Err(_) => return Some(note(&path, "test_may_create")),
        }
    }
    let open = sockets::read(host, &sockets::TCP).unwrap_or_default();
    let closed = ports
        .into_iter()
        .find(|p| !open.iter().any(|s| s.listens() && s.local_port == *p))?;
    Some(note(&format!("port {closed}"), "test_would_open"))
}

/// port of `80`, `127.0.0.1:80`, `[::]:80`, `*:80` or `name`; None for a socket.
fn port(listen: &str) -> Option<u16> {
    if listen.starts_with("unix:") {
        return None;
    }
    let last = listen.rsplit(':').next().unwrap_or(listen);
    Some(last.parse().unwrap_or(80))
}

/// judge reads what the test said. The configuration is in quotes in it, which
/// may be a password on a line with a mistake. An agent that is not root is
/// refused files that nginx itself may open: that is no mistake, but one that
/// is found all the same is told.
fn judge(out: &ExecOutput, server: &mut Server) -> Option<Note> {
    if out.exit_code == 0 {
        (server.level, server.configuration) = ("ok", "valid");
        return None;
    }
    let is_error = |l: &&str| {
        ["[emerg]", "[alert]", "[crit]", "[error]"]
            .iter()
            .any(|e| l.contains(e))
    };
    let refused = |l: &&str| without_quoted(l).contains("ermission denied");
    let errors: Vec<&str> = out.stderr.lines().filter(is_error).collect();
    let line = match errors.iter().find(|l| !refused(l)) {
        Some(line) => line,
        None if errors.is_empty() => "",
        None => {
            (server.level, server.configuration) = ("ok", "not_tested");
            return Some(note("nginx -t", "test_was_refused"));
        }
    };
    (server.level, server.configuration) = ("critical", "invalid");
    let text = line.split_once("] ").map_or("", |(_, t)| t);
    // Newer lines have the process first: "141#141: ".
    let text = text
        .split_once(": ")
        .filter(|(id, _)| id.contains('#'))
        .map_or(text, |(_, t)| t);
    let text = without_quoted(text);
    let (text, place) = match text.rsplit_once(" in /") {
        Some((text, place)) => (text, format!("/{place}")),
        None => (text.as_str(), String::new()),
    };
    server.problem = clean(text, 300);
    server.place = clean(&place, 300);
    None
}

/// without_quoted leaves out all from the first quote to the last: a password
/// may have quotes of its own. Without a last one the text goes on in the next line.
fn without_quoted(text: &str) -> String {
    match (text.find('"'), text.rfind('"')) {
        (Some(first), Some(last)) if first < last => {
            format!("{}…{}", &text[..first], &text[last + 1..])
        }
        (Some(first), _) => format!("{}…", &text[..first]),
        _ => text.to_string(),
    }
}

#[cfg(test)]
#[path = "nginx_test.rs"]
mod tests;
