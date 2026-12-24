//! Caddy. `caddy adapt` turns the Caddyfile into JSON and writes nothing, unlike
//! `caddy validate`, which creates logs and a certificate authority.

use crate::logs::{Format, Log};
use crate::summary::{when_running, words, Found, Site};
use collector::host::{read_file, stat_file, Host, HostError};
use collector::text::clean;
use report::{not_run, note, processes, read_note, FixedCommands};
use serde_json::Value;

const CADDYFILE: &str = "/etc/caddy/Caddyfile";
const JSON: &str = "/etc/caddy/caddy.json";
/// Where the packages keep the certificates that Caddy got by itself.
const STORE: &str = "/var/lib/caddy/.local/share/caddy/certificates";

pub fn find(host: &dyn Host, commands: &dyn FixedCommands) -> Option<Found> {
    let mut found = Found::default();
    found.server.server = "caddy";
    let processes = processes(host);
    found.server.running = processes.runs(&["caddy"]);
    found.server.configuration = "not_tested";
    found.server.level = "warning";
    let version = match commands.command("caddy-version") {
        Err(HostError::NotFound) => return None,
        Err(e) => {
            found.notes.push(note("caddy", not_run(&e)));
            return Some(found);
        }
        Ok(out) => out.stdout,
    };
    let version = version.split_whitespace().next().unwrap_or("");
    found.server.version = clean(version.trim_start_matches('v'), 32);
    found.server.level = when_running(found.server.running);
    if found.server.running.is_none() {
        found
            .notes
            .extend(processes.hidden.map(|why| note("caddy", why)));
    }
    let conf = configuration(host, commands, &mut found);
    sites(&conf, &mut found);
    store(host, &mut found);
    logs(&conf, &mut found);
    Some(found)
}

/// configuration is the JSON, or null when there is none.
fn configuration(host: &dyn Host, commands: &dyn FixedCommands, found: &mut Found) -> Value {
    if matches!(host.stat(CADDYFILE), Err(HostError::NotFound)) {
        let json = stat_file(host, JSON).and_then(|s| read_file(host, JSON, s.size, 4 << 20));
        return match json {
            Ok((data, _)) => parsed(&data, JSON, found),
            Err(HostError::NotFound) => {
                found.notes.push(note(CADDYFILE, "missing"));
                Value::Null
            }
            Err(e) => {
                found.notes.push(read_note(JSON, &e));
                Value::Null
            }
        };
    }
    match commands.command("caddy-adapt") {
        Ok(out) if out.exit_code == 0 => parsed(out.stdout.as_bytes(), CADDYFILE, found),
        Ok(out) => {
            let (problem, place) = mistake(&out.stderr);
            // Of a file that the agent may not read, but Caddy may.
            if problem.is_empty() && out.stderr.contains(": permission denied") {
                found.notes.push(note("caddy adapt", "test_was_refused"));
                return Value::Null;
            }
            (found.server.level, found.server.configuration) = ("critical", "invalid");
            (found.server.problem, found.server.place) = (problem, place);
            Value::Null
        }
        Err(e) => {
            found.server.level = "warning";
            found.notes.push(note("caddy adapt", not_run(&e)));
            Value::Null
        }
    }
}

fn parsed(data: &[u8], path: &str, found: &mut Found) -> Value {
    match serde_json::from_slice(data) {
        Ok(v) => {
            found.server.configuration = "syntax_ok";
            v
        }
        Err(e) => {
            (found.server.level, found.server.configuration) = ("critical", "invalid");
            found.server.place = format!("{path}:{}", e.line());
            Value::Null
        }
    }
}

/// mistake finds file and line, `/etc/caddy/Caddyfile:12`. What is said beside
/// them quotes the configuration in too many ways to be shown.
fn mistake(stderr: &str) -> (String, String) {
    const KNOWN: [&str; 4] = [
        "unrecognized directive",
        "wrong argument count",
        "unexpected token",
        "ambiguous site definition",
    ];
    let said = stderr.to_lowercase();
    let known = KNOWN
        .iter()
        .find(|k| said.contains(*k))
        .copied()
        .unwrap_or("");
    let place = stderr.split_whitespace().find_map(|w| {
        let (path, line) = w.trim_end_matches([':', ',', ';']).rsplit_once(':')?;
        let line = line.parse::<u32>().ok()?;
        path.starts_with("/etc/caddy/")
            .then(|| format!("{path}:{line}"))
    });
    (known.into(), clean(&place.unwrap_or_default(), 300))
}

fn list<'a>(v: &'a Value, key: &str) -> impl Iterator<Item = &'a Value> {
    v[key].as_array().into_iter().flatten()
}

fn texts<'a>(v: &'a Value, key: &str) -> Vec<&'a str> {
    list(v, key).filter_map(Value::as_str).collect()
}

fn sites(conf: &Value, found: &mut Found) {
    for server in conf["apps"]["http"]["servers"]
        .as_object()
        .into_iter()
        .flat_map(|s| s.values())
    {
        let addresses = words(texts(server, "listen").into_iter());
        let routes: Vec<&Value> = list(server, "routes").collect();
        for route in &routes {
            let hosts: Vec<&str> = list(route, "match")
                .flat_map(|m| texts(m, "host"))
                .collect();
            let site = Site {
                server: "caddy",
                names: words(hosts.into_iter()),
                addresses: addresses.clone(),
            };
            // A site without a name has a route for each of its directives.
            if !found.sites.contains(&site) {
                found.sites.push(site);
            }
        }
    }
    for file in list(&conf["apps"]["tls"]["certificates"], "load_files") {
        if let Some(path) = file["certificate"].as_str() {
            found.certificates.insert(path.to_string(), Vec::new());
        }
    }
}

