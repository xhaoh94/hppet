// SPDX-License-Identifier: AGPL-3.0-only
// Record Win32 events in memory. This test must never inject real input.
#include "rtc/Input.h"
#include <cstdio>
#include <vector>

#define CHECK(x) do { if (!(x)) { fprintf(stderr, "line %d: %s\n", __LINE__, #x); return 1; } } while (0)

int main() {
    std::vector<INPUT> events;
    tv::Input input({0, 0, 1920, 1080}, [](void *context, UINT count, const INPUT *batch) {
        auto &out = *static_cast<std::vector<INPUT> *>(context);
        out.insert(out.end(), batch, batch + count);
    }, &events);
    const uint8_t key[] = {5, 0, 0, 4, 'K', 'e', 'y', 'A'};
    const uint8_t right[] = {2, 0, 2, 0, 128, 0, 128, 2, 0, 0, 0};
    const uint8_t stale[] = {1, 0, 0, 0, 0, 0, 1, 0, 0, 0};
    input.receiveBinary(key, sizeof(key) - 1);
    CHECK(events.empty());
    input.receiveBinary(key, sizeof(key));
    input.receiveBinary(right, sizeof(right));
    input.receiveBinary(stale, sizeof(stale));
    CHECK(events.size() == 3);
    CHECK(events[0].type == INPUT_KEYBOARD && events[0].ki.wScan == 0x1e);
    CHECK(events[1].type == INPUT_MOUSE && (events[1].mi.dwFlags & MOUSEEVENTF_ABSOLUTE));
    CHECK(events[2].mi.dwFlags == MOUSEEVENTF_RIGHTDOWN);
    input.release();
    CHECK(events.size() == 5);
    CHECK(events[3].ki.wScan == 0x1e && (events[3].ki.dwFlags & KEYEVENTF_KEYUP));
    CHECK(events[4].mi.dwFlags == MOUSEEVENTF_RIGHTUP);
    input.receiveBinary(key, sizeof(key));
    input.close();
    input.receiveBinary(key, sizeof(key));
    CHECK(events.size() == 7 && (events.back().ki.dwFlags & KEYEVENTF_KEYUP));
}
