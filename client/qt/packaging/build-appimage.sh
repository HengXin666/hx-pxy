#!/usr/bin/env bash
# Builds dist/HX-Pxy-<version>-<arch>.AppImage and dist/SHA256SUMS:
#   hx-pxyd (Go, CGO_ENABLED=0) + mihomo built from pinned source plus mihomo-patches/ + geo databases (bundle.lock, sha256-checked) + the Qt client (Release),
#   Qt deployed by linuxdeploy + linuxdeploy-plugin-qt, packed by appimagetool (pinned, sha256-checked).
# Run from anywhere; CI runs it on ubuntu-24.04 x86_64 (.github/workflows/client-release.yml).
#
# Environment:
#   HXPXY_APPIMAGE_ARCH   x86_64 (default, the released asset) or aarch64 (local experiments only)
#   HXPXY_EXPECT_VERSION  fail unless project(VERSION) in client/qt/CMakeLists.txt equals this (CI: from the tag)
#   BUILD_DIR, DIST_DIR   default build/appimage and dist under the repo root
#   HXPXY_APPIMAGE_TOOLS  cache dir for the downloaded tools and the mihomo source (default $BUILD_DIR/tools)
#   QMAKE                 qmake of the Qt to deploy (default: qmake6 or qmake on PATH; $QT_ROOT_DIR/bin/qmake)
#   GO                    go binary (default: go on PATH)
#   FETCHCONTENT_SOURCE_DIR_HXUIQT  build against a local HX-UI-Qt checkout instead of fetching the pinned tag
set -euo pipefail

HERE="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd -- "${HERE}/../../.." && pwd)"
QT_SRC="${ROOT}/client/qt"
# shellcheck source=SCRIPTDIR/bundle.lock
. "${HERE}/bundle.lock"

ARCH="${HXPXY_APPIMAGE_ARCH:-x86_64}"
case "${ARCH}" in
    x86_64) GOARCH=amd64 ;;
    aarch64) GOARCH=arm64 ;;
    *) echo "unsupported HXPXY_APPIMAGE_ARCH=${ARCH}" >&2; exit 2 ;;
esac
BUILD_DIR="${BUILD_DIR:-${ROOT}/build/appimage}"
DIST_DIR="${DIST_DIR:-${ROOT}/dist}"
TOOLS="${HXPXY_APPIMAGE_TOOLS:-${BUILD_DIR}/tools}"
GO="${GO:-go}"
APPDIR="${BUILD_DIR}/AppDir"

log() { printf '\033[1m==> %s\033[0m\n' "$*"; }
die() { echo "error: $*" >&2; exit 1; }

# The single version source: project(hx-pxy-client VERSION x.y.z)
VERSION="$(sed -nE 's/^project\(hx-pxy-client VERSION ([0-9]+\.[0-9]+\.[0-9]+[^ )]*).*/\1/p' "${QT_SRC}/CMakeLists.txt")"
[[ -n "${VERSION}" ]] || die "could not read project(VERSION) from client/qt/CMakeLists.txt"
if [[ -n "${HXPXY_EXPECT_VERSION:-}" && "${HXPXY_EXPECT_VERSION}" != "${VERSION}" ]]; then
    die "version mismatch: expected ${HXPXY_EXPECT_VERSION}, client/qt/CMakeLists.txt says ${VERSION}"
fi
OUTPUT_NAME="HX-Pxy-${VERSION}-${ARCH}.AppImage"

# fetch <url> <sha256> <dest>: download once into the tools cache, always verify
fetch() {
    local url="$1" sum="$2" dest="$3"
    if [[ ! -f "${dest}" ]] || ! echo "${sum}  ${dest}" | sha256sum -c --status; then
        log "download ${url}"
        curl --fail --silent --show-error --location --retry 3 --output "${dest}.tmp" "${url}"
        mv "${dest}.tmp" "${dest}"
    fi
    echo "${sum}  ${dest}" | sha256sum -c --quiet || die "sha256 mismatch for ${url}"
}

