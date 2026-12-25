// SPDX-License-Identifier: AGPL-3.0-only
// Check logind's local display session, including when launched via systemd --user.
// A missing or inaccessible lock state must never authorize capture or input.
#include "host.h"
#include <dlfcn.h>
#include <pthread.h>
#include <stdlib.h>
#include <unistd.h>

typedef struct sd_bus sd_bus;
typedef struct sd_bus_error sd_bus_error;
static int (*display_id)(uid_t, char **);
static int (*encode_path)(const char *, const char *, char **);
static int (*open_system)(sd_bus **);
static sd_bus *(*unref)(sd_bus *);
static int (*property)(sd_bus *, const char *, const char *, const char *, const char *, sd_bus_error *, char, void *);
static pthread_once_t once = PTHREAD_ONCE_INIT;
static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static sd_bus *bus;

static void init(void) {
    void *lib = dlopen("libsystemd.so.0", RTLD_NOW | RTLD_LOCAL);
    if (!lib) return;
    display_id = dlsym(lib, "sd_uid_get_display");
    encode_path = dlsym(lib, "sd_bus_path_encode");
    open_system = dlsym(lib, "sd_bus_open_system");
    unref = dlsym(lib, "sd_bus_unref");
    property = dlsym(lib, "sd_bus_get_property_trivial");
}

static int flag(const char *path, const char *key) {
    int val = 0;
    if (property(bus, "org.freedesktop.login1", path, "org.freedesktop.login1.Session",
                 key, NULL, 'b', &val) < 0) {
        bus = unref(bus);
        return -1;
    }
    return val;
}

int hp_desktop_active(void) {
    pthread_once(&once, init);
    if (!open_system || !display_id || !unref || !encode_path || !property) return 0;
    char *id = NULL, *path = NULL;
    int ok = 0;
    pthread_mutex_lock(&lock);
    if (display_id(getuid(), &id) >= 0 &&
        encode_path("/org/freedesktop/login1/session", id, &path) >= 0 &&
        (bus || open_system(&bus) >= 0)) {
        ok = flag(path, "Active") == 1 && flag(path, "Remote") == 0 && flag(path, "LockedHint") == 0;
    }
    free(id);
    free(path);
    pthread_mutex_unlock(&lock);
    return ok;
}
