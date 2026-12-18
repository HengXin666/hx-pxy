// 规则: the compiled rule table with search; each row shows where the rule came from
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts

ColumnLayout {
    id: page
    spacing: 12
    function sourceTint(s) {
        if (s === "client") return Theme.warning;
        if (s.indexOf("enhancement:") === 0) return Theme.brand;
        if (s.indexOf("global:") === 0) return Theme.info;
        return Theme.mutedForeground;
    }

    PageHeader {
        Layout.leftMargin: 24
        Layout.rightMargin: 24
        Layout.topMargin: 22
        title: "规则"
        subtitle: backend.rules.count + " 条" + (backend.rules.text.length > 0 ? " 匹配" : "") + " · 从上到下匹配, 第一条命中即生效"
        FieldBox {
            icon: Icons.search
            placeholder: "搜索 类型 / 内容 / 策略 / 来源"
            implicitWidth: 280
            onTextChanged: backend.rules.text = text
        }
    }

    Rectangle {
        Layout.fillWidth: true
        Layout.fillHeight: true
        Layout.leftMargin: 24
        Layout.rightMargin: 24
        Layout.bottomMargin: 24
        radius: Theme.radiusXl
        color: Theme.card
        border.color: Theme.border
        clip: true

        ListView {
            id: list
            anchors.fill: parent
            anchors.margins: 1
            clip: true
            reuseItems: true
            boundsBehavior: Flickable.StopAtBounds
            model: backend.rules
            ScrollBar.vertical: ScrollBar {}
            delegate: Rectangle {
                required property int index
                required property int ruleIndex
                required property string type
                required property string payload
                required property string proxy
                required property string source
                required property string sourceLabel
                width: list.width
                height: 36
                color: index % 2 ? Theme.surface1 : "transparent"
                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 14
                    anchors.rightMargin: 14
                    spacing: 12
                    Text {
                        Layout.preferredWidth: 44
                        text: ruleIndex
                        color: Theme.textFaint
                        font.pixelSize: 11
                        font.family: Theme.fontMono
                        horizontalAlignment: Text.AlignRight
                    }
                    Text {
                        Layout.preferredWidth: 130
                        text: type
                        color: Theme.mutedForeground
                        font.pixelSize: 12
                        font.family: Theme.fontMono
                        elide: Text.ElideRight
                    }
                    Text {
                        Layout.fillWidth: true
                        text: payload.length > 0 ? payload : "—"
                        color: Theme.foreground
                        font.pixelSize: 13
                        font.family: Theme.fontMono
                        elide: Text.ElideRight
                    }
                    Text {
                        Layout.preferredWidth: 140
                        text: proxy
                        color: proxy === "DIRECT" ? Theme.success : proxy === "REJECT" ? Theme.destructive : Theme.brand
                        font.pixelSize: 12
                        font.weight: Font.Medium
                        elide: Text.ElideRight
                    }
                    Item {
                        Layout.preferredWidth: 120
                        Layout.preferredHeight: 20
                        Badge { anchors.right: parent.right; text: sourceLabel; tint: page.sourceTint(source) }
                    }
                }
            }
        }
        EmptyState {
            anchors.centerIn: parent
            visible: list.count === 0
            icon: Icons.list
            title: !backend.connected ? "未连接" : backend.rules.text.length > 0 ? "没有匹配的规则" : "规则表为空"
        }
    }
}
