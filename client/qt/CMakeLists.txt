cmake_minimum_required(VERSION 3.21)
project(hx-pxy-client VERSION 0.1.0 LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)
set(CMAKE_AUTOMOC ON)
set(CMAKE_EXPORT_COMPILE_COMMANDS ON)
if(NOT CMAKE_BUILD_TYPE AND NOT CMAKE_CONFIGURATION_TYPES)
    set(CMAKE_BUILD_TYPE RelWithDebInfo)
endif()

# Qt 6.8 is the floor (Debian CI); the user's Arch desktop runs 6.12.
find_package(Qt6 6.8 REQUIRED COMPONENTS Core Gui Widgets Network Concurrent Qml Quick QuickControls2)
qt_standard_project_setup(REQUIRES 6.8)

# Everything that does not need the QML engine: API client, SSE, models, formatting, tray rendering.
# Unit tests link this.
add_library(hxpxy_core STATIC
    src/api/types.cpp src/api/types.h
    src/api/token_source.cpp src/api/token_source.h
    src/api/api_client.cpp src/api/api_client.h
    src/api/sse_parser.cpp src/api/sse_parser.h
    src/api/event_stream.cpp src/api/event_stream.h
    src/core/format.cpp src/core/format.h
    src/core/error_text.cpp src/core/error_text.h
    src/core/client_status.cpp src/core/client_status.h
    src/core/app_settings.cpp src/core/app_settings.h
    src/core/autostart.cpp src/core/autostart.h
    src/core/backend.cpp src/core/backend_actions.cpp src/core/backend.h
    src/models/connection_model.cpp src/models/connection_model.h
    src/models/connection_filter.cpp src/models/connection_filter.h
    src/models/node_model.cpp src/models/node_model.h
    src/models/group_model.cpp src/models/group_model.h
    src/models/log_model.cpp src/models/log_model.h
    src/models/rule_model.cpp src/models/rule_model.h
    src/models/profile_model.cpp src/models/profile_model.h
    src/models/traffic_history.cpp src/models/traffic_history.h
    src/tray/tray_icon_renderer.cpp src/tray/tray_icon_renderer.h
)
target_include_directories(hxpxy_core PUBLIC src)
target_link_libraries(hxpxy_core PUBLIC Qt6::Core Qt6::Gui Qt6::Network Qt6::Concurrent)
target_compile_options(hxpxy_core PRIVATE -Wall -Wextra)

qt_add_executable(hx-pxy-client
    src/main.cpp
    src/app/single_instance.cpp src/app/single_instance.h
    src/app/screenshot_runner.cpp src/app/screenshot_runner.h
    src/tray/tray_controller.cpp src/tray/tray_controller.h
)
# the generated QML type registration includes <speed_chart.h> by bare name
target_include_directories(hx-pxy-client PRIVATE src/ui)
target_compile_definitions(hx-pxy-client PRIVATE HXPXY_VERSION="${PROJECT_VERSION}")
target_compile_options(hx-pxy-client PRIVATE -Wall -Wextra)

set_source_files_properties(qml/Theme.qml qml/Icons.qml PROPERTIES QT_QML_SINGLETON_TYPE TRUE)
qt_add_qml_module(hx-pxy-client
    URI HxPxy
    VERSION 1.0
    SOURCES
        src/ui/speed_chart.cpp src/ui/speed_chart.h
    QML_FILES
        qml/Main.qml
        qml/Theme.qml
        qml/Icons.qml
        qml/Icon.qml
        qml/ToolTipLite.qml
        qml/IconButton.qml
        qml/PillButton.qml
        qml/ToggleSwitch.qml
        qml/Badge.qml
        qml/LatencyBadge.qml
        qml/FieldBox.qml
        qml/Card.qml
        qml/SettingRow.qml
        qml/Segmented.qml
        qml/EmptyState.qml
        qml/PageHeader.qml
        qml/Toast.qml
        qml/HxDialog.qml
        qml/ConfirmDialog.qml
        qml/NavItem.qml
        qml/CodeEditor.qml
        qml/OfflineBanner.qml
        qml/StatLine.qml
        qml/PortRow.qml
        qml/UsageBar.qml
        qml/ProfileSummary.qml
        qml/OverviewPage.qml
        qml/NodeTile.qml
        qml/GroupCard.qml
        qml/ProxiesPage.qml
        qml/ProfileRow.qml
        qml/EnhancementEditor.qml
        qml/AddProfileDialog.qml
        qml/ImportDialog.qml
        qml/ProfilesPage.qml
        qml/SortHeader.qml
        qml/ConnectionRow.qml
        qml/ConnectionsPage.qml
        qml/RulesPage.qml
        qml/LogsPage.qml
        qml/SettingsPage.qml
)
target_link_libraries(hx-pxy-client PRIVATE hxpxy_core Qt6::Widgets Qt6::Qml Qt6::Quick Qt6::QuickControls2)

install(TARGETS hx-pxy-client RUNTIME DESTINATION bin)

option(HXPXY_TESTS "build unit tests (ctest)" ON)
if(HXPXY_TESTS)
    find_package(Qt6 6.8 REQUIRED COMPONENTS Test)
    enable_testing()
    foreach(t api_types sse_parser connection_model tray_icon models_misc)
        add_executable(test_${t} tests/test_${t}.cpp)
        if(t STREQUAL "api_types")
            target_sources(test_${t} PRIVATE tests/api_fixtures.cpp)
        endif()
        target_link_libraries(test_${t} PRIVATE hxpxy_core Qt6::Test)
        add_test(NAME ${t} COMMAND test_${t})
        set_tests_properties(${t} PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    endforeach()
endif()
