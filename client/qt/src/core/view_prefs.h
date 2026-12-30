// UI preferences of round 2 (QSettings [ui2] in ~/.config/HX/hx-pxy-client.conf): tray style, the floating speed
// bar, the 代理 page's node order and filter, speed test limits, the 规则 page's grouping, the sidebar's
// folded 高级 group and 概览's first-run checklist. Presentation only;
// nothing here changes proxy state, which lives in hx-pxyd.
#pragma once

#include <QObject>
#include <QSettings>

#define HXPXY_PREF(Type, name, Setter, def)                                                                    \
    Q_PROPERTY(Type name READ name WRITE Setter NOTIFY changed)                                               \
public:                                                                                                       \
    Type name() const { return m_s.value(QStringLiteral("ui2/" #name), QVariant::fromValue<Type>(def)).value<Type>(); } \
    void Setter(const Type &v) {                                                                              \
        if (v == name()) return;                                                                              \
        m_s.setValue(QStringLiteral("ui2/" #name), QVariant::fromValue<Type>(v));                             \
        emit changed();                                                                                       \
    }                                                                                                         \
                                                                                                              \
private:

class UiPrefs : public QObject {
    Q_OBJECT
    // tray icon: indicator (HX-UI-Qt TrayIndicator, default) | text (numbers) | icon (static app icon)
    HXPXY_PREF(QString, trayStyle, setTrayStyle, QStringLiteral("indicator"))
    HXPXY_PREF(bool, speedBar, setSpeedBar, false)
    HXPXY_PREF(bool, speedBarClickThrough, setSpeedBarClickThrough, false)
    HXPXY_PREF(double, speedBarOpacity, setSpeedBarOpacity, 0.92)
    HXPXY_PREF(bool, speedBarGraph, setSpeedBarGraph, true)
    // 代理 page: config | name | latency, and hide timed-out nodes
    HXPXY_PREF(QString, proxySort, setProxySort, QStringLiteral("config"))
    HXPXY_PREF(bool, hideUnreachable, setHideUnreachable, false)
    // latency button: url (Mihomo URL test, fast, whole group at once) | real (真延迟, one node after another)
    HXPXY_PREF(QString, latencyMode, setLatencyMode, QStringLiteral("url"))
    // speed test (GET /speedtest)
    HXPXY_PREF(QString, speedTestUrl, setSpeedTestUrl, QStringLiteral("https://speed.cloudflare.com/__down?bytes=25000000"))
    HXPXY_PREF(int, speedTestSeconds, setSpeedTestSeconds, 15)
    HXPXY_PREF(int, speedTestMaxMB, setSpeedTestMaxMB, 25)
    // 规则 page: segment | source | proxy | type
    HXPXY_PREF(QString, ruleGroupBy, setRuleGroupBy, QStringLiteral("segment"))
    // sidebar: the 高级 group unfolded; 概览's first-run checklist closed with 不再显示
    HXPXY_PREF(bool, navAdvancedOpen, setNavAdvancedOpen, false)
    HXPXY_PREF(bool, guideDismissed, setGuideDismissed, false)
    // 首次向导 (FirstRunDialog, #192) was shown once; it does not open by itself again
    HXPXY_PREF(bool, firstRunShown, setFirstRunShown, false)
public:
    explicit UiPrefs(QObject *parent = nullptr)
        : QObject(parent), m_s(QSettings::IniFormat, QSettings::UserScope, "HX", "hx-pxy-client") {}

signals:
    void changed();

private:
    QSettings m_s;
};

#undef HXPXY_PREF
