/* SPDX-License-Identifier: Apache-2.0 WITH LLVM-exception */
#ifndef VIVE_RANGES_H
#define VIVE_RANGES_H

#include "vive_words.h"

/* Endpoint test shared by all projections of a signed-pitch window series.
   The member check and offset are separate so the footprint is loop invariant. */
static inline bool vv_byte_windows_fit(uint64_t len, uint64_t first, uint64_t width,
                                       uint64_t pitch, uint64_t rows) {
    if (!width || !rows) return true;
    if (width > len || first > len - width) return false;
    const bool back = pitch >> 63;
    const uint64_t room = back ? first : len - width - first;
    const vv_product_words travel = vv_word_product(rows - 1, back ? -pitch : pitch);
    return !travel.hi && travel.lo <= room;
}

/* Exports reject malformed host ranges before entering the worker. Keep
   that worker hot across a sequence of such checks in GCC's cost model. */
#if defined(__GNUC__) && __GNUC__ >= 9 && !defined(__clang__)
#define VV_IF_INVALID(test) if (__builtin_expect_with_probability(!!(test), 0, 1.0))
#else
#define VV_IF_INVALID(test) if (test)
#endif

/* Byte capacity of a host range, including the last address. On flat
   targets unsigned negation gives UINTPTR_MAX - base + 1 for a live
   object and zero for null. */
static inline size_t vv_byte_capacity(const void *data) {
    uintptr_t base = (uintptr_t)data;
    if (SIZE_MAX == UINTPTR_MAX && (uintptr_t)(void *)0 == 0)
        return (size_t)(0 - base);
    uintmax_t tail = UINTPTR_MAX - base;
    size_t room = tail >= SIZE_MAX ? SIZE_MAX : (size_t)tail + 1;
    return data ? room : 0;
}

static inline bool vv_byte_range_valid(const void *data, size_t len) {
    return len <= vv_byte_capacity(data);
}

/* Divide the addressable byte extent before scaling the caller's count.
   For a null or misaligned base only an empty range can be admitted. */
static inline bool vv_element_range_valid(const void *data, size_t count,
                                          size_t size, size_t alignment) {
    return count <= ((uintptr_t)data % alignment ? 0 : vv_byte_capacity(data) / size);
}

typedef struct vv_addr_range {
    uintptr_t first, last;
} vv_addr_range;

/* Nonempty live objects start above zero. The reversed empty interval thus
   misses even a live object whose last byte is UINTPTR_MAX. */
static inline bool vv_addr_range_open(vv_addr_range *range, const void *data, size_t len) {
    if (!len) {
        range->first = UINTPTR_MAX;
        range->last = 0;
        return true;
    }
    range->first = (uintptr_t)data;
    range->last = range->first + (len - 1);
    return range->first && range->first <= range->last;
}

/* Recover the endpoints of an already admitted object. */
static inline vv_addr_range vv_object_range(const void *p, size_t width) {
    uintptr_t first = (uintptr_t)p;
    vv_addr_range range = {first, first + (width - 1)};
    return range;
}

static inline bool vv_element_range_open(vv_addr_range *range, const void *data,
                                         size_t count, size_t size, size_t alignment) {
    if (!vv_element_range_valid(data, count, size, alignment)) return false;
    vv_addr_range empty = {UINTPTR_MAX, 0};
    *range = count ? vv_object_range(data, count * size) : empty;
    return true;
}

static inline bool vv_addr_ranges_overlap(vv_addr_range a, vv_addr_range b) {
    return a.first <= b.last && b.first <= a.last;
}

/* Writers form a nonempty disjoint sequence sorted by last byte. Find
   the first writer that reaches the reader, then compare its start. */
static inline bool vv_reader_apart(const vv_addr_range *writers, size_t count, vv_addr_range reader) {
    if (writers[count - 1].last < reader.first) return true;
    size_t lo = 0;
    for (size_t n = count; n > 1; n -= n / 2) {
        size_t mid = lo + n / 2;
        lo = vv_select(writers[mid - 1].last < reader.first, mid, lo);
    }
    return writers[lo].first > reader.last;
}

/* Opened ranges, writable first. Sort that nonempty prefix in place with
   gapped insertion. Empty intervals have last == 0 and sort before live ones. */
static inline bool vv_ranges_apart(vv_addr_range *ranges, size_t count, size_t writers) {
    size_t gap = 1;
    while (gap < writers / 8) gap = 8 * gap + 1;
    for (; gap; gap /= 8) {
        for (size_t i = gap; i < writers; ++i) {
            vv_addr_range item = ranges[i];
            if (ranges[i - gap].last <= item.last) continue;
            size_t j = i;
            do {
                ranges[j] = ranges[j - gap];
                j -= gap;
            } while (j >= gap && ranges[j - gap].last > item.last);
            ranges[j] = item;
        }
    }
    for (size_t i = 1; i < writers; ++i)
        if (ranges[i].first <= ranges[i - 1].last) return false;
    for (size_t i = writers; i < count; ++i)
        if (!vv_reader_apart(ranges, writers, ranges[i])) return false;
    return true;
}

#ifndef __cplusplus
/* An in-bounds offset fits size_t. Keep the conversion in a function so
   even an unreachable access with a huge word literal compiles in C. */
static inline size_t vv_word_index(uint64_t offset) {
    return (size_t)offset;
}

/* Word spans use element counts internally and byte extents for host alias checks. */
static inline bool vv_word_span_size(const uint64_t *data, size_t count, size_t *bytes) {
    if (count > SIZE_MAX / sizeof *data || (count && (uintptr_t)data % _Alignof(uint64_t)))
        return false;
    *bytes = count * sizeof *data;
    return true;
}

/* The leading reads require element last. The word count is
   between last + 1 and the largest count convertible to a byte extent. */
static inline bool vv_word_span_required(const uint64_t *data, size_t count,
                                         uint64_t last, size_t *bytes) {
    const size_t limit = SIZE_MAX / sizeof *data;
    if (last >= limit) return false;
    const size_t first = (size_t)last + 1;
    if (count - first > limit - first || (uintptr_t)data % _Alignof(uint64_t)) return false;
    *bytes = count * sizeof *data;
    return true;
}

#endif

/* Each view is validated before a call runs. For nonempty valid ranges, the
   last byte of b is within [a, a + n + m - 1) exactly when they overlap.
   A width too large for uintptr_t makes overlap unavoidable. */
static inline bool vv_byte_ranges_overlap(const void *a, size_t n,
                                          const void *b, size_t m) {
    if (!n || !m) return false;
    uintptr_t x = (uintptr_t)a, y = (uintptr_t)b;
#ifdef __clang__
    /* Two equal power-of-two ranges aligned to their size overlap only at
       the same address. Keep the general path for unknown caller addresses. */
    bool aligned_peers = n == m && !(n & (n - 1)) && !((x | y) & (n - 1));
    if (__builtin_constant_p(aligned_peers) && aligned_peers) return a == b;
#endif
    uintptr_t tail = m - 1, width = n + tail;
    return width < n || y + tail - x < width;
}

#endif
