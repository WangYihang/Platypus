//! From the XML of `nvidia-smi -q -x` to the report. Each number is optional: a
//! card that does not have it says `N/A` or `[Not Supported]`, and that is not 0.

use crate::agent::{clean, not_run, Labels, Lang, Output};
use serde::Serialize;

/// The web UI shows 1000 rows of a table.
const MAX_PROCESSES: usize = 1000;

/// The end of a key says what a number is, and the page knows `_bytes` and
/// `_percent`. It has no word for °C and W, so they are in the heading.
const LABELS: &[(&str, &str, &str)] = &[
    ("driver", "Driver", "驱动版本"),
    ("cards", "Cards", "显卡"),
    ("mig_instances", "MIG instances", "MIG 实例"),
    ("processes", "Processes", "进程"),
    ("card", "Card", "显卡编号"),
    ("use_percent", "Use", "使用率"),
    ("memory_used_bytes", "Memory used", "已用显存"),
    ("memory_total_bytes", "Memory in total", "总显存"),
    ("temperature_celsius", "Temperature (°C)", "温度（°C）"),
    ("power_watts", "Power (W)", "功率（W）"),
    ("power_limit_watts", "Power limit (W)", "功率上限（W）"),
    ("gpu_instance", "GPU instance", "GPU 实例"),
    ("compute_instance", "Compute instance", "计算实例"),
    ("pid", "PID", "PID"),
    ("type", "Type", "类型"),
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
    #[serde(skip_serializing_if = "Option::is_none")]
    pub driver: Option<String>,
    pub cards: Vec<Card>,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub mig_instances: Vec<Instance>,
    /// Before the list that may be long.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub notes: Vec<Note>,
    pub processes: Vec<Process>,
}

#[derive(Serialize, Debug, PartialEq)]
pub struct Card {
    /// Text, so that it is not shown as an amount. The same for pid.
    pub card: String,
    pub name: String,
    pub use_percent: Option<f64>,
    pub memory_used_bytes: Option<u64>,
    pub memory_total_bytes: Option<u64>,
    pub temperature_celsius: Option<f64>,
    pub power_watts: Option<f64>,
    pub power_limit_watts: Option<f64>,
}

/// A part of a card that is divided with MIG.
#[derive(Serialize, Debug, PartialEq)]
pub struct Instance {
    pub card: String,
    pub gpu_instance: String,
    pub compute_instance: String,
    pub memory_used_bytes: Option<u64>,
    pub memory_total_bytes: Option<u64>,
}

#[derive(Serialize, Debug, PartialEq)]
pub struct Process {
    pub card: String,
    pub gpu_instance: Option<String>,
    pub pid: String,
    pub name: String,
    #[serde(rename = "type")]
    pub kind: String,
    pub memory_used_bytes: Option<u64>,
}

#[derive(Serialize, Debug, PartialEq)]
pub struct Note {
    pub about: String,
    pub note: String,
}

pub fn report(lang: Lang, run: Result<Output, String>) -> Report {
    let mut out = Report {
        lang,
        labels: lang.labels(LABELS),
        ..Default::default()
    };
    let run = match run {
        Ok(run) => run,
        Err(e) => {
            out.note("nvidia-smi", not_run(lang, "nvidia-smi", &e));
            return out;
        }
    };
    if run.stdout_truncated {
        out.note(
            "nvidia-smi",
            lang.say(
                "Its answer was larger than 4 MiB, so it was not read.",
                "输出超过 4 MiB，没有读取。",
            ),
        );
        return out;
    }
    let xml = &run.stdout;
    out.driver = text(xml, "driver_version");
    for (i, gpu) in all(xml, "gpu").enumerate() {
        out.add(i.to_string(), gpu);
    }
    if out.cards.is_empty() || run.exit_code != 0 {
        out.note("nvidia-smi", failure(lang, &run));
    }
    let more = out.processes.len().saturating_sub(MAX_PROCESSES);
    if more > 0 {
        out.processes.truncate(MAX_PROCESSES);
        out.note(
            lang.say("processes", "进程"),
            lang.say(
                format!("{more} more are not shown."),
                format!("还有 {more} 个没有显示。"),
            ),
        );
    }
    out
}

impl Report {
    fn note(&mut self, about: impl Into<String>, note: impl Into<String>) {
        self.notes.push(Note {
            about: about.into(),
            note: note.into(),
        });
    }

