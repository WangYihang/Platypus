//! From the output of `fail2ban-client status` to the report.

use crate::agent::{clean, not_run, Labels, Lang, Output};
use serde::Serialize;

/// Addresses shown of one jail, and of all; the web UI shows 1000 rows.
const MAX_OF_JAIL: usize = 200;
const MAX_ADDRESSES: usize = 1000;
/// Where the command in plugin.yaml cuts a line.
const CUT: usize = 9000;

const LABELS: &[(&str, &str, &str)] = &[
    ("jails", "Jails", "Jail 列表"),
    ("failed_now", "Failures now", "当前失败次数"),
    ("failed_total", "Failures in total", "累计失败次数"),
    ("banned_now", "Banned now", "当前封禁"),
    ("banned_total", "Banned in total", "累计封禁"),
    ("jail", "Jail", "Jail"),
    ("notes", "Notes", "说明"),
    ("about", "About", "对象"),
    ("note", "Note", "说明"),
];

#[derive(Serialize, Default, Debug)]
pub struct Report {
    #[serde(skip)]
    lang: Lang,
    #[serde(rename = "_labels", skip_serializing_if = "Option::is_none")]
    labels: Option<Labels>,
    pub jails: Vec<Jail>,
    /// Before the long list.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub notes: Vec<Note>,
    pub banned_now: Vec<Banned>,
}

#[derive(Serialize, Default, Debug, PartialEq)]
pub struct Jail {
    pub name: String,
    pub failed_now: Option<u64>,
    pub failed_total: Option<u64>,
    pub banned_now: Option<u64>,
    pub banned_total: Option<u64>,
}

#[derive(Serialize, Debug, PartialEq)]
pub struct Banned {
    pub address: String,
    pub jail: String,
}

#[derive(Serialize, Debug, PartialEq)]
pub struct Note {
    pub about: String,
    pub note: String,
}

/// command runs a command of plugin.yaml by its name.
pub fn report(lang: Lang, command: impl Fn(&str) -> Result<Output, String>) -> Report {
    let mut out = Report {
        lang,
        labels: lang.labels(LABELS),
        ..Default::default()
    };
    let mut ask = |name| match command(name) {
        Ok(run) => Some(run),
        Err(e) => {
            out.note("fail2ban", not_run(lang, "fail2ban", &e));
            None
        }
    };
    let Some(status) = ask("status") else {
        return out;
    };
    let Some(names) = value(&status.stdout, "Jail list") else {
        out.note("fail2ban", failure(lang, &status));
        return out;
    };
    let names: Vec<&str> = names
        .split(',')
        .map(str::trim)
        .filter(|n| !n.is_empty())
        .collect();
    if names.is_empty() {
        out.note(
            "fail2ban",
            lang.say(
                "It runs, but no jail is switched on.",
                "正在运行，但没有启用任何 jail。",
            ),
        );
        return out;
    }
    let (names, odd): (Vec<&str>, Vec<&str>) = names.into_iter().partition(|n| plain(n));
    let Some(run) = ask("jails") else { return out };
    // Each answer begins with this line, and the name.
    for answer in run.stdout.split("Status for the jail: ").skip(1) {
        out.add(answer);
    }
    out.note_missing(&names, run.timed_out());
    if !odd.is_empty() {
        out.note(
            &odd.join(", "),
            lang.say(
                "Not asked: only letters, digits, _, . and - are allowed in the name of a jail.",
                "没有查询：jail 的名称只能包含字母、数字、_、. 和 -。",
            ),
        );
    }
    out
}

impl Report {
    fn note(&mut self, about: &str, note: impl Into<String>) {
        self.notes.push(Note {
            about: clean(about, 200),
            note: note.into(),
        });
    }

    fn add(&mut self, answer: &str) {
        let name = clean(answer.lines().next().unwrap_or(""), 100);
        let number = |key| value(answer, key)?.parse().ok();
        let banned_now = number("Currently banned");
        let list = value(answer, "Banned IP list").unwrap_or("");
        let mut addresses: Vec<&str> = list.split_whitespace().collect();
        if list.len() > CUT - 100 {
            addresses.pop(); // may be half of one
        }
        let room = MAX_OF_JAIL.min(MAX_ADDRESSES - self.banned_now.len());
        addresses.truncate(room);
        let shown = addresses.len();
        self.banned_now
            .extend(addresses.into_iter().map(|a| Banned {
                address: clean(a, 100),
                jail: name.clone(),
            }));
        if let Some(all) = banned_now.filter(|n| *n > shown as u64) {
            let note = self.lang.say(
                format!("{shown} of {all} banned addresses are shown."),
                format!("共封禁 {all} 个地址，只显示 {shown} 个。"),
            );
            self.note(&name, note);
        }
        self.jails.push(Jail {
            name,
            failed_now: number("Currently failed"),
            failed_total: number("Total failed"),
            banned_now,
            banned_total: number("Total banned"),
        });
    }

