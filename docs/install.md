# Install

There are four ways to run the server:

| Way | Take it when |
|---|---|
| [One file](#one-file) | You want to try it, or run it as a service without containers |
| [Docker](#docker) | You have Docker and want one container |
| [Docker Compose](#docker-compose) | You want to keep it running with Docker |
| [Helm](#helm) | You have a Kubernetes cluster |

Put the name or address of your server in place of `platypus.example.com`:
browsers and hosts must reach it there on port 9443. The server makes its own
certificate, so the browser warns you once. Read [hardening](hardening.md)
before the server faces a network that you do not trust.

## One file

Linux and macOS, amd64 and arm64.

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh
platypus-server
```

**First admin.** The server prints its address and a secret. Open the address
and paste the secret, which is the part after `#bootstrap=`.

**Keep it running (Linux with systemd).** Stop the server that you started, then
set up a service. It starts with no data:

```bash
sudo platypus-server install --external-addr platypus.example.com:9443
```

Open `https://platypus.example.com:9443` and paste the secret that this prints,
a few seconds later:

```bash
sudo cat /var/lib/platypus/bootstrap.secret
```

**Upgrade.** [Back up](backup.md) first. Run the `curl` command again, then
start the server again; as a service with
`sudo systemctl restart platypus-server`.

Full guide: [quickstart](quickstart.md).

## Docker

```bash
docker run -d --name platypus --restart unless-stopped --stop-timeout 40 \
  -p 9443:9443 -p 9443:9443/udp -v platypus_data:/app/data \
  -e PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 \
  ghcr.io/wangyihang/platypus-server:v2.11.0
```

**First admin.** Open `https://platypus.example.com:9443` and paste the secret
that this prints:

```bash
docker cp platypus:/app/data/bootstrap.secret - | tar -xO
```

**Upgrade.** [Back up](backup.md) first. Remove the container with
`docker stop platypus && docker rm platypus`, which keeps the data, and run the
first command with the new version.

## Docker Compose

In an empty folder:

```bash
curl -fsSLO https://github.com/WangYihang/Platypus/releases/latest/download/compose.yaml
echo PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 > .env
docker compose up -d --wait
```

**First admin.** Open `https://platypus.example.com:9443` and paste the secret
that this prints:

```bash
docker compose cp platypus-server:/app/data/bootstrap.secret - | tar -xO
```

**Upgrade.** Take the [script](upgrading.md#with-one-command), which also backs up.

Full guide, with automatic HTTPS and monitoring:
[Deploying with Docker Compose](deploy-compose.md).

## Helm

You need `helm` 3.14 or later, a default StorageClass and a cluster that gives a
LoadBalancer an address:

```bash
helm install platypus oci://ghcr.io/wangyihang/charts/platypus --version 2.11.0 \
  -n platypus --create-namespace \
  --set externalAddr=platypus.example.com:9443 --set service.type=LoadBalancer \
  --set observability.enabled=false
```

**First admin.** Point the name at the address of the service
(`kubectl -n platypus get service platypus`), open
`https://platypus.example.com:9443` and paste the secret that this prints:

```bash
kubectl -n platypus rollout status statefulset/platypus
kubectl -n platypus debug -q -i platypus-0 --image=busybox:1.37 \
  --target=platypus --profile=restricted -- cat /proc/1/root/app/data/bootstrap.secret
```

**Upgrade.** [Back up](backup.md) first. Then:

```bash
helm upgrade platypus oci://ghcr.io/wangyihang/charts/platypus --version <new version> \
  -n platypus --reset-then-reuse-values
```

Full guide, with Ingress and your own certificate:
[Deploying on Kubernetes](deploy-kubernetes.md).

## Add the first host

In the web UI, open the project and choose **Enroll agent**. It gives you one
command to run on the host. With one file, the server needs GitHub for this,
to fetch the agent. The host then waits under *Hosts* until you
**Approve** it.

With no machine at hand, a container can be the host, on any machine with
Docker. This opens a shell in one; paste the command from the server there:

```sh
docker run --rm -it --hostname guest-1 --cap-drop ALL --security-opt no-new-privileges --memory 256m --pids-limit 200 buildpack-deps:26.04-curl
```

`exit` ends and removes the container. The host stays in the list as offline;
open it and choose **Archive host** to take it out.

## Back up

Set up a [backup](backup.md) once you have hosts. If the key that encrypts the
keys of the server's CA is lost, every agent has to be installed again; a backup
has it. [Where the data and the key are](configuration.md#where-the-data-and-the-key-are).

## Just have a look

[deploy/compose/demo/compose.yaml](../deploy/compose/demo/compose.yaml) starts
the server and three demo hosts in containers, on your own computer only. It
needs Docker 28 or later. [What the containers may do and what leaves your
computer](https://platypus.overflow.host/try/) is on a page of its own.

<details><summary>Commands</summary>

In an empty folder (in Windows PowerShell with `curl.exe` in place of `curl`):

```sh
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/deploy/compose/demo/compose.yaml
docker compose up -d
```

Open `https://localhost:9443` and log in with the username and the password that
this prints:

```sh
docker compose logs password
```

**Remove**, all data included:

```sh
docker compose down --volumes
```

The same with the downloaded images, except those that other containers use:

```sh
docker compose down --volumes --rmi all
```

</details>

## Remove

These commands delete the server with all data and its key. Downloaded images
stay. The agents stay on
the hosts: [remove the hosts](agent-link.md#stopping-an-agent-or-removing-a-host)
in the web UI first, while they are online.

<details><summary>One file</summary>

Stop the server. In the folder you started it in:

```bash
sudo rm /usr/local/bin/platypus-server
rm -r data
```

</details>

<details><summary>One file, as a service</summary>

```bash
sudo systemctl disable --now platypus-server
sudo rm -rf /etc/systemd/system/platypus-server.service /etc/platypus /var/lib/platypus /var/lib/private/platypus
sudo rm -f /usr/local/bin/platypus-server /usr/local/bin/platypus-server.old
```

</details>

<details><summary>Docker</summary>

```bash
docker rm -f platypus
docker volume rm platypus_data
```

</details>

<details><summary>Docker Compose</summary>

In the folder of `compose.yaml`:

```bash
docker compose down --volumes
```

</details>

<details><summary>Helm</summary>

```bash
helm uninstall platypus -n platypus
kubectl delete namespace platypus
```

</details>
