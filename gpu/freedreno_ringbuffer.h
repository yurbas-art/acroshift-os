#pragma once
#include "freedreno_drmif.h"
struct fd_ringbuffer {
    unsigned *start, *cur, *end, *last_start;
    struct fd_bo *bo;
    unsigned ts;
};
struct fd_ringmarker {
    struct fd_ringbuffer *r;
    unsigned *ptr;
};
struct fd_ringbuffer *fd_ringbuffer_new(struct fd_pipe *, unsigned);
struct fd_ringmarker *fd_ringmarker_new(struct fd_ringbuffer *);
#define fd_ringmarker_mark(m) ((m)->ptr = (m)->r->cur)
#define fd_ringmarker_dwords(a, b) ((b)->ptr - (a)->ptr)
#define fd_ringbuffer_del(r) ((void)0)
#define fd_ringbuffer_timestamp(r) ((r)->ts)
#define fd_ringbuffer_reset(r) ((r)->last_start = (r)->cur = (r)->start)
#define fd_ringbuffer_emit_reloc(r, b, o, bits) (*(r)->cur++ = ((b)->addr + (o)) | (bits))
#define fd_ringbuffer_emit_reloc_ring(ring, m)                                                     \
    fd_ringbuffer_emit_reloc(ring, (m)->r->bo, 4 * ((m)->ptr - (m)->r->start), 0)
void fd_ringbuffer_flush(struct fd_ringbuffer *);
