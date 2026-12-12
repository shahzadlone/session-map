/* SPDX-License-Identifier: Apache-2.0 WITH LLVM-exception */
#ifndef VIVE_ABI_H
#define VIVE_ABI_H

#ifndef __cplusplus
#include <assert.h>
#include <stdalign.h>
#include <stdbool.h>
#endif
#include <stddef.h>
#include <stdint.h>
#ifdef __cplusplus
#include <string.h>
#endif

/* Shared by C workers and C++ callers of the generated headers. */
typedef struct vv_span {
    const uint64_t *data;
    size_t len;
} vv_span;

typedef struct vv_slice {
    const void *data;
    size_t len;
} vv_slice;

typedef struct vv_bytes {
    const uint8_t *data;
    size_t len;
} vv_bytes;

typedef struct vv_mutbytes {
    uint8_t *data;
    size_t len;
} vv_mutbytes;

typedef struct vv_buffer {
    void *data;
    size_t len, cap;
} vv_buffer;

typedef struct vv_slots {
    void *data;
    unsigned char *used;
    size_t len, cap;
} vv_slots;

/* A zero-initialized handle carries one checked slot store between calls.
   The binding owns its resident layout and finalizer. */
typedef struct vv_slot_state {
    vv_slots slots;
    void (*drop)(vv_slots *);
    bool failed;
} vv_slot_state;

typedef struct vv_buffer_state {
    vv_buffer buffer;
    void (*drop)(vv_buffer *);
    bool failed;
} vv_buffer_state;

#ifdef __cplusplus
#define VV_STATE_INLINE extern "C++" inline
#else
#define VV_STATE_INLINE static inline
#endif
/* An open method may reenter the package through this store's original handle.
   Binding through the loan preserves the worker's pointer provenance. */
typedef struct vv_slot_loan {
    vv_slots *store;
    vv_slot_state *bound;
} vv_slot_loan;

VV_STATE_INLINE vv_slot_state *vv_slot_loan_bind(vv_slot_loan *loan, vv_slot_state *owner) {
    if (loan->store != &owner->slots) return NULL;
    loan->bound = (vv_slot_state *)loan->store;
    return loan->bound;
}

typedef struct vv_buffer_loan {
    vv_buffer *store;
    vv_buffer_state *bound;
} vv_buffer_loan;

VV_STATE_INLINE vv_buffer_state *vv_buffer_loan_bind(vv_buffer_loan *loan, vv_buffer_state *owner) {
    if (loan->store != &owner->buffer) return NULL;
    loan->bound = (vv_buffer_state *)loan->store;
    return loan->bound;
}

VV_STATE_INLINE void vv_slot_state_dispose(vv_slot_state *state) {
    if (state->drop) state->drop(&state->slots);
    const vv_slot_state empty = {{NULL, NULL, 0, 0}, NULL, false};
    *state = empty;
}

VV_STATE_INLINE void vv_buffer_state_dispose(vv_buffer_state *state) {
    if (state->drop) state->drop(&state->buffer);
    const vv_buffer_state empty = {{NULL, 0, 0}, NULL, false};
    *state = empty;
}

/* Exclusive caller-owned storage for snapshots whose checked owner header
   stays fixed throughout the call. Zero initialization creates an empty workspace. */
typedef struct {
    uint64_t *data;
    size_t capacity;
    void (*release)(void *);
} vv_word_workspace;

static inline void vv_word_workspace_dispose(vv_word_workspace *workspace) {
    if (workspace->release) workspace->release(workspace->data);
    const vv_word_workspace empty = {NULL, 0, NULL};
    *workspace = empty;
}

/* A shared reference borrows a value and its package identity. A whole
   owner lends its live disposer slot, so a reset invalidates that loan. */
#ifdef __cplusplus
#define VV_READ_STATE(State) using state_type = State;
#else
#define VV_READ_STATE(State)
#endif
#define VV_READ_OWNER(Name, Borrow, State, Value) \
    typedef struct Name { \
        const Value *value; \
        void (*const *domain)(Value *); \
        VV_READ_STATE(State) \
    } Name; \
    VV_STATE_INLINE Name Borrow(const State *owner) { \
        Name result = {owner ? &owner->value : NULL, owner ? &owner->drop : NULL}; \
        return result; \
    }

/* The declaring worker supplies the resident and its disposer. A temporary
   carrier lives only inside the host scope. Its null disposer records a fault
   even after the temporary and all pointers into it have gone away. */
#if defined(__cplusplus) && __cplusplus >= 202002L
extern "C++" { namespace vive::borrowed::detail { template<class> struct loan_ops; } }
#define VV_RECORD_METHODS(Name) \
    extern "C++" { template<> struct vive::borrowed::detail::loan_ops<Name> { \
        static constexpr auto bind = Name##_bind, open = Name##_open; \
        static constexpr auto close = Name##_close; \
    }; }