    fn add(&mut self, card: String, gpu: &str) {
        // The parts of a card have elements with the names of those of the card.
        let mig = first(gpu, "mig_devices").unwrap_or("");
        let whole = gpu.replacen(mig, "", usize::from(!mig.is_empty()));
        let gpu = whole.as_str();
        let memory = first(gpu, "fb_memory_usage").unwrap_or("");
        // Drivers before 530 call both without gpu_ and current_, and some
        // versions give an average and the moment in place of one power.
        let power = first(gpu, "gpu_power_readings")
            .or(first(gpu, "power_readings"))
            .unwrap_or("");
        let any = |names: &[&str]| names.iter().find_map(|n| number(power, n));
        let row = Card {
            card: card.clone(),
            name: text(gpu, "product_name").unwrap_or_default(),
            use_percent: number(gpu, "gpu_util"),
            memory_used_bytes: bytes(memory, "used"),
            memory_total_bytes: bytes(memory, "total"),
            temperature_celsius: number(gpu, "gpu_temp"),
            power_watts: any(&["power_draw", "average_power_draw", "instant_power_draw"]),
            power_limit_watts: any(&["current_power_limit", "enforced_power_limit", "power_limit"]),
        };
        self.note_what_is_missing(&row, text(gpu, "current_mig").as_deref() == Some("Enabled"));
        self.cards.push(row);
        self.mig_instances
            .extend(all(mig, "mig_device").map(|part| {
                let memory = first(part, "fb_memory_usage").unwrap_or("");
                Instance {
                    card: card.clone(),
                    gpu_instance: text(part, "gpu_instance_id").unwrap_or_default(),
                    compute_instance: text(part, "compute_instance_id").unwrap_or_default(),
                    memory_used_bytes: bytes(memory, "used"),
                    memory_total_bytes: bytes(memory, "total"),
                }
            }));
        let lang = self.lang;
        let mut processes: Vec<Process> = all(gpu, "process_info")
            .map(|p| Process {
                card: card.clone(),
                gpu_instance: text(p, "gpu_instance_id"),
                pid: text(p, "pid").unwrap_or_default(),
                name: text(p, "process_name").unwrap_or_default(),
                kind: match text(p, "type").as_deref() {
                    Some("C") => lang.say("compute", "计算"),
                    Some("G") => lang.say("graphics", "图形"),
                    Some("C+G") => lang.say("compute, graphics", "计算、图形"),
                    other => other.unwrap_or_default().into(),
                },
                memory_used_bytes: bytes(p, "used_memory"),
            })
            .collect();
        processes.sort_by_key(|p| std::cmp::Reverse(p.memory_used_bytes));
        self.processes.extend(processes);
    }

    fn note_what_is_missing(&mut self, card: &Card, mig: bool) {
        let lang = self.lang;
        let missing: Vec<String> = [
            ("use", "使用率", card.use_percent.is_none()),
            ("memory", "显存", card.memory_used_bytes.is_none()),
            ("temperature", "温度", card.temperature_celsius.is_none()),
            ("power", "功率", card.power_watts.is_none()),
        ]
        .iter()
        .filter(|(_, _, is)| *is)
        .map(|(en, zh, _)| lang.say(*en, *zh))
        .collect();
        if missing.is_empty() {
            return;
        }
        let what = missing.join(&lang.say(", ", "、"));
        let note = if mig {
            lang.say(
                format!("MIG is on, and nvidia-smi gives no value for: {what}."),
                format!("已启用 MIG，nvidia-smi 不提供：{what}。"),
            )
        } else {
            lang.say(
                format!("On this card nvidia-smi gives no value for: {what}."),
                format!("对于这张显卡，nvidia-smi 不提供：{what}。"),
            )
        };
        let id = &card.card;
        self.note(lang.say(format!("card {id}"), format!("显卡 {id}")), note);
    }
}

/// What nvidia-smi says in place of cards, or beside them. It writes most of it
/// to the standard output.
fn failure(lang: Lang, run: &Output) -> String {
    let all = format!("{}\n{}", run.stdout, run.stderr);
    if run.timed_out() {
        lang.say("It did not answer in time.", "没有及时响应。")
    } else if all.contains("couldn't communicate with the NVIDIA driver") {
        lang.say(
            "The program is installed, but the NVIDIA driver is not running.",
            "程序已安装，但 NVIDIA 驱动没有运行。",
        )
    } else if all.contains("version mismatch") {
        lang.say(
            "The driver that runs and the installed one have different versions, as after an upgrade. Restart the host.",
            "正在运行的驱动与已安装的驱动版本不同，通常是因为刚刚升级过。请重启主机。",
        )
    } else if all.contains("No devices were found") || run.exit_code == 0 {
        lang.say("The driver found no card.", "驱动没有找到显卡。")
    } else {
        // Not a line of the XML.
        let line = all
            .lines()
            .map(str::trim)
            .find(|l| !l.is_empty() && !l.starts_with('<'));
        let (code, line) = (run.exit_code, clean(line.unwrap_or("-"), 200));
        lang.say(
            format!("It failed with code {code}: {line}"),
            format!("运行失败，退出码 {code}：{line}"),
        )
    }
}