# fetch_geodata <dest dir>: the pinned geo databases (bundle.lock GEODATA_*), raw.githubusercontent.com first and
# the jsDelivr mirror of the same commit second; whatever is kept matches the pinned sha256
fetch_geodata() {
    local dest="$1" entry name rest upstream sum cached url
    mkdir -p "${dest}" "${TOOLS}/geodata-${GEODATA_COMMIT}"
    while IFS= read -r entry; do
        [[ -n "${entry}" ]] || continue
        name="${entry%%=*}"; rest="${entry#*=}"; upstream="${rest%%:*}"; sum="${rest#*:}"
        cached="${TOOLS}/geodata-${GEODATA_COMMIT}/${upstream}"
        for url in "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/${GEODATA_COMMIT}/${upstream}" \
            "https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@${GEODATA_COMMIT}/${upstream}"; do
            echo "${sum}  ${cached}" | sha256sum -c --status 2>/dev/null && break
            log "download ${url}"
            rm -f "${cached}.tmp"
            curl --fail --silent --show-error --location --retry 3 --output "${cached}.tmp" "${url}" &&
                echo "${sum}  ${cached}.tmp" | sha256sum -c --status && mv "${cached}.tmp" "${cached}" ||
                echo "warning: ${url} failed or did not match its sha256" >&2
        done
        echo "${sum}  ${cached}" | sha256sum -c --quiet || die "no pinned copy of ${upstream} (meta-rules-dat ${GEODATA_COMMIT})"
        install -Dm0644 "${cached}" "${dest}/${name}"
    done <<< "${GEODATA_FILES}"
}

pick() { local name="$1_${ARCH}"; printf '%s' "${!name}"; }

# build_mihomo: the pinned Mihomo source with client/qt/packaging/mihomo-patches applied, built the way upstream
# builds its "compatible" release (GOAMD64=v1, with_gvisor), into ${BUILD_DIR}/mihomo
build_mihomo() {
    local tarball="${TOOLS}/mihomo-${MIHOMO_VERSION}.tar.gz" src="${BUILD_DIR}/mihomo-src" patch
    log "mihomo ${MIHOMO_VERSION} from source + $(ls "${HERE}/mihomo-patches" | wc -l) patch(es)"
    fetch "https://github.com/MetaCubeX/mihomo/archive/refs/tags/${MIHOMO_VERSION}.tar.gz" "${MIHOMO_SOURCE_SHA256}" "${tarball}"
    rm -rf "${src}"
    mkdir -p "${src}"
    tar -xzf "${tarball}" -C "${src}" --strip-components=1
    for patch in "${HERE}/mihomo-patches/"*.patch; do
        patch -d "${src}" -p1 --forward --batch --quiet < "${patch}" || die "mihomo patch does not apply: ${patch}"
    done
    (cd "${src}" && CGO_ENABLED=0 GOOS=linux GOARCH="${GOARCH}" GOAMD64=v1 "${GO}" build -tags with_gvisor -trimpath \
        -buildvcs=false -ldflags "-s -w -buildid= -X github.com/metacubex/mihomo/constant.Version=${MIHOMO_VERSION}-hx" \
        -o "${BUILD_DIR}/mihomo" .)
}

find_qmake() {
    if [[ -n "${QMAKE:-}" ]]; then printf '%s' "${QMAKE}"; return; fi
    if [[ -n "${QT_ROOT_DIR:-}" && -x "${QT_ROOT_DIR}/bin/qmake" ]]; then printf '%s' "${QT_ROOT_DIR}/bin/qmake"; return; fi
    command -v qmake6 || command -v qmake || die "no qmake found; set QMAKE or QT_ROOT_DIR"
}