    /// A jail that was stopped meanwhile, or that there was no time for.
    fn note_missing(&mut self, names: &[&str], timed_out: bool) {
        let missing: Vec<&str> = names
            .iter()
            .copied()
            .filter(|n| !self.jails.iter().any(|j| j.name == clean(n, 100)))
            .collect();
        if missing.is_empty() {
            return;
        }
        let n = missing.len();
        let note = if timed_out {
            self.lang.say(
                format!("fail2ban did not answer in time. Missing jails: {n}."),
                format!("fail2ban 没有及时响应，缺少 {n} 个 jail。"),
            )
        } else {
            self.lang.say(
                format!("fail2ban did not answer about it. Missing jails: {n}."),
                format!("fail2ban 没有给出结果，缺少 {n} 个 jail。"),
            )
        };
        self.note(&missing.join(", "), note);
    }
}

/// The names that the command in plugin.yaml lets through.
fn plain(name: &str) -> bool {
    !name.starts_with(['.', '-'])
        && name
            .chars()
            .all(|c| c.is_ascii_alphanumeric() || "_.-".contains(c))
}

fn failure(lang: Lang, run: &Output) -> String {
    let has = |part| run.stderr.contains(part);
    if run.timed_out() {
        lang.say("It did not answer in time.", "没有及时响应。")
    } else if has("Permission denied to socket") {
        not_run(lang, "fail2ban", "cannot_switch_user")
    } else if has("Is fail2ban running?") {
        lang.say(
            "It is installed, but its service is not running.",
            "已安装，但服务没有运行。",
        )
    } else {
        let code = run.exit_code;
        let line = clean(run.stderr.lines().last().unwrap_or("-"), 200);
        lang.say(
            format!("It failed with code {code}: {line}"),
            format!("运行失败，退出码 {code}：{line}"),
        )
    }
}

