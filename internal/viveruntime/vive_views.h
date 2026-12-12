/* SPDX-License-Identifier: Apache-2.0 WITH LLVM-exception */
#ifndef VIVE_VIEWS_H
#define VIVE_VIEWS_H

#include "vive_ranges.h"

/* Entry guards for counted Core loops. All arithmetic is in the mathematical
   word range. A false result transfers control to the original checked loop. */
enum vv_loop_relation {
    VV_LOOP_LT, VV_LOOP_LE, VV_LOOP_GT, VV_LOOP_GE, VV_LOOP_EQ, VV_LOOP_NE
};

static inline bool vv_loop_offset(uint64_t base, bool negative, uint64_t offset,
                                  uint64_t *value) {
    if (offset > (negative ? base : UINT64_MAX - base)) return false;
    *value = negative ? base - offset : base + offset;
    return true;
}

static inline bool vv_loop_count(uint64_t start, uint64_t limit, bool down,
                                 uint64_t step, bool negative_phase, uint64_t phase,
                                 enum vv_loop_relation test, bool post, uint64_t *count) {
    uint64_t first, k = 0;
    if (!vv_loop_offset(start, negative_phase, phase, &first)) return false;
    switch (test) {
    case VV_LOOP_LT:
        if (first < limit) {
            if (down) return false;
            k = 1 + (limit - first - 1) / step;
        }
        break;
    case VV_LOOP_LE:
        if (first <= limit) {
            if (down) return false;
            k = (limit - first) / step;
            if (k == UINT64_MAX) return false;
            ++k;
        }
        break;
    case VV_LOOP_GT:
        if (first > limit) {
            if (!down) return false;
            k = 1 + (first - limit - 1) / step;
        }
        break;
    case VV_LOOP_GE:
        if (first >= limit) {
            if (!down) return false;
            k = (first - limit) / step;
            if (k == UINT64_MAX) return false;
            ++k;
        }
        break;
    case VV_LOOP_EQ:
        k = first == limit;
        break;
    case VV_LOOP_NE:
        if (first != limit) {
            if (down != (first > limit)) return false;
            uint64_t distance = down ? first - limit : limit - first;
            if (distance % step) return false;
            k = distance / step;
        }
        break;
    }
    if (k > (down ? first : UINT64_MAX - first) / step || (post && k == UINT64_MAX))
        return false;
    *count = k + post;
    return *count <= (down ? start : UINT64_MAX - start) / step;
}

static inline bool vv_loop_span(uint64_t count, uint64_t extent, uint64_t width,
                                uint64_t base, bool subtract_base, uint64_t scale,
                                bool subtract_offset, uint64_t offset,
                                bool down, uint64_t step) {
    if (!count) return true;
    uint64_t first;
    if (subtract_base) {
        if (subtract_offset || (scale && base > offset / scale)) return false;
        first = offset - base * scale;
    } else {
        if (scale && base > UINT64_MAX / scale) return false;
        if (!vv_loop_offset(base * scale, subtract_offset, offset, &first)) return false;
    }
    if (first > extent || width > extent - first) return false;
    return !step || count - 1 <= (down ? first : extent - first - width) / step;
}

/* The element has no padding and every byte is initialized. Use a byte
   fill only if the compiler can fold the comparison. Otherwise retain
   the original typed stores, with no scan of a dynamic value. */
static inline int vv_fill_byte(const void *src, size_t width) {
#if VV_HAS_BUILTIN(__builtin_constant_p)
    const unsigned char *p = (const unsigned char *)src;
    const unsigned char byte = p[0];
    const uint64_t pattern = (UINT64_MAX / UINT8_MAX) * byte;
    uint64_t diff = 0;
    for (; width > sizeof pattern; p += sizeof pattern, width -= sizeof pattern) {
        uint64_t word;
        (memcpy)(&word, p, sizeof word);
        diff = diff | (word ^ pattern);
    }
    uint64_t tail = pattern;
    (memcpy)(&tail, p, width);
    bool uniform = (diff | (tail ^ pattern)) == 0;
    return __builtin_constant_p(uniform) && uniform ? byte : -1;
#else
    (void)src; (void)width;
    return -1;
#endif
}

/* With width <= n <= 2*width, the two fixed-size transfers cover every byte.
   The source and destination are disjoint. Overlapping writes copy the same bytes. */
static inline void vv_copy_ends(uint8_t *dst, const uint8_t *src, size_t n, size_t width) {
    (memcpy)(dst, src, width);
    (memcpy)(dst + n - width, src + n - width, width);
}

enum { VV_SMALL_COPY_BYTES = 64 };

