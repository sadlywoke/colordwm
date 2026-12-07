#!/bin/sh
# Build and install the collector on Debian. Run from this directory.
set -eu

DOMAIN="${ACME_DOMAIN:-79-108-164-168.sslip.io}"

go build -trimpath -ldflags "-s -w" -o colordwm-analytics .

sudo install -m 0755 colordwm-analytics /usr/local/bin/colordwm-analytics
sudo install -m 0644 colordwm-analytics.service /etc/systemd/system/colordwm-analytics.service

if [ ! -f /etc/colordwm-analytics.env ]; then
  TOKEN="$(head -c 24 /dev/urandom | base64 | tr -d '/+=' | head -c 32)"
  sudo sh -c "printf 'ANALYTICS_TOKEN=%s\n' '$TOKEN' > /etc/colordwm-analytics.env"
  sudo chmod 0600 /etc/colordwm-analytics.env
  echo "generated stats token: $TOKEN"
fi

sudo sed -i "s|-domain=[^ ]*|-domain=${DOMAIN}|" /etc/systemd/system/colordwm-analytics.service
sudo systemctl daemon-reload
sudo systemctl enable --now colordwm-analytics
sudo systemctl restart colordwm-analytics
sleep 1
sudo systemctl --no-pager --lines=10 status colordwm-analytics || true
