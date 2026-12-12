#ifndef SESSION_MAP_PERSISTENCE_HOST_H
#define SESSION_MAP_PERSISTENCE_HOST_H
#include <stdint.h>
uint64_t sm_p_mkdir(uint64_t);
uint64_t sm_p_opendir(uint64_t, uint64_t, uint64_t);
uint64_t sm_p_open(uint64_t, uint64_t);
uint64_t sm_p_stat(uint64_t, uint64_t);
uint64_t sm_p_uid(uint64_t);
uint64_t sm_p_size(uint64_t);
uint64_t sm_p_read(uint64_t, uint64_t);
uint64_t sm_p_decode(uint64_t);
uint64_t sm_p_encode(uint64_t);
uint64_t sm_p_create(uint64_t);
uint64_t sm_p_write(uint64_t);
uint64_t sm_p_sync(uint64_t, uint64_t);
uint64_t sm_p_close(uint64_t, uint64_t);
uint64_t sm_p_rename(uint64_t);
uint64_t sm_p_link(uint64_t);
uint64_t sm_p_unlink(uint64_t);
uint64_t sm_p_remove(uint64_t);
#endif
