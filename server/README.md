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
Authorization: Bearer <ANALYTICS_TOKEN>
-> 200 application/json
```

`/stats` returns 404 unless the token matches `ANALYTICS_TOKEN` from
`/etc/colordwm-analytics.env`. The token is compared in constant time.

## Hardening

- `events.jsonl` is capped (`-max-bytes`, default 64 MiB). Past the cap the server
  answers 503 instead of filling the disk.
- Rate limit: 20 events per minute per IP, burst 10. The limiter keys on the TCP
  peer address, never on a client-supplied header, so it cannot be bypassed by
  spoofing `X-Forwarded-For`. If you put a reverse proxy in front, start the
  service with `-trust-proxy` so the real client address is used.
- Request bodies are capped at 4 KiB, install ids are validated, text fields are
  stripped of control characters and truncated.
- HTTP server has read/write/idle timeouts and a 16 KiB header cap.
- Reports are cached for 15 s (`-report-ttl`) instead of re-reading the log on
  every request.
- Service runs as `colordwm` with an empty capability set except
  `CAP_NET_BIND_SERVICE`, plus a systemd sandbox (strict filesystem, no new
  privileges, syscall filter, no executable memory).

## Deploy

```sh
cd /home/x/colordwm-analytics
./deploy.sh            # builds, installs, enables, starts
```

It prints the generated stats token the first time. Save it.

## Read the numbers

```sh
# over HTTPS, from anywhere
curl -s -H "Authorization: Bearer <token>" https://bblab.lol/stats | jq .

# or on the box, no token needed
sudo -u colordwm /usr/local/bin/colordwm-analytics -data=/var/lib/colordwm-analytics -report
```

## HTTPS

TLS terminates at Cloudflare, not on this box. `cloudflared` runs as its own
systemd service, the collector listens on `127.0.0.1:8080` only, and the tunnel's
public hostname points at `http://localhost:8080`.

Because the only thing that can reach the listener is a local process, the
collector trusts `CF-Connecting-IP` for rate limiting (`-behind-cloudflare`). A
remote client cannot spoof it: the port is not reachable from outside.

Ports 80 and 443 are not used and stay closed in the firewall.

If you ever want to drop Cloudflare and serve directly, run with `-domain=...`
and the binary goes back to issuing its own Let's Encrypt certificate on 80/443.

## Daily digest

Set the webhook once and the server posts a plain daily summary at 09:00 local
time (`-digest-at HH:MM` changes it):

```sh
echo 'DISCORD_WEBHOOK_URL=https://discord.com/api/webhooks/...' | sudo tee -a /etc/colordwm-analytics.env
sudo systemctl restart colordwm-analytics
```

The message is six lines, no emoji, no commentary:

```
colordwm - 2026-12-07
new installs 24h: 2
total installs: 12
active 24h: 3
active 7d: 7
active 30d: 9
```

Preview it without sending:

```sh
sudo -u colordwm /usr/local/bin/colordwm-analytics -data=/var/lib/colordwm-analytics -digest-test
```

## Privacy note

The client sends a random installation id, the app version and the Windows build
once per launch and once a day while running. It is used only to count installs
and active users. No personal data is collected and the server keeps no request
logs.