/* Use fixed endpoints for short sequences and small byte extents.
   The element size is constant and count * element is representable. */
static inline void vv_copy_disjoint_elements(void *target, const void *source,
                                            size_t count, size_t element) {
    uint8_t *dst = (uint8_t *)target;
    const uint8_t *src = (const uint8_t *)source;
    size_t n = count * element;
    if (count > 16 && n > VV_SMALL_COPY_BYTES) (memcpy)(dst, src, n);
    else if (count > 32) vv_copy_ends(dst, src, n, 32 * element);
    else if (count > 16) vv_copy_ends(dst, src, n, 16 * element);
    else if (count >= 8) vv_copy_ends(dst, src, n, 8 * element);
    else if (count >= 4) vv_copy_ends(dst, src, n, 4 * element);
    else if (count >= 2) vv_copy_ends(dst, src, n, 2 * element);
    else if (count == 1) (memcpy)(dst, src, element);
}

/* Fill a complete run of identical bytes. The fixed endpoints overlap
   on short spans and write the same value to each shared byte. */
static inline void vv_fill_ends(uint8_t *dst, int byte, size_t n, size_t width) {
    (memset)(dst, byte, width);
    (memset)(dst + n - width, byte, width);
}

static inline void vv_fill_uniform(uint8_t *dst, int byte, size_t n) {
    enum { VV_FIXED_END_BYTES = VV_SMALL_COPY_BYTES / 2 };
    if (n > VV_SMALL_COPY_BYTES) (memset)(dst, byte, n);
    else if (n >= VV_FIXED_END_BYTES) vv_fill_ends(dst, byte, n, VV_FIXED_END_BYTES);
    else if (n >= 16) vv_fill_ends(dst, byte, n, 16);
    else if (n >= 8) vv_fill_ends(dst, byte, n, 8);
    else if (n >= 4) vv_fill_ends(dst, byte, n, 4);
    else if (n >= 2) vv_fill_ends(dst, byte, n, 2);
    else if (n) *dst = byte;
}

/* Keep the unit stride visible to the dispatcher and both memcpy endpoints. */
#if defined(__GNUC__) && defined(__OPTIMIZE__) && !defined(__OPTIMIZE_SIZE__)
__attribute__((flatten))
#endif
static inline void vv_copy_disjoint(uint8_t *dst, const uint8_t *src, size_t n) {
    vv_copy_disjoint_elements(dst, src, n, 1);
}

/* Bounds count elements of the same, fully initialized plain type.
   Leave a short or overlapping range for the original ordered loop. */
static inline bool vv_try_copy_range(void *target, size_t dn, const void *input, size_t sn,
                                     uint64_t first, uint64_t stop, size_t width) {
    if (first >= stop || stop > dn || stop > sn || stop > SIZE_MAX / width) return false;
    size_t offset = first * width, bytes = (stop - first) * width;
    uint8_t *dst = (uint8_t *)target + offset;
    const uint8_t *src = (const uint8_t *)input + offset;
    if (vv_byte_ranges_overlap(dst, bytes, src, bytes)) return false;
    vv_copy_disjoint(dst, src, bytes);
    return true;
}

static inline bool vv_try_fill_range(void *target, size_t dn, const void *value,
                                     uint64_t first, uint64_t stop, size_t width) {
    if (first >= stop || stop > dn || stop > SIZE_MAX / width) return false;
    int byte = vv_fill_byte(value, width);
    if (byte < 0) return false;
    (memset)((uint8_t *)target + first * width, byte, (stop - first) * width);
    return true;
}

/* A fitted sequence of equal-width loads and stores in execution order. */
static inline void vv_copy_ordered(uint8_t *dst, const uint8_t *src, size_t n,
                                   size_t width, bool reverse) {
    if (dst == src || !n) return;
    if (!vv_byte_ranges_overlap(dst, n, src, n)) {
        vv_copy_disjoint(dst, src, n);
        return;
    }
    if (reverse == ((uintptr_t)dst > (uintptr_t)src)) {
        (memmove)(dst, src, n);
        return;
    }

    size_t distance = reverse ? (uintptr_t)src - (uintptr_t)dst : (uintptr_t)dst - (uintptr_t)src;
    if (distance >= width) {
        /* Every dependent byte reads a completed element. The output repeats
           the first distance bytes in traversal order. Each copy reads only
           the completed prefix (suffix on a backward traversal). */
        size_t first = reverse ? n - distance : 0;
        vv_copy_disjoint(dst + first, src + first, distance);
        for (size_t done = distance; done < n; ) {
            size_t count = done < n - done ? done : n - done;
            size_t to = reverse ? n - done - count : done;
            size_t from = reverse ? n - count : 0;
            vv_copy_disjoint(dst + to, dst + from, count);
            done += count;
        }
        return;
    }

    /* An overlapping part of this element still holds its original bytes. */
    for (size_t i = 0; i < n; i += width) {
        size_t at = reverse ? n - i - width : i;
        uint8_t value[sizeof(uint64_t)];
        (memcpy)(value, src + at, width);
        (memcpy)(dst + at, value, width);
    }
}

