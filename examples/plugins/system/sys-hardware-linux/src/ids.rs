//! pci.ids and usb.ids: the names of vendors and their devices.

use crate::reader::Reader;
use collector::text::clean;
use std::collections::HashMap;

const DIRS: [&str; 2] = ["/usr/share/hwdata", "/usr/share/misc"];
const MAX_NAME: usize = 160;

#[derive(Default)]
pub struct Ids {
    text: String,
    /// Where the line of a vendor starts.
    vendors: HashMap<String, usize>,
}

impl Ids {
    /// read takes the first of the files that is there. A host without one
    /// shows numbers.
    pub fn read(r: &mut Reader, file: &str, skip: bool) -> Self {
        if skip {
            return Ids::default();
        }
        let texts = DIRS.iter().map(|dir| r.raw(&format!("{dir}/{file}")));
        Ids::parse(
            texts
                .into_iter()
                .find(|t| !t.is_empty())
                .unwrap_or_default(),
        )
    }

    fn parse(text: String) -> Self {
        let mut vendors = HashMap::new();
        let mut at = 0;
        for line in text.split_inclusive('\n') {
            // After the vendors come lists of classes, which start with a
            // letter and a space.
            if let Some((id, _)) = entry(line) {
                vendors.entry(id.to_string()).or_insert(at);
            }
            at += line.len();
        }
        Ids { text, vendors }
    }

    /// names returns the names of a vendor and its device, empty when they
    /// are not known. IDs are four lowercase hexadecimal digits.
    pub fn names(&self, vendor: &str, device: &str) -> (String, String) {
        let Some(at) = self.vendors.get(vendor) else {
            return Default::default();
        };
        let mut lines = self.text[*at..].lines();
        let vendor = lines.next().and_then(entry).map_or("", |(_, name)| name);
        let device = lines
            .take_while(|l| l.starts_with('\t') || l.starts_with('#'))
            .filter_map(|l| entry(l.strip_prefix('\t')?))
            .find(|(id, _)| *id == device)
            .map_or("", |(_, name)| name);
        (clean(vendor, MAX_NAME), clean(device, MAX_NAME))
    }
}

/// entry splits "8086  Intel Corporation".
fn entry(line: &str) -> Option<(&str, &str)> {
    let (id, name) = line.split_once("  ")?;
    let hex = id.len() == 4 && id.bytes().all(|b| b.is_ascii_hexdigit());
    hex.then(|| (id, name.trim()))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn names_are_those_of_the_vendor() {
        let ids = Ids::parse(
            "# list\n1af4  Red Hat, Inc.\n\t1000  Virtio network device\n\t\t1af4 0001  sub\n# more\n\t1001  Virtio block device\n\
             8086  Intel Corporation\n\t1001  Other\n\nC 03  Display controller\n\t00  VGA\n"
                .into(),
        );
        let of = |v, d| {
            let (v, d) = ids.names(v, d);
            format!("{v}|{d}")
        };
        assert_eq!(of("1af4", "1001"), "Red Hat, Inc.|Virtio block device");
        assert_eq!(of("8086", "1001"), "Intel Corporation|Other");
        assert_eq!(of("1af4", "0001"), "Red Hat, Inc.|");
        assert_eq!(of("ffff", "1001"), "|");
    }
}
