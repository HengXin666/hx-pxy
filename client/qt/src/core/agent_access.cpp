#include "core/agent_access.h"

#include <QJsonDocument>
#include <QNetworkReply>
#include <QNetworkRequest>
#include <QUrl>

#include "api/token_source.h"

namespace {
constexpr int kInfoTimeoutMs = 3000;
const QString kSkill = QStringLiteral("https://github.com/HengXin666/hx-pxy/blob/main/skills/hx-pxy/SKILL.md");
}  // namespace

/**
 * Agent 接入: 站点走哪条规则哪个出口, MCP 工具与发现入口
 * .agents/notes/implemented/feature/2026-12-22-agent-access-mcp.md
 */
AgentAccess::AgentAccess(QObject *parent) : QObject(parent) {}

void AgentAccess::setBaseUrl(const QString &url) {
    if (url == m_baseUrl) return;
    m_baseUrl = url;
    emit configChanged();
    emit changed();
}

void AgentAccess::setTokenFile(const QString &path) {
    if (path == m_tokenFile) return;
    m_tokenFile = path;
    emit configChanged();
}

QString AgentAccess::mcpUrl() const {
    return m_advertisedUrl.isEmpty() ? defaultMcpUrl(m_baseUrl) : m_advertisedUrl;
}

QString AgentAccess::defaultMcpUrl(const QString &baseUrl) {
    QString base = baseUrl.trimmed();
    while (base.endsWith('/')) base.chop(1);
    return base.isEmpty() ? QString() : base + QStringLiteral("/api/v1/mcp");
}

void AgentAccess::refresh() {
    if (m_reply) m_reply->abort();
    QNetworkRequest request(QUrl(m_baseUrl.trimmed() + QStringLiteral("/api/v1/system/info")));
    request.setTransferTimeout(kInfoTimeoutMs);
    m_reply = m_nam.get(request);
    emit changed();
    QNetworkReply *reply = m_reply;
    connect(reply, &QNetworkReply::finished, this, [this, reply] {
        reply->deleteLater();
        if (m_reply == reply) m_reply = nullptr;
        if (reply->error() == QNetworkReply::OperationCanceledError && !m_reply.isNull()) return;
        if (reply->error() != QNetworkReply::NoError) {
            m_error = QStringLiteral("读不到守护进程信息: %1").arg(reply->errorString());
            emit changed();
            return;
        }
        apply(QJsonDocument::fromJson(reply->readAll()).object());
    });
}

void AgentAccess::apply(const QJsonObject &info) {
    const QJsonObject mcp = info.value(QStringLiteral("mcp")).toObject();
    m_available = !mcp.value(QStringLiteral("url")).toString().isEmpty();
    m_advertisedUrl = mcp.value(QStringLiteral("url")).toString();
    m_advertisedTokenFile = mcp.value(QStringLiteral("tokenFile")).toString();
    m_lastCallAt = mcp.value(QStringLiteral("lastCallAt")).toString();
    m_error = m_available ? QString() : QStringLiteral("这个守护进程版本还没有 Agent 接入 (system/info 没有 mcp), 先更新");
    emit changed();
}

QJsonObject AgentAccess::mcpConfig(const QString &url, const QByteArray &token) {
    const QJsonObject server{
        {QStringLiteral("type"), QStringLiteral("http")},
        {QStringLiteral("url"), url},
        {QStringLiteral("headers"),
         QJsonObject{{QStringLiteral("Authorization"), QStringLiteral("Bearer ") + QString::fromLatin1(token)}}},
    };
    return QJsonObject{{QStringLiteral("mcpServers"), QJsonObject{{QStringLiteral("hx-pxy"), server}}}};
}

QString AgentAccess::configJson() const {
    const QString file = m_tokenFile.isEmpty() ? m_advertisedTokenFile : m_tokenFile;
    const QByteArray token = api::readToken(file);
    if (token.isEmpty() || mcpUrl().isEmpty()) return {};
    return QString::fromUtf8(QJsonDocument(mcpConfig(mcpUrl(), token)).toJson(QJsonDocument::Indented));
}

QString AgentAccess::promptText(const QString &url, const QString &tokenFile) {
    return QStringLiteral(
               "这台机器上跑着 hx-pxy (代理控制面, 数据面是 Mihomo), 可以用 MCP 接入:\n"
               "- 地址: %1 (streamable HTTP, JSON-RPC)\n"
               "- 鉴权: 请求头 Authorization: Bearer <令牌>, 令牌是文件 %2 的内容 (只在本机直连可用)\n"
               "- 用法与安全规则见 skill: %3\n"
               "先调 status; 某个站点慢或打不开先调 explain_route {host}; 要量各段耗时用 diagnose。"
               "切节点 (select), 改模式 (set_mode) 会改变我的网络, 动手前先告诉我; 不要停止或重启 Mihomo / hx-pxyd。")
        .arg(url, tokenFile.isEmpty() ? QStringLiteral("~/.local/share/hx-pxy/client-token") : tokenFile, kSkill);
}

QString AgentAccess::agentPrompt() const {
    return promptText(mcpUrl(), m_tokenFile.isEmpty() ? m_advertisedTokenFile : m_tokenFile);
}
