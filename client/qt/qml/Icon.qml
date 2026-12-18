// A Material path icon (24 grid) drawn with Shape, crisp at any size
import QtQuick
import QtQuick.Shapes

Shape {
    id: root
    property string path
    property int size: 18
    property color color: Theme.foreground
    implicitWidth: size
    implicitHeight: size
    preferredRendererType: Shape.CurveRenderer
    ShapePath {
        strokeWidth: -1
        fillColor: root.color
        scale: Qt.size(root.size / 24, root.size / 24)
        PathSvg { path: root.path }
    }
}