/// Looks only for the names it needs. An XML parser would give up the whole report
/// for one process with a strange name.
fn all<'a>(xml: &'a str, tag: &str) -> impl Iterator<Item = &'a str> {
    let (open, close) = (format!("<{tag}"), format!("</{tag}>"));
    let mut rest = xml;
    std::iter::from_fn(move || loop {
        rest = &rest[rest.find(&open)? + open.len()..];
        // <gpu id="…"> is one, <gpu_util> is not.
        if !rest.starts_with(['>', ' ']) {
            continue;
        }
        let start = rest.find('>')? + 1;
        let end = start + rest[start..].find(&close)?;
        let inside = &rest[start..end];
        rest = &rest[end..];
        return Some(inside);
    })
}

fn first<'a>(xml: &'a str, tag: &str) -> Option<&'a str> {
    all(xml, tag).next()
}

/// None for `N/A`, `[N/A]`, `[Not Supported]` and the like.
fn text(xml: &str, tag: &str) -> Option<String> {
    let raw = first(xml, tag)?.trim();
    if raw.is_empty() || raw == "N/A" || raw.starts_with('[') {
        return None;
    }
    let plain = raw
        .replace("&lt;", "<")
        .replace("&gt;", ">")
        .replace("&quot;", "\"");
    Some(clean(
        &plain.replace("&apos;", "'").replace("&amp;", "&"),
        200,
    ))
}

/// The number before the unit.
fn number(xml: &str, tag: &str) -> Option<f64> {
    text(xml, tag)?.split_whitespace().next()?.parse().ok()
}

/// All amounts of memory are in MiB.
fn bytes(xml: &str, tag: &str) -> Option<u64> {
    number(xml, tag).map(|mib| (mib * 1_048_576.0) as u64)
}

#[cfg(test)]
mod tests {
    use super::*;

    // Real outputs; testdata/README.md says where they come from.
    const T4: &str = include_str!("../testdata/tesla-t4.xml");
    const P400: &str = include_str!("../testdata/quadro-p400.xml");
    const A100: &str = include_str!("../testdata/a100-mig.xml");
    const RTX4000: &str = include_str!("../testdata/rtx-4000-sff-ada.xml");
    const MIB: u64 = 1 << 20;

    fn run(exit_code: i32, stdout: &str) -> Report {
        ask(Lang::NotAsked, exit_code, stdout)
    }

    fn ask(lang: Lang, exit_code: i32, stdout: &str) -> Report {
        let run = Output {
            exit_code,
            stdout: stdout.into(),
            ..Default::default()
        };
        report(lang, Ok(run))
    }

    fn notes(r: &Report) -> Vec<(&str, &str)> {
        r.notes
            .iter()
            .map(|n| (n.about.as_str(), n.note.as_str()))
            .collect()
    }

    #[test]
    fn a_card_and_its_processes() {
        let r = run(0, T4);
        assert_eq!(r.driver.as_deref(), Some("515.105.01"));
        assert_eq!(
            r.cards,
            [Card {
                card: "0".into(),
                name: "Tesla T4".into(),
                use_percent: Some(0.0),
                memory_used_bytes: Some(1032 * MIB),
                memory_total_bytes: Some(15360 * MIB),
                temperature_celsius: Some(40.0),
                power_watts: Some(26.78),
                power_limit_watts: Some(70.0),
            }]
        );
        let of: Vec<_> = r
            .processes
            .iter()
            .map(|p| (&*p.pid, &*p.name, &*p.kind, p.memory_used_bytes))
            .collect();
        assert_eq!(
            of,
            [
                ("5762", "python", "compute", Some(1005 * MIB)),
                ("675", "/usr/lib/xorg/Xorg", "graphics", Some(22 * MIB)),
            ]
        );
        assert_eq!(notes(&r), []);
    }

    /// Of a driver of 2026, which has another power, and more in the XML.
    #[test]
    fn a_new_driver() {
        let r = run(0, RTX4000);
        let c = &r.cards[0];
        assert_eq!(
            (c.power_watts, c.power_limit_watts, c.temperature_celsius),
            (Some(8.81), Some(70.0), Some(38.0))
        );
        assert_eq!((r.processes.len(), notes(&r)), (4, vec![]));
    }

    /// No recording of a host with several cards: two of one card, put together.
    #[test]
    fn several_cards_and_one_without_power() {
        let second = &P400[P400.find("<gpu id").unwrap()..];
        let r = run(0, &T4.replace("</nvidia_smi_log>", second));
        let of: Vec<_> = r
            .cards
            .iter()
            .map(|c| (&*c.card, &*c.name, c.power_watts))
            .collect();
        assert_eq!(
            of,
            [("0", "Tesla T4", Some(26.78)), ("1", "Quadro P400", None)]
        );
        assert!(r.processes.iter().all(|p| p.card == "0"));
        assert_eq!(
            notes(&r),
            [(
                "card 1",
                "On this card nvidia-smi gives no value for: power."
            )]
        );
    }

