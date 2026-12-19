// Hide a proxy group on the 代理 page (stored per profile in the daemon) or delete it from the config (the
// active profile's groups layer). CLIENT_API §3.3.1;
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>

#include "api/api_client.h"
#include "core/backend.h"

using api::ApiClient;
using api::Reply;

/**
 * 代理页去掉不要的代理组: 隐藏存守护进程, 删除写当前 profile 的 groups 增强层
 * .agents/notes/implemented/feature/2026-12-19-client-group-hide-delete.md
 */
void Backend::setGroupHidden(const QString &group, bool hidden) {
    m_api->sendJson("PUT", "/groups/" + ApiClient::seg(group) + "/hidden", QJsonDocument(QJsonObject{{"hidden", hidden}}),
                    this, [this, group, hidden](const Reply &r) {
                        if (!check(r)) return;
                        refreshGroups();  // the `groups` event follows too; this keeps a lone window current
                        emit toast(hidden ? QStringLiteral("已隐藏「%1」, 点「显示已隐藏」可恢复").arg(group)
                                          : QStringLiteral("已恢复显示「%1」").arg(group),
                                   false);
                    });
}

void Backend::deleteGroup(const QString &group) {
    m_api->del("/groups/" + ApiClient::seg(group), this, [this, group](const Reply &r) {
        if (r.code == QLatin1String("group_referenced")) {
            const auto e = r.json().object().value("error").toObject();
            emit groupDeleteRefused(group, e.value("references").toArray().toVariantList(), e.value("total").toInt());
            return;
        }
        if (!check(r)) return;
        refreshGroups();
        emit toast(QStringLiteral("已从配置中删除「%1」(配置 → 增强 → groups 可撤销)").arg(group), false);
    });
}
