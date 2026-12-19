#!/usr/bin/env bash
# Installs a built HX-Pxy AppImage the way the other apps in ~/Apps are installed:
#   <apps>/HX-Pxy-<version>-x86_64.AppImage, the stable symlink <apps>/HX-Pxy.AppImage,
#   ~/.local/share/applications/hx-pxy.desktop (Exec = the symlink), hicolor icons extracted from the AppImage.
# The in-app updater later drops the next version next to it and repoints the symlink (src/update/installer.cpp),
# so the menu entry never needs rewriting.
#
# usage: install-local.sh [--apps-dir DIR] <HX-Pxy-x.y.z-x86_64.AppImage>
#   --apps-dir / HX_APPS_DIR   default ~/Apps (/home/hx/Apps on the author's desktop)
set -euo pipefail

APPS_DIR="${HX_APPS_DIR:-${HOME}/Apps}"
DATA_HOME="${XDG_DATA_HOME:-${HOME}/.local/share}"
CONFIG_HOME="${XDG_CONFIG_HOME:-${HOME}/.config}"
LINK_NAME="HX-Pxy.AppImage"

usage() { sed -n '2,9p' "$0" | sed 's/^# \{0,1\}//'; exit "${1:-0}"; }
die() { echo "error: $*" >&2; exit 1; }

src=""
while [[ $# -gt 0 ]]; do
    case "$1" in
        --apps-dir) APPS_DIR="${2:?--apps-dir needs a directory}"; shift 2 ;;
        -h|--help) usage 0 ;;
        -*) die "unknown option $1" ;;
        *) [[ -z "${src}" ]] || die "only one AppImage"; src="$1"; shift ;;
    esac
done
[[ -n "${src}" ]] || usage 2
[[ -f "${src}" ]] || die "no such file: ${src}"
name="$(basename -- "${src}")"
[[ "${name}" =~ ^HX-Pxy-[0-9]+\.[0-9]+\.[0-9]+.*\.AppImage$ ]] || die "expected HX-Pxy-<version>-<arch>.AppImage, got ${name}"

mkdir -p "${APPS_DIR}"
dest="${APPS_DIR}/${name}"
if [[ "$(readlink -f -- "${src}")" != "$(readlink -f -- "${dest}" 2>/dev/null || true)" ]]; then
    cp -f -- "${src}" "${dest}.tmp"
    mv -f -- "${dest}.tmp" "${dest}"
fi
chmod 0755 "${dest}"
# relative target: the directory can move without breaking the link
ln -sfn -- "${name}" "${APPS_DIR}/${LINK_NAME}"
link="${APPS_DIR}/${LINK_NAME}"
echo "installed ${dest}"
echo "stable entry ${link} -> ${name}"

# Icons: --appimage-extract needs no FUSE; it only works on a matching CPU, otherwise keep what is there.
tmp="$(mktemp -d)"
trap 'rm -rf "${tmp}"' EXIT
if (cd "${tmp}" && "${dest}" --appimage-extract 'usr/share/icons/hicolor/*/apps/hx-pxy.png' >/dev/null 2>&1); then
    for icon in "${tmp}"/squashfs-root/usr/share/icons/hicolor/*/apps/hx-pxy.png; do
        [[ -f "${icon}" ]] || continue
        size="$(basename "$(dirname "$(dirname "${icon}")")")"
        install -Dm0644 "${icon}" "${DATA_HOME}/icons/hicolor/${size}/apps/hx-pxy.png"
    done
    echo "icons in ${DATA_HOME}/icons/hicolor/*/apps/hx-pxy.png"
else
    echo "warning: could not extract icons from ${name} (different CPU?); the menu entry falls back to a generic icon" >&2
fi

desktop="${DATA_HOME}/applications/hx-pxy.desktop"
mkdir -p "$(dirname "${desktop}")"
cat > "${desktop}.tmp" <<DESKTOP
[Desktop Entry]
Type=Application
Name=HX-Pxy
GenericName=代理客户端
Comment=hx-pxy 桌面客户端: 托盘网速, 模式, 系统代理与 TUN, 代理组, 连接与日志
Exec="${link}"
TryExec=${link}
Icon=hx-pxy
Terminal=false
Categories=Network;Qt;
Keywords=proxy;clash;mihomo;tun;hx-pxy;
StartupWMClass=hx-pxy-client
StartupNotify=true
DESKTOP
mv -f "${desktop}.tmp" "${desktop}"
echo "menu entry ${desktop}"

# 登录时启动 writes the AppImage's real path; point it at the stable link instead.
autostart="${CONFIG_HOME}/autostart/hx-pxy-client.desktop"
if [[ -f "${autostart}" ]] && grep -qE '^Exec=.*HX-Pxy-[^/]*\.AppImage' "${autostart}"; then
    sed -i -E "s#^Exec=\"?[^\"]*HX-Pxy-[^/\"]*\.AppImage\"?#Exec=\"${link}\"#" "${autostart}"
    echo "autostart ${autostart} -> ${link}"
fi

if command -v update-desktop-database >/dev/null; then
    update-desktop-database -q "${DATA_HOME}/applications" || true
fi
if command -v gtk-update-icon-cache >/dev/null; then
    gtk-update-icon-cache -q -t "${DATA_HOME}/icons/hicolor" 2>/dev/null || true
fi
