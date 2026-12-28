# Recorded outputs of `nvidia-smi -q -x`

From the tests of Telegraf 1.41.0 (`plugins/inputs/nvidia_smi/testdata`), which got them from its users:
<https://github.com/influxdata/telegraf/tree/v1.41.0/plugins/inputs/nvidia_smi/testdata>

| Here | There | Shows |
|---|---|---|
| `tesla-t4.xml` | `tesla-t4.xml` | a compute and a graphics process |
| `quadro-p400.xml` | `quadro-p400.xml` | a card that does not know its power |
| `a100-mig.xml` | `a100-sxm4-v12.xml` | a card divided with MIG |
| `rtx-4000-sff-ada.xml` | `rtx-4000-sff-ada-v13.xml` | the format of a driver of 2026 |

Changed: `supported_clocks` is left out because it is long, and serial numbers, UUIDs and board ids are 0.

Copyright (c) 2015-2025 InfluxData Inc., under the
[MIT License](https://github.com/influxdata/telegraf/blob/v1.41.0/LICENSE).
