// SiteDialog: add or edit a 测试 page item: name and URL, with a live preview of the tile's mark (matched from
// the name, then the host, by HxBrands.brandFor; an edited default keeps its own mark when nothing matches).
//   SiteDialog { id: dlg; tester: siteTester }   dlg.openNew()   dlg.openEdit(row, name, url, brand)
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    property var tester
    property int row: -1
    property string fixedBrand: ""

    readonly property string host: {
        const m = urlField.text.trim().match(/^https?:\/\/([^\/:?#]+)/i);
        return m ? m[1] : "";
    }
    readonly property string autoSlug: HxBrands.brandFor(nameField.text) || HxBrands.brandFor(host)
    readonly property string slug: autoSlug !== "" ? autoSlug : fixedBrand
    readonly property bool matched: slug !== "" && HxBrands.has(slug)
    readonly property color mark: matched ? HxBrands.color(slug) : Theme.mutedForeground
    readonly property bool urlOk: tester ? tester.validUrl(urlField.text) : false
    readonly property bool canSave: nameField.text.trim().length > 0 && urlOk

    title: row < 0 ? "添加测试项" : "编辑测试项"
    iconName: row < 0 ? "plus" : "pencil"
    dialogWidth: 440

    function openNew() {
        row = -1;
        fixedBrand = "";
        nameField.text = "";
        urlField.text = "https://";
        open();
        nameField.forceActiveFocus();
    }
    function openEdit(r, name, url, brand) {
        row = r;
        fixedBrand = brand;
        nameField.text = name;
        urlField.text = url;
        open();
        nameField.forceActiveFocus();
    }
    function openDemo(name, url) {
        openNew();
        nameField.text = name;
        urlField.text = url;
    }
    function save() {
        if (!canSave) return;
        // store "" (match live) unless only the original mark fits
        const b = autoSlug === "" ? fixedBrand : "";
        const ok = row < 0 ? tester.add(nameField.text, urlField.text, b) : tester.update(row, nameField.text, urlField.text, b);
        if (ok) close();
    }

    // preview: the tile as it will look
    Rectangle {
        Layout.fillWidth: true
        implicitHeight: 62
        radius: Theme.radiusLg
        color: Qt.rgba(dlg.mark.r, dlg.mark.g, dlg.mark.b, Theme.dark ? 0.08 : 0.05)
        border.width: 1
        border.color: Qt.rgba(dlg.mark.r, dlg.mark.g, dlg.mark.b, 0.35)
        Behavior on color { ColorAnimation { duration: Theme.durBase } }
        RowLayout {
            anchors.fill: parent
            anchors.leftMargin: Theme.space3
            anchors.rightMargin: Theme.space3
            spacing: Theme.space3
            Rectangle {
                Layout.preferredWidth: 36
                Layout.preferredHeight: 36
                radius: Theme.radiusMd
                color: Qt.rgba(dlg.mark.r, dlg.mark.g, dlg.mark.b, Theme.dark ? 0.14 : 0.1)
                BrandIcon {
                    anchors.centerIn: parent
                    size: 20
                    brand: dlg.slug
                    name: nameField.text.length > 0 ? nameField.text : "?"
                    colored: true
                }
            }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 1
                Text {
                    Layout.fillWidth: true
                    text: nameField.text.trim().length > 0 ? nameField.text.trim() : "名称"
                    color: nameField.text.trim().length > 0 ? Theme.foreground : Theme.textFaint
                    font.pixelSize: Theme.fontBody
                    font.weight: Font.DemiBold
                    elide: Text.ElideRight
                }
                Text {
                    Layout.fillWidth: true
                    text: dlg.matched ? "图标 · " + HxBrands.title(dlg.slug) : "图标 · 未匹配, 用首字"
                    color: Theme.textFaint
                    font.pixelSize: Theme.fontCaption
                    elide: Text.ElideRight
                }
            }
        }
    }

    Text { text: "名称"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall; Layout.topMargin: Theme.space1 }
    TextField {
        id: nameField
        Layout.fillWidth: true
        placeholderText: "例如 GitHub"
        onAccepted: urlField.forceActiveFocus()
    }
    Text { text: "URL"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    TextField {
        id: urlField
        Layout.fillWidth: true
        iconName: "link"
        placeholderText: "https://example.com"
        error: text.length > 8 && !dlg.urlOk
        onAccepted: dlg.save()
    }
    Text {
        Layout.fillWidth: true
        text: urlField.error ? "需要 http:// 或 https:// 开头的地址" : "计时到响应头; 任何 HTTP 状态都算可达"
        color: urlField.error ? Theme.destructive : Theme.textFaint
        font.pixelSize: Theme.fontCaption
        wrapMode: Text.WordWrap
    }

    buttons: [
        Button { text: "取消"; kind: "ghost"; onClicked: dlg.close() },
        Button { text: dlg.row < 0 ? "添加" : "保存"; kind: "primary"; enabled: dlg.canSave; onClicked: dlg.save() }
    ]
}
