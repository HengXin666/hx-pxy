// Settings: daemon address and token file (both optional), poll interval, one or two lines.
import QtQuick
import QtQuick.Controls as QQC2
import org.kde.kirigami as Kirigami

Kirigami.FormLayout {
    property alias cfg_baseUrl: url.text
    property alias cfg_tokenFile: token.text
    property alias cfg_intervalMs: interval.value
    property alias cfg_vertical: vertical.checked

    QQC2.TextField { id: url; Kirigami.FormData.label: "hx-pxyd 地址:"; placeholderText: "自动 (19090, 再 19390)" }
    QQC2.TextField { id: token; Kirigami.FormData.label: "令牌文件:"; placeholderText: "自动 (~/.local/share/hx-pxy*/client-token)" }
    QQC2.SpinBox { id: interval; Kirigami.FormData.label: "刷新间隔 (ms):"; from: 500; to: 10000; stepSize: 500 }
    QQC2.CheckBox { id: vertical; Kirigami.FormData.label: "布局:"; text: "上下两行 (关掉为一行)" }
}