static inline bool vv_span_open(vv_span *out, const uint64_t *data, size_t len,
                                uint64_t start, uint64_t count) {
    if (start > len || count > len - start) return false;
    out->data = count ? data + start : NULL;
    out->len = (size_t)count;
    return true;
}

static inline bool vv_slice_open(vv_slice *out, const void *data, size_t len,
                                 uint64_t start, uint64_t count, size_t stride) {
    if (start > len || count > len - start) return false;
    out->data = count ? (const unsigned char *)data + (size_t)start * stride : NULL;
    out->len = (size_t)count;
    return true;
}

/* Both slices contain initialized integers of the same type and may overlap. */
static inline bool vv_slices_equal(const vv_slice *left, const vv_slice *right, size_t width) {
    return left->len == right->len &&
        (!left->len || memcmp(left->data, right->data, left->len * width) == 0);
}

static inline bool vv_slots_has(const vv_slots *s, uint64_t i) {
    return i < s->cap && s->used[i];
}

#ifdef VV_LITTLE_WORD
#define VV_FIRST_NONZERO_BYTE(bits) (vv_ctz64(VV_LITTLE_WORD(64, (bits))) / 8)

/* Convert the first differing bit to its byte offset in memory order. */
static inline bool vv_byte_word_mismatch(const uint8_t *data, uint64_t pos, size_t width,
                                        uint64_t fill, uint64_t *at) {
    uint64_t word = fill;
    (memcpy)(&word, data + pos, width);
    if (word == fill) return false;
    *at = pos + VV_FIRST_NONZERO_BYTE(word ^ fill);
    return true;
}
#endif

/* Find the first differing byte of a nonempty fitted view. */
static inline bool vv_byte_mismatch(const uint8_t *data, uint64_t n, uint64_t value, uint64_t *at) {
    if (*data != value) {
        *at = 0;
        return true;
    }
#ifdef VV_LITTLE_WORD
    const uint64_t fill = value * UINT64_C(0x0101010101010101);
    if (n < 8) {
        if (n < 4) return n >= 2 && vv_byte_word_mismatch(data, n - 2, 2, fill, at);
        if (n <= 5) return vv_byte_word_mismatch(data, n - 4, 4, fill, at);
        return vv_byte_word_mismatch(data, 0, 4, fill, at) ||
               vv_byte_word_mismatch(data, n - 4, 4, fill, at);
    }
    uint64_t pos = 1;
    while (n - pos >= 16) {
        if (vv_byte_word_mismatch(data, pos, 8, fill, at) ||
            vv_byte_word_mismatch(data, pos + 8, 8, fill, at)) return true;
        pos += 16;
    }
    /* Any leading bytes of the final overlapping word already match. */
    if (n == pos) return false;
    uint64_t last = n - 8;
    if (pos < last && vv_byte_word_mismatch(data, pos, 8, fill, at)) return true;
    return vv_byte_word_mismatch(data, last, 8, fill, at);
#else
    for (uint64_t pos = 1; pos < n; ++pos) {
        if (data[pos] != value) {
            *at = pos;
            return true;
        }
    }
    return false;
#endif
}

/* Return the first occupied index in [start, limit), or the caller's limit.
   The occupancy bytes are 0 or 1, separate from the element storage. */
static inline uint64_t vv_slots_find(const vv_slots *s, uint64_t start, uint64_t limit) {
    uint64_t end = limit < s->cap ? limit : s->cap;
    if (start >= end) return limit;
    if (s->used[start]) return start;
#ifdef VV_LITTLE_WORD
    while (end - start >= sizeof(uint64_t)) {
        uint64_t word;
        (memcpy)(&word, s->used + start, sizeof(word));
        if (word) return start + VV_FIRST_NONZERO_BYTE(word);
        start += sizeof(word);
    }
#endif
    while (start < end && !s->used[start]) ++start;
    return start < end ? start : limit;
}

#undef VV_FIRST_NONZERO_BYTE

static inline uint64_t vv_slots_mask(const vv_slots *s, uint64_t start) {
    if (start >= s->cap) return 0;
    uint64_t n = s->cap - start;
    return vv_pack_flags(s->used + start, n < 64 ? n : 64);
}

#endif
