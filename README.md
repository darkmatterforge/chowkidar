# Chowkidar

> A watchman for your containers and everything around them. It notices what breaks, fixes what it can, and tells you when it needs you.

[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL%20v3-blue.svg)](https://www.gnu.org/licenses/agpl-3.0)
[![Build](https://github.com/darkmatterforge/chowkidar/actions/workflows/docker-publish.yml/badge.svg)](https://github.com/darkmatterforge/chowkidar/actions/workflows/docker-publish.yml)
[![Docker Pulls](https://img.shields.io/docker/pulls/darkmatterforge/chowkidar)](https://hub.docker.com/r/darkmatterforge/chowkidar)
[![Image Size](https://img.shields.io/docker/image-size/darkmatterforge/chowkidar/latest)](https://hub.docker.com/r/darkmatterforge/chowkidar)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![GitHub Stars](https://img.shields.io/github/stars/darkmatterforge/chowkidar?style=flat)](https://github.com/darkmatterforge/chowkidar/stargazers)

## What it does

- **Watches containers** on one or many Docker hosts and Kubernetes clusters: by their own health checks, or by a script of yours.
- **Watches the rest too**: websites, certificates, PostgreSQL, MySQL, Redis, MongoDB, ports, pings, DNS, your own scripts, and jobs that must report in.
- **Fixes by itself**: restart, start, stop or your script, with a number of tries, a wait after each, and Docker's own restart policy always first.
- **Tells you once**: one message per problem that changes as things happen, quiet nights, a daily summary. Telegram, Discord, Slack, email, ntfy, Pushover, Gotify and webhooks.
- **Updates images** when you want it to, and goes back by itself when the new version isn't healthy. Databases only if you turn that on, with a copy of their data first.
- **Shows the past**: a timeline of every host to drag along, uptime, problems, memory and processor of every app.
- **Leaves things alone** when you say so: one app, a whole check, or a maintenance window.

## Start

```bash
docker run -d \
  --name chowkidar \
  --restart unless-stopped \
  -p 8080:8080 \
  -v ./config:/config \
  -v /var/run/docker.sock:/var/run/docker.sock \
  darkmatterforge/chowkidar:latest
```

Open `http://localhost:8080`, make your account, and add a first check. There is a `docker-compose.yml` too.

## Kubernetes

A cluster is a host like any other: k3s, MicroK8s, Talos, or one in the cloud. Each Deployment, StatefulSet and DaemonSet is one app, called by its namespace and name, as in `media/photos`. It's healthy when every copy it should have is ready. Jobs, pods that belong to nothing, and apps run by a kind of their own aren't shown.

1. Pick what Chowkidar may do, and apply that file from [deploy/kubernetes](deploy/kubernetes):
   - `look.yaml` only looks.
   - `act.yaml` can also restart, stop, start and update apps.

   Neither can read Secrets. The top of each file has the commands that print its token and CA certificate.
2. Under Settings, Hosts, add a host, pick Kubernetes, and paste both.

To run Chowkidar inside the cluster instead, apply `act.yaml` and then `chowkidar.yaml`. It finds that cluster by itself.

What is different from Docker:

- **Checks only tell you**, until you turn on "Let checks fix things here" for that host. Kubernetes already restarts what crashes.
- **Stop** scales an app down to no copies, and Start brings back as many as it had. A DaemonSet can only be restarted.
- **Updates** wait for you when Argo CD, Flux or Helm sets an app's version, because that tool may put the old one back. You can change this for each host or app.
- **An update can't copy the data** in an app's volumes first, as it does on Docker. Databases are only updated by themselves when you turn that on.
- **Only the main container's image** is looked up, not those of sidecars. Private images are downloaded with the cluster's own logins.
- **Memory and processor charts** need a metrics server in the cluster. k3s comes with one.

## Coming from 0.x

Start 1.0 on the same `/config` folder. The first start brings your jobs, hosts, notifications, maintenance windows, sign-in and history across, and says in the log what works differently. The old files stay as they are, so you can go back. Keep `CHOWKIDAR_SECRET_KEY` the same.

## Environment

Everything is set on the page. These few are read when it starts:

| Variable | Default | What it is |
|---|---|---|
| `CHOWKIDAR_SECRET_KEY` | made for you | Seals the passwords in the settings. Without it, a key is made in `/config/data/secret.key`; keep that file with your backups |
| `APP_PATH` | `/config` | Where everything is kept |
| `APP_PORT` | `8080` | The port of the page |
| `DOCKER_HOST` | the socket | Where Docker is, for the first start only |
| `CLUSTER_ADDRESS`, `CLUSTER_TOKEN`, `CLUSTER_CA` | | A Kubernetes cluster to add, for the first start only. The certificate is base64, as in a kubeconfig |
| `WEB_ADDRESS` | | The address people open, for links and single sign-on. Set again on every start |
| `SSO_ISSUER`, `SSO_CLIENT_ID`, `SSO_CLIENT_SECRET` | | Your OpenID Connect server, instead of filling it in on the page. Set again on every start |
| `SSO_NAME` | | What the button on the sign-in page says |
| `SSO_ADMINS`, `SSO_READERS` | | Groups on that server, separated by commas, whose people get the Admin or the Read only group |
| `SSO_NEWCOMERS` | `Read only` | The access group of anyone else that server lets through, or `nobody` to keep them out |
| `SSO_GROUPS_CLAIM`, `SSO_SCOPES` | `groups` | Where that server lists someone's groups, and scopes to ask for beside `openid profile email` |
| `WATCH_ONLY` | `false` | `true` for a second copy beside the one in charge: it restarts, updates and sends nothing by itself. An update you press is still made, after asking |
| `CONTAINER_NAME`, `CONTAINER_LABEL`, `CONTAINER_ENV_VAR` | | Make a first check for these containers, for the first start only |

## People, single sign-on and keys

The first account may do everything. Under Settings, People you add others, each in an access group that says what they may do. There are two to begin with, and you can add your own:

| Group | May |
|---|---|
| Admin | Everything |
| Read only | See the dashboard, every app and its history |

A group of your own can also be allowed to look and act: restart, stop, pause and update apps, but not change the settings.

**Single sign-on** works with any OpenID Connect server, such as authentik, Keycloak, Authelia, Entra ID or Google. Fill it in under Settings, Account, and give that server the address shown there to send people back to. The first time someone comes in, their account is made by itself:

- Each access group can name groups on your server. Whoever is in one of them there gets that access group, and it follows along when it changes there. With several, the one that may do the most counts.
- Anyone in none of them gets the group for new people, Read only unless you change it. Choose to keep them out when strangers can make an account on that server.
- Someone who already has a password here under the same name becomes one person with it, as long as both may do the same. They then stay in the group you chose here, and both ways in keep working.
- A server that keeps groups elsewhere, such as Keycloak's `realm_access.roles`, needs that name filled in.

Someone with a password must always be able to do everything, so that you aren't locked out when that server is away.

**Keys** let a script or another app in. Make one under Settings, Account, and send it as `Authorization: Bearer <key>`. One that may only look can read, for example, `/api/apps`; one that may act can also restart, pause and update. No key can read or change the settings.

A Telegram agent can put a Restart button in its messages that works right in the chat. That needs a bot nothing else listens to, because Telegram gives each press to one listener only.

## Safety

Anyone who can open the page can control your containers, so it asks for a sign-in; put it behind HTTPS when it leaves your network. Passwords and tokens are kept encrypted and never sent to the browser. For less access to Docker, use the socket proxy in `docker-compose.yml`.

## For developers

| | |
|---|---|
| `./dev.sh` | Runs it from the source, with pages that change as you save |
| `./check.sh` | Everything a change must pass |
| `./test.sh` | Works through the pages in a browser, with a real Docker |
| `./test-cluster.sh` | Tries it in the Kubernetes cluster that `kubectl` points at |
| `./build.sh` | Builds the image |
| `./production.sh` | Starts or updates it with docker compose |

How the code is laid out, and its rules, are in [AGENTS.md](AGENTS.md).

## Unraid

Install it from Community Applications, map `/mnt/user/appdata/chowkidar` to `/config`.

## License

[AGPL-3.0](LICENSE) — Copyright (C) 2026 Dark Matter Forge.

You may use and build on this software, but any modified version must remain open source under the same terms. See [NOTICE](NOTICE) for full usage terms and trademark information.
