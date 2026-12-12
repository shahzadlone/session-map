/* SPDX-License-Identifier: Apache-2.0 WITH LLVM-exception */
#ifndef VIVE_WORDS_H
#define VIVE_WORDS_H

#include "vive_abi.h"
#include <limits.h>
#include <string.h>

/* GCC lowers whole fixed-size array moves to string copies in cold
   workers. Expose their short element loops to scalar replacement. */
#if defined(__GNUC__) && !defined(__clang__) && defined(__OPTIMIZE__) && !defined(__OPTIMIZE_SIZE__)
#define VV_UNROLL_COPY() _Pragma("GCC unroll 16")
#else
#define VV_UNROLL_COPY()
#endif

#ifdef __cplusplus
#define VV_RESTRICT __restrict
#define VV_LITERAL(T) T
#define VV_ZERO(T) T{}
extern "C++" {
/* A temporary call operand stays live through the full call expression. */
template <typename T> static inline T *vv_arg_address(T &&value) { return &value; }
}
#else
#define VV_RESTRICT restrict
#define VV_LITERAL(T) (T)
#define VV_ZERO(T) (T){0}
#define vv_arg_address(...) (&(__VA_ARGS__))
#endif

#ifdef __has_builtin
#define VV_HAS_BUILTIN(op) __has_builtin(op)
#else
#define VV_HAS_BUILTIN(op) 0
#endif

/* The checked lane graph supplies unsigned operands of the same width.
   A min and a max of the same pair can each issue as one instruction. */
#if VV_HAS_BUILTIN(__builtin_elementwise_min) && VV_HAS_BUILTIN(__builtin_elementwise_max)
#define VV_LANE_MIN(T, a, b) __builtin_elementwise_min((a), (b))
#define VV_LANE_MAX(T, a, b) __builtin_elementwise_max((a), (b))
#else
#define VV_LANE_PICK(T, pred, a, b) (((T)(pred) & (a)) | (~(T)(pred) & (b)))
#define VV_LANE_MIN(T, a, b) VV_LANE_PICK(T, (a) < (b), a, b)
#define VV_LANE_MAX(T, a, b) VV_LANE_PICK(T, (a) > (b), a, b)
#endif

/* A fixed-size memcpy can use a host word when its byte order is known. */
#if VV_HAS_BUILTIN(__builtin_bswap16) && VV_HAS_BUILTIN(__builtin_bswap32) && VV_HAS_BUILTIN(__builtin_bswap64)
#define VV_SWAP_WORD(bits, value) __builtin_bswap##bits(value)
#endif
#if defined(__BYTE_ORDER__) && defined(__ORDER_LITTLE_ENDIAN__) && __BYTE_ORDER__ == __ORDER_LITTLE_ENDIAN__
#define VV_LITTLE_WORD(bits, value) (value)
#ifdef VV_SWAP_WORD
#define VV_BIG_WORD VV_SWAP_WORD
#endif
#elif defined(__BYTE_ORDER__) && defined(__ORDER_BIG_ENDIAN__) && __BYTE_ORDER__ == __ORDER_BIG_ENDIAN__
#define VV_BIG_WORD(bits, value) (value)
#ifdef VV_SWAP_WORD
#define VV_LITTLE_WORD VV_SWAP_WORD
#endif
#endif

/* Pack at most 64 consecutive bytes, each known to be 0 or 1. */
static inline uint64_t vv_pack_flags(const unsigned char *used, uint64_t n) {
    uint64_t mask = 0, i = 0;
#ifdef VV_LITTLE_WORD
    for (; i + 8 <= n; i += 8) {
        uint64_t word;
        memcpy(&word, used + i, sizeof(word));
        uint64_t byte = (VV_LITTLE_WORD(64, word) * UINT64_C(0x0102040810204080)) >> 56;
        mask |= byte << i;
    }
#endif
    for (; i < n; ++i) mask |= (uint64_t)(used[i] != 0) << i;
    return mask;
}

/* Dense boolean vectors let the compiler keep predicates in mask registers.
   The caller supplies a width of 8, 16, 32 or 64 and its matching integer. */
