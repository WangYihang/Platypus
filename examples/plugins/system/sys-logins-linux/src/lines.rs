//! Turns log lines, oldest first, into events. Shared by the journal and
//! text logs: joins sudo commands that syslog split and pairs what
//! belongs together.

use crate::event::{Event, Kind, MAX_COMMAND};
use crate::message::{parse, Outcome};
use std::collections::HashMap;

/// No program here writes longer messages: sshd stops at 1 KiB, sudo
/// splits at about that.
const MAX_MESSAGE: usize = 16 * 1024;

#[derive(Default)]
pub struct Line {
    pub ts_us: Option<i64>,
    /// None for programs that are of no interest.
    pub service: Option<&'static str>,
    pub pid: i64,
    pub msg: String,
    pub key: String,
    /// Fields of the event that come from the line around the message.
    pub base: Event,
    pub problem: Option<&'static str>,
}

/// What a line gave: at most an event or a problem.
#[derive(Default)]
pub struct Slot {
    pub ts_us: Option<i64>,
    pub event: Option<Box<Event>>,
    pub problem: Option<&'static str>,
}

#[derive(Default)]
struct Assembler {
    slots: Vec<Slot>,
    /// The slot with the last sudo command of a process and user.
    sudo: HashMap<(i64, String), usize>,
    /// The slot with the last su of a process.
    su: HashMap<i64, usize>,
    lead: usize,
}

/// assemble returns a slot per line and how many of the first ones need
/// lines before them to be complete.
pub fn assemble(lines: Vec<Line>) -> (Vec<Slot>, usize) {
    let mut a = Assembler::default();
    for line in lines {
        let slot = a.slot(line);
        a.slots.push(slot);
    }
    (a.slots, a.lead)
}

/// "PREFIXn times SUFFIX": the number and what follows " times".
fn repeated<'a>(msg: &'a str, prefix: &str) -> Option<(i64, &'a str)> {
    let (n, rest) = msg.strip_prefix(prefix)?.split_once(" times")?;
    Some((n.parse::<u32>().ok()?.into(), rest))
}

impl Assembler {
    fn slot(&mut self, line: Line) -> Slot {
        let mut slot = Slot {
            ts_us: line.ts_us,
            problem: line.problem,
            event: None,
        };
        if line.ts_us.is_none() || slot.problem.is_some() {
            return slot;
        }
        if let Some((n, _)) = repeated(&line.msg, "last message repeated ") {
            slot.event = self.repeat_last(&line, n);
            return slot;
        }
        let Some(service) = line.service else {
            return slot;
        };
        if line.msg.len() > MAX_MESSAGE {
            slot.problem = Some("messages are too long, skipped");
            return slot;
        }
        // rsyslog: "message repeated 2 times: [ Failed password ...]"
        let inner = repeated(&line.msg, "message repeated ")
            .and_then(|(n, rest)| Some((n, rest.strip_prefix(": [")?.strip_suffix(']')?)));
        let (n, msg) = inner.unwrap_or((1, &line.msg));
        match parse(service, msg) {
            Outcome::Event(mut e) => {
                if n > 1 {
                    e.add_count(n - 1);
                }
                self.complete(&line, &mut e);
                self.remember(&line, &mut e);
                slot.event = Some(e);
            }
            Outcome::Continued { user, rest } => {
                slot.event = self.continue_sudo((line.pid, user), &rest);
                if slot.event.is_none() {
                    self.lead = self.slots.len() + 1;
                    slot.problem = Some("parts of a long sudo command are without its start");
                }
            }
            Outcome::Malformed => slot.problem = Some("messages could not be parsed, skipped"),
            Outcome::Ignored => {}
        }
        slot
    }

    /// complete fills in what the message does not say.
    fn complete(&self, line: &Line, e: &mut Event) {
        e.source = line.base.source;
        e.ts_inferred = line.base.ts_inferred;
        e.log_host.clone_from(&line.base.log_host);
        e.flags.extend(&line.base.flags);
        e.ts_us = line.ts_us.unwrap_or_default();
        e.event_key.clone_from(&line.key);
        e.pid = line.pid;
    }

    /// repeat_last is the previous line's event n more times.
    fn repeat_last(&mut self, line: &Line, n: i64) -> Option<Box<Event>> {
        let Some(last) = self.slots.last() else {
            self.lead = 1;
            return None;
        };
        let mut e = last.event.clone()?;
        e.count = if n > 1 { n } else { 0 };
        e.ts_us = line.ts_us.unwrap_or(e.ts_us);
        e.event_key.clone_from(&line.key);
        Some(e)
    }

