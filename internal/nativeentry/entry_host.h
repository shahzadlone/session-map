#ifndef SESSION_MAP_ENTRY_HOST_H
#define SESSION_MAP_ENTRY_HOST_H

#include <stddef.h>
#include <stdint.h>
#include "../../internal/nativeapp/api.h"
#include "../../internal/nativeargv/api.h"

/* POSIX/Go lifetime and I/O adapters. No host pointer crosses as a handle. */
uint64_t sm_cli_open(uint8_t *wire, size_t size);
int sm_cli_exit(uint64_t ctx, int success);
uint64_t sm_cli_notice(uint64_t ctx, uint64_t action, uint64_t off, uint64_t size);
uint64_t sm_cli_prepare(uint64_t ctx, uint64_t mapoff, uint64_t mapsize,
                        uint64_t cmdoff, uint64_t cmdsize, uint64_t rest, uint64_t count);
#endif
