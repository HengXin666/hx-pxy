// Client-side preferences (QSettings, ~/.config/HX/hx-pxy-client.conf): backend URL, token file, theme,
// latency test, autostart. Only UI preferences live here; proxy state lives in hx-pxyd.
#pragma once

#include <QObject>
#include <QSettings>

class AppSettings : public QObject {
    Q_OBJECT
    Q_PROPERTY(QString baseUrl READ baseUrl WRITE setBaseUrl NOTIFY connectionChanged)
    Q_PROPERTY(QString tokenFile READ tokenFile WRITE setTokenFile NOTIFY connectionChanged)
    Q_PROPERTY(QString effectiveBaseUrl READ effectiveBaseUrl NOTIFY connectionChanged)
    Q_PROPERTY(QString effectiveTokenFile READ effectiveTokenFile NOTIFY connectionChanged)
    Q_PROPERTY(bool urlFromEnv READ urlFromEnv CONSTANT)
    Q_PROPERTY(bool tokenFromEnv READ tokenFromEnv CONSTANT)
    Q_PROPERTY(QString theme READ theme WRITE setTheme NOTIFY themeChanged)
    Q_PROPERTY(QString latencyUrl READ latencyUrl WRITE setLatencyUrl NOTIFY latencyChanged)
    Q_PROPERTY(int latencyTimeoutMs READ latencyTimeoutMs WRITE setLatencyTimeoutMs NOTIFY latencyChanged)
    Q_PROPERTY(bool autostart READ autostart WRITE setAutostart NOTIFY autostartChanged)
public:
    explicit AppSettings(QObject *parent = nullptr);

    QString baseUrl() const;
    void setBaseUrl(const QString &u);
    QString tokenFile() const;
    void setTokenFile(const QString &f);
    QString effectiveBaseUrl() const;
    QString effectiveTokenFile() const;
    bool urlFromEnv() const;
    bool tokenFromEnv() const;

    QString theme() const;  // system | dark | light
    void setTheme(const QString &t);
    QString latencyUrl() const;
    void setLatencyUrl(const QString &u);
    int latencyTimeoutMs() const;
    void setLatencyTimeoutMs(int ms);

    // 测试 page items as JSON (core/site_items.h), empty = the defaults; per-request timeout
    QByteArray siteTests() const;
    void setSiteTests(const QByteArray &json);
    int siteTestTimeoutMs() const;
    void setSiteTestTimeoutMs(int ms);

    bool autostart() const;
    // The 设置 toggle; either answer is remembered as the user's decision.
    void setAutostart(bool on);
    // Login autostart is on by default (issue #87): the first run with no decision on record turns it on and
    // records that, so a later 关 from the toggle sticks. True when it turned it on now.
    bool applyAutostartDefault();

    // The one-time "仍在托盘运行" notification after the first close-to-tray has been shown (tray/window_close.h).
    bool trayHintShown() const;
    void setTrayHintShown(bool shown);
    // The daemon binary key (tray/tun_cap_notice.h) the "TUN 权限缺失" notification was last shown for.
    QString tunCapNoticeKey() const;
    void setTunCapNoticeKey(const QString &key);

    // Session override (--theme on the command line, screenshot mode); not persisted.
    void overrideTheme(const QString &t);
    // The bundled daemon's address and token for this session (daemon/launch_plan.h); not persisted.
    // Ranks below HX_PXY_URL / HX_PXY_CLIENT_TOKEN_FILE and the 设置 fields, above the defaults.
    void setSessionConnection(const QString &url, const QString &tokenFile);

signals:
    void connectionChanged();
    void themeChanged();
    void latencyChanged();
    void autostartChanged();
    void error(const QString &text);

private:
    QSettings m_s;
    QString m_themeOverride;
    QString m_sessionUrl;
    QString m_sessionToken;
};