/// The value of a line such as "|  |- Total failed:\t12".
fn value<'a>(text: &'a str, key: &str) -> Option<&'a str> {
    text.lines().find_map(|l| {
        let l = l.trim_start_matches(['|', '`', '-', ' ']);
        l.strip_prefix(key)?.strip_prefix(':').map(str::trim)
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    const STATUS: &str =
        "Status\n|- Number of jail:\t3\n`- Jail list:\tnginx-http-auth, recidive, sshd\n";
    /// A real output, see testdata/README.md.
    const JAILS: &str = include_str!("../testdata/jails.txt");

    fn output(stdout: &str) -> Output {
        Output {
            stdout: stdout.into(),
            ..Default::default()
        }
    }

    const NEEDS_ROOT: &str = "The agent does not run as root, and fail2ban answers only root.";

    fn of(status: Output, jails: Output) -> Report {
        ask(Lang::NotAsked, status, jails)
    }

    fn ask(lang: Lang, status: Output, jails: Output) -> Report {
        report(lang, |name| {
            Ok(if name == "status" {
                status.clone()
            } else {
                jails.clone()
            })
        })
    }

    fn notes(r: &Report) -> Vec<(&str, &str)> {
        r.notes
            .iter()
            .map(|n| (n.about.as_str(), n.note.as_str()))
            .collect()
    }

    #[test]
    fn jails_and_who_is_banned() {
        let r = of(output(STATUS), output(JAILS));
        let jails: Vec<_> = r
            .jails
            .iter()
            .map(|j| {
                (
                    &*j.name,
                    [j.failed_now, j.failed_total, j.banned_now, j.banned_total]
                        .map(Option::unwrap),
                )
            })
            .collect();
        assert_eq!(
            jails,
            [
                ("nginx-http-auth", [0, 0, 0, 0]),
                ("recidive", [3, 3, 5000, 5000]),
                ("sshd", [2, 11, 3, 3])
            ]
        );
        let sshd: Vec<_> = r
            .banned_now
            .iter()
            .filter(|b| b.jail == "sshd")
            .map(|b| &*b.address)
            .collect();
        assert_eq!(sshd, ["203.0.113.5", "198.51.100.77", "2001:db8:4::9"]);
        assert_eq!(r.banned_now.len(), 200 + 3);
        assert_eq!(
            notes(&r),
            [("recidive", "200 of 5000 banned addresses are shown.")]
        );
    }

    /// The command cuts late enough for 200 of the longest addresses.
    #[test]
    fn a_line_that_is_cut() {
        assert!(include_str!("../plugin.yaml").contains(&format!("cut -c 1-{CUT};")));
        let line = format!(
            "   `- Banned IP list:\t{}",
            "2001:0db8:0000:0000:0000:0000:0000:0000/128 ".repeat(300)
        );
        let r = of(
            output("`- Jail list:\ta"),
            output(&format!("Status for the jail: a\n{}\n", &line[..CUT])),
        );
        assert_eq!(r.banned_now.len(), 200);
        assert!(r.banned_now.iter().all(|b| b.address.ends_with("/128")));
    }

    #[test]
    fn many_jails_stay_within_the_rows_of_the_page() {
        let sshd = &JAILS[JAILS.find("Status for the jail: recidive").unwrap()
            ..JAILS.find("Status for the jail: sshd").unwrap()];
        let r = of(output("`- Jail list:\trecidive"), output(&sshd.repeat(6)));
        assert_eq!(
            (r.banned_now.len(), notes(&r)[5].1),
            (1000, "0 of 5000 banned addresses are shown.")
        );
    }

    #[test]
    fn a_jail_that_did_not_answer() {
        let end = JAILS.find("Status for the jail: sshd").unwrap();
        let late = Output {
            exit_code: -1,
            stderr: "timed out after 20 s".into(),
            ..output(&JAILS[..end])
        };
        let r = of(output(STATUS), late);
        assert_eq!(r.jails.len(), 2);
        assert_eq!(
            notes(&r)[1],
            ("sshd", "fail2ban did not answer in time. Missing jails: 1.")
        );
    }

    #[test]
    fn a_jail_with_an_odd_name_is_not_asked() {
        let list = "`- Jail list:\t$(touch /tmp/x), --help, it's, my jail, sshd";
        let r = of(output(list), output("Status for the jail: sshd\n"));
        assert_eq!((r.jails.len(), r.notes.len()), (1, 1));
        assert_eq!(notes(&r)[0].0, "$(touch /tmp/x), --help, it's, my jail");
    }

    #[test]
    fn in_the_language_of_the_page() {
        let r = ask(Lang::of(r#"{"lang":"zh"}"#), output(STATUS), output(JAILS));
        assert_eq!(
            notes(&r),
            [("recidive", "共封禁 5000 个地址，只显示 200 个。")]
        );
        let labels = r.labels.as_ref().unwrap();
        // The page has words for `name` and `address`; each other key needs a heading.
        let json = serde_json::to_value(&r).unwrap();
        let tables = json.as_object().unwrap();
        let columns = tables.values().filter_map(|v| v.get(0)?.as_object());
        let keys = columns.flat_map(|row| row.keys()).chain(tables.keys());
        let bare: Vec<_> = keys
            .filter(|k| {
                !labels.contains_key(k.as_str())
                    && !["_labels", "name", "address"].contains(&k.as_str())
            })
            .collect();
        assert!(bare.is_empty(), "{bare:?}");
        // An older page would show the labels as data.
        assert_eq!(Lang::of("{}"), Lang::NotAsked);
        assert!(of(output(STATUS), output(JAILS)).labels.is_none());
    }

    #[test]
    fn says_why_there_is_nothing() {
        let failed = |stderr: &str| {
            of(
                Output {
                    exit_code: 255,
                    stderr: stderr.into(),
                    ..Default::default()
                },
                output(""),
            )
            .notes
            .remove(0)
            .note
        };
        // Both from fail2ban 1.1.0.
        assert_eq!(
            failed("2026-12-28 05:02:29,960 fail2ban                [11]: ERROR   Failed to access socket path: /var/run/fail2ban/fail2ban.sock. Is fail2ban running?\n"),
            "It is installed, but its service is not running."
        );
        assert_eq!(
            failed("2026-12-28 05:02:33,597 fail2ban                [40]: ERROR   Permission denied to socket: /var/run/fail2ban/fail2ban.sock, (you must be root)\n"),
            NEEDS_ROOT
        );
        let none = of(
            output("Status\n|- Number of jail:\t0\n`- Jail list:\t\n"),
            output(""),
        );
        assert_eq!(
            notes(&none),
            [("fail2ban", "It runs, but no jail is switched on.")]
        );
        let error = |e: &str| {
            report(Lang::English, |_| Err(e.into()))
                .notes
                .remove(0)
                .note
        };
        assert_eq!(
            error("/usr/bin/fail2ban-client: no such file or directory"),
            "fail2ban is not installed on this host."
        );
        assert_eq!(
            error("cannot_switch_user: the agent does not run as root"),
            NEEDS_ROOT
        );
    }
}
