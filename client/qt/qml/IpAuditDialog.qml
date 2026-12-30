// IP 验货单: one node's exit audited through the node. Type (机房 / 伪家宽 / 住宅 / 移动) and quality (A-F) are two
// verdicts; the grade comes from reputation and guest tests only. Every finding shows its source and time and
// opens the page it was read from, so a line can be re-checked. A group run lists its nodes; pick one to read it
//   IpAuditDialog { id: dlg }   dlg.openForNode(name)   dlg.openForGroup(group)
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    readonly property var ia: backend.ipAudit
    readonly property var r: ia.report
    readonly property bool hasReport: r && r.ip !== undefined
    property string group: ""

    function openForNode(node) {
        group = "";
        ia.showReport(node);
        open();
    }
    function openForGroup(g) {
        group = g;
        if (!ia.running) ia.auditGroup(g);
        open();
    }
    function signalColor(s) { return s === "good" ? Theme.success : s === "bad" ? Theme.destructive : Theme.textFaint; }
    function accessTone(a) { return a === "yes" ? "success" : a === "no" ? "danger" : "neutral"; }

    title: group.length > 0 ? "验货 · " + group : "IP 验货单"
    text: "所有请求都经这个节点发出; 类型和质量分开判断, 查不到的写未知"
    iconName: "shield-check"
    dialogWidth: 720

    RowLayout {
        Layout.fillWidth: true
        visible: dlg.ia.runState.length > 0 && (dlg.group.length > 0 || dlg.ia.running)
        spacing: Theme.space2
        ProgressBar {
            Layout.fillWidth: true
            value: dlg.ia.total > 0 ? dlg.ia.done / dlg.ia.total : 0
        }
        Text {
            text: dlg.ia.done + " / " + dlg.ia.total + (dlg.ia.runState === "canceled" ? " 已停止" : "")
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
            font.family: Theme.fontMono
        }
        Button {
            visible: dlg.ia.running
            kind: "secondary"
            iconName: "x"
            text: "停止"
            onClicked: dlg.ia.cancel()
        }
    }

    Flickable {
        id: flick
        Layout.fillWidth: true
        Layout.preferredHeight: Math.min(body.implicitHeight, dlg.host ? dlg.host.height - 280 : 560)
        contentHeight: body.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        B.ScrollBar.vertical: ScrollBar {}

        ColumnLayout {
            id: body
            width: flick.width - 14
            spacing: Theme.space3

            Flow {
                Layout.fillWidth: true
                visible: dlg.group.length > 0
                spacing: Theme.space2
                Repeater {
                    model: dlg.ia.nodes
                    delegate: Tag {
                        required property var modelData
                        text: modelData.node + "  " + (modelData.stateLabel.length > 0 ? modelData.stateLabel
                              : modelData.typeLabel + " " + modelData.grade)
                        selected: dlg.ia.reportNode === modelData.node
                        onClicked: if (modelData.state === "done") dlg.ia.showReport(modelData.node)
                    }
                }
            }

            Text {
                Layout.fillWidth: true
                visible: !dlg.hasReport && dlg.ia.reportNode.length > 0 && !dlg.ia.loading && !dlg.ia.running
                text: "「" + dlg.ia.reportNode + "」还没有验货单"
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
            }

            ColumnLayout {
                Layout.fillWidth: true
                visible: dlg.hasReport
                spacing: Theme.space3

                Text {
                    Layout.fillWidth: true
                    text: dlg.ia.reportNode + "  ·  " + (dlg.r.ip || "") + "  ·  " + (dlg.r.where || "") + "  ·  " + (dlg.r.checkedAt || "")
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                    elide: Text.ElideRight
                }

                RowLayout {
                    Layout.fillWidth: true
                    spacing: Theme.space4
                    Card {
                        Layout.fillWidth: true
                        Layout.alignment: Qt.AlignTop
                        spacing: Theme.space1
                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: Theme.space1
                            Text { text: "类型"; color: Theme.mutedForeground; font.pixelSize: Theme.fontCaption }
                            RowLayout {
                                spacing: Theme.space2
                                Text { text: dlg.r.typeLabel || ""; color: Theme.foreground; font.pixelSize: Theme.fontTitle; font.weight: Font.Bold }
                                Badge { text: dlg.r.originLabel || ""; tone: "neutral" }
                                Badge { visible: (dlg.r.confidenceLabel || "").length > 0; text: dlg.r.confidenceLabel || ""; tone: "info" }
                            }
                            Repeater {
                                model: dlg.r.typeReasons || []
                                delegate: Text {
                                    required property var modelData
                                    Layout.fillWidth: true
                                    text: modelData
                                    wrapMode: Text.Wrap
                                    color: Theme.mutedForeground
                                    font.pixelSize: Theme.fontSmall
                                }
                            }
                        }
                    }
                    Card {
                        Layout.fillWidth: true
                        Layout.alignment: Qt.AlignTop
                        spacing: Theme.space1
                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: Theme.space1
                            Text { text: "质量 (只看信誉与实测)"; color: Theme.mutedForeground; font.pixelSize: Theme.fontCaption }
                            RowLayout {
                                spacing: Theme.space2
                                Badge { text: dlg.r.grade || ""; tone: dlg.r.gradeTone || "neutral"; solid: true }
                                Text {
                                    visible: (dlg.r.score || -1) >= 0
                                    text: dlg.r.score + " / 100"
                                    color: Theme.foreground
                                    font.pixelSize: Theme.fontBody
                                    font.family: Theme.fontMono
                                }
                            }
                            Repeater {
                                model: dlg.r.qualityReasons || []
                                delegate: Text {
                                    required property var modelData
                                    Layout.fillWidth: true
                                    text: modelData
                                    wrapMode: Text.Wrap
                                    color: Theme.mutedForeground
                                    font.pixelSize: Theme.fontSmall
                                }
                            }
                        }
                    }
                }

                RowLayout {
                    spacing: Theme.space2
                    Text { text: "AI"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
                    Repeater {
                        model: dlg.r.ai || []
                        delegate: Badge {
                            required property var modelData
                            text: modelData.name + " " + modelData.label + (modelData.region ? " " + modelData.region : "")
                            tone: dlg.accessTone(modelData.access)
                        }
                    }
                }

                Repeater {
                    model: dlg.r.sections || []
                    delegate: ColumnLayout {
                        id: section
                        required property var modelData
                        Layout.fillWidth: true
                        spacing: 2
                        Text { text: section.modelData.label; color: Theme.foreground; font.pixelSize: Theme.fontSmall; font.weight: Font.Bold }
                        Repeater {
                            model: section.modelData.rows
                            delegate: RowLayout {
                                id: row
                                required property var modelData
                                Layout.fillWidth: true
                                spacing: Theme.space2
                                Rectangle { implicitWidth: 8; implicitHeight: 8; radius: height / 2; color: dlg.signalColor(row.modelData.signal) }
                                Text {
                                    Layout.preferredWidth: 120
                                    text: row.modelData.source
                                    color: Theme.mutedForeground
                                    font.pixelSize: Theme.fontCaption
                                    font.family: Theme.fontMono
                                    elide: Text.ElideRight
                                }
                                Text {
                                    Layout.fillWidth: true
                                    text: row.modelData.note + (row.modelData.penalty > 0 ? "  (-" + row.modelData.penalty + ")" : "")
                                    color: Theme.foreground
                                    font.pixelSize: Theme.fontSmall
                                    wrapMode: Text.Wrap
                                }
                                Text {
                                    text: row.modelData.at
                                    color: Theme.textFaint
                                    font.pixelSize: Theme.fontCaption
                                    font.family: Theme.fontMono
                                }
                                IconButton {
                                    visible: row.modelData.url.length > 0
                                    iconName: "external-link"
                                    tip: "打开出处复查"
                                    onClicked: Qt.openUrlExternally(row.modelData.url)
                                }
                            }
                        }
                    }
                }

                Text {
                    Layout.fillWidth: true
                    visible: (dlg.r.skipped || []).length > 0
                    text: "未取得: " + (dlg.r.skipped || []).map(s => s.source + " (" + s.label + ")").join(", ")
                    wrapMode: Text.Wrap
                    color: Theme.textFaint
                    font.pixelSize: Theme.fontCaption
                }
            }
        }
    }

    Text {
        Layout.fillWidth: true
        visible: dlg.ia.error.length > 0
        text: dlg.ia.error
        wrapMode: Text.Wrap
        color: Theme.destructive
        font.pixelSize: Theme.fontSmall
    }

    buttons: [
        Button {
            visible: dlg.group.length === 0 && dlg.ia.reportNode.length > 0
            kind: "primary"
            iconName: "refresh-cw"
            text: dlg.hasReport ? "重新验货" : "开始验货"
            enabled: backend.connected && !dlg.ia.running
            onClicked: dlg.ia.auditNode(dlg.ia.reportNode, true)
        },
        Button { text: "关闭"; onClicked: dlg.close() }
    ]
}
