cmake_minimum_required(VERSION 3.21)
project(hx-pxy-client VERSION 0.3.26 LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)
set(CMAKE_AUTOMOC ON)
set(CMAKE_EXPORT_COMPILE_COMMANDS ON)
if(NOT CMAKE_BUILD_TYPE AND NOT CMAKE_CONFIGURATION_TYPES)
    set(CMAKE_BUILD_TYPE RelWithDebInfo)
endif()

# Qt 6.8 is the floor (Debian CI); the user's Arch desktop runs 6.12.
# WebSockets: the remote terminal (docs/CLIENT_UNIFY.md §8 U6) is the daemon's only bidirectional stream.
find_package(Qt6 6.8 REQUIRED COMPONENTS Core Gui Widgets Network Concurrent WebSockets Qml Quick QuickControls2)
qt_standard_project_setup(REQUIRES 6.8)

# HX-UI-Qt: the shared HX component library (AppWindow, Sidebar, Card, DataTable, HxUpdater, ...). Every
# generic component comes from it; this app keeps only its pages and a few composite views.
# Local development against a checkout: -DFETCHCONTENT_SOURCE_DIR_HXUIQT=/path/to/HX-UI-Qt
include(FetchContent)
FetchContent_Declare(HxUiQt
    GIT_REPOSITORY https://github.com/HengXin666/HX-UI-Qt.git
    GIT_TAG        v0.17.0
    GIT_SHALLOW    TRUE)
FetchContent_MakeAvailable(HxUiQt)

# Single version source: project(VERSION) -> hxpxy_version.h (About/设置, updater, --version).
configure_file(src/app_version.h.in ${CMAKE_CURRENT_BINARY_DIR}/generated/hxpxy_version.h @ONLY)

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
    src/core/switch_op.cpp src/core/switch_op.h
    src/core/app_settings.cpp src/core/app_settings.h
    src/core/autostart.cpp src/core/autostart.h
    src/core/backend.cpp src/core/backend_actions.cpp src/core/backend.h
    src/core/groups_feed.cpp src/core/groups_feed.h
    src/core/backend_probe.cpp src/core/backend_latency.cpp src/core/backend_groups.cpp src/core/backend_daemon_info.cpp
    src/core/latency_run.cpp src/core/latency_run.h
    src/core/speed_test.cpp src/core/speed_test.h src/core/view_prefs.h
    src/core/diagnose.cpp src/core/diagnose.h
    src/core/checkup.cpp src/core/checkup.h
    src/core/leak_check.cpp src/core/leak_check.h src/core/leak_view.cpp src/core/leak_view.h
    src/core/ip_audit.cpp src/core/ip_audit_auto.cpp src/core/ip_audit.h
    src/core/node_board.cpp src/core/node_board_rows.cpp src/core/node_board.h
    src/core/node_speed.cpp src/core/node_speed.h
    src/core/ip_audit_keys.cpp src/core/ip_audit_keys.h
    src/core/env_fix.cpp src/core/env_fix.h
    src/core/listener_repin.cpp src/core/listener_repin.h
    src/core/agent_access.cpp src/core/agent_access.h
    src/core/site_items.cpp src/core/site_items.h
    src/core/site_probe.cpp src/core/site_probe.h
    src/core/site_test.cpp src/core/site_test.h
    src/models/connection_model.cpp src/models/connection_model.h
    src/models/connection_filter.cpp src/models/connection_filter.h
    src/models/node_model.cpp src/models/node_model.h
    src/models/node_filter.cpp src/models/node_filter.h
    src/models/brand_match.cpp src/models/brand_match.h
    src/models/group_model.cpp src/models/group_model.h
    src/models/route_summary.cpp src/models/route_summary.h
    src/models/log_model.cpp src/models/log_model.h
    src/models/rule_model.cpp src/models/rule_model.h
    src/models/rule_group_model.cpp src/models/rule_group_model.h
    src/models/profile_model.cpp src/models/profile_model.h
    src/models/traffic_history.cpp src/models/traffic_history.h
    src/models/topology_model.cpp src/models/topology_model.h
    src/models/topology_rules.cpp src/models/topology_rules.h
    src/core/rule_topology.cpp src/core/rule_topology.h
    src/core/target_search.cpp src/core/target_search.h
    src/core/node_groups.cpp src/core/node_groups.h
    src/models/server_node_model.cpp src/models/server_node_model.h
    src/core/server_nodes.cpp src/core/server_nodes.h
    src/models/keyed_row_model.cpp src/models/keyed_row_model.h
    src/models/exit_rows.cpp src/models/exit_rows.h
    src/models/residential_rows.cpp src/models/residential_rows.h
    src/models/residential_form.cpp src/models/residential_form.h
    src/core/server_groups.cpp src/core/server_groups.h
    src/core/server_egress.cpp src/core/server_egress.h
    src/core/server_residential.cpp src/core/server_residential.h
    src/models/relay_rows.cpp src/models/relay_rows.h
    src/models/relay_usage.cpp src/models/relay_usage.h
    src/models/service_form.cpp src/models/service_form.h
    src/core/server_relay.cpp src/core/server_relay.h
    src/core/server_services.cpp src/core/server_services.h
    src/core/server_entry.cpp src/core/server_entry.h
    src/models/remote_rows.cpp src/models/remote_rows.h
    src/core/server_remotes.cpp src/core/server_remotes.h
    src/models/forward_rows.cpp src/models/forward_rows.h
    src/core/client_forwards.cpp src/core/client_forwards.h
    src/models/terminal_buffer.cpp src/models/terminal_buffer.h
    src/core/remote_terminal.cpp src/core/remote_terminal.h
    src/core/exit_ip.cpp src/core/exit_ip.h
    src/tray/tray_icon_renderer.cpp src/tray/tray_icon_renderer.h
    src/tray/window_close.cpp src/tray/window_close.h
    src/tray/tun_cap_notice.cpp src/tray/tun_cap_notice.h
    src/desktop/plasmoid_installer.cpp src/desktop/plasmoid_installer.h
    src/daemon/launch_plan.cpp src/daemon/launch_plan.h
    src/app/handover_state.cpp src/app/handover_state.h
    src/app/instance_protocol.cpp src/app/instance_protocol.h
    src/app/single_instance.cpp src/app/single_instance.h
    src/daemon/daemon_launcher.cpp src/daemon/daemon_launcher.h src/daemon/daemon_tun.cpp
    src/daemon/daemon_update.cpp src/daemon/upgrade_guard.cpp src/daemon/upgrade_guard.h
)
target_include_directories(hxpxy_core PUBLIC src ${CMAKE_CURRENT_BINARY_DIR}/generated)
target_link_libraries(hxpxy_core PUBLIC Qt6::Core Qt6::Gui Qt6::Network Qt6::Concurrent Qt6::WebSockets)
target_compile_options(hxpxy_core PRIVATE -Wall -Wextra)
# source builds find the KDE panel widget in the checkout; installs and the AppImage use share/hx-pxy-client/plasmoid
target_compile_definitions(hxpxy_core PRIVATE HXPXY_SOURCE_PLASMOID="${CMAKE_CURRENT_SOURCE_DIR}/../plasmoid")

