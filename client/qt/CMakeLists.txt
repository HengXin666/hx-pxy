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
    src/daemon/launch_plan.cpp src/daemon/launch_plan.h
    src/daemon/daemon_launcher.cpp src/daemon/daemon_launcher.h
    # AppImage self-update; TO BE MOVED to HX-UI-Qt (shared with HXLoLi-Studio)
    src/update/version.cpp src/update/version.h
    src/update/github.cpp src/update/github.h
    src/update/installer.cpp src/update/installer.h
    src/update/updater.cpp src/update/updater.h
)
target_include_directories(hxpxy_core PUBLIC src ${CMAKE_CURRENT_BINARY_DIR}/generated)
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
target_compile_options(hx-pxy-client PRIVATE -Wall -Wextra)

file(GLOB HXPXY_QML CONFIGURE_DEPENDS ${CMAKE_CURRENT_SOURCE_DIR}/qml/*.qml)
list(SORT HXPXY_QML)
foreach(f ${HXPXY_QML})
    get_filename_component(n ${f} NAME)
    # place every file at the module root, next to qmldir and the C++ types
    set_source_files_properties(${f} PROPERTIES QT_RESOURCE_ALIAS ${n})
endforeach()
set_source_files_properties(qml/Theme.qml qml/Icons.qml PROPERTIES QT_QML_SINGLETON_TYPE TRUE)
qt_add_qml_module(hx-pxy-client
    URI HxPxy
    VERSION 1.0
    SOURCES
        src/ui/speed_chart.cpp src/ui/speed_chart.h
    QML_FILES ${HXPXY_QML}
)
target_link_libraries(hx-pxy-client PRIVATE hxpxy_core Qt6::Widgets Qt6::Qml Qt6::Quick Qt6::QuickControls2)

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

option(HXPXY_TESTS "build unit tests (ctest)" ON)
if(HXPXY_TESTS)
    find_package(Qt6 6.8 REQUIRED COMPONENTS Test)
    enable_testing()
    foreach(t api_types sse_parser connection_model tray_icon models_misc backend_live updater daemon_launcher)
        add_executable(test_${t} tests/test_${t}.cpp)
        if(t STREQUAL "api_types")
            target_sources(test_${t} PRIVATE tests/api_fixtures.cpp)
        endif()
        target_link_libraries(test_${t} PRIVATE hxpxy_core Qt6::Test)
        add_test(NAME ${t} COMMAND test_${t})
        set_tests_properties(${t} PROPERTIES ENVIRONMENT "QT_QPA_PLATFORM=offscreen")
    endforeach()
endif()