#if defined(__clang__) && __clang_major__ >= 16 && !defined(VV_LANES_PORTABLE) && \
    (!defined(__ARM_ARCH) || defined(__ARM_NEON)) && \
    defined(__BYTE_ORDER__) && __BYTE_ORDER__ == __ORDER_LITTLE_ENDIAN__
#define VV_FLAG_VECTORS 1
#define VV_NATIVE_PACK_FLAGS(bits, src, dst) do { \
    typedef uint8_t vv_flags __attribute__((ext_vector_type(bits))); \
    typedef bool vv_mask __attribute__((ext_vector_type(bits))); \
    vv_flags lanes; \
    (memcpy)(&lanes, src, sizeof(lanes)); \
    vv_mask packed = __builtin_convertvector(lanes, vv_mask); \
    (memcpy)(&(dst), &packed, sizeof(dst)); \
} while (0)
#else
#define VV_NATIVE_PACK_FLAGS(bits, src, dst) ((dst) = vv_pack_flags(src, bits))
#endif

#if defined(__ARM_ARCH_ISA_A64) && defined(__ARM_NEON) && !defined(VV_LANES_PORTABLE) && \
    defined(__BYTE_ORDER__) && __BYTE_ORDER__ == __ORDER_LITTLE_ENDIAN__
#if VV_HAS_BUILTIN(__builtin_aarch64_addpv16qi_uuu)
#define VV_ADD_PAIRS(a, b) ((vv_mask_bytes)__builtin_aarch64_addpv16qi_uuu((a), (b)))
#elif VV_HAS_BUILTIN(__builtin_neon_vpaddq_v)
/* Clang's NEON type code 48 denotes a vector of 16 unsigned bytes. */
typedef signed char vv_signed_bytes __attribute__((vector_size(16)));
#define VV_ADD_PAIRS(a, b) \
    ((vv_mask_bytes)__builtin_neon_vpaddq_v((vv_signed_bytes)(a), (vv_signed_bytes)(b), 48))
#endif
#endif

#ifdef VV_ADD_PAIRS
/* For masks of 32 or 64 bits, weight each flag within its octet and sum
   adjacent pairs three times. Only the first bits/8 bytes are live. */
typedef uint8_t vv_mask_bytes __attribute__((vector_size(16)));
static inline uint64_t vv_pack_blocks(const uint8_t *src, unsigned bits) {
    const vv_mask_bytes weights = {1,2,4,8,16,32,64,128, 1,2,4,8,16,32,64,128};
    vv_mask_bytes v[4];
    for (unsigned i = 0; i < bits / 16; ++i) {
        vv_mask_bytes x;
        (memcpy)(&x, src + 16 * i, sizeof(x));
        v[i] = -x & weights;
    }
    vv_mask_bytes lo = VV_ADD_PAIRS(v[0], v[1]);
    vv_mask_bytes hi = bits == 64 ? VV_ADD_PAIRS(v[2], v[3]) : lo;
    lo = VV_ADD_PAIRS(lo, hi);
    lo = VV_ADD_PAIRS(lo, lo);
    uint64_t low;
    (memcpy)(&low, &lo, sizeof(low));
    return low & (UINT64_MAX >> (64 - bits));
}
#undef VV_ADD_PAIRS
#define VV_PACK_FLAGS(bits, src, dst) do { \
    if ((bits) <= 16) VV_NATIVE_PACK_FLAGS(bits, src, dst); \
    else (dst) = (uint##bits##_t)vv_pack_blocks(src, bits); \
} while (0)
#else
#define VV_PACK_FLAGS VV_NATIVE_PACK_FLAGS
#endif

typedef struct { uint64_t hi, lo; } vv_product_words;

static inline vv_product_words vv_word_product(uint64_t a, uint64_t b) {
#if defined(__SIZEOF_INT128__)
    const __uint128_t full = (__uint128_t)a * b;
    const vv_product_words result = {(uint64_t)(full >> 64), (uint64_t)full};
#else
    const uint64_t al = (uint32_t)a, bl = (uint32_t)b;
    const uint64_t ah = a >> 32, bh = b >> 32;
    const uint64_t ll = al * bl, hl = ah * bl, lh = al * bh;
    const uint64_t carry = (ll >> 32) + (uint32_t)hl + (uint32_t)lh;
    const vv_product_words result = {ah * bh + (hl >> 32) + (lh >> 32) + (carry >> 32),
                                     (carry << 32) | (uint32_t)ll};
#endif
    return result;
}

