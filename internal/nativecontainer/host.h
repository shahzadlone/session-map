#pragma once
#include <stdint.h>
#include <stddef.h>
uint64_t sm_ctr_effect(uint64_t, uint64_t, uint64_t);
uint64_t sm_ctr_text(uint64_t, uint64_t, uint8_t *, size_t);
static inline uint64_t sm_ctr_word(uint64_t h, uint64_t field, const uint8_t *p, size_t n) {
    return sm_ctr_text(h, field, (uint8_t *)p, n);
}

/* Shared operation IDs for the named Vive imports and the Go host switch. */
#define SM_CTR_ZERO(name, id) enum { sm_ctr_op_##name = id }; \
    static inline uint64_t sm_ctr_##name(uint64_t h) { return sm_ctr_effect(h, id, 0); }
#define SM_CTR_ONE(name, id) enum { sm_ctr_op_##name = id }; \
    static inline uint64_t sm_ctr_##name(uint64_t h, uint64_t arg) { return sm_ctr_effect(h, id, arg); }
SM_CTR_ZERO(bind_flags, 1)
SM_CTR_ZERO(lock_store, 2)
SM_CTR_ZERO(load_map, 3)
SM_CTR_ONE(select_entry, 4)
SM_CTR_ZERO(load_bindings, 5)
SM_CTR_ZERO(create_client, 6)
SM_CTR_ZERO(use_approval, 7)
SM_CTR_ONE(check_pinned_dir, 8)
SM_CTR_ZERO(check_id, 9)
SM_CTR_ZERO(check_executable, 10)
SM_CTR_ZERO(check_hooks, 11)
SM_CTR_ONE(run_podman, 12)
SM_CTR_ZERO(check_engine, 13)
SM_CTR_ZERO(check_container, 14)
SM_CTR_ZERO(check_volume, 15)
SM_CTR_ZERO(pin_volume, 16)
SM_CTR_ZERO(read_mountinfo, 17)
SM_CTR_ZERO(check_storage, 18)
SM_CTR_ZERO(check_static_dir, 19)
SM_CTR_ZERO(read_oci, 20)
SM_CTR_ZERO(check_oci, 21)
SM_CTR_ZERO(check_layer, 22)
SM_CTR_ZERO(pin_layers, 23)
SM_CTR_ZERO(make_review, 24)
SM_CTR_ZERO(save_approval, 25)
SM_CTR_ZERO(compare_approval, 26)
SM_CTR_ZERO(print_review, 27)
#undef SM_CTR_ZERO
#undef SM_CTR_ONE
