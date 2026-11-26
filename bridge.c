#include "bridge.h"
#include <stdlib.h>

extern int goPluginCall(char *, uint8_t *, size_t, cliproxy_buffer *);
extern void goPluginShutdown(void);

static cliproxy_host_api host_api;

static int plugin_call(const char *method, const uint8_t *request, size_t request_len, cliproxy_buffer *out) {
    return goPluginCall((char *)method, (uint8_t *)request, request_len, out);
}

static void plugin_free(void *ptr, size_t len) {
    (void)len;
    free(ptr);
}

static void plugin_shutdown(void) {
    goPluginShutdown();
}

int cliproxy_plugin_init(const cliproxy_host_api *host, cliproxy_plugin_api *plugin) {
    if (!host || !plugin || host->abi_version != 1 || !host->call || !host->free_buffer) {
        return 1;
    }
    host_api = *host;
    plugin->abi_version = 1;
    plugin->call = plugin_call;
    plugin->free_buffer = plugin_free;
    plugin->shutdown = plugin_shutdown;
    return 0;
}

int bridge_host_call(const char *method, const uint8_t *request, size_t request_len, cliproxy_buffer *out) {
    if (!host_api.call || !out) {
        return 1;
    }
    return host_api.call(host_api.host_ctx, method, request, request_len, out);
}

void bridge_host_free(void *ptr, size_t len) {
    if (host_api.free_buffer && ptr) {
        host_api.free_buffer(ptr, len);
    }
}
