// Lossless swap of the bundled hx-pxyd / Mihomo (daemon_launcher.h, upgrade_guard.h): stage, rename in only what
// changed, grant the capability on the new files before anything runs them (renamed back if that fails), then
// watch the daemon against how it was before the swap and roll back to the kept copies when it got worse. Same class as daemon_launcher.cpp.
#include "daemon/daemon_launcher.h"

#include <QCryptographicHash>
#include <QDir>
#include <QEventLoop>
#include <QFile>
#include <QFileInfo>
#include <QJsonDocument>
#include <QJsonObject>
#include <QNetworkAccessManager>
#include <QNetworkProxy>
#include <QNetworkReply>
#include <QThread>
#include <QUrl>
#include <cstdio>
#include <unistd.h>

namespace hxpxy::daemon {

namespace {

const QStringList kSwapBinaries{QStringLiteral("hx-pxyd"), QStringLiteral("mihomo")};
// Reached through the client's own mixed port; the same request before and after the swap.
const char kProxyProbeUrl[] = "http://www.gstatic.com/generate_204";

QByteArray fileSha256(const QString &path) {
    QFile f(path);
    if (!f.open(QIODevice::ReadOnly)) return {};
    QCryptographicHash h(QCryptographicHash::Sha256);
    h.addData(&f);
    return h.result();
}

bool sameContent(const QString &a, const QString &b) {
    const QFileInfo fa(a), fb(b);
    return fa.exists() && fb.exists() && fa.size() == fb.size() && fileSha256(a) == fileSha256(b);
}

// Copies src to dst with 0755, replacing whatever dst was.
bool copyExecutable(const QString &src, const QString &dst) {
    QFile::remove(dst);
    return QFile::copy(src, dst) &&
           QFile::setPermissions(dst, QFile::ReadOwner | QFile::WriteOwner | QFile::ExeOwner | QFile::ReadGroup |
                                          QFile::ExeGroup | QFile::ReadOther | QFile::ExeOther);
}

bool renameOver(const QString &from, const QString &to) {
    return ::rename(QFile::encodeName(from).constData(), QFile::encodeName(to).constData()) == 0;
}

// Makes `link` a second name of `target` (same inode, so it keeps the file capability).
bool hardLink(const QString &target, const QString &link) {
    QFile::remove(link);
    return ::link(QFile::encodeName(target).constData(), QFile::encodeName(link).constData()) == 0;
}

QString canonicalDir(const QString &dir) {
    const QString c = QFileInfo(dir).canonicalFilePath();
    return c.isEmpty() ? dir : c;
}

// GET url within timeoutMs on this (worker) thread; *code is 0 when nothing answered.
QByteArray blockingGet(QNetworkAccessManager &nam, QNetworkRequest request, int timeoutMs, int *code) {
    request.setTransferTimeout(timeoutMs);
    QNetworkReply *reply = nam.get(request);
    QEventLoop loop;
    QObject::connect(reply, &QNetworkReply::finished, &loop, &QEventLoop::quit);
    loop.exec();
    *code = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
    const QByteArray body = reply->readAll();
    delete reply;
    return body;
}

} // namespace

HealthSnapshot ProcessRunner::readHealth(const QString &baseUrl, const QString &tokenFile, const QString &runtimeDir) {
    HealthSnapshot s;
    QNetworkAccessManager nam;
    nam.setProxy(QNetworkProxy::NoProxy);
    int code = 0;
    blockingGet(nam, QNetworkRequest(QUrl(baseUrl + QStringLiteral("/health/ready"))), 2000, &code);
    s.ready = code == 200;
    QFile token(tokenFile);
    QNetworkRequest status(QUrl(baseUrl + QStringLiteral("/api/v1/client/status")));
    if (token.open(QIODevice::ReadOnly)) status.setRawHeader("Authorization", "Bearer " + token.readAll().trimmed());
    const QJsonObject st = QJsonDocument::fromJson(blockingGet(nam, status, 2000, &code)).object();
    if (code == 200) {
        const QJsonObject dp = st.value(QStringLiteral("dataplane")).toObject();
        s.dataplaneRunning = dp.value(QStringLiteral("running")).toBool();
        s.mihomoVersion = dp.value(QStringLiteral("version")).toString().section(QLatin1Char('\n'), 0, 0).trimmed();
        s.tunActive = st.value(QStringLiteral("tun")).toObject().value(QStringLiteral("active")).toBool();
        s.mixedPort = st.value(QStringLiteral("ports")).toObject().value(QStringLiteral("mixed")).toInt();
    }
    QFile record(QDir(runtimeDir).filePath(QStringLiteral("mihomo.pid")));
    if (record.open(QIODevice::ReadOnly)) {
        const qint64 pid = QJsonDocument::fromJson(record.readAll()).object().value(QStringLiteral("pid")).toInteger();
        if (pid > 1 && QFileInfo::exists(QStringLiteral("/proc/%1").arg(pid))) s.mihomoPid = pid;
    }
    if (s.mixedPort > 0) {
        QNetworkAccessManager viaProxy;
        viaProxy.setProxy(QNetworkProxy(QNetworkProxy::HttpProxy, QStringLiteral("127.0.0.1"), quint16(s.mixedPort)));
        blockingGet(viaProxy, QNetworkRequest(QUrl(QLatin1String(kProxyProbeUrl))), 8000, &code);
        s.proxyOk = code == 204;
    }
    return s;
}

QString DaemonLauncher::bundleKey() const {
    QCryptographicHash h(QCryptographicHash::Sha256);
    for (const QString &b : kSwapBinaries) h.addData(fileSha256(QDir(m_in.bundleBinDir).filePath(b)));
    return QString::fromLatin1(h.result().toHex());
}

HealthSnapshot DaemonLauncher::readHealthNow() const {
    return m_runner->readHealth(m_plan.baseUrl, QDir(m_plan.dataDir).filePath(QStringLiteral("client-token")),
                                QDir(m_plan.dataDir).filePath(QStringLiteral("runtime")));
}

bool DaemonLauncher::sleepUnlessCancelled(int ms) const {
    for (int left = ms; left > 0 && !m_cancel; left -= 50) QThread::msleep(qMin(left, 50));
    return !m_cancel;
}

QString DaemonLauncher::stageAndSwap(bool alreadyRunning, bool *changed) {
    *changed = false;
    const QDir bin(canonicalDir(m_plan.binDir));
    const QDir bundle(m_in.bundleBinDir);
    QStringList differ;
    for (const QString &b : kSwapBinaries)
        if (!sameContent(bundle.filePath(b), bin.filePath(b))) differ << b;
    if (differ.isEmpty()) return {};
    const QString key = bundleKey();
    QFile rejected(bin.filePath(QLatin1String(kRejectedName)));
    bool haveAll = true;
    for (const QString &b : kSwapBinaries) haveAll = haveAll && QFileInfo::exists(bin.filePath(b));
    if (haveAll && rejected.open(QIODevice::ReadOnly) && QString::fromLatin1(rejected.readAll().trimmed()) == key) {
        m_updateNote = QStringLiteral("这个版本的守护进程上次换上后检查未通过, 已回滚; 继续使用之前的版本");
        qWarning("[daemon] %s", qPrintable(m_updateNote));
        return {};
    }
    // The current copies carry CAP_NET_ADMIN (TUN): the new ones get it before anything runs them, so TUN never
    // falls back. The grant names the final paths (the exact command lines HX-ArchGuard allowlists), so the new
    // copies are renamed in first; the running processes keep their old inodes, and nothing is restarted until
    // the grant is verified. A declined or failed grant renames the old copies back.
    const bool mihomoCapable = QFileInfo::exists(bin.filePath(QStringLiteral("mihomo"))) &&
                               m_runner->hasNetAdminCapability(bin.filePath(QStringLiteral("mihomo")));
    const bool daemonCapable = QFileInfo::exists(bin.filePath(QStringLiteral("hx-pxyd"))) &&
                               m_runner->hasNetAdminCapability(bin.filePath(QStringLiteral("hx-pxyd")));
    const bool capable = mihomoCapable || daemonCapable;
    const auto discardStaged = [&] {
        for (const QString &b : differ) QFile::remove(bin.filePath(b + QLatin1String(kStagedSuffix)));
    };
    for (const QString &b : differ) {
        if (!copyExecutable(bundle.filePath(b), bin.filePath(b + QLatin1String(kStagedSuffix)))) {
            discardStaged();
            return QStringLiteral("无法把 %1 复制到 %2").arg(bundle.filePath(b), bin.absolutePath());
        }
    }
    const HealthSnapshot before = alreadyRunning ? readHealthNow() : HealthSnapshot{};
    QStringList swapped;
    // puts the kept copies back over what was renamed in (same inode as before, capability included)
    const auto restore = [&] {
        for (const QString &b : swapped) {
            const QString live = bin.filePath(b);
            const QString back = live + QStringLiteral(".rollback");
            if (!hardLink(live + QLatin1String(kPreviousSuffix), back) || !renameOver(back, live))
                qWarning("[daemon] could not restore %s", qPrintable(live));
            QFile::remove(live + QLatin1String(kPreviousSuffix));
        }
        discardStaged();
    };
    for (const QString &b : differ) {
        const QString live = bin.filePath(b);
        if (QFileInfo::exists(live) && !hardLink(live, live + QLatin1String(kPreviousSuffix))) {
            restore();
            return QStringLiteral("无法保留 %1 的旧副本").arg(live);
        }
        if (!renameOver(live + QLatin1String(kStagedSuffix), live)) {
            restore();
            return QStringLiteral("无法换上新的 %1").arg(live);
        }
        swapped << b;
    }
    if (capable) {
        const bool withMihomo = swapped.contains(QStringLiteral("mihomo"));
        const QStringList args = trustedSetcapArgs(bin.absolutePath(), withMihomo);
        QString out;
        const int rc = m_runner->runPrivileged(args, 180000, &out);
        bool granted = rc == 0;
        for (const QString &b : swapped)
            granted = granted && m_runner->hasNetAdminCapability(bin.filePath(b));
        if (!granted) {
            restore();
            m_updateNote = rc == 126 ? QStringLiteral("新版守护进程需要 TUN 权限授权, 已取消; 继续使用之前的版本")
                           : rc != 0 ? QStringLiteral("新版守护进程授权失败 (%1), 继续使用之前的版本: %2")
                                           .arg(rc)
                                           .arg(out.trimmed().left(200))
                                     : QStringLiteral("新版守护进程授权后仍没有 TUN 权限, 继续使用之前的版本");
            qWarning("[daemon] %s", qPrintable(m_updateNote));
            return {};
        }
    }
    m_updateNote.clear();
    m_lastSwapped = swapped;
    *changed = true;
    qInfo("[daemon] swapped in %s (capability kept: %d); before: %s", qPrintable(swapped.join(QLatin1Char(' '))),
          int(capable), qPrintable(describe(before)));
    if (alreadyRunning) m_swap = SwapRecord{swapped, before, key.toLatin1()};
    return {};
}

void DaemonLauncher::startWatchIfSwapped() {
    if (!m_swap) return;
    const SwapRecord record = *m_swap;
    m_swap.reset();
    runInWorker([this, record] { return watchSwap(record); },
                [this](const QString &problem) {
                    if (m_cancel) return;
                    if (!problem.isEmpty()) {
                        m_updateNote = problem;
                        emit changed();
                    }
                    emit updateChecked(problem.isEmpty(), problem);
                });
}

QStringList DaemonLauncher::settle(const HealthSnapshot &before) {
    QStringList worse;
    for (int waited = 0;; waited += m_timing.pollMs) {
        worse = regressions(before, readHealthNow());
        if (worse.isEmpty() || waited >= m_timing.recoverMs || !sleepUnlessCancelled(m_timing.pollMs)) break;
    }
    if (!worse.isEmpty() || m_cancel) return m_cancel ? QStringList() : worse;
    // as good as before: it has to stay so; one bad reading in a row is forgiven (a flaky request)
    bool lastBad = false;
    for (int i = 0; i < m_timing.steadyChecks; ++i) {
        if (!sleepUnlessCancelled(m_timing.steadyGapMs)) return {};
        worse = regressions(before, readHealthNow());
        if (!worse.isEmpty() && lastBad) return worse;
        lastBad = !worse.isEmpty();
    }
    return lastBad ? worse : QStringList();
}

QString DaemonLauncher::watchSwap(const SwapRecord &record) {
    QStringList worse = settle(record.before);
    bool mihomoReplaced = false;
    // A changed Mihomo is replaced by hx-pxyd itself once its connections drained: judge it again then.
    if (worse.isEmpty() && !m_cancel && record.swapped.contains(QStringLiteral("mihomo")) && record.before.mihomoPid > 0) {
        for (int waited = 0; waited < m_timing.mihomoSwapMs && !m_cancel; waited += m_timing.pollMs) {
            const qint64 pid = readHealthNow().mihomoPid;
            if (pid > 0 && pid != record.before.mihomoPid) {
                mihomoReplaced = true;
                break;
            }
            sleepUnlessCancelled(m_timing.pollMs);
        }
        if (mihomoReplaced) worse = settle(record.before);
        else if (!m_cancel) qInfo("[daemon] Mihomo not replaced yet; keeping %s.old for a manual rollback", "mihomo");
    }
    if (m_cancel) return {};
    if (worse.isEmpty()) {
        qInfo("[daemon] swap checked: %s", qPrintable(describe(readHealthNow())));
        return {};
    }
    const QString why = worse.join(QStringLiteral(", "));
    qWarning("[daemon] swap made it worse (%s); rolling back", qPrintable(why));
    rollback(record, mihomoReplaced);
    return QStringLiteral("新版守护进程换上后%1, 已自动回滚到之前的版本").arg(why);
}

void DaemonLauncher::restoreKept(const QStringList &swapped, const QByteArray &key) {
    const QDir bin(canonicalDir(m_plan.binDir));
    for (const QString &b : swapped) {
        const QString live = bin.filePath(b);
        const QString back = live + QStringLiteral(".rollback");
        if (!hardLink(live + QLatin1String(kPreviousSuffix), back) || !renameOver(back, live))
            qWarning("[daemon] rollback could not restore %s", qPrintable(live));
    }
    // the rejected bundle is not swapped in again by the restart that follows or by the next start
    QFile rejected(bin.filePath(QLatin1String(kRejectedName)));
    if (rejected.open(QIODevice::WriteOnly | QIODevice::Truncate)) rejected.write(key + '\n');
}

void DaemonLauncher::rollback(const SwapRecord &record, bool mihomoReplaced) {
    restoreKept(record.swapped, record.bundleKey);
    // a Mihomo that already runs the new binary must be exec'd again; otherwise the old one is still serving
    if (mihomoReplaced) requestDataPlaneStop();
    emit restartExpected();
    const QString error = launchBlocking(true, true);
    if (!error.isEmpty()) qWarning("[daemon] rollback restart: %s", qPrintable(error));
    else qInfo("[daemon] rolled back; now: %s", qPrintable(describe(readHealthNow())));
}

} // namespace hxpxy::daemon
