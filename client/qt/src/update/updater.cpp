#include "update/updater.h"

#include "update/github.h"
#include "update/installer.h"
#include "update/version.h"

#include <QDateTime>
#include <QFileInfo>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QTimer>

namespace hxpxy {

using namespace update;

namespace {

constexpr qint64 kCheckInterval = 24 * 3600;
constexpr int kStartupDelayMs = 20000; // 等托盘, 守护进程和网络都起来再查
const QString kSumsName = QStringLiteral("SHA256SUMS");
const QString kRateLimited = QStringLiteral("GitHub 接口达到访问次数上限 (未登录每小时 60 次)");

} // namespace

Updater::Updater(UpdaterOptions opt, UpdatePrefs prefs, QObject *parent)
    : QObject(parent), opt_(std::move(opt)), prefs_(prefs), net_(new QNetworkAccessManager(this)) {
    if (!supported())
        setState(State::Unsupported, unsupportedReason());
}

Updater::~Updater() {
    if (reply_)
        reply_->abort();
    if (part_.isOpen())
        part_.remove();
}

QUrl Updater::defaultReleaseUrl() {
    const QString env = qEnvironmentVariable("HX_PXY_UPDATE_URL");
    return QUrl(env.isEmpty() ? QStringLiteral("https://api.github.com/repos/HengXin666/hx-pxy/releases?per_page=30")
                              : env);
}

QString Updater::unsupportedReason() const {
    if (opt_.appImage.isEmpty())
        return QStringLiteral("只有 AppImage 能自动更新; 源码构建请用 git 更新");
    const QFileInfo f(opt_.appImage);
    if (!f.isFile() || !QFileInfo(f.absolutePath()).isWritable())
        return QStringLiteral("AppImage 所在目录不可写: ") + f.absolutePath();
    return {};
}

QString Updater::state() const {
    switch (state_) {
    case State::Idle: return QStringLiteral("idle");
    case State::Unsupported: return QStringLiteral("unsupported");
    case State::Checking: return QStringLiteral("checking");
    case State::Latest: return QStringLiteral("latest");
    case State::Available: return QStringLiteral("available");
    case State::Downloading: return QStringLiteral("downloading");
    case State::Ready: return QStringLiteral("ready");
    case State::Error: return QStringLiteral("error");
    }
    return {};
}

void Updater::setState(State s, const QString &message) {
    state_ = s;
    message_ = message;
    emit changed();
}

void Updater::fail(const QString &message) {
    qWarning("[update] %s", qPrintable(message));
    if (part_.isOpen())
        part_.remove();
    setState(State::Error, message);
}

void Updater::setAutoCheck(bool on) {
    if (prefs_.autoCheck == on)
        return;
    prefs_.autoCheck = on;
    emit prefsChanged();
}

void Updater::setAutoInstall(bool on) {
    if (prefs_.autoInstall == on)
        return;
    prefs_.autoInstall = on;
    emit prefsChanged();
}

QNetworkRequest Updater::request(const QUrl &url) const {
    QNetworkRequest req(url);
    req.setHeader(QNetworkRequest::UserAgentHeader, QStringLiteral("hx-pxy-client/") + opt_.currentVersion);
    req.setRawHeader("Accept", "application/vnd.github+json");
    req.setTransferTimeout(30000);
    // token 只发给 Release API, 不跟着下载跳到别的主机
    const QByteArray token = githubToken();
    if (url == opt_.releaseUrl && !token.isEmpty())
        req.setRawHeader("Authorization", "Bearer " + token);
    return req;
}

QNetworkReply *Updater::get(const QUrl &url) {
    return net_->get(request(url));
}

void Updater::checkOnStartup() {
    if (!supported() || !prefs_.autoCheck)
        return;
    if (QDateTime::currentSecsSinceEpoch() - prefs_.lastCheck < kCheckInterval)
        return;
    QTimer::singleShot(kStartupDelayMs, this, [this] {
        if (state_ == State::Idle)
            check();
    });
}

void Updater::check() {
    if (!supported() || state_ == State::Checking || state_ == State::Downloading || state_ == State::Ready)
        return;
    setState(State::Checking, QStringLiteral("正在检查更新…"));
    reply_ = get(opt_.releaseUrl);
    connect(reply_, &QNetworkReply::finished, this, [this, r = reply_.data()] { onRelease(r); });
}

void Updater::onRelease(QNetworkReply *reply) {
    reply->deleteLater();
    if (isRateLimited(reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt()))
        return checkWeb();
    if (reply->error() != QNetworkReply::NoError)
        return fail(QStringLiteral("检查更新失败: ") + reply->errorString());
    const QJsonObject rel = pickRelease(QJsonDocument::fromJson(reply->readAll()));
    if (rel.isEmpty())
        return fail(QStringLiteral("还没有客户端 Release (标签 %1*)").arg(QLatin1String(kTagPrefix)));
    const QString tag = rel.value(QStringLiteral("tag_name")).toString();
    if (!takeTag(tag, rel.value(QStringLiteral("html_url")).toString()))
        return;
    const QString want = appImageAssetName(latest_);
    for (const QJsonValue &a : rel.value(QStringLiteral("assets")).toArray()) {
        const QJsonObject o = a.toObject();
        const QString name = o.value(QStringLiteral("name")).toString();
        const QUrl url(o.value(QStringLiteral("browser_download_url")).toString());
        if (name == want) {
            assetUrl_ = url;
            assetSize_ = o.value(QStringLiteral("size")).toInteger(-1);
        } else if (name == kSumsName) {
            sumsUrl_ = url;
        }
    }
    offer(tag);
}

QJsonObject Updater::pickRelease(const QJsonDocument &doc) {
    if (doc.isObject())
        return doc.object();
    QJsonObject best;
    QString bestVersion;
    for (const QJsonValue &v : doc.array()) {
        const QJsonObject o = v.toObject();
        if (o.value(QStringLiteral("draft")).toBool() || o.value(QStringLiteral("prerelease")).toBool())
            continue;
        const auto ver = parseClientTag(o.value(QStringLiteral("tag_name")).toString());
        if (!ver)
            continue;
        const QString s = versionString(*ver);
        if (best.isEmpty() || isNewer(s, bestVersion)) {
            best = o;
            bestVersion = s;
        }
    }
    return best;
}

// API 被限流时: 网页的 releases/latest 跳到 releases/tag/<tag>, 资产按固定文件名下载
void Updater::checkWeb() {
    const QUrl web = webReleaseUrl(opt_.releaseUrl);
    if (web.isEmpty())
        return fail(kRateLimited + QStringLiteral(", 请稍后再试"));
    reply_ = net_->head(request(web));
    connect(reply_, &QNetworkReply::finished, this, [this, web, r = reply_.data()] {
        r->deleteLater();
        const QString tag = tagFromReleaseUrl(r->url());
        if (r->error() != QNetworkReply::NoError || tag.isEmpty())
            return fail(
                kRateLimited +
                QStringLiteral(", 改从网页获取也失败 (%1); 请稍后再试, 或设置环境变量 GITHUB_TOKEN")
                    .arg(r->error() != QNetworkReply::NoError ? r->errorString() : QStringLiteral("没找到版本号")));
        if (!takeTag(tag, r->url().toString()))
            return;
        assetUrl_ = assetDownloadUrl(web, tag, appImageAssetName(latest_));
        sumsUrl_ = assetDownloadUrl(web, tag, kSumsName);
        offer(tag);
    });
}

bool Updater::takeTag(const QString &tag, const QString &notesUrl) {
    prefs_.lastCheck = QDateTime::currentSecsSinceEpoch();
    emit prefsChanged();
    // 同一个仓库也发服务端 Release, 只认 client-v 开头的标签
    const auto v = parseClientTag(tag);
    if (!v) {
        fail(QStringLiteral("最新 Release 不是客户端版本 (标签 %1, 应以 %2 开头)").arg(tag, QLatin1String(kTagPrefix)));
        return false;
    }
    latest_ = versionString(*v);
    notesUrl_ = notesUrl;
    if (!isNewer(latest_, opt_.currentVersion)) {
        setState(State::Latest, QStringLiteral("已是最新版本 ") + opt_.currentVersion);
        return false;
    }
    assetUrl_.clear();
    sumsUrl_.clear();
    assetSize_ = -1;
    return true;
}

void Updater::offer(const QString &tag) {
    const QString want = appImageAssetName(latest_);
    if (assetUrl_.isEmpty() || sumsUrl_.isEmpty())
        return fail(QStringLiteral("Release %1 缺少 %2 或 %3").arg(tag, want, kSumsName));
    setState(State::Available, QStringLiteral("发现新版本 ") + latest_);
    if (prefs_.autoInstall)
        install();
}

void Updater::install() {
    if (state_ != State::Available && !(state_ == State::Error && !assetUrl_.isEmpty()))
        return;
    progress_ = 0;
    emit progressChanged();
    setState(State::Downloading, QStringLiteral("正在下载 ") + latest_);
    reply_ = get(sumsUrl_);
    connect(reply_, &QNetworkReply::finished, this, [this, r = reply_.data()] { onSums(r); });
}

void Updater::onSums(QNetworkReply *reply) {
    reply->deleteLater();
    if (reply->error() != QNetworkReply::NoError)
        return fail(QStringLiteral("下载校验文件失败: ") + reply->errorString());
    expectedSha_ = parseSha256Sums(reply->readAll()).value(appImageAssetName(latest_));
    if (expectedSha_.isEmpty())
        return fail(QStringLiteral("SHA256SUMS 里没有 ") + appImageAssetName(latest_));

    // 临时文件放在同一目录, 装的时候 rename 才是原子的
    const QFileInfo cur(opt_.appImage);
    part_.setFileName(cur.absolutePath() + QStringLiteral("/.") + appImageAssetName(latest_) + QStringLiteral(".part"));
    if (!part_.open(QIODevice::WriteOnly | QIODevice::Truncate))
        return fail(QStringLiteral("无法写入 ") + part_.fileName());
    hash_.reset();
    reply_ = get(assetUrl_);
    connect(reply_, &QNetworkReply::readyRead, this, [this, r = reply_.data()] {
        const QByteArray chunk = r->readAll();
        hash_.addData(chunk);
        if (part_.write(chunk) != chunk.size())
            r->abort();
    });
    connect(reply_, &QNetworkReply::downloadProgress, this, [this](qint64 got, qint64 total) {
        if (total <= 0)
            total = assetSize_;
        progress_ = total > 0 ? double(got) / double(total) : 0;
        emit progressChanged();
    });
    connect(reply_, &QNetworkReply::finished, this, &Updater::onDownloaded);
}

void Updater::onDownloaded() {
    QNetworkReply *r = reply_;
    r->deleteLater();
    const QByteArray rest = r->readAll();
    hash_.addData(rest);
    const bool written = part_.write(rest) == rest.size() && part_.flush();
    if (r->error() != QNetworkReply::NoError)
        return fail(QStringLiteral("下载失败: ") + r->errorString());
    if (!written)
        return fail(QStringLiteral("写入失败 (磁盘满了?): ") + part_.fileName());
    const QByteArray got = hash_.result().toHex();
    if (got != expectedSha_)
        return fail(QStringLiteral("校验不符, 已丢弃下载: 期望 %1, 实际 %2")
                        .arg(QString::fromLatin1(expectedSha_), QString::fromLatin1(got)));
    part_.close();

    const QString oldPath = QFileInfo(opt_.appImage).absoluteFilePath();
    const InstallResult res = installAppImage(part_.fileName(), oldPath, opt_.currentVersion, latest_);
    if (!res.error.isEmpty()) {
        QFile::remove(part_.fileName());
        return fail(res.error);
    }
    installedPath_ = res.newPath;
    repointDesktopFiles(opt_.desktopFiles, oldPath, res.newPath);
    emit installed(oldPath, res.newPath);
    qInfo("[update] installed %s (backup %s)", qPrintable(res.newPath), qPrintable(res.backupPath));
    progress_ = 1;
    emit progressChanged();
    setState(State::Ready, QStringLiteral("已更新到 %1, 重启后生效").arg(latest_));
}

void Updater::restart() {
    if (state_ == State::Ready)
        emit restartRequested(installedPath_);
}

} // namespace hxpxy
