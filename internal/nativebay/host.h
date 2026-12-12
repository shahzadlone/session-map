#pragma once
#include <stdint.h>
#include <stddef.h>
#include "../nativeplan/api.h"
#include "../nativetree/api.h"

/* The checked planner ABI returns false on domain rejection. Never coerce
 * rejection to an action: it is an error in the calling workflow. */
static inline uint64_t sm_bay_decide(uint64_t kind, uint64_t state, uint64_t approved) {
    uint64_t action;
    return vive_sm_plan_decide(kind, state, approved, &action) ? action : UINT64_MAX;
}
static inline uint64_t sm_bay_observe(uint64_t runtime, uint64_t decision) {
    uint64_t state;
    return vive_sm_plan_observe_bay(runtime, decision, &state) ? state : UINT64_MAX;
}
extern uint64_t sm_bay_effect(uint64_t, uint64_t, uint64_t);
extern uint64_t sm_bay_text(uint64_t, uint8_t*, size_t, uint8_t*, size_t,
                            uint8_t*, size_t, uint8_t*, size_t);
static inline uint64_t sm_bay_report(uint64_t h, const uint8_t *b, size_t bl,
        const uint8_t *s, size_t sl, const uint8_t *r, size_t rl, const uint8_t *a, size_t al) {
    return sm_bay_text(h, (uint8_t*)b, bl, (uint8_t*)s, sl, (uint8_t*)r, rl, (uint8_t*)a, al);
}
