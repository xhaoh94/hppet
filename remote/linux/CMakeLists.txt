# SPDX-License-Identifier: AGPL-3.0-only
cmake_minimum_required(VERSION 3.22)
project(hppet_linux C)
set(CMAKE_C_STANDARD 11)
set(CMAKE_ARCHIVE_OUTPUT_DIRECTORY "${CMAKE_BINARY_DIR}/lib")
set(TAILRTC_BUILD_TESTS OFF CACHE BOOL "")
set(TAILRTC_DTLS_SERVER_ONLY OFF CACHE BOOL "")
add_subdirectory(../upstream/tailrtc rtc)

find_program(WAYLAND_SCANNER wayland-scanner REQUIRED)
find_path(WAYLAND_INCLUDE wayland-client.h REQUIRED)
set(linux_src "${CMAKE_CURRENT_SOURCE_DIR}/../upstream/linux")
add_library(hppet-linux STATIC host.c desktop.c clipboard.c
    ${linux_src}/src/encoder/tr_sw_csc.c
    ${linux_src}/src/encoder/tr_encoder_sw.c)
target_include_directories(hppet-linux PRIVATE ${linux_src}/include ${WAYLAND_INCLUDE} ${CMAKE_CURRENT_BINARY_DIR})
target_link_libraries(hppet-linux PRIVATE tailrtc)
target_compile_options(hppet-linux PRIVATE -Wall -Wextra -Werror)
foreach(ext wlr-screencopy-unstable-v1 wlr-virtual-pointer-unstable-v1 virtual-keyboard-unstable-v1 wlr-data-control-unstable-v1)
    if(ext STREQUAL "wlr-data-control-unstable-v1")
        set(xml "${CMAKE_CURRENT_SOURCE_DIR}/${ext}.xml")
    else()
        set(xml "${linux_src}/protocols/${ext}.xml")
    endif()
    add_custom_command(OUTPUT "${ext}.h" "${ext}.c"
        COMMAND "${WAYLAND_SCANNER}" client-header "${xml}" "${ext}.h"
        COMMAND "${WAYLAND_SCANNER}" private-code "${xml}" "${ext}.c"
        DEPENDS "${xml}" VERBATIM)
    target_sources(hppet-linux PRIVATE "${ext}.h" "${ext}.c")
endforeach()
