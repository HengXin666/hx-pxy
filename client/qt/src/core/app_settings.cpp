#include "core/app_settings.h"

#include "api/token_source.h"
#include "core/autostart.h"

#include <QtGlobal>

namespace {
constexpr auto kDefaultLatencyUrl = "https://www.gstatic.com/generate_204";
}

AppSettings::AppSettings(QObject *parent)
    : QObject(parent), m_s(QSettings::IniFormat, QSettings::UserScope, "HX", "hx-pxy-client") {}

QString AppSettings::baseUrl() const { return m_s.value("connection/baseUrl").toString(); }

void AppSettings::setBaseUrl(const QString &u) {
    if (u.trimmed() == baseUrl()) return;
    m_s.setValue("connection/baseUrl", u.trimmed());
    emit connectionChanged();
}

QString AppSettings::tokenFile() const { return m_s.value("connection/tokenFile").toString(); }

void AppSettings::setTokenFile(const QString &f) {
    if (f.trimmed() == tokenFile()) return;
    m_s.setValue("connection/tokenFile", f.trimmed());
    emit connectionChanged();
}

QString AppSettings::effectiveBaseUrl() const {
    return api::resolveBaseUrl(baseUrl().isEmpty() ? m_sessionUrl : baseUrl());
}

QString AppSettings::effectiveTokenFile() const {
    if (!m_sessionToken.isEmpty() && !tokenFromEnv() && tokenFile().isEmpty()) return m_sessionToken;
    return api::resolveTokenFile(tokenFile());
}

void AppSettings::setSessionConnection(const QString &url, const QString &tokenFile) {
    if (url == m_sessionUrl && tokenFile == m_sessionToken) return;
    m_sessionUrl = url;
    m_sessionToken = tokenFile;
    emit connectionChanged();
}
bool AppSettings::urlFromEnv() const { return !qEnvironmentVariableIsEmpty("HX_PXY_URL"); }
bool AppSettings::tokenFromEnv() const { return !qEnvironmentVariableIsEmpty("HX_PXY_CLIENT_TOKEN_FILE"); }

QString AppSettings::theme() const {
    if (!m_themeOverride.isEmpty()) return m_themeOverride;
    return m_s.value("ui/theme", "system").toString();
}

void AppSettings::setTheme(const QString &t) {
    m_themeOverride.clear();
    if (t == m_s.value("ui/theme", "system").toString()) {
        emit themeChanged();
        return;
    }
    m_s.setValue("ui/theme", t);
    emit themeChanged();
}

void AppSettings::overrideTheme(const QString &t) {
    m_themeOverride = t;
    emit themeChanged();
}

QString AppSettings::latencyUrl() const { return m_s.value("latency/url", kDefaultLatencyUrl).toString(); }

void AppSettings::setLatencyUrl(const QString &u) {
    const QString v = u.trimmed().isEmpty() ? QString::fromLatin1(kDefaultLatencyUrl) : u.trimmed();
    if (v == latencyUrl()) return;
    m_s.setValue("latency/url", v);
    emit latencyChanged();
}

int AppSettings::latencyTimeoutMs() const { return m_s.value("latency/timeoutMs", 5000).toInt(); }

void AppSettings::setLatencyTimeoutMs(int ms) {
    ms = qBound(500, ms, 30000);
    if (ms == latencyTimeoutMs()) return;
    m_s.setValue("latency/timeoutMs", ms);
    emit latencyChanged();
}

QByteArray AppSettings::siteTests() const { return m_s.value("tests/items").toByteArray(); }

void AppSettings::setSiteTests(const QByteArray &json) {
    if (json.isEmpty()) m_s.remove("tests/items");
    else m_s.setValue("tests/items", QString::fromUtf8(json));  // readable in the .conf
}

int AppSettings::siteTestTimeoutMs() const { return qBound(1000, m_s.value("tests/timeoutMs", 5000).toInt(), 30000); }

void AppSettings::setSiteTestTimeoutMs(int ms) { m_s.setValue("tests/timeoutMs", qBound(1000, ms, 30000)); }

bool AppSettings::autostart() const { return autostart::enabled(); }

void AppSettings::setAutostart(bool on) {
    QString err;
    if (!autostart::setEnabled(on, &err)) emit error(err);
    else m_s.setValue("autostart/decided", true);
    emit autostartChanged();
}

bool AppSettings::applyAutostartDefault() {
    if (m_s.value("autostart/decided", false).toBool()) return false;
    QString err;
    if (!autostart::setEnabled(true, &err)) {
        // left undecided: the next start tries again
        qWarning("[autostart] %s", qPrintable(err));
        return false;
    }
    m_s.setValue("autostart/decided", true);
    emit autostartChanged();
    return true;
}

bool AppSettings::trayHintShown() const { return m_s.value("ui/trayHintShown", false).toBool(); }

void AppSettings::setTrayHintShown(bool shown) { m_s.setValue("ui/trayHintShown", shown); }

QString AppSettings::tunCapNoticeKey() const { return m_s.value("ui/tunCapNoticeKey").toString(); }

void AppSettings::setTunCapNoticeKey(const QString &key) { m_s.setValue("ui/tunCapNoticeKey", key); }