    /// remember keeps the place of e for the lines that belong to it. The
    /// two lines that shadow's su writes become one event.
    fn remember(&mut self, line: &Line, e: &mut Event) {
        let at = self.slots.len();
        if e.kind == Kind::Sudo {
            self.sudo.insert((line.pid, e.user.clone()), at);
        }
        if e.kind != Kind::Su || line.pid == 0 {
            return;
        }
        let Some(before) = self.su.insert(line.pid, at) else {
            return;
        };
        let same = |b: &mut Box<Event>| {
            (&b.user, &b.target_user, b.success) == (&e.user, &e.target_user, e.success)
                && b.tty.is_empty() != e.tty.is_empty()
        };
        if let Some(b) = self.slots[before].event.take_if(same) {
            let tty = if e.tty.is_empty() { &b.tty } else { &e.tty };
            *e = Event {
                tty: tty.clone(),
                ..*b
            };
        }
    }

    /// continue_sudo moves the event of a split command to this line, so
    /// it is only complete once all its lines are read.
    fn continue_sudo(&mut self, who: (i64, String), rest: &str) -> Option<Box<Event>> {
        let at = self.sudo.get_mut(&who)?;
        let mut e = self.slots[*at].event.take()?;
        *at = self.slots.len();
        // One byte more than the limit, to be flagged as cut.
        if e.command.len() <= MAX_COMMAND {
            e.command.push(' ');
            e.command.push_str(rest);
        }
        Some(e)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn line(service: &'static str, pid: i64, msg: &str) -> Line {
        Line {
            ts_us: Some(1_000_000),
            service: Some(service),
            pid,
            msg: msg.into(),
            key: msg.into(),
            ..Default::default()
        }
    }

    fn events(slots: &[Slot]) -> Vec<&Event> {
        slots.iter().filter_map(|s| s.event.as_deref()).collect()
    }

    #[test]
    fn split_sudo_commands_are_joined() {
        let head = "alice : TTY=pts/0 ; PWD=/ ; USER=root ; COMMAND=/bin/echo a";
        let (slots, lead) = assemble(vec![
            line("sudo", 1, "alice : (command continued) of an earlier one"),
            line("sudo", 7, head),
            line("sshd", 9, "Server listening on 0.0.0.0 port 22."),
            line("sudo", 7, "alice : (command continued) b"),
            line("sudo", 7, "alice : (command continued) c"),
        ]);
        assert_eq!(lead, 1);
        assert!(slots[0].problem.is_some());
        let e = events(&slots);
        assert_eq!(
            (e.len(), e[0].command.as_str(), e[0].event_key.as_str()),
            (1, "/bin/echo a b c", head)
        );
        // It is at the place of its last line.
        assert!(slots[4].event.is_some());

        let more = format!("alice : (command continued) {}", "x".repeat(900));
        let mut lines = vec![line("sudo", 7, head)];
        lines.extend((0..50).map(|_| line("sudo", 7, &more)));
        let (mut slots, _) = assemble(lines);
        let mut e = slots.pop().unwrap().event.unwrap();
        e.finish(None);
        assert_eq!(
            (e.command.len(), e.flags.clone()),
            (MAX_COMMAND, vec!["command_truncated"])
        );
    }

    #[test]
    fn repeats_and_pairs() {
        let failed = "Failed password for root from 192.0.2.1 port 4 ssh2";
        let (slots, _) = assemble(vec![
            line("sshd", 1, failed),
            line("sshd", 1, &format!("message repeated 2 times: [ {failed}]")),
            Line {
                service: None,
                ..line("sshd", 0, "last message repeated 3 times")
            },
            line("su", 5, "Successful su for root by alice"),
            line("su", 5, "+ /dev/pts/0 alice:root"),
            line("su", 6, "FAILED su for root by alice"),
        ]);
        let e = events(&slots);
        let counts: Vec<_> = e.iter().map(|e| (e.kind, e.count)).collect();
        assert_eq!(
            counts[..3],
            [
                (Kind::LoginFailed, 0),
                (Kind::LoginFailed, 2),
                (Kind::LoginFailed, 3)
            ]
        );
        assert_eq!(e.len(), 5);
        assert_eq!((e[3].tty.as_str(), e[3].success), ("pts/0", Some(true)));
        assert_eq!(e[4].success, Some(false));
        let repeat = Line {
            service: None,
            ..line("sshd", 0, "last message repeated 3 times")
        };
        assert_eq!(assemble(vec![repeat]).1, 1);
    }

    #[test]
    fn long_messages_are_reported() {
        let (slots, _) = assemble(vec![line("sshd", 1, &"Failed from ".repeat(20_000))]);
        assert!(slots[0].event.is_none() && slots[0].problem.is_some());
    }
}
