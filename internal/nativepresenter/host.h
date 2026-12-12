#ifndef SESSION_MAP_PRESENTER_HOST_H
#define SESSION_MAP_PRESENTER_HOST_H
#include <stdbool.h>
#include <stdint.h>
bool sm_presenter_effect(uint64_t handle, uint64_t operation, uint64_t argument, uint64_t *value);
#endif