#else
#define VV_RECORD_METHODS(Name)
#endif
#define VV_OWNER_LOAN(Name, State, Value) \
    typedef struct Name { Value *value; State *bound; void (*drop)(Value *); } Name; \
    VV_STATE_INLINE State *Name##_bind(Name *loan, State *owner) { \
        if (!loan->drop || loan->value != &owner->value || !owner->drop) return NULL; \
        if (loan->bound && loan->bound != owner) return NULL; \
        loan->bound = (State *)loan->value; \
        return loan->bound; \
    } \
    VV_STATE_INLINE State *Name##_open(Name *loan, State *temp) { \
        if (!loan->drop || (loan->bound && !loan->bound->drop)) return NULL; \
        if (!loan->bound) { \
            temp->value = *loan->value; \
            temp->drop = loan->drop; \
            loan->bound = temp; \
        } \
        return loan->bound; \
    } \
    VV_STATE_INLINE void Name##_close(Name *loan, State *temp) { \
        if (loan->bound != temp) return; \
        if (temp->drop) *loan->value = temp->value; \
        else loan->drop = NULL; \
        loan->bound = NULL; \
    } \
    VV_RECORD_METHODS(Name)

/* Typed, translation-unit-local entry for a selected package export. */
#define VIVE_INLINE_FN(symbol) vv_inline_##symbol

#if defined(__cplusplus) && __cplusplus >= 201703L
extern "C++" {
namespace vive {
namespace {
/* Resolve on instantiation. Eagerly storing every address makes debug
   builds emit unused workers, including their external dependencies. */
template<auto Function>
constexpr auto entry_address() { return Function; }

template<auto Function>
constexpr auto entry = entry_address<Function>();
}
}
}
#define VV_HEADER_ENTRY(scope, symbol)                                  \
  extern "C++" { namespace vive { namespace {                           \
    template<> constexpr auto entry_address<&scope symbol>() {          \
      return &scope VIVE_INLINE_FN(symbol);                             \
    }                                                                   \
  } } }
#else
#define VV_HEADER_ENTRY(scope, symbol)
#endif

#ifdef __cplusplus
extern "C++" {
namespace vive {
namespace detail {
// Only the disposer distinguishes a live private payload from a vacant one.
// A moved-from store also exposes its size and failure state.
template<class State> void vacate(State& state) noexcept { state.drop = nullptr; }
inline void vacate(vv_slot_state& state) noexcept { state = {}; }
inline void vacate(vv_buffer_state& state) noexcept { state = {}; }

// C carriers are trivially copyable. Transfer their representation without
// evaluating fields of a vacant payload or an inactive variant arm.
template<class State> void move_state(State& to, State& from) noexcept {
    memcpy(&to, &from, sizeof(State));
    vacate(from);
}

template<class State, void (*Dispose)(State*)>
class owned_state {
    State state_;

public:
    owned_state() noexcept { vacate(state_); }
    owned_state(const owned_state&) = delete;
    owned_state& operator=(const owned_state&) = delete;

    owned_state(owned_state&& other) noexcept {
        move_state(state_, other.state_);
    }
    owned_state& operator=(owned_state&& other) noexcept {
        if (this != &other) {
            reset();
            move_state(state_, other.state_);
        }
        return *this;
    }
    ~owned_state() { reset(); }

    State* get() noexcept { return &state_; }
    const State* get() const noexcept { return &state_; }
    void reset() noexcept { Dispose(&state_); }
};

/* Nested host methods must use the pointer derived from the current loan. */
template<class State, void (*Dispose)(State*), class Loan, State* (*Bind)(Loan*, State*)>
class reentrant_state {
    owned_state<State, Dispose> owner_;
    State *current_ = owner_.get();
public:
    using loan_type = Loan;
    reentrant_state() noexcept = default;
    reentrant_state(const reentrant_state&) = delete;
    reentrant_state& operator=(const reentrant_state&) = delete;
    State *get() noexcept { return current_; }
    const State *get() const noexcept { return current_; }
    void reset() noexcept { owner_.reset(); }

    template<class F> bool with_loan(Loan *loan, F&& visit) {
        auto *bound = Bind(loan, current_);
        if (!bound) return false;
        struct scope {
            State *&current, *previous;
            ~scope() { current = previous; }
        } restore{current_, current_};
        current_ = bound;
        return visit();
    }
};
}

template<class T> class buffer;
template<class T> class opaque_buffer;
template<class State> class value_owner;
template<class State, class Read> class value_ref;
class slot_state : public detail::owned_state<vv_slot_state, vv_slot_state_dispose> {};
class reentrant_slot_state : public detail::reentrant_state<
    vv_slot_state, vv_slot_state_dispose, vv_slot_loan, vv_slot_loan_bind> {};
class reentrant_buffer_state : public detail::reentrant_state<
    vv_buffer_state, vv_buffer_state_dispose, vv_buffer_loan, vv_buffer_loan_bind> {};
}
}
#endif

#endif
