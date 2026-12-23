// 接入 Agent: what the 设置 page hands an Agent. The MCP endpoint comes from GET /api/v1/system/info `mcp`
// (no secret in it); the token is read from the token file only when the user presses 复制 MCP 配置, goes
// straight into the returned text for the clipboard, and is never kept in a property or logged.
#pragma once

#include <QJsonObject>
#include <QNetworkAccessManager>
#include <QObject>
#include <QPointer>

class QNetworkReply;

class AgentAccess : public QObject {
    Q_OBJECT
    Q_PROPERTY(QString baseUrl READ baseUrl WRITE setBaseUrl NOTIFY configChanged)
    Q_PROPERTY(QString tokenFile READ tokenFile WRITE setTokenFile NOTIFY configChanged)
    Q_PROPERTY(QString mcpUrl READ mcpUrl NOTIFY changed)
    // the daemon advertises `mcp` in system/info (older daemons do not: no MCP tools for the client)
    Q_PROPERTY(bool available READ available NOTIFY changed)
    Q_PROPERTY(bool loading READ loading NOTIFY changed)
    // RFC 3339 of the last MCP tools/call; empty before the first one
    Q_PROPERTY(QString lastCallAt READ lastCallAt NOTIFY changed)
    Q_PROPERTY(QString error READ error NOTIFY changed)
public:
    explicit AgentAccess(QObject *parent = nullptr);

    QString baseUrl() const { return m_baseUrl; }
    void setBaseUrl(const QString &url);
    QString tokenFile() const { return m_tokenFile; }
    void setTokenFile(const QString &path);
    QString mcpUrl() const;
    bool available() const { return m_available; }
    bool loading() const { return m_reply != nullptr; }
    QString lastCallAt() const { return m_lastCallAt; }
    QString error() const { return m_error; }

    // Reads system/info again (no token: local callers may read it).
    Q_INVOKABLE void refresh();
    // The mcpServers JSON with the token filled in; empty when the token file cannot be read.
    Q_INVOKABLE QString configJson() const;
    // A short prompt for an Agent: endpoint, where the token is, the skill; carries no token.
    Q_INVOKABLE QString agentPrompt() const;

    // Pure halves, for the tests.
    static QString defaultMcpUrl(const QString &baseUrl);
    static QJsonObject mcpConfig(const QString &url, const QByteArray &token);
    static QString promptText(const QString &url, const QString &tokenFile);

signals:
    void configChanged();
    void changed();

private:
    void apply(const QJsonObject &info);

    QNetworkAccessManager m_nam;
    QPointer<QNetworkReply> m_reply;
    QString m_baseUrl;
    QString m_tokenFile;
    QString m_advertisedUrl;
    QString m_advertisedTokenFile;
    QString m_lastCallAt;
    QString m_error;
    bool m_available = false;
};
