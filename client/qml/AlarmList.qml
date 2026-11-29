import QtQuick
import QtQuick.Controls.Basic

// Лента последних тревог на стене.
//
// Зачем отдельно от карточки. Карточка живёт четверть минуты и показывает
// одно, самое свежее событие. Дежурный не смотрит в экран непрерывно:
// событие, случившееся в этот момент, иначе пропадало бы бесследно, и по
// журналу потом не понять, было ли оно вообще. Лента хранит несколько
// последних — с временем и камерой, чтобы можно было вернуться к моменту.
//
// Лента не перекрывает видео: она узкая и стоит в углу, а строки мелкие.
Item {
    id: list

    /**
     * События от новых к старым: {timeText, cameraId, cameraName, text}.
     *
     * Разбор полей события — в карточке тревоги (AlarmCard.headline),
     * здесь только показ: одна и та же строка не должна собираться
     * в двух местах по-разному.
     */
    property var items: []

    signal activated(string cameraId, string cameraName)
    signal cleared()

    visible: items.length > 0
    implicitWidth: 300
    implicitHeight: column.implicitHeight + 16

    Rectangle {
        anchors.fill: parent
        radius: 8
        // Плотнее карточки: лента не должна притягивать взгляд сильнее
        // самой тревоги.
        color: "#cc111820"
        border.width: 1
        border.color: "#2a3442"
    }

    Column {
        id: column
        anchors.fill: parent
        anchors.margins: 8
        spacing: 2

        Row {
            width: parent.width
            spacing: 8

            Label {
                text: qsTr("Последние тревоги")
                color: "#8ab4f8"
                font.pixelSize: 11
                font.bold: true
                width: parent.width - clearButton.width - parent.spacing
                elide: Text.ElideRight
            }

            Button {
                id: clearButton
                text: "\u2715"
                flat: true
                implicitWidth: 20
                implicitHeight: 16
                padding: 0
                // Подсказка обязательна: крестик мелкий, и без неё
                // непонятно, что он очищает именно ленту.
                ToolTip.visible: hovered
                ToolTip.text: qsTr("Очистить ленту")
                onClicked: list.cleared()
            }
        }

        Repeater {
            model: list.items

            delegate: Item {
                id: row

                // modelData объявляем свойством: у делегата Repeater это
                // переменная контекста, и через id строки (row.modelData)
                // без объявления не видна.
                required property var modelData

                width: column.width
                height: 18

                Rectangle {
                    anchors.fill: parent
                    radius: 3
                    color: rowMouse.containsMouse ? "#33ffffff" : "transparent"
                }

                MouseArea {
                    id: rowMouse
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    // Нажатие открывает камеру события: чаще всего оператору
                    // нужно именно посмотреть, что там сейчас.
                    onClicked: list.activated(row.modelData.cameraId,
                                              row.modelData.cameraName)
                }

                Row {
                    anchors.fill: parent
                    anchors.leftMargin: 4
                    anchors.rightMargin: 4
                    spacing: 6

                    Label {
                        text: row.modelData.timeText
                        color: "#9aa4b2"
                        font.pixelSize: 11
                        font.family: "monospace"
                    }

                    Label {
                        text: row.modelData.text
                        color: "#e6edf3"
                        font.pixelSize: 11
                        width: row.width - 56
                        elide: Text.ElideRight
                    }
                }
            }
        }
    }
}