qt_add_executable(hx-pxy-client
    src/main.cpp
    src/app/screenshot_runner.cpp src/app/screenshot_runner.h
    src/app/frame_log.cpp src/app/frame_log.h
    src/tray/tray_controller.cpp src/tray/tray_controller.h
)
target_compile_options(hx-pxy-client PRIVATE -Wall -Wextra)

file(GLOB HXPXY_QML CONFIGURE_DEPENDS ${CMAKE_CURRENT_SOURCE_DIR}/qml/*.qml)
list(SORT HXPXY_QML)
foreach(f ${HXPXY_QML})
    get_filename_component(n ${f} NAME)
    # place every file at the module root, next to qmldir and the C++ types
    set_source_files_properties(${f} PROPERTIES QT_RESOURCE_ALIAS ${n})
endforeach()
qt_add_qml_module(hx-pxy-client
    URI HxPxy
    VERSION 1.0
    QML_FILES ${HXPXY_QML}
)
target_link_libraries(hx-pxy-client PRIVATE hxpxy_core Qt6::Widgets Qt6::Qml Qt6::Quick Qt6::QuickControls2)
hxui_link(hx-pxy-client)

# App icon: window icon and tray fallback come from :/icons; the hicolor copies serve the .desktop entry.
set(HXPXY_ICON_SIZES 16 32 48 64 128 256 512)
set(HXPXY_ICON_FILES)
foreach(size ${HXPXY_ICON_SIZES})
    list(APPEND HXPXY_ICON_FILES assets/icons/hx-pxy-${size}.png)
    install(FILES assets/icons/hx-pxy-${size}.png
        DESTINATION share/icons/hicolor/${size}x${size}/apps RENAME hx-pxy.png)
endforeach()
qt_add_resources(hx-pxy-client "app_icons" PREFIX "/icons" BASE assets/icons FILES ${HXPXY_ICON_FILES})

install(TARGETS hx-pxy-client RUNTIME DESTINATION bin)
install(FILES packaging/hx-pxy.desktop DESTINATION share/applications)
install(DIRECTORY ../plasmoid/ DESTINATION share/hx-pxy-client/plasmoid PATTERN "README.md" EXCLUDE)

option(HXPXY_TESTS "build unit tests (ctest)" ON)
if(HXPXY_TESTS)
    find_package(Qt6 6.8 REQUIRED COMPONENTS Test)
    enable_testing()
    foreach(t api_types sse_parser connection_model tray_icon models_misc backend_live daemon_launcher daemon_update daemon_ownership window_close autostart_default round2 client021 topology exit_ip site_test c4_brands_filter server_nodes exit_page relay_page remotes_page remote_terminal residential_edit service_edit diagnose checkup ip_audit tun_cap_notice forwards_page agent_access big_groups groups_feed handover single_instance soft_restart switch_op)
        add_executable(test_${t} tests/test_${t}.cpp)
        if(t STREQUAL "api_types")
            target_sources(test_${t} PRIVATE tests/api_fixtures.cpp)
        endif()
        target_link_libraries(test_${t} PRIVATE hxpxy_core Qt6::Test)
        add_test(NAME ${t} COMMAND test_${t})
        set_tests_properties(${t} PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    endforeach()
    # 泄露检测 (#165): kept out of the shared list above so parallel page work does not collide on one line
    add_executable(test_leak_check tests/test_leak_check.cpp)
    target_link_libraries(test_leak_check PRIVATE hxpxy_core Qt6::Test)
    add_test(NAME leak_check COMMAND test_leak_check)
    set_tests_properties(leak_check PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    add_executable(test_leak_view tests/test_leak_view.cpp)
    target_link_libraries(test_leak_view PRIVATE hxpxy_core Qt6::Test)
    add_test(NAME leak_view COMMAND test_leak_view)
    set_tests_properties(leak_view PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    # 修复环境 (#163), apart from the list above so parallel branches adding tests do not collide on one line
    add_executable(test_env_fix tests/test_env_fix.cpp)
    target_link_libraries(test_env_fix PRIVATE hxpxy_core Qt6::Test)
    add_test(NAME env_fix COMMAND test_env_fix)
    set_tests_properties(env_fix PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    # 改钉预览 (#215), apart from the shared list for the same reason
    add_executable(test_relay_usage tests/test_relay_usage.cpp)
    target_link_libraries(test_relay_usage PRIVATE hxpxy_core Qt6::Test)
    add_test(NAME relay_usage COMMAND test_relay_usage)
    set_tests_properties(relay_usage PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    add_executable(test_listener_repin tests/test_listener_repin.cpp)
    target_link_libraries(test_listener_repin PRIVATE hxpxy_core Qt6::Test)
    add_test(NAME listener_repin COMMAND test_listener_repin)
    set_tests_properties(listener_repin PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    # 节点看板 (#164), apart from the shared list for the same reason
    add_executable(test_node_board tests/test_node_board.cpp)
    target_link_libraries(test_node_board PRIVATE hxpxy_core Qt6::Test)
    add_test(NAME node_board COMMAND test_node_board)
    set_tests_properties(node_board PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    # 代理页先筛后测与路由总览 (#242, #243), apart from the shared list for the same reason
    add_executable(test_proxies_intent tests/test_proxies_intent.cpp)
    target_link_libraries(test_proxies_intent PRIVATE hxpxy_core Qt6::Test)
    add_test(NAME proxies_intent COMMAND test_proxies_intent)
    set_tests_properties(proxies_intent PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    # 规则拓扑 (#252), apart from the shared list for the same reason
    add_executable(test_rule_topology tests/test_rule_topology.cpp)
    target_link_libraries(test_rule_topology PRIVATE hxpxy_core Qt6::Test)
    add_test(NAME rule_topology COMMAND test_rule_topology)
    set_tests_properties(rule_topology PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    # 网速: 看板速度列, 测一下, 历史, 自动抽样, 切换关闭模式 (#253, #259, #261), apart from the shared list for the same reason
    add_executable(test_node_speed tests/test_node_speed.cpp)
    target_link_libraries(test_node_speed PRIVATE hxpxy_core Qt6::Test)
    add_test(NAME node_speed COMMAND test_node_speed)
    set_tests_properties(node_speed PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    # 概览 connection line (#192), apart from the list above so parallel branches adding tests do not collide on one line
    add_executable(test_connection_state tests/test_connection_state.cpp)
    target_link_libraries(test_connection_state PRIVATE hxpxy_core Qt6::Test)
    add_test(NAME connection_state COMMAND test_connection_state)
    set_tests_properties(connection_state PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
endif()
