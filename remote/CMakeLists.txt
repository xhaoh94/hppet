cmake_minimum_required(VERSION 3.24)
project(hppet_remote LANGUAGES C CXX)
set(CMAKE_MSVC_RUNTIME_LIBRARY MultiThreaded)
set(CMAKE_CXX_STANDARD 20)
set(CMAKE_C_STANDARD 11)
add_compile_definitions(WIN32_LEAN_AND_MEAN NOMINMAX UNICODE _UNICODE _WIN32_WINNT=0x0A00 _CRT_SECURE_NO_WARNINGS)
add_compile_options(/utf-8)
set(TAILRTC_BUILD_TESTS ON CACHE BOOL "Run upstream tests" FORCE)
set(TAILRTC_DTLS_SERVER_ONLY OFF CACHE BOOL "" FORCE)
add_subdirectory(upstream/tailrtc)
enable_testing()
add_executable(remote_loopback native/loopback.cpp)
target_link_libraries(remote_loopback PRIVATE tailrtc)
add_test(NAME remote_loopback COMMAND remote_loopback)
add_test(NAME remote_loss COMMAND remote_loopback drop)
set(host upstream/windows/host)
file(GLOB capture CONFIGURE_DEPENDS ${host}/media/*.cpp)
add_library(capture STATIC ${capture} ${host}/media/SehGuard.c ${host}/rtc/Input.cpp ${host}/rtc/RtcMedia.cpp)
target_include_directories(capture PUBLIC ${host})
target_link_libraries(capture PUBLIC d3d11 d3dcompiler dxgi shcore windowsapp mfplat mfuuid mf ole32 oleaut32 winmm user32 gdi32 shlwapi uuid dwmapi wtsapi32 advapi32 shell32)
add_executable(remote_input native/input_test.cpp)
target_link_libraries(remote_input PRIVATE capture)
add_test(NAME remote_input COMMAND remote_input)
add_library(decode STATIC native/decoder.cpp)
target_link_libraries(decode PUBLIC d3d11 mfplat mfuuid ole32 wmcodecdspuuid strmiids)
add_library(hppet-media SHARED native/bridge.cpp)
target_link_libraries(hppet-media PRIVATE capture decode tailrtc)

# The normal remote worker never talks to Winlogon. This separate, static-CRT
# Credential Provider is loaded by LogonUI and consumes only the short-lived,
# CryptProtectMemory-protected handoff created by the worker.
add_library(hppet-unlock SHARED
    windows_unlock/windows_unlock.cpp
    windows_unlock/credential_provider.cpp
    windows_unlock/credential_provider.def)
target_link_libraries(hppet-unlock PRIVATE
    advapi32 wtsapi32 credui crypt32 secur32 shlwapi ole32 uuid)
set_target_properties(hppet-unlock PROPERTIES OUTPUT_NAME "hppet-unlock")

add_executable(remote_decode native/decode_test.cpp)
target_link_libraries(remote_decode PRIVATE decode)
if(TEST_H264)
    add_executable(remote_video native/video_test.cpp)
    target_link_libraries(remote_video PRIVATE hppet-media tailrtc)
    add_test(NAME remote_video COMMAND remote_video "${TEST_H264}")
    add_test(NAME remote_decode COMMAND remote_decode "${TEST_H264}")
endif()
