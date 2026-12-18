// Latency text coloured by value: green < 200 ms, amber < 500 ms, red above or timeout, grey untested
import QtQuick

Text {
    property int delay: 0
    property string label: ""
    color: label === "超时" ? Theme.destructive
         : delay <= 0 ? Theme.textFaint
         : delay < 200 ? Theme.success
         : delay < 500 ? Theme.warning : Theme.destructive
    text: label
    font.pixelSize: 11
    font.family: Theme.fontMono
    font.weight: Font.Medium
}
