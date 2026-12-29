#include "core/error_text.h"

namespace errtext {

QString forCode(const QString &code, const QString &message) {
    if (code == QLatin1String("revision_conflict")) return QStringLiteral("状态已在另一个前端修改, 已刷新, 请确认后再试");
    if (code == QLatin1String("tun_unavailable"))
        return QStringLiteral("TUN 不可用") + (message.isEmpty() ? QString() : QStringLiteral(": ") + message);
    if (code == QLatin1String("service_role")) return QStringLiteral("服务角色不开 TUN 和系统代理, 先在概览切到桌面代理");
    if (code == QLatin1String("confirmation_required")) return QStringLiteral("切到桌面代理需要先确认要接管的内容");
    if (code == QLatin1String("profile_active")) return QStringLiteral("不能删除正在使用的配置, 先切换到别的配置");
    if (code == QLatin1String("compile_failed"))
        return message.isEmpty() ? QStringLiteral("编译失败, 已回滚") : message;
    if (code == QLatin1String("name_conflict"))
        return QStringLiteral("配置里的节点或组与 hx-pxy 自有名字冲突") + (message.isEmpty() ? QString() : QStringLiteral(": ") + message);
    if (code == QLatin1String("unauthorized") || code == QLatin1String("http_401"))
        return QStringLiteral("本机令牌无效, 检查 设置 → 令牌文件");
    if (code == QLatin1String("diagnose_busy")) return QStringLiteral("另一个诊断正在进行, 等它结束再试");
    if (code == QLatin1String("probe_busy")) return QStringLiteral("另一个真延迟或网速测试正在进行, 等它结束再试");
    if (code == QLatin1String("dataplane_not_running")) return QStringLiteral("Mihomo 没有运行, 无法测试");
    if (code == QLatin1String("network")) return QStringLiteral("无法连接 hx-pxyd") + (message.isEmpty() ? QString() : QStringLiteral(" (") + message + ')');
    if (code == QLatin1String("not_found") || code == QLatin1String("http_404"))
        return message.isEmpty() ? QStringLiteral("资源不存在 (守护进程是否以 client 形态运行?)") : message;
    return message.isEmpty() ? code : message;
}

}  // namespace errtext
