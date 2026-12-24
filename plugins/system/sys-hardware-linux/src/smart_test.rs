use super::*;
use collector::fake::FakeHost;
use std::cell::RefCell;

/// A smartctl at PATHS[at] that answers each time the same.
struct Fake {
    at: usize,
    answer: Result<ExecOutput, HostError>,
    calls: RefCell<Vec<String>>,
}

impl Commands for Fake {
    fn exec(&self, command: &str, args: &[String]) -> Result<ExecOutput, HostError> {
        let line = format!("{command} {}", args.join(" "));
        self.calls.borrow_mut().push(line);
        if PATHS.get(self.at) == Some(&command) {
            self.answer.clone()
        } else {
            Err(HostError::NotFound)
        }
    }
}

fn asked(answer: Result<ExecOutput, HostError>, at: usize, name: &str) -> (Health, Vec<String>) {
    let calls = RefCell::default();
    let fake = Fake { at, answer, calls };
    let host = FakeHost::new(|_| true);
    let page = Page::new(&host, 500, 400_000, Item::clone);
    let mut health = Health::default();
    ask(&page, &fake, name, &mut health);
    (health, fake.calls.into_inner())
}

fn says(exit_code: i32, stdout: &str) -> Health {
    let out = ExecOutput {
        exit_code,
        stdout: stdout.into(),
        ..Default::default()
    };
    asked(Ok(out), 0, "sda").0
}

macro_rules! output {
    ($name:literal) => {
        include_str!(concat!("../testdata/", $name, ".json"))
    };
}

#[test]
fn only_the_one_command() {
    let (health, calls) = asked(Err(HostError::NotFound), 9, "nvme0n1");
    assert_eq!(health.missing, "not_installed");
    let want = "smartctl --json=c -H -A -i -n standby /dev/nvme0n1";
    assert_eq!(
        calls,
        [format!("/usr/sbin/{want}"), format!("/usr/bin/{want}")]
    );
    for name in ["", "../sda", "sda -s off", "-soff/x", "cciss!c0d0"] {
        let (health, calls) = asked(Ok(ExecOutput::default()), 0, name);
        assert_eq!((health.missing, calls.len()), ("unsupported", 0), "{name}");
    }
}

#[test]
fn healthy_disks() {
    let nvme = says(0, output!("nvme-healthy"));
    assert_eq!((nvme.missing, nvme.passed), ("", Some(true)));
    assert_eq!((nvme.temperature_c, nvme.wear_percent), (Some(50), Some(0)));
    assert_eq!((nvme.media_errors, nvme.critical_warning), (Some(0), 0));
    let sata = says(0, output!("sata-healthy"));
    assert_eq!((sata.missing, sata.passed), ("", Some(true)));
    assert_eq!(
        (sata.temperature_c, sata.power_on_hours),
        (Some(31), Some(1))
    );
    // The emulated disk has no such counter, which is not 0.
    assert_eq!(
        (sata.reallocated_sectors, sata.pending_sectors),
        (Some(0), None)
    );
    let warm = sata.attributes.last().unwrap();
    assert_eq!(
        (warm.id, warm.name.as_str(), warm.value.as_str()),
        (190, "Airflow Temperature Cel", "31 (Min/Max 31/31)")
    );
}

#[test]
fn bad_disks() {
    // The exit status has bits for these; they are no failure to answer.
    let warned = says(8, output!("nvme-critical-warning"));
    assert_eq!(
        (warned.missing, warned.passed, warned.critical_warning),
        ("", Some(false), 4)
    );
    let failing = says(8, output!("nvme-failing"));
    assert_eq!(
        (failing.spare_percent, failing.spare_limit_percent),
        (Some(3), Some(10))
    );
    assert_eq!(
        (failing.wear_percent, failing.media_errors),
        (Some(104), Some(212))
    );
    let bad = says(0, output!("sata-bad-sectors"));
    assert_eq!(bad.passed, Some(true));
    assert_eq!(
        (bad.pending_sectors, bad.uncorrectable_sectors),
        (Some(24), Some(24))
    );
    assert_eq!(
        (bad.reallocated_sectors, bad.cable_errors),
        (Some(136), Some(12))
    );
    assert_eq!(says(24, output!("sata-failing")).passed, Some(false));
}

#[test]
fn why_there_is_nothing() {
    let old = "=======> UNRECOGNIZED OPTION: json=c\n\nUse smartctl -h to get a usage summary\n";
    let sas = r#"{"smartctl":{"messages":[{"string":"/dev/sda: Inappropriate ioctl, please try adding '-d megaraid,N'"}]}}"#;
    for (exit_code, out, want) in [
        (2, output!("sata-standby"), "standby"),
        (2, output!("permission-denied"), "needs_root"),
        (1, output!("unknown-device"), "unsupported"),
        (0, output!("sata-smart-disabled"), "disabled"),
        (1, old, "too_old"),
        (2, sas, "raid_controller"),
        (-1, "", "no_answer"),
        (0, "{}", "no_answer"),
        (0, "[1]", "no_answer"),
    ] {
        let health = says(exit_code, out);
        assert_eq!((health.missing, health.passed), (want, None), "{out}");
    }
    let (health, _) = asked(Err(HostError::Other("timed out".into())), 1, "sda");
    assert_eq!(
        (health.missing, health.detail.as_str()),
        ("no_answer", "timed out")
    );
}

#[test]
fn a_page_asks_three() {
    let host = FakeHost::new(|_| true);
    let page = Page::new(&host, 500, 400_000, Item::clone);
    let fake = Fake {
        at: 0,
        answer: Err(HostError::Other(String::new())),
        calls: RefCell::default(),
    };
    let mut asked = 0;
    while !page.worked() {
        ask(&page, &fake, "sda", &mut Health::default());
        asked += 1;
    }
    assert_eq!(asked, 3);
}
