//! The crontab and anacrontab line formats.

/// Which fields a line has before its command.
#[derive(Clone, Copy, PartialEq, Debug)]
pub enum Format {
    /// Schedule and user: /etc/crontab and /etc/cron.d.
    System,
    /// Schedule only: a user's crontab.
    User,
    /// Period, delay and job name: /etc/anacrontab.
    Anacron,
}

#[derive(Debug, PartialEq, Default)]
pub struct Job {
    pub schedule: String,
    /// Empty but in Format::System.
    pub user: String,
    /// The job identifier, Format::Anacron only.
    pub name: String,
    pub command: String,
}

#[derive(Debug, PartialEq)]
pub enum Line {
    /// Blank, or sets a variable. Its value may be a secret.
    Nothing,
    Malformed,
    Job(Job),
}

/// parse_line reads a line that is not a comment (strip_comment_marker).
pub fn parse_line(text: &str, format: Format) -> Line {
    let text = text.trim();
    if text.is_empty() || is_var_assignment(text) {
        return Line::Nothing;
    }
    match split_job(text, format) {
        Some(job) if !job.command.is_empty() => Line::Job(job),
        _ => Line::Malformed,
    }
}

fn split_job(text: &str, format: Format) -> Option<Job> {
    if format == Format::Anacron {
        let (period, rest) = split_word(text)?;
        let (delay, rest) = split_word(rest)?;
        let (name, command) = split_word(rest)?;
        return Some(Job {
            schedule: format!("{period} (delay {delay}min)"),
            name: name.to_string(),
            command: command.to_string(),
            ..Default::default()
        });
    }
    let (schedule, rest) = split_schedule(text)?;
    let (user, command) = match format {
        Format::System => split_word(rest.trim_start())?,
        _ => ("", rest.trim()),
    };
    Some(Job {
        schedule,
        user: user.to_string(),
        command: command.to_string(),
        ..Default::default()
    })
}

/// split_word returns the first word and what follows it, trimmed.
fn split_word(s: &str) -> Option<(&str, &str)> {
    let (word, rest) = s.split_once(char::is_whitespace)?;
    Some((word, rest.trim()))
}

/// strip_comment_marker peels a leading `#` off the line and says whether
/// the line is live. A '#' inside a command is part of it.
pub fn strip_comment_marker(raw: &str) -> (&str, bool) {
    match raw.trim_start().strip_prefix('#') {
        Some(rest) => (rest, false),
        None => (raw, true),
    }
}

/// is_var_assignment says whether a line is NAME=value: '=' before any
/// blank, and no start of a schedule.
pub fn is_var_assignment(line: &str) -> bool {
    let schedule = |c: char| c == '@' || c == '*' || c.is_ascii_digit();
    if line.starts_with(schedule) {
        return false;
    }
    let ws = line.find(char::is_whitespace).unwrap_or(usize::MAX);
    match line.split_once('=') {
        // "NAME = value" is an assignment too.
        Some((name, _)) => name.len() < ws || is_name(name.trim_end()),
        None => false,
    }
}

fn is_name(s: &str) -> bool {
    !s.is_empty() && s.chars().all(|c| c.is_ascii_alphanumeric() || c == '_')
}

/// split_schedule peels "@daily" or five fields off the front, keeping
/// their spacing.
pub fn split_schedule(line: &str) -> Option<(String, &str)> {
    let line = line.trim_start();
    let blank = |c: char| c == ' ' || c == '\t';
    let fields = if line.starts_with('@') { 1 } else { 5 };
    let mut end = 0;
    for _ in 0..fields {
        let start = end + line[end..].find(|c| !blank(c))?;
        end = start + line[start..].find(blank)?;
    }
    Some((line[..end].to_string(), &line[end..]))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn job(text: &str, format: Format) -> Option<[String; 4]> {
        match parse_line(text, format) {
            Line::Job(j) => Some([j.schedule, j.user, j.name, j.command]),
            _ => None,
        }
    }

    #[test]
    fn formats() {
        let got = job("*/5 * * * *  root  /x -a  b", Format::System).unwrap();
        assert_eq!(got, ["*/5 * * * *", "root", "", "/x -a  b"]);
        let got = job("@reboot /x", Format::User).unwrap();
        assert_eq!(got, ["@reboot", "", "", "/x"]);
        let got = job("7   25\tcron.weekly  nice run-parts /x", Format::Anacron).unwrap();
        let want = ["7 (delay 25min)", "", "cron.weekly", "nice run-parts /x"];
        assert_eq!(got, want);
    }

    #[test]
    fn what_is_no_job() {
        for text in [
            "",
            "  ",
            "PATH=/bin:/usr/bin",
            "TOKEN = s3cret x",
            "A=1 2 3 4 5 6 7",
        ] {
            assert_eq!(parse_line(text, Format::System), Line::Nothing, "{text}");
        }
        for text in [
            "* * *",
            "@reboot",
            "* * * * * root",
            "garbage",
            "@daily root ",
        ] {
            assert_eq!(parse_line(text, Format::System), Line::Malformed, "{text}");
        }
    }

    #[test]
    fn split_five_field_schedule() {
        let (sched, rest) = split_schedule("0 5 * * * root /usr/bin/foo").unwrap();
        assert_eq!(sched, "0 5 * * *");
        assert_eq!(rest.trim_start(), "root /usr/bin/foo");
    }

    #[test]
    fn split_shorthand_reboot() {
        let (sched, rest) = split_schedule("@reboot /usr/bin/foo").unwrap();
        assert_eq!(sched, "@reboot");
        assert_eq!(rest.trim_start(), "/usr/bin/foo");
    }

    #[test]
    fn split_shorthand_daily() {
        let (sched, rest) = split_schedule("@daily root /usr/bin/foo").unwrap();
        assert_eq!(sched, "@daily");
        assert!(rest.contains("root"));
    }

    #[test]
    fn split_too_few_fields() {
        assert!(split_schedule("0 5 * *").is_none());
    }

    #[test]
    fn split_compound_schedule_preserves_spacing() {
        // Crontab fields can contain commas, slashes, ranges.
        let (sched, _) = split_schedule("*/15 0,12 * * 1-5 root job").unwrap();
        assert_eq!(sched, "*/15 0,12 * * 1-5");
    }

    #[test]
    fn var_assignment_caught() {
        assert!(is_var_assignment("PATH=/usr/bin"));
        assert!(is_var_assignment("MAILTO=ops@example.com"));
        assert!(is_var_assignment("FOO=bar=baz"));
    }

    #[test]
    fn schedule_not_var_assignment() {
        assert!(!is_var_assignment("0 5 * * * root foo"));
        assert!(!is_var_assignment("@reboot /bin/foo"));
        assert!(!is_var_assignment("*/5 * * * * foo"));
    }

    #[test]
    fn strip_comment_disabled() {
        let (text, enabled) = strip_comment_marker("# 0 5 * * * root foo");
        assert!(!enabled);
        assert_eq!(text.trim(), "0 5 * * * root foo");
    }

    #[test]
    fn strip_comment_indented() {
        let (text, enabled) = strip_comment_marker("   # 0 5 * * * root foo");
        assert!(!enabled);
        assert_eq!(text.trim(), "0 5 * * * root foo");
    }

    #[test]
    fn strip_no_comment() {
        let (text, enabled) = strip_comment_marker("0 5 * * * root foo");
        assert!(enabled);
        assert_eq!(text, "0 5 * * * root foo");
    }
}
