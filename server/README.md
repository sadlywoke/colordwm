# colordwm analytics collector

Minimal, self-hosted usage counter for colordwm. It answers two questions and
nothing else:

- how many people installed it (`total_installs`)
- how many are actively using it (`active_24h` / `active_7d` / `active_30d`)

No IPs, no hardware IDs, no geographic data, no per-user history beyond a random
install id the client generates once.

## Layout

| File | Purpose |
| --- | --- |
| `main.go` | server, storage, report |
| `colordwm-analytics.service` | systemd unit (unprivileged user, hardened) |
| `deploy.sh` | build + install on Debian |

Data lives in `/var/lib/colordwm-analytics/events.jsonl` — append-only JSON lines,
one per event. Back it up by copying that file. Delete it to start over.

## API

```
POST /v1/ping
{"id":"<random uuid>","e":"launch","v":"1.0.9","o":"26100","a":"x64"}
-> 204

GET /stats?token=<ANALYTICS_TOKEN>
-> 200 application/json
```

`/stats` returns 404 unless the token matches `ANALYTICS_TOKEN` from
`/etc/colordwm-analytics.env`.

## Deploy

```sh
cd /home/x/colordwm-analytics
./deploy.sh            # builds, installs, enables, starts
```

It prints the generated stats token the first time. Save it.

## Read the numbers

```sh
# over HTTP, from anywhere
curl -s "https://79-108-164-168.sslip.io/stats?token=<token>" | jq .

# or on the box, no token needed
sudo -u colordwm /usr/local/bin/colordwm-analytics -data=/var/lib/colordwm-analytics -report
```

## HTTPS

`sslip.io` resolves `79-108-164-168.sslip.io` back to this server's IP, so Let's
Encrypt can issue a real certificate without owning a domain. The binary handles
the ACME challenge itself (port 80) and serves TLS on 443. Certificates are
cached in `/var/lib/colordwm-analytics/certs`.

If the IP ever changes, update `-domain` in the unit to match, or point a real
domain at the box and set `ACME_DOMAIN` before running `deploy.sh`.

Open ports `80` and `443` in the firewall:

```sh
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
```

## Privacy note for the README of the app

> colordwm sends a random installation id, the app version and the Windows build
> to the author's server once per launch and once a day while running. It is used
> only to count installs and active users. No personal data is collected.
