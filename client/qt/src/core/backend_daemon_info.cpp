// Backend: what the daemon is (GET /api/v1/system/info, CLIENT_API §1.1), read on every (re)connect (#111).
#include <QJsonDocument>
#include <QJsonObject>

#include "api/api_client.h"
#include "app/instance_protocol.h"
#include "core/backend.h"
#include "daemon/launch_plan.h"
#include "hxpxy_version.h"

void Backend::refreshDaemonInfo() {
    m_infoApi->setBaseUrl(m_api->baseUrl());
    m_infoApi->setToken(m_api->token());
    m_infoApi->get(QStringLiteral("/system/info"), this, [this](const api::Reply &r) {
        // an older daemon without the route (404) is no error here: it simply says nothing
        const api::DaemonInfo info = r.ok() ? api::DaemonInfo::fromJson(r.json().object()) : api::DaemonInfo{};
        if (info == m_daemonInfo) return;
        m_daemonInfo = info;
        emit daemonInfoChanged();
    });
}

QString Backend::daemonVersion() const {
    const QString v = hxpxy::daemon::normalizedVersion(m_daemonInfo.version);
    return hxpxy::daemon::isReleaseVersion(v) ? QStringLiteral("v") + v : v;
}

bool Backend::daemonNewer() const {
    return hxpxy::daemon::isReleaseVersion(m_daemonInfo.version) &&
           instance::compareVersions(hxpxy::daemon::normalizedVersion(m_daemonInfo.version), QStringLiteral(HXPXY_VERSION)) > 0;
}
