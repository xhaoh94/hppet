// SPDX-License-Identifier: AGPL-3.0-only
// Windows Credential Provider handoff for hppet remote unlock.

#include "windows_unlock.h"

#include <aclapi.h>
#include <dpapi.h>
#include <sddl.h>
#include <wtsapi32.h>

#include <cstddef>
#include <cstring>
#include <vector>

namespace hppet::windows_unlock {
namespace {

enum Phase : LONG { preparing, ready, consumed, rejected, completed, cancelled };

struct Grant {
  LONG phase;
  DWORD logon_pid;
  ULONGLONG issued;
  char nonce[64];
  DWORD password_size;
  BYTE encrypted[1024];  // Must be a multiple of CRYPTPROTECTMEMORY_BLOCK_SIZE.
};

// Keep this ABI in lockstep with go/cmd/hppet-remote/windows_unlock.go. The
// trailing four bytes are the natural 8-byte struct padding on amd64.
static_assert(offsetof(Grant, nonce) == 16);
static_assert(offsetof(Grant, password_size) == 80);
static_assert(offsetof(Grant, encrypted) == 84);
static_assert(sizeof(Grant) == 1112);
static_assert(sizeof(((PasswordBuffer*)nullptr)->text) <=
              sizeof(((Grant*)nullptr)->encrypted));

struct Mapping {
  HANDLE handle = nullptr;
  Grant* grant = nullptr;

  ~Mapping() {
    if (grant) UnmapViewOfFile(grant);
    if (handle) CloseHandle(handle);
  }

  bool Open() {
    handle = OpenFileMappingW(FILE_MAP_READ | FILE_MAP_WRITE | READ_CONTROL,
                              FALSE, kMapping);
    if (handle) {
      grant = static_cast<Grant*>(MapViewOfFile(
          handle, FILE_MAP_WRITE, 0, 0, sizeof(Grant)));
    }
    return grant != nullptr;
  }
};

DWORD ActiveConsoleSession() {
  return WTSGetActiveConsoleSessionId();
}

bool CurrentConsole(DWORD& session) {
  if (!ProcessIdToSessionId(GetCurrentProcessId(), &session)) return false;
  return session != 0xFFFFFFFF && session == ActiveConsoleSession();
}

std::vector<BYTE> TokenUserInfo(HANDLE token) {
  DWORD size = 0;
  GetTokenInformation(token, TokenUser, nullptr, 0, &size);
  if (!size) return {};
  std::vector<BYTE> info(size);
  if (!GetTokenInformation(token, TokenUser, info.data(), size, &size))
    return {};
  return info;
}

std::vector<BYTE> EffectiveUser() {
  HANDLE token = nullptr;
  if (!OpenThreadToken(GetCurrentThread(), TOKEN_QUERY, TRUE, &token) &&
      (GetLastError() != ERROR_NO_TOKEN ||
       !OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &token))) {
    return {};
  }
  auto info = TokenUserInfo(token);
  CloseHandle(token);
  return info;
}

std::wstring SessionString(DWORD session, WTS_INFO_CLASS field) {
  LPWSTR text = nullptr;
  DWORD bytes = 0;
  if (!WTSQuerySessionInformationW(WTS_CURRENT_SERVER_HANDLE, session, field,
                                   &text, &bytes)) {
    return {};
  }
  std::wstring result(text ? text : L"");
  WTSFreeMemory(text);
  return result;
}

bool LocalAccount(DWORD session) {
  wchar_t computer[MAX_COMPUTERNAME_LENGTH + 1]{};
  DWORD length = ARRAYSIZE(computer);
  return GetComputerNameW(computer, &length) && length &&
         _wcsicmp(SessionString(session, WTSDomainName).c_str(), computer) == 0;
}

RequestInfo Identify(Mapping& mapping) {
  RequestInfo info;
  auto* grant = mapping.grant;
  if (!grant || InterlockedCompareExchange(&grant->phase, ready, ready) != ready ||
      grant->logon_pid != GetCurrentProcessId() || !ConsoleLocked() ||
      GetTickCount64() - grant->issued >= kRequestLifetimeMs) {
    return {};
  }

  const DWORD session = ActiveConsoleSession();
  const auto user = SessionString(session, WTSUserName);
  const auto domain = SessionString(session, WTSDomainName);
  if (user.empty() || domain.empty()) return {};
  info.account = domain + L"\\" + user;

  BYTE sid[SECURITY_MAX_SID_SIZE]{};
  DWORD sid_bytes = sizeof(sid);
  DWORD domain_chars = 256;
  wchar_t resolved_domain[256]{};
  SID_NAME_USE use{};
  if (!LookupAccountNameW(nullptr, info.account.c_str(), sid, &sid_bytes,
                          resolved_domain, &domain_chars, &use) ||
      use != SidTypeUser) {
    return {};
  }

  PSID owner = nullptr;
  PSECURITY_DESCRIPTOR security = nullptr;
  if (GetSecurityInfo(mapping.handle, SE_KERNEL_OBJECT,
                      OWNER_SECURITY_INFORMATION, &owner, nullptr, nullptr,
                      nullptr, &security) != ERROR_SUCCESS) {
    return {};
  }
  const bool matches = owner && EqualSid(owner, sid);
  if (security) LocalFree(security);

  LPWSTR sid_text = nullptr;
  if (!matches ||
      !ConvertSidToStringSidW(reinterpret_cast<PSID>(sid), &sid_text)) {
    return {};
  }
  info.sid = sid_text;
  LocalFree(sid_text);
  info.nonce.assign(grant->nonce, sizeof(grant->nonce));
  info.expires = grant->issued + kRequestLifetimeMs;
  return info;
}

}  // namespace

