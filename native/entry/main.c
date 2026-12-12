/* POSIX startup: retain exact argument boundaries, lend them to the checked
 * entry point, then publish its exit status. No flag or route policy here. */
#include "api.h"
#include "entry_host.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

int main(int argc, char **argv) {
    size_t size = 0;
    for (int i = 1; i < argc; ++i) {
        size_t n = strlen(argv[i]);
        if (size > SIZE_MAX - 8 || n > SIZE_MAX - size - 8) {
            fputs("session-map: argument list is too large\n", stderr);
            return 1;
        }
        size += 8 + n;
    }
    uint8_t *wire = size ? malloc(size) : NULL;
    if (size && !wire) {
        perror("session-map: argv");
        return 1;
    }
    size_t offset = 0;
    for (int i = 1; i < argc; ++i) {
        uint64_t n = strlen(argv[i]);
        for (unsigned j = 0; j < 8; ++j) wire[offset++] = (uint8_t)(n >> (8 * j));
        memcpy(wire + offset, argv[i], n);
        offset += n;
    }
    uint64_t ctx = sm_cli_open(wire, size), status;
    bool ok = vive_sm_entry(ctx, argc > 0 ? (uint64_t)(argc - 1) : 0, wire, size, &status);
    int code = sm_cli_exit(ctx, ok && status == 1);
    free(wire);
    return code;
}
