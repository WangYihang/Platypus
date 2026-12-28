# NVIDIA GPU

A plugin of Platypus for Linux hosts with the NVIDIA driver. **Show report** on the host's **Plugins** page shows:

- of each card its use, memory, temperature, power and power limit
- the parts of a card divided with MIG, with their memory
- the processes on each card, with their memory

Where the driver gives no value, the cell is empty and a note says so. It is never 0.

**Not tried on a real card yet.** It was made and tested with [recorded outputs](testdata/README.md).

## What it may do

One fixed command, `/usr/bin/nvidia-smi -q -x`, which prints and changes no setting. It reads no files. The agent does
not have to run as root. If the driver is not in use, `nvidia-smi` starts it, as it does by hand; that can take seconds for
each card. After 20 seconds the agent ends it.

It does not see cards that only a virtual machine can use, nor `nvidia-smi` in another place, such as on NixOS and in WSL.

## Try it on a real card

On the host with the card:

```sh
nvidia-smi -q -x > gpu.xml; nvidia-smi
```

Then here, with the path of that file. The numbers have to be those of the table that `nvidia-smi` printed:

```sh
GPU_XML=$PWD/gpu.xml cargo test a_real_card -- --ignored --nocapture
```

The file holds the serial numbers of the cards and the names of the processes: look before you pass it on.

## Build

```sh
RUSTFLAGS="--remap-path-prefix=${CARGO_HOME:-$HOME/.cargo}=/cargo --remap-path-prefix=$PWD=/src" \
    cargo +nightly-2025-11-21 build --release --locked --target wasm32-unknown-unknown
```

That gives the same bytes in every directory ([why](../../../docs/plugins/AUTHORS.md#a-build-that-others-can-repeat)).
Then sign and install it as [the guide](../../../docs/plugins/AUTHORS.md) says.
