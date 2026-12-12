#ifndef SESSION_MAP_THREAD_HOST_H
#define SESSION_MAP_THREAD_HOST_H
#include <stddef.h>
#include <stdint.h>
uint64_t sm_thread_effect(uint64_t handle, uint8_t *operation, size_t size, uint64_t arg);
static inline uint64_t sm_thread_io(uint64_t handle, const uint8_t *operation, size_t size, uint64_t arg) {
    return sm_thread_effect(handle, (uint8_t *)operation, size, arg);
}
#endif