bool ConsoleLocked() {
  DWORD session = 0xFFFFFFFF;
  if (!CurrentConsole(session)) return false;

  LPWSTR data = nullptr;
  DWORD bytes = 0;
  if (!WTSQuerySessionInformationW(WTS_CURRENT_SERVER_HANDLE, session,
                                   WTSSessionInfoEx, &data, &bytes)) {
    return false;
  }
  const auto* info = reinterpret_cast<WTSINFOEXW*>(data);
  const bool locked =
      info && bytes >= sizeof(*info) && info->Level == 1 &&
      info->Data.WTSInfoExLevel1.SessionId == session &&
      info->Data.WTSInfoExLevel1.SessionState == WTSActive &&
      info->Data.WTSInfoExLevel1.SessionFlags == WTS_SESSIONSTATE_LOCK &&
      info->Data.WTSInfoExLevel1.UserName[0];
  WTSFreeMemory(data);
  return locked;
}

RequestInfo PendingRequest() {
  Mapping mapping;
  return mapping.Open() ? Identify(mapping) : RequestInfo{};
}

bool Consume(const RequestInfo& request, PasswordBuffer& password) {
  Mapping mapping;
  if (request.nonce.empty() || !mapping.Open()) return false;

  auto& grant = *mapping.grant;
  const auto current = Identify(mapping);
  if (current.nonce != request.nonce || current.sid != request.sid ||
      current.account != request.account ||
      InterlockedCompareExchange(&grant.phase, consumed, ready) != ready) {
    return false;
  }

  const DWORD size = grant.password_size;
  if (!size || size % sizeof(wchar_t) != 0 ||
      size >= sizeof(password.text)) {
    return false;
  }

  BYTE local[sizeof(grant.encrypted)]{};
  memcpy(local, grant.encrypted, sizeof(local));
  SecureZeroMemory(grant.encrypted, sizeof(grant.encrypted));
  const bool ok =
      CryptUnprotectMemory(local, sizeof(local), CRYPTPROTECTMEMORY_CROSS_PROCESS) &&
      InterlockedCompareExchange(&grant.phase, consumed, consumed) == consumed;
  if (ok) memcpy(password.text.data(), local, size);
  SecureZeroMemory(local, sizeof(local));
  if (!ok) return false;

  // The host writes UTF-16 characters without the terminator. The zero-filled
  // PasswordBuffer supplies it and the length check rejects malformed data.
  return wcslen(password.text.data()) == size / sizeof(wchar_t);
}

void Report(const RequestInfo& request, bool accepted) {
  Mapping mapping;
  if (!mapping.Open() || request.nonce.size() != sizeof(Grant::nonce) ||
      memcmp(request.nonce.data(), mapping.grant->nonce,
             sizeof(Grant::nonce)) != 0) {
    return;
  }
  InterlockedCompareExchange(&mapping.grant->phase,
                             accepted ? completed : rejected, consumed);
}

}  // namespace hppet::windows_unlock
