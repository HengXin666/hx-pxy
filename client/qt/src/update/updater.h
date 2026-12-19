// AppImage 自更新: 查 GitHub Release, 下载 AppImage 与 SHA256SUMS, 校验后原地替换; 也是 QML 里的 updater 对象.
// TO BE MOVED to HX-UI-Qt: near-copy of HXLoLi-Studio's src/update/updater.h, adapted to hx-pxy
// (repo HengXin666/hx-pxy, tag prefix client-v, asset HX-Pxy-<version>-x86_64.AppImage).
// Why: .agents/notes/implemented/feature/2026-12-19-client-appimage.md
#pragma once

#include <QCryptographicHash>
#include <QFile>
#include <QJsonDocument>
#include <QJsonObject>
#include <QObject>
#include <QPointer>
#include <QStringList>
#include <QUrl>

class QNetworkAccessManager;
class QNetworkReply;
class QNetworkRequest;

namespace hxpxy {

struct UpdatePrefs {
    bool autoCheck = true;    // 启动时查 (一天最多一次)
    bool autoInstall = false; // 查到就下载安装, 否则只提示
    qint64 lastCheck = 0;     // 上次查的时间, 秒
};

struct UpdaterOptions {
    QString currentVersion;
    QString appImage;         // $APPIMAGE; 空表示不是 AppImage
    QUrl releaseUrl;          // 最新 Release 的 API 地址
    QStringList desktopFiles; // 安装后要改 Exec 路径的 .desktop (自启动项等)
};

class Updater : public QObject {
    Q_OBJECT
    Q_PROPERTY(QString state READ state NOTIFY changed)
    Q_PROPERTY(QString message READ message NOTIFY changed)
    Q_PROPERTY(QString latest READ latest NOTIFY changed)
    Q_PROPERTY(QString notesUrl READ notesUrl NOTIFY changed)
    Q_PROPERTY(double progress READ progress NOTIFY progressChanged)
    Q_PROPERTY(bool supported READ supported CONSTANT)
    Q_PROPERTY(bool autoCheck READ autoCheck WRITE setAutoCheck NOTIFY prefsChanged)
    Q_PROPERTY(bool autoInstall READ autoInstall WRITE setAutoInstall NOTIFY prefsChanged)
public:
    enum class State { Idle, Unsupported, Checking, Latest, Available, Downloading, Ready, Error };
    Q_ENUM(State)

    Updater(UpdaterOptions opt, UpdatePrefs prefs, QObject *parent = nullptr);
    ~Updater() override;

    // GitHub 的 Release 列表, 环境变量 HX_PXY_UPDATE_URL 可换成测试用的假 Release (http 或 file);
    // 返回数组时取最新的 client-v* 正式版, 返回单个对象 (releases/latest 形状) 时直接用它
    static QUrl defaultReleaseUrl();

    // 启动时调: 开着自动检查且距上次超过一天才查
    void checkOnStartup();
    Q_INVOKABLE void check();
    Q_INVOKABLE void install();
    // 交给 App 退出后用新文件重启
    Q_INVOKABLE void restart();

    State stateValue() const { return state_; }
    QString state() const;
    QString message() const { return message_; }
    QString latest() const { return latest_; }
    QString notesUrl() const { return notesUrl_; }
    double progress() const { return progress_; }
    bool supported() const { return unsupportedReason().isEmpty(); }
    QString installedPath() const { return installedPath_; }
    const UpdatePrefs &prefs() const { return prefs_; }
    bool autoCheck() const { return prefs_.autoCheck; }
    void setAutoCheck(bool on);
    bool autoInstall() const { return prefs_.autoInstall; }
    void setAutoInstall(bool on);

signals:
    void changed();
    void progressChanged();
    void prefsChanged();
    // 新版本已装好, 退出本进程后启动 path
    void restartRequested(const QString &path);
    // 新文件已就位 (软链与 .desktop 已改); 守护进程的稳定副本等由接收方刷新
    void installed(const QString &oldPath, const QString &newPath);

private:
    QString unsupportedReason() const;
    void setState(State s, const QString &message = {});
    void onRelease(QNetworkReply *reply);
    // 数组: 非草稿, 非预发布, client-v 开头里版本最高的一个; 对象: 原样; 都没有返回空对象
    static QJsonObject pickRelease(const QJsonDocument &doc);
    void checkWeb();
    // 记下 tag 对应的版本; 不比当前新或看不懂时设好状态并返回 false
    bool takeTag(const QString &tag, const QString &notesUrl);
    // 资产地址齐了就提示有新版本, 开着自动安装就装
    void offer(const QString &tag);
    void onSums(QNetworkReply *reply);
    void onDownloaded();
    void fail(const QString &message);
    QNetworkRequest request(const QUrl &url) const;
    QNetworkReply *get(const QUrl &url);

    UpdaterOptions opt_;
    UpdatePrefs prefs_;
    QNetworkAccessManager *net_;
    State state_ = State::Idle;
    QString message_;
    QString latest_;
    QString notesUrl_;
    QUrl assetUrl_;
    QUrl sumsUrl_;
    qint64 assetSize_ = -1;
    QByteArray expectedSha_;
    double progress_ = 0;
    QPointer<QNetworkReply> reply_;
    QFile part_;
    QCryptographicHash hash_{QCryptographicHash::Sha256};
    QString installedPath_;
};

} // namespace hxpxy