static inline uint64_t vv_clz64(uint64_t word) {
    if (!word) return 64;
#if !defined(VV_PORTABLE_BITCOUNT) && (defined(__GNUC__) || defined(__clang__))
    return __builtin_clzll(word) - (sizeof(unsigned long long) * CHAR_BIT - 64);
#else
    uint64_t count = 0;
    while (!(word & (UINT64_C(1) << 63))) {
        word <<= 1;
        ++count;
    }
    return count;
#endif
}

/* Count all 64 bits of a zero-extended word. */
static inline uint64_t vv_clz64_from32(uint32_t word) {
#if !defined(VV_PORTABLE_BITCOUNT) && (defined(__GNUC__) || defined(__clang__)) && UINT_MAX == UINT32_MAX
    return 32 + (word ? __builtin_clz(word) : 32);
#else
    return vv_clz64(word);
#endif
}

/* The sentinel gives clz32(d - 1) including the all-zero case.
   The extra reciprocal bit selects n times the rounded-up factor
   or (n + 1) times the rounded-down factor. Both fit uint64_t. */
static inline uint32_t vv_invariant_quotient32(uint32_t n, uint64_t d) {
    const unsigned zeros = (unsigned)vv_clz64(((d - 1) << 32) | UINT32_C(0x80000000));
    const uint64_t key = (UINT64_MAX / d) >> zeros;
    const uint32_t factor = (uint32_t)((key + 1) >> 1);
    const uint32_t bias = (key & 1) ? 0 : factor;
    return (uint32_t)(((uint64_t)n * factor + bias) >> (63 - zeros));
}

static inline uint64_t vv_ctz64(uint64_t word) {
    if (!word) return 64;
#if !defined(VV_PORTABLE_BITCOUNT) && (defined(__GNUC__) || defined(__clang__))
    return __builtin_ctzll(word);
#else
    uint64_t count = 0;
    while (!(word & 1)) {
        word >>= 1;
        ++count;
    }
    return count;
#endif
}

/* The first set bit is a power of two, permitting a vector leading count. */
static inline uint64_t vv_ctz64_from32(uint32_t word) {
#if !defined(VV_PORTABLE_BITCOUNT) && (defined(__GNUC__) || defined(__clang__)) && UINT_MAX == UINT32_MAX
    if (!word) return 64;
    return 31 - __builtin_clz(word & -word);
#else
    return vv_ctz64(word);
#endif
}

static inline uint64_t vv_select(bool test, uint64_t yes, uint64_t no) {
#ifdef __clang__
    return __builtin_unpredictable(test) ? yes : no;
#else
    return test ? yes : no;
#endif
}
static inline uint32_t vv_select32(bool test, uint32_t yes, uint32_t no) {
#ifdef __clang__
    return __builtin_unpredictable(test) ? yes : no;
#else
    return test ? yes : no;
#endif
}

/* If one operand fits, clipping its peer to the lane maximum preserves min. */
static inline uint64_t vv_word_min(uint64_t x, uint64_t y) {
#ifdef __clang__
#if __has_builtin(__builtin_elementwise_min)
    if (__builtin_constant_p(x <= UINT16_MAX) && x <= UINT16_MAX) {
        uint16_t right = y < UINT16_MAX ? (uint16_t)y : UINT16_MAX;
        return __builtin_elementwise_min((uint16_t)x, right);
    }
    if (__builtin_constant_p(y <= UINT16_MAX) && y <= UINT16_MAX) {
        uint16_t left = x < UINT16_MAX ? (uint16_t)x : UINT16_MAX;
        return __builtin_elementwise_min(left, (uint16_t)y);
    }
#endif
#endif
    return vv_select(x < y, x, y);
}

static inline uint64_t vv_word_max(uint64_t x, uint64_t y) {
#ifdef __clang__
#if __has_builtin(__builtin_elementwise_max)
    if (__builtin_constant_p((x | y) <= UINT16_MAX) && (x | y) <= UINT16_MAX)
        return __builtin_elementwise_max((uint16_t)x, (uint16_t)y);
#endif
#endif
    return vv_select(x < y, y, x);
}

#endif