# The wayland platform plugins load a shell integration (xdg-shell), a graphics integration (wayland-egl) and
# client decorations at runtime; linuxdeploy-plugin-qt deploys none of them, and without xdg-shell Qt falls back
# to xcb on a Wayland session. Copy them next to the deployed plugins with the same $ORIGIN rpath.
deploy_wayland_integrations() {
    local plugdir="$1" qtlibs="$2" dir lib
    [[ -f "${APPDIR}/usr/plugins/platforms/libqwayland.so" || -f "${APPDIR}/usr/plugins/platforms/libqwayland-egl.so" ]] ||
        return 0
    for dir in wayland-shell-integration wayland-graphics-integration-client wayland-decoration-client; do
        [[ -d "${plugdir}/${dir}" ]] || continue
        mkdir -p "${APPDIR}/usr/plugins/${dir}"
        cp -L "${plugdir}/${dir}"/*.so "${APPDIR}/usr/plugins/${dir}/"
        patchelf --set-rpath '$ORIGIN/../../lib' "${APPDIR}/usr/plugins/${dir}"/*.so
    done
    for lib in libQt6WaylandEglClientHwIntegration.so.6 libQt6WlShellIntegration.so.6; do
        [[ -e "${qtlibs}/${lib}" && ! -e "${APPDIR}/usr/lib/${lib}" ]] || continue
        cp -L "${qtlibs}/${lib}" "${APPDIR}/usr/lib/"
        patchelf --set-rpath '$ORIGIN' "${APPDIR}/usr/lib/${lib}"
    done
    [[ -f "${APPDIR}/usr/plugins/wayland-shell-integration/libxdg-shell.so" ]] ||
        die "wayland platform deployed without the xdg-shell integration"
}

main() {
    mkdir -p "${BUILD_DIR}" "${DIST_DIR}" "${TOOLS}"
    rm -rf "${APPDIR}"

    log "hx-pxyd client-v${VERSION} (linux/${GOARCH}, CGO_ENABLED=0)"
    (cd "${ROOT}" && CGO_ENABLED=0 GOOS=linux GOARCH="${GOARCH}" "${GO}" build -trimpath -buildvcs=false \
        -ldflags "-s -w -X main.version=client-v${VERSION}" \
        -o "${BUILD_DIR}/hx-pxyd" ./cmd/hx-pxyd)

    build_mihomo

    log "geo databases (meta-rules-dat ${GEODATA_COMMIT})"
    rm -rf "${BUILD_DIR}/geo"
    fetch_geodata "${BUILD_DIR}/geo"

    log "linuxdeploy ${LINUXDEPLOY_VERSION}, plugin-qt ${LINUXDEPLOY_QT_VERSION}, appimagetool ${APPIMAGETOOL_VERSION}"
    local ld="${TOOLS}/linuxdeploy-${ARCH}.AppImage" ldqt="${TOOLS}/linuxdeploy-plugin-qt-${ARCH}.AppImage"
    fetch "https://github.com/linuxdeploy/linuxdeploy/releases/download/${LINUXDEPLOY_VERSION}/linuxdeploy-${ARCH}.AppImage" \
        "$(pick LINUXDEPLOY_SHA256)" "${ld}"
    fetch "https://github.com/linuxdeploy/linuxdeploy-plugin-qt/releases/download/${LINUXDEPLOY_QT_VERSION}/linuxdeploy-plugin-qt-${ARCH}.AppImage" \
        "$(pick LINUXDEPLOY_QT_SHA256)" "${ldqt}"
    local ait="${TOOLS}/appimagetool-${ARCH}.AppImage"
    fetch "https://github.com/AppImage/appimagetool/releases/download/${APPIMAGETOOL_VERSION}/appimagetool-${ARCH}.AppImage" \
        "$(pick APPIMAGETOOL_SHA256)" "${ait}"
    chmod +x "${ld}" "${ldqt}" "${ait}"

    log "Qt client ${VERSION} (Release)"
    local qmake qt_prefix
    qmake="$(find_qmake)"
    qt_prefix="$("${qmake}" -query QT_INSTALL_PREFIX)"
    cmake -S "${QT_SRC}" -B "${BUILD_DIR}/qt" -G Ninja -DCMAKE_BUILD_TYPE=Release -DHXPXY_TESTS=OFF \
        -DCMAKE_INSTALL_PREFIX=/usr -DCMAKE_PREFIX_PATH="${qt_prefix}" \
        ${FETCHCONTENT_SOURCE_DIR_HXUIQT:+-DFETCHCONTENT_SOURCE_DIR_HXUIQT="${FETCHCONTENT_SOURCE_DIR_HXUIQT}"}
    cmake --build "${BUILD_DIR}/qt"
    DESTDIR="${APPDIR}" cmake --install "${BUILD_DIR}/qt"

    log "AppDir: daemon, mihomo, bundle manifest"
    install -Dm0755 "${BUILD_DIR}/hx-pxyd" "${APPDIR}/usr/bin/hx-pxyd"
    install -Dm0755 "${BUILD_DIR}/mihomo" "${APPDIR}/usr/bin/mihomo"
    mkdir -p "${APPDIR}/usr/share/hx-pxy"
    # hx-pxyd copies the ones the runtime directory lacks on start (<exe>/../share/hx-pxy/geo)
    cp -r "${BUILD_DIR}/geo" "${APPDIR}/usr/share/hx-pxy/geo"
    {
        echo "hx-pxy-client ${VERSION}"
        echo "hx-pxyd $(git -C "${ROOT}" describe --always --dirty 2>/dev/null || echo unknown)"
        echo "mihomo ${MIHOMO_VERSION} source sha256:${MIHOMO_SOURCE_SHA256} patches: $(cd "${HERE}/mihomo-patches" && ls | tr '\n' ' ')"
        echo "geodata meta-rules-dat@${GEODATA_COMMIT}"
    } > "${APPDIR}/usr/share/hx-pxy/bundle.txt"
    cp "${QT_SRC}/assets/icons/hx-pxy-256.png" "${BUILD_DIR}/hx-pxy.png"

    log "linuxdeploy (Qt plugins, QML from client/qt/qml)"
    local platforms="" plugdir
    plugdir="$("${qmake}" -query QT_INSTALL_PLUGINS)"
    # xcb is always deployed; add wayland (Wayland sessions) and offscreen (headless smoke test in CI)
    # when this Qt has them. Qt 6.10+ ships one libqwayland.so in place of -egl / -generic; without it a Wayland
    # session falls back to XWayland, which drops frames on NVIDIA (#123).
    for p in libqwayland.so libqwayland-egl.so libqwayland-generic.so libqoffscreen.so; do
        [[ -f "${plugdir}/platforms/${p}" ]] && platforms="${platforms:+${platforms};}${p}"
    done
    (
        cd "${BUILD_DIR}"
        export APPIMAGE_EXTRACT_AND_RUN=1 # CI runners have no FUSE
        export ARCH VERSION QMAKE="${qmake}"
        # HX-UI-Qt is linked statically, but its QML imports Qt modules (Shapes, Effects, ...) the app's own
        # QML never names: scan its sources too so those Qt modules get deployed
        export QML_SOURCES_PATHS="${QT_SRC}/qml:${BUILD_DIR}/qt/_deps/hxuiqt-src/src/qml"
        [ -n "${FETCHCONTENT_SOURCE_DIR_HXUIQT:-}" ] && QML_SOURCES_PATHS="${QT_SRC}/qml:${FETCHCONTENT_SOURCE_DIR_HXUIQT}/src/qml"
        export EXTRA_PLATFORM_PLUGINS="${platforms}"
        local qtlibs
        qtlibs="$("${qmake}" -query QT_INSTALL_LIBS)"
        export LD_LIBRARY_PATH="${qtlibs}${LD_LIBRARY_PATH:+:${LD_LIBRARY_PATH}}"
        export PATH="${TOOLS}:${PATH}" # linuxdeploy finds plugins by name on PATH
        ln -sf "${ldqt}" "${TOOLS}/linuxdeploy-plugin-qt"
        "${ld}" --appdir "${APPDIR}" \
            --executable "${APPDIR}/usr/bin/hx-pxy-client" \
            --desktop-file "${HERE}/hx-pxy.desktop" \
            --icon-file "${BUILD_DIR}/hx-pxy.png" \
            --custom-apprun "${HERE}/AppRun" \
            --plugin qt
    )
    deploy_wayland_integrations "${plugdir}" "$("${qmake}" -query QT_INSTALL_LIBS)"
    # linuxdeploy links the root icon to its preferred 64 px hicolor size; the AppImage icon (.DirIcon, what
    # file managers show) should be the 256 px one, so pack with appimagetool after fixing it.
    rm -f "${APPDIR}/hx-pxy.png" "${APPDIR}/.DirIcon"
    cp "${BUILD_DIR}/hx-pxy.png" "${APPDIR}/hx-pxy.png"
    ln -s hx-pxy.png "${APPDIR}/.DirIcon"
    file -L "${APPDIR}/.DirIcon" | grep -q '256 x 256' || die ".DirIcon is not the 256 px icon"
    log "appimagetool -> ${OUTPUT_NAME}"
    APPIMAGE_EXTRACT_AND_RUN=1 ARCH="${ARCH}" "${ait}" --no-appstream "${APPDIR}" "${BUILD_DIR}/${OUTPUT_NAME}"

    mv -f "${BUILD_DIR}/${OUTPUT_NAME}" "${DIST_DIR}/${OUTPUT_NAME}"
    (cd "${DIST_DIR}" && sha256sum "${OUTPUT_NAME}" > SHA256SUMS)
    log "done: ${DIST_DIR}/${OUTPUT_NAME}"
    cat "${DIST_DIR}/SHA256SUMS"
}

main "$@"
