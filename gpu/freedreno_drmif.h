#pragma once
#include <stdint.h>
struct fd_device;
struct fd_pipe;
enum { FD_GMEM_SIZE, FD_DEVICE_ID };
struct fd_bo {
    uint32_t addr, size;
    void *p;
};
struct fd_bo *fd_bo_new(struct fd_device *, unsigned, unsigned);
#define fd_bo_size(b) ((b)->size)
#define fd_bo_map(b) ((b)->p)
#define fd_bo_del(b) ((void)0)
void fd_pipe_get_param(struct fd_pipe *, int, uint64_t *);
void fd_pipe_wait(struct fd_pipe *, unsigned);
