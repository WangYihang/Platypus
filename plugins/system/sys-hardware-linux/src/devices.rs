//! PCI and USB devices.

use crate::ids::Ids;
use crate::item::{Item, Pci, Usb};
use crate::reader::Reader;

/// The base classes of the PCI specification that hosts have.
const CLASSES: &[(&str, &str)] = &[
    ("00", "Unclassified"),
    ("01", "Storage"),
    ("02", "Network"),
    ("03", "Display"),
    ("04", "Multimedia"),
    ("05", "Memory"),
    ("06", "Bridge"),
    ("07", "Communication"),
    ("08", "System"),
    ("09", "Input"),
    ("0a", "Docking station"),
    ("0b", "Processor"),
    ("0c", "Serial bus"),
    ("0d", "Wireless"),
    ("0e", "Intelligent I/O"),
    ("0f", "Satellite"),
    ("10", "Encryption"),
    ("11", "Signal processing"),
    ("12", "Accelerator"),
    ("13", "Instrumentation"),
];

pub fn pci(r: &mut Reader, address: &str, ids: &Ids) {
    let dir = r.real(&format!("/sys/bus/pci/devices/{address}"));
    let mut id = |file: &str| {
        let value = r.text(&format!("{dir}/{file}"));
        value.trim_start_matches("0x").to_lowercase()
    };
    let (class, vendor_id, device_id) = (id("class"), id("vendor"), id("device"));
    let subsystem_id = format!("{}:{}", id("subsystem_vendor"), id("subsystem_device"));
    let (vendor, device) = ids.names(&vendor_id, &device_id);
    let class_name = CLASSES.iter().find(|(c, _)| class.starts_with(c));
    let driver = r.link_name(&format!("{dir}/driver"));
    r.items.push(Item::Pci(Pci {
        address: address.to_string(),
        class_name: class_name.map_or("", |(_, name)| name),
        class,
        vendor_id,
        device_id,
        // Bridges have none, and some devices only zeros.
        subsystem_id: match subsystem_id.as_str() {
            ":" | "0000:0000" => String::new(),
            _ => subsystem_id,
        },
        vendor,
        device,
        driver,
    }));
}

pub fn usb(r: &mut Reader, address: &str, ids: &Ids) {
    let dir = r.real(&format!("/sys/bus/usb/devices/{address}"));
    let mut value = |file: &str| r.text(&format!("{dir}/{file}"));
    let (vendor_id, product_id) = (value("idVendor"), value("idProduct"));
    let (vendor, product) = ids.names(&vendor_id, &product_id);
    let or = |own: String, listed: String| if own.is_empty() { listed } else { own };
    let device = Usb {
        address: address.to_string(),
        vendor: or(value("manufacturer"), vendor),
        product: or(value("product"), product),
        // Of a hub of the host this is the PCI address of its controller.
        serial: match address.starts_with("usb") {
            true => String::new(),
            false => value("serial"),
        },
        speed_mbps: value("speed"),
        vendor_id,
        product_id,
    };
    r.items.push(Item::Usb(device));
}
