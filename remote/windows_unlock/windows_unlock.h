// SPDX-License-Identifier: AGPL-3.0-only
// Windows Credential Provider handoff for hppet remote unlock.

#ifndef HPPET_WINDOWS_UNLOCK_H_
#define HPPET_WINDOWS_UNLOCK_H_

#include <windows.h>
#include <wincred.h>

#include <array>
#include <memory>
#include <string>

namespace hppet::windows_unlock {

// Keep this identity independent from other remote desktop products. It is
// registered only in the 64-bit Credential Provider view by the installer.
inline constexpr wchar_t kProviderId[] =
    L"{6C7F2D9E-4A2B-4C91-8D66-1F33F1A7B5E0}";
inline constexpr wchar_t kNotifyEvent[] = L"Local\\Hppet.Unlock.v1";
inline constexpr wchar_t kMapping[] = L"Local\\Hppet.Unlock.Handoff.v1";
inline constexpr ULONGLONG kRequestLifetimeMs = 10000;

struct RequestInfo {
  std::string nonce;
  std::wstring sid;
  std::wstring account;
  ULONGLONG expires = 0;
};

struct PasswordBuffer {
  std::array<wchar_t, CREDUI_MAX_PASSWORD_LENGTH + 1> text{};
  ~PasswordBuffer() { SecureZeroMemory(text.data(), sizeof(text)); }
};

bool ConsoleLocked();
RequestInfo PendingRequest();
bool Consume(const RequestInfo& request, PasswordBuffer& password);
void Report(const RequestInfo& request, bool accepted);

}  // namespace hppet::windows_unlock

#endif  // HPPET_WINDOWS_UNLOCK_H_