/// store adds the certificates that Caddy got by itself, for its sites only:
/// those of old sites stay there until they end.
fn store(host: &dyn Host, found: &mut Found) {
    let names: Vec<String> = found.sites.iter().flat_map(|s| s.names.clone()).collect();
    let issuers = match host.list(STORE, 100) {
        Ok((issuers, _)) => issuers,
        Err(HostError::NotFound) => return,
        Err(e) => return found.notes.push(read_note(STORE, &e)),
    };
    for issuer in issuers {
        for name in &names {
            let folder = name.replace('*', "wildcard_");
            let path = format!("{STORE}/{}/{folder}/{folder}.crt", issuer.name);
            if !name.contains('/') && host.stat(&path).is_ok() {
                found.certificates.insert(path, vec![name.clone()]);
            }
        }
    }
}

fn logs(conf: &Value, found: &mut Found) {
    let all = conf["logging"]["logs"]
        .as_object()
        .into_iter()
        .flat_map(|l| l.values());
    for log in all.filter(|l| {
        texts(l, "include")
            .iter()
            .any(|i| i.starts_with("http.log.access"))
    }) {
        match log["writer"]["filename"].as_str() {
            Some(path) => found.logs.push(Log {
                path: path.into(),
                format: Format::Json,
            }),
            None => found.notes.push(note("caddy", "log_not_in_file")),
        }
    }
    if found.logs.is_empty()
        && !found.sites.is_empty()
        && found.notes.iter().all(|n| n.note != "log_not_in_file")
    {
        found.notes.push(note("caddy", "no_access_log"));
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use collector::fake::{allowed, FakeHost};
    use collector::host::ExecOutput;

    struct Caddy(i32, &'static str);

    impl FixedCommands for Caddy {
        fn command(&self, name: &str) -> Result<ExecOutput, HostError> {
            let (stdout, stderr, exit_code) = match name {
                "caddy-version" => ("v2.10.2 h1:x=\n", "", 0),
                "caddy-adapt" if self.0 == 0 => (self.1, "", 0),
                "caddy-adapt" => ("", self.1, self.0),
                _ => panic!("{name}"),
            };
            Ok(ExecOutput {
                stdout: stdout.into(),
                stderr: stderr.into(),
                exit_code,
                ..Default::default()
            })
        }
    }

    fn host() -> FakeHost {
        FakeHost::new(|p| allowed(include_str!("../plugin.yaml"), p))
            .file(CADDYFILE, "x")
            .file("/proc/9/comm", "caddy\n")
            .file(&format!("{STORE}/local/shop.lab/shop.lab.crt"), "x")
            .file(&format!("{STORE}/local/old.lab/old.lab.crt"), "x")
    }

    #[test]
    fn finds_sites_certificates_and_logs() {
        // What Caddy 2.10 made of the Caddyfile of the trial.
        let found = find(&host(), &Caddy(0, include_str!("../testdata/caddy.json"))).unwrap();
        let sites: Vec<_> = found
            .sites
            .iter()
            .map(|s| (s.names.join(" "), s.addresses.join(" ")))
            .collect();
        assert_eq!(
            sites,
            [
                ("shop.lab www.shop.lab".into(), ":443".into()),
                (String::new(), ":8080".into())
            ]
        );
        assert_eq!(
            found.certificates.keys().collect::<Vec<_>>(),
            [&format!("{STORE}/local/shop.lab/shop.lab.crt")]
        );
        assert_eq!(
            found.logs,
            [Log {
                path: "/var/log/caddy/shop.log".into(),
                format: Format::Json
            }]
        );
        assert_eq!(
            (found.server.configuration, found.server.version.as_str()),
            ("syntax_ok", "2.10.2")
        );
        let all = format!("{found:?}");
        assert!(!all.contains("s3cr3t") && !all.contains("$2a$"), "{all}");
    }

    #[test]
    fn a_site_of_several_routes_is_one() {
        const CONF: &str = r#"{"apps":{"http":{"servers":{
            "a":{"listen":[":9081"],"routes":[{"match":[{"path":["/down"]}]},{"handle":[]}]},
            "b":{"listen":[":9082"],"routes":[{}]}}}}}"#;
        let sites = find(&host(), &Caddy(0, CONF)).unwrap().sites;
        let addresses: Vec<_> = sites.iter().flat_map(|s| &s.addresses).collect();
        assert_eq!(addresses, [":9081", ":9082"]);
    }

    #[test]
    fn a_mistake_is_told_without_the_text_of_the_configuration() {
        for (said, problem) in [
            ("Error: /etc/caddy/Caddyfile:2: unrecognized directive: hunter2\n", "unrecognized directive"),
            ("Error: adapt: /etc/caddy/Caddyfile:2 - Error during parsing: Wrong argument count: hunter2\n", "wrong argument count"),
            ("Error: adapting config using caddyfile: parsing hunter2, at /etc/caddy/Caddyfile:2\n", ""),
        ] {
            let server = find(&host(), &Caddy(1, said)).unwrap().server;
            assert_eq!((server.configuration, server.problem.as_str()), ("invalid", problem));
            assert_eq!(server.place, "/etc/caddy/Caddyfile:2");
        }
    }

    #[test]
    fn a_file_the_agent_may_not_read_is_no_mistake() {
        let said = "Error: reading config file: open /etc/caddy/Caddyfile: permission denied\n";
        let found = find(&host(), &Caddy(1, said)).unwrap();
        assert_eq!(
            (found.server.configuration, found.server.level),
            ("not_tested", "ok")
        );
        assert!(found
            .notes
            .contains(&note("caddy adapt", "test_was_refused")));
    }
}