    #[test]
    fn a_card_divided_with_mig() {
        let r = run(0, A100);
        let c = &r.cards[0];
        // Not those of the first instance.
        assert_eq!(
            (c.memory_used_bytes, c.memory_total_bytes),
            (Some(50 * MIB), Some(81920 * MIB))
        );
        assert_eq!((c.use_percent, c.power_watts), (None, Some(67.03)));
        let of: Vec<_> = r
            .mig_instances
            .iter()
            .map(|m| (&*m.gpu_instance, m.memory_used_bytes))
            .collect();
        assert_eq!(of, ["3", "4", "5", "6"].map(|id| (id, Some(12 * MIB))));
        assert_eq!(
            notes(&r),
            [(
                "card 0",
                "MIG is on, and nvidia-smi gives no value for: use."
            )]
        );
    }

    #[test]
    fn a_strange_name_does_not_cost_the_report() {
        let r = run(0, &T4.replace(">python<", ">a <b> &amp;&lt;\u{1b}[31m<"));
        assert_eq!((r.cards.len(), &*r.processes[0].name), (1, "a <b> &<[31m"));
    }

    #[test]
    fn says_why_there_is_nothing() {
        let of = |code, text| run(code, text).notes.remove(0).note;
        // github.com/microsoft/WSL/issues/7716
        let no_driver = "NVIDIA-SMI has failed because it couldn't communicate with the NVIDIA driver. Make sure that the latest NVIDIA driver is installed and running.\n\n";
        assert_eq!(
            of(9, no_driver),
            "The program is installed, but the NVIDIA driver is not running."
        );
        // github.com/NVIDIA/nvidia-container-toolkit/issues/171
        assert!(of(
            18,
            "Failed to initialize NVML: Driver/library version mismatch\n"
        )
        .ends_with("Restart the host."));
        // github.com/NVIDIA/open-gpu-kernel-modules/issues/862
        assert_eq!(
            of(6, "No devices were found\n"),
            "The driver found no card."
        );
        assert_eq!(
            of(15, "\nSomething else\n"),
            "It failed with code 15: Something else"
        );
        let late = Output {
            exit_code: -1,
            stderr: "timed out after 20 s".into(),
            ..Default::default()
        };
        assert_eq!(
            report(Lang::English, Ok(late)).notes[0].note,
            "It did not answer in time."
        );
        let error = |e: &str| report(Lang::English, Err(e.into())).notes.remove(0).note;
        assert_eq!(
            error("/usr/bin/nvidia-smi: no such file or directory"),
            "nvidia-smi is not installed on this host."
        );
        assert_eq!(
            error("capability_denied: commands"),
            "The permission to run fixed commands was not granted."
        );
    }

    #[test]
    fn many_processes_are_cut() {
        let one = "<process_info><pid>1</pid></process_info>";
        let r = run(
            0,
            &T4.replace("<processes>", &format!("<processes>{}", one.repeat(1000))),
        );
        assert_eq!(
            (r.processes.len(), notes(&r)),
            (1000, vec![("processes", "2 more are not shown.")])
        );
    }

    #[test]
    fn in_the_language_of_the_page() {
        let r = ask(Lang::of(r#"{"lang":"zh"}"#), 0, A100);
        assert_eq!(
            notes(&r),
            [("显卡 0", "已启用 MIG，nvidia-smi 不提供：使用率。")]
        );
        let labels = r.labels.as_ref().unwrap();
        assert_eq!(labels["temperature_celsius"], "温度（°C）");
        // The page has a word for `name`; each other key needs a heading.
        let json = serde_json::to_value(&r).unwrap();
        let tables = json.as_object().unwrap();
        let columns = tables.values().filter_map(|v| v.get(0)?.as_object());
        let keys = columns.flat_map(|row| row.keys()).chain(tables.keys());
        let bare: Vec<_> = keys
            .filter(|k| {
                !labels.contains_key(k.as_str()) && !["_labels", "name"].contains(&k.as_str())
            })
            .collect();
        assert!(bare.is_empty(), "{bare:?}");
        // An older page would show the labels as data.
        assert_eq!(Lang::of("{}"), Lang::NotAsked);
        assert!(run(0, A100).labels.is_none());
    }

    /// For the output of a card at hand: README.md.
    #[test]
    #[ignore = "needs GPU_XML"]
    fn a_real_card() {
        let xml = std::fs::read_to_string(std::env::var("GPU_XML").unwrap()).unwrap();
        println!("{}", serde_json::to_string_pretty(&run(0, &xml)).unwrap());
    }
}
