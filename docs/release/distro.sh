#!/bin/sh
# Starts the release in a clean container, under Xvfb and a software
# Vulkan driver, and prints whether it reached the main menu. The archive is
# mounted on /rel; the argument names the package manager. See
# compatibility.md.
set -e
exec 3>&1 >/tmp/setup.log 2>&1
case "$1" in
 apt) export DEBIAN_FRONTEND=noninteractive; apt-get update; apt-get install -y --no-install-recommends xvfb xauth mesa-vulkan-drivers libvulkan1 libx11-6 libxext6 libxkbcommon0 libxkbcommon-x11-0 libegl1 libgl1 ;;
 dnf) dnf install -y xorg-x11-server-Xvfb mesa-vulkan-drivers vulkan-loader libxkbcommon libxkbcommon-x11 libX11 mesa-libEGL procps-ng ;;
 pacman) pacman -Syu --noconfirm xorg-server-xvfb vulkan-swrast vulkan-icd-loader libxkbcommon libxkbcommon-x11 libx11 mesa ;;
 zypper) zypper -n install xorg-x11-server-Xvfb Mesa-vulkan-device-select libvulkan1 libvulkan_lvp libxkbcommon0 libxkbcommon-x11-0 libX11-6 Mesa-libEGL1 ;;
 apk) apk add xvfb mesa-vulkan-swrast vulkan-loader libxkbcommon libx11 ;;
esac || { echo "setup failed" >&3; tail -5 /tmp/setup.log >&3; exit 1; }
exec >&3 2>&1
. /etc/os-release; echo "$PRETTY_NAME; $( (ldd --version 2>&1 || true) | head -1)"
Xvfb :9 -screen 0 1280x720x24 >/dev/null 2>&1 & sleep 2
export DISPLAY=:9 HOME=/tmp/home XDG_RUNTIME_DIR=/tmp/run; mkdir -p $HOME $XDG_RUNTIME_DIR /tmp/game; chmod 700 $XDG_RUNTIME_DIR
cp -r /rel/* /tmp/game; cd /tmp/game
set +e
./waterworks >/tmp/out 2>&1 & P=$!
for i in $(seq 40); do grep -q 'msg="main menu"' /tmp/out && break; kill -0 $P 2>/dev/null || break; sleep .5; done
grep 'adapter selected\|main menu\|rror' /tmp/out | cut -c1-260 | head -5
kill -TERM $P 2>/dev/null; wait $P; echo "exit $?"; [ -s /tmp/out ] || echo "no output"; grep -q "main menu" /tmp/out || tail -5 /tmp/out
