#define _LARGEFILE64_SOURCE
#include <sys/mman.h>
#include <fcntl.h>
#include "msm_kgsl.h"
#include "freedreno_ringbuffer.h"
#include "ws.h"
static int fd;
static struct kgsl_devinfo info;
static struct kgsl_drawctxt_create ctx;
#define call(op, p)                                                                                \
    do {                                                                                           \
        if (ioctl(fd, IOCTL_KGSL_##op, p) < 0) {                                                   \
            perror(#op);                                                                           \
            exit(2);                                                                               \
        }                                                                                          \
    } while (0)
static void done(struct fd_winsys *w) {
    close(fd);
}
struct fd_winsys *fd_winsys_fbdev_open(void) {
    static struct fd_winsys w = {.destroy = done};
    fd = open("/dev/kgsl-3d0", O_RDWR);
    if (fd < 0) {
        perror("open");
        exit(2);
    }
    struct kgsl_device_getproperty q = {KGSL_PROP_DEVICE_INFO, &info, sizeof(info)};
    call(DEVICE_GETPROPERTY, &q);
    fprintf(stderr, "Adreno %u chip=%08x gmem=%u mmu=%u\n", info.gpu_id, info.chip_id,
            info.gmem_sizebytes, info.mmu_enabled);
    if (info.gpu_id != 220 || !info.gmem_sizebytes || !info.mmu_enabled)
        exit(3);
    call(DRAWCTXT_CREATE, &ctx);
    return &w;
}
void fd_pipe_get_param(struct fd_pipe *p, int id, uint64_t *v) {
    *v = id == FD_GMEM_SIZE ? info.gmem_sizebytes : info.device_id;
}
struct fd_bo *fd_bo_new(struct fd_device *d, unsigned n, unsigned flags) {
    struct kgsl_gpumem_alloc a = {.size = (n + 4095) & ~4095};
    call(GPUMEM_ALLOC, &a);
    struct fd_bo *b = calloc(1, sizeof *b);
    b->addr = a.gpuaddr;
    b->size = n;
    b->p = mmap64(0, a.size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, a.gpuaddr);
    if (b->p == MAP_FAILED) {
        perror("mmap");
        exit(4);
    }
    return b;
}
struct fd_ringbuffer *fd_ringbuffer_new(struct fd_pipe *p, unsigned n) {
    struct fd_ringbuffer *r = calloc(1, sizeof *r);
    r->bo = fd_bo_new(0, n, 0);
    r->start = r->cur = r->last_start = r->bo->p;
    r->end = r->start + n / 4;
    return r;
}
struct fd_ringmarker *fd_ringmarker_new(struct fd_ringbuffer *r) {
    struct fd_ringmarker *m = calloc(1, sizeof *m);
    m->r = r;
    m->ptr = r->cur;
    return m;
}
void fd_pipe_wait(struct fd_pipe *p, unsigned ts) {
    struct kgsl_device_waittimestamp w = {.timestamp = ts, .timeout = 3000};
    call(DEVICE_WAITTIMESTAMP, &w);
}
void fd_ringbuffer_flush(struct fd_ringbuffer *r) {
    assert(r->cur <= r->end && r->cur > r->last_start);
    struct kgsl_ibdesc desc = {.gpuaddr = r->bo->addr + 4 * (r->last_start - r->start),
                               .sizedwords = r->cur - r->last_start};
    struct kgsl_ringbuffer_issueibcmds s = {.drawctxt_id = ctx.drawctxt_id,
                                            .ibdesc_addr = (unsigned long)&desc,
                                            .numibs = 1,
                                            .flags = KGSL_CONTEXT_SUBMIT_IB_LIST};
    __sync_synchronize();
    call(RINGBUFFER_ISSUEIBCMDS, &s);
    r->ts = s.timestamp;
    if (getenv("GPU_DEBUG"))
        fprintf(stderr, "submit %u dwords timestamp %u\n", desc.sizedwords, r->ts);
    fd_pipe_wait(0, r->ts);
    r->last_start = r->cur;
}
void verify(struct fd_surface *s) {
    unsigned *p = fd_bo_map(s->bo), c = p[s->pitch * 128 + 128], n = 0;
    for (unsigned y = 0; y < 256; y++)
        for (unsigned x = 0; x < 256; x++)
            n += p[y * s->pitch + x] == c;
    fprintf(stderr, "corner=%08x center=%08x count=%u\n", p[0], c, n);
    if (n < 21000 || n > 23000 || p[0] != 0xff505050 || (c != 0xff0000ff && c != 0xffff0000))
        exit(5);
    unsigned bad = 0;
    for (unsigned y = 0; y < 256; y++)
        for (unsigned x = 0; x < 256; x++) {
            unsigned expected =
                (x >= 70 && x < 186 && y >= 32 && y < 224) ? 0xffff0000 : 0xff505050;
            bad += p[y * s->pitch + x] != expected;
        }
    printf("Adreno 220 / Freedreno A2xx\n256x256: %u pixel errors\n", bad);
    if (bad)
        exit(6);
    puts("PASS");
}
