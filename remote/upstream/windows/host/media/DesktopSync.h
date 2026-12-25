#pragma once
#include <windows.h>
#include <wtsapi32.h>
#include <string>

namespace tv {

struct DesktopSyncState {
    bool changed = false;
    bool attachedToInput = false;
    bool isSecure = false;
    bool mismatch = false;
    DWORD lastError = ERROR_SUCCESS;
};

inline std::wstring desktopObjectName(HDESK desk, DWORD* errOut = nullptr) {
    if (errOut) *errOut = ERROR_SUCCESS;
    if (!desk) {
        if (errOut) *errOut = ERROR_INVALID_HANDLE;
        return {};
    }
    DWORD needed = 0;
    if (!GetUserObjectInformationW(desk, UOI_NAME, nullptr, 0, &needed)) {
        const DWORD err = GetLastError();
        if (err != ERROR_INSUFFICIENT_BUFFER || needed == 0) {
            if (errOut) *errOut = err != ERROR_SUCCESS ? err : ERROR_GEN_FAILURE;
            return {};
        }
    }
    if (!needed) {
        if (errOut) *errOut = ERROR_GEN_FAILURE;
        return {};
    }
    std::wstring name(needed / sizeof(wchar_t), L'\0');
    if (!GetUserObjectInformationW(desk, UOI_NAME, name.data(), needed, &needed)) {
        if (errOut) *errOut = GetLastError();
        return {};
    }
    if (!name.empty() && name.back() == L'\0') name.pop_back();
    if (name.empty() && errOut) *errOut = ERROR_INVALID_DATA;
    return name;
}

// Inspects whether the calling thread is attached to the active input desktop without switching it.
inline DesktopSyncState checkThreadInputDesktop() {
    DesktopSyncState state{};
    HDESK input = OpenInputDesktop(0, FALSE, DESKTOP_READOBJECTS);
    if (!input) {
        state.lastError = GetLastError();
        return state;
    }

    DWORD inputNameErr = ERROR_SUCCESS;
    const std::wstring inputName = desktopObjectName(input, &inputNameErr);
    CloseDesktop(input);

    HDESK current = GetThreadDesktop(GetCurrentThreadId());
    DWORD currentNameErr = ERROR_SUCCESS;
    const std::wstring currentName = desktopObjectName(current, &currentNameErr);
    if (inputName.empty() || currentName.empty()) {
        state.lastError = inputNameErr != ERROR_SUCCESS ? inputNameErr : currentNameErr;
        return state;
    }

    state.isSecure = (_wcsicmp(inputName.c_str(), L"Default") != 0);
    if (_wcsicmp(inputName.c_str(), currentName.c_str()) == 0) {
        state.attachedToInput = true;
    } else {
        state.mismatch = true;
    }
    return state;
}

// hppet runs in the interactive user's session. Never follow a desktop switch.
inline DesktopSyncState syncThreadInputDesktopDetailed(HDESK* = nullptr) {
    return checkThreadInputDesktop();
}

inline bool syncThreadInputDesktop() {
    return syncThreadInputDesktopDetailed().changed;
}

// Returns true only when Windows explicitly reports the host process's session is locked.
inline bool isCurrentProcessSessionLocked() {
    WTSINFOEXW* info = nullptr;
    DWORD bytes = 0;
    if (!WTSQuerySessionInformationW(WTS_CURRENT_SERVER_HANDLE, WTS_CURRENT_SESSION, WTSSessionInfoEx,
                                     reinterpret_cast<LPWSTR*>(&info), &bytes) || !info) {
        return false;
    }
    const bool locked = bytes >= sizeof(WTSINFOEXW) &&
                        info->Level == 1 &&
                        info->Data.WTSInfoExLevel1.SessionFlags == WTS_SESSIONSTATE_LOCK;
    WTSFreeMemory(info);
    return locked;
}

} // namespace tv
