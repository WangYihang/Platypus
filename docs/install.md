# Install

There are four ways to run the server. If you only want to look at Platypus, start
with the [demo in containers](#just-have-a-look), which you can remove with one command.

| Way | Take it when |
|---|---|
| [One file](#one-file) | You want to try it, or run it as a service without containers |
| [Docker](#docker) | You have Docker and want one container |
| [Docker Compose](#docker-compose) | You want to keep it running with Docker |
| [Helm](#helm) | You have a Kubernetes cluster |

All of them install 2.0.0-rc.1, which is a test version: try it on a private
network and keep it off the open internet. The next release brings security
improvements.

Put the name or address of your server in place of `platypus.example.com`:
browsers and hosts must reach it there on port 9443, and it goes into every
install command for a host. The server makes its own certificate, so the
browser warns you once.

## One file

Linux and macOS, amd64 and arm64.

```bash
curl -fsSL https://raw.githubusercontent.com/WangYihang/Platypus/main/scripts/install.sh | sh
platypus-server
```

**First admin.** The server prints its address and a secret. Open the address
and paste the secret, which is the part after `#bootstrap=`. It is also in
`./data/bootstrap.secret`.

**Data and key.** Both are in `./data`, below the folder you started it in. The
key `./data/ca.kek` decrypts the keys of the server's CA. That is fine for
trying it out.

**Keep it running (Linux with systemd).** This sets up a service with data and
key in separate places: `/var/lib/platypus` and `/etc/platypus/ca.kek`. It
starts empty, without what is in `./data`.

```bash
sudo platypus-server install --external-addr platypus.example.com:9443
sudo cat /var/lib/platypus/bootstrap.secret
```

**Upgrade.** [Back up](upgrading.md) first. Run the `curl` command again, then
start the server again; as a service with
`sudo systemctl restart platypus-server`.

**Remove.** Stop the server and delete the program and the data:

```bash
sudo rm /usr/local/bin/platypus-server
rm -r data
```

Of the service, all data and the key included:

```bash
sudo systemctl disable --now platypus-server
sudo rm -rf /etc/systemd/system/platypus-server.service /etc/platypus /var/lib/platypus /var/lib/private/platypus
```

Full guide: [quickstart](quickstart.md).

## Docker

```bash
docker run -d --name platypus --restart unless-stopped --stop-timeout 40 \
  -p 9443:9443 -v platypus_data:/app/data \
  -e PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 \
  ghcr.io/wangyihang/platypus-server:v2.0.0-rc.1
```

**First admin.** Open `https://platypus.example.com:9443` and paste the secret
that this prints:

```bash
docker cp platypus:/app/data/bootstrap.secret - | tar -xO
```

**Data and key.** Both are in the volume `platypus_data`. Whoever gets a copy of
that volume also has the key, `ca.kek`, which decrypts the keys of the server's
CA. If that matters, take [Docker Compose](#docker-compose), which keeps them
apart.

**Upgrade.** [Back up](upgrading.md) first. Then remove the container, which
keeps the volume, and run the first command with the new version:

```bash
docker stop platypus && docker rm platypus
```

**Remove**, all data included:

```bash
docker rm -f platypus
docker volume rm platypus_data
```

## Docker Compose

In an empty folder:

```bash
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/deploy/compose/quick/compose.yaml
echo PLATYPUS_EXTERNAL_ADDR=platypus.example.com:9443 > .env
docker compose up -d --wait
```

**First admin.** Open `https://platypus.example.com:9443` and paste the secret
that this prints:

```bash
docker compose cp platypus-server:/app/data/bootstrap.secret - | tar -xO
```

**Data and key.** The server makes the key by itself and keeps it on a volume of
its own, `platypus_platypus_key`; the data is in `platypus_platypus_data`. So a
copy of the data alone does not decrypt the keys of the server's CA. Without the
key they are lost, so keep a copy of it somewhere else:

```bash
docker compose cp platypus-server:/home/nonroot/ca.kek - | tar -xO
```

**Upgrade.** [Back up](upgrading.md) first. The file names the newest release,
so fetch it again and start it:

```bash
curl -fsSLO https://raw.githubusercontent.com/WangYihang/Platypus/main/deploy/compose/quick/compose.yaml
docker compose up -d --wait
```

**Remove**, all data and the key included:

```bash
docker compose down --volumes
```

For production, with your own key, automatic HTTPS and monitoring, take the
[full Compose setup](deploy-compose.md). It can
[go on with the data of this one](deploy-compose.md#from-the-quick-file).

## Helm

You need `helm` 3.14 or later, `git`, a default StorageClass and a cluster that gives a
LoadBalancer an address. The chart cannot be pulled yet, so for now it comes
from a checkout:

```bash
git clone --depth 1 --branch v2.0.0-rc.1 https://github.com/WangYihang/Platypus
Platypus/deploy/helm/deps.sh
helm install platypus Platypus/deploy/helm/platypus -n platypus --create-namespace \
  --set externalAddr=platypus.example.com:9443 --set service.type=LoadBalancer \
  --set observability.enabled=false
```

From 2.0.0-rc.2 on, which is not released yet, the first two commands go away
and the chart is `oci://ghcr.io/wangyihang/charts/platypus`.

**First admin.** Point the name at the address of the service
(`kubectl -n platypus get service platypus`), open
`https://platypus.example.com:9443` and paste the secret that this prints:

```bash
kubectl -n platypus rollout status statefulset/platypus
kubectl -n platypus debug -q -i platypus-0 --image=busybox:1.37 \
  --target=platypus --profile=restricted -- cat /proc/1/root/app/data/bootstrap.secret
```

**Data and key.** The data is on a volume, the key in the Secret `platypus-kek`.
Without the key the keys of the server's CA are lost, so keep a copy of it
somewhere else.

**Upgrade.** [Back up](upgrading.md) first. Then, with the chart of the new
release:

```bash
helm upgrade platypus Platypus/deploy/helm/platypus -n platypus --reset-then-reuse-values
```

**Remove**, all data and the key included:

```bash
helm uninstall platypus -n platypus
kubectl delete namespace platypus
```

Ingress, your own certificate, several replicas and monitoring are in
[Deploying on Kubernetes](deploy-kubernetes.md).

## Just have a look

[deploy/compose/demo/compose.yaml](../deploy/compose/demo/compose.yaml) starts
the server and three demo hosts in containers, on your own computer only. It
needs Docker 28 or later. The hosts hold invented mistakes for Platypus to find.
[Where to look, what the containers may do and what leaves your
computer](https://platypus.execve.workers.dev/try/) is on a page of its own.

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

## Add the first host

In the web UI, open the project and choose **Enroll agent**. It gives you one
command to run on the host. The Docker image has the agents in it; with one file
or Helm, the server fetches them from GitHub when they are first needed. The host
then waits under *Hosts* until you
**Approve** it.

Platypus sends usage statistics only if an administrator agrees. [What they
are](https://platypus.execve.workers.dev/usage-statistics/) is on a page of its
own.

With no machine at hand, a container can be the host, on any machine with
Docker. This opens a shell in one; paste the command from the server there:

```sh
docker run --rm -it --hostname guest-1 --cap-drop ALL --security-opt no-new-privileges --memory 256m --pids-limit 200 buildpack-deps:26.04-curl
```

`exit` ends and removes the container. The host stays in the list as offline;
open it and choose **Archive host** to take it out.
