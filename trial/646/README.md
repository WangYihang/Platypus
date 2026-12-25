# Trial for #646: a direct connection

Throwaway code, not part of the product and not built with it. What came of it
is in [the design note](../../docs/design/direct-connection.md). It copies
made-up bytes: it reads no file, runs no command and needs no root.

## Try it on real networks

Three programs from one file, with the same secret. Build it here, and for the
system of each machine:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o direct .   # or darwin, windows, arm64
export TRIAL_SECRET=some-long-words                           # on all three
```

1. **Relay**, on a machine that both others reach, such as the one of the
   server. Open TCP 7646, UDP 7646 and UDP 7647 there: `./direct relay -relay :7646`
2. **Host**, on a host behind NAT: `./direct host -relay RELAY:7646`
3. **Your computer**, from each network of interest (at home, over a phone, at
   work): `./direct home -relay RELAY:7646`

The third takes about a minute and ends by itself. It prints the kind of NAT on
both sides, how many of 5 tries went direct and how soon, and the speed of both
ways; no addresses. It copies 20 MiB through the relay and 100 MiB directly;
`-size` changes that. `-many` on host and computer tries harder with one hard
NAT, and opens 256 ports for it. Stop the first two with Ctrl+C, and close the
ports again.

Whoever has the secret can use the relay, and each side learns the addresses of
the other. The connection to the relay is not encrypted. So use it for the
test only.

## The laboratory

`lab/networks.py` builds the networks that people have, of namespaces with
nftables on one Linux: home router, carrier-grade NAT, phone hotspot, office,
cloud, VPN, IPv6, and lines with loss, delay, jitter or slow UDP. It needs root,
Python 3 and `nft`, and `cubic` and `bbr` in the sysctl
`net.ipv4.tcp_allowed_congestion_control`.

```bash
go build -o direct . && go build -o line ./lab/line
cd lab
python3 run.py ../direct ../line reach.jsonl reach              # 5 minutes: which pairs go direct
TCP=cubic python3 run.py ../direct ../line speed.jsonl speed    # half an hour: copies that may and may not
TCP=bbr python3 run.py ../direct ../line bad.jsonl bad          # an hour: the same on bad lines
```

A last word chooses cases by a part of the name: `reach "hotspot > home"`. `JOBS`
is how many run at once; with the server on 100 Mbit/s leave it at 1.

`lab/product.py DIRECTORY ../line product.jsonl` does it with the product itself: it starts
`platypus-server`, `platypus-agent` and `platypus-cli` from DIRECTORY and compares
`cp --no-direct` with `cp`, both directions, and every byte (25 minutes).

The IPv6 cases need a kernel with IPv6; `run.py` does only these there. The machine
of the trial had none, so they ran in QEMU without hardware help: their
times are too long. `lab.py` and `extra.py`, which made the first table, are in
the history of the repository.
