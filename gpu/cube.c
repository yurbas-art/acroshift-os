#include <math.h>
#include <time.h>
#include <fcntl.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include "freedreno.h"
#include "freedreno_ringbuffer.h"
#include "ws.h"
#include "shaders.h"

#define N 320
#define STRIDE 736
static unsigned *fb, var[64];
static unsigned char glyph[95][512];
static int screen;
static double now(void) {
    struct timespec t;
    if (clock_gettime(CLOCK_MONOTONIC, &t))
        abort();
    return t.tv_sec + t.tv_nsec / 1e9;
}
static void label(int y, int scale, const char *s, unsigned color) {
    int x = (720 - 16 * scale * strlen(s)) / 2;
    for (; *s; s++, x += 16 * scale)
        for (int j = 0; j < 32 * scale; j++)
            for (int i = 0; i < 16 * scale; i++)
                if (glyph[*s - 32][j / scale * 16 + i / scale] > 82)
                    fb[(y + j) * STRIDE + x + i] = color;
}
static void setup(void) {
    FILE *f = fopen("/usr/local/share/hikari/glyphs", "rb");
    assert(f && fread(glyph, 1, sizeof glyph, f) == sizeof glyph);
    fclose(f);
    screen = open("/dev/fb0", O_RDWR);
    assert(screen >= 0 && ioctl(screen, 0x4600, var) == 0);
    assert(var[0] == 720 && var[1] == 1280 && var[6] == 32 && !var[4] && !var[5]);
    fb = mmap(NULL, STRIDE * 1280 * 4, PROT_READ | PROT_WRITE, MAP_SHARED, screen, 0);
    assert(fb != MAP_FAILED);
    for (int i = 0; i < STRIDE * 1280; i++)
        fb[i] = 0xff1a1008;
    label(72, 2, "ADRENO 220", 0xffffd964);
    label(158, 1, "FREEDRENO   /   KGSL   /   ARMv7", 0xffd5b9a2);
    label(1060, 1, "320 x 320    /    2x SCALE", 0xffd5b9a2);
    label(1150, 2, "TAP TO EXIT", 0xffffd964);
}
static double render_ms, copy_ms, pan_ms;
static void present(unsigned *p, int pitch, double fps) {
    double a0 = now();
    // Stage both scanlines in cached memory. Reads from fb0 are very slow.
    unsigned row[2 * N] __attribute__((aligned(64)));
    unsigned src[N] __attribute__((aligned(64)));
    for (int y = 0; y < N; y++) {
        unsigned *dst = fb + (260 + y * 2) * STRIDE + 40;
        // Burst reads avoid a separate bus transaction for each GPU pixel.
        memcpy(src, p + y * pitch, sizeof src);
        for (int x = 0; x < N; x++) {
            unsigned a = src[x];
            unsigned b = 0xff000000 | (a & 0xff00) | ((a >> 16) & 255) | ((a & 255) << 16);
            row[x * 2] = row[x * 2 + 1] = b;
        }
        memcpy(dst, row, sizeof row);
        memcpy(dst + STRIDE, row, sizeof row);
    }
    static double shown = -1;
    if (fps != shown) {
        shown = fps;
        char buf[32];
        if (fps > 0)
            snprintf(buf, sizeof buf, "%.1f FPS", fps);
        else
            strcpy(buf, "... FPS");
        for (int i = 920 * STRIDE; i < 1020 * STRIDE; i++)
            fb[i] = 0xff1a1008;
        label(930, 2, buf, 0xffffffff);
    }
    // FBIOPAN_DISPLAY waits for the video panel on this device.
    double a1 = now();
    copy_ms += 1000 * (a1 - a0);
    if (ioctl(screen, 0x4606, var) < 0) {
        perror("pan");
        exit(1);
    }
    pan_ms += 1000 * (now() - a1);
}
static void draw(struct fd_state *s, float t) {
    float a = .83f * t + .65f, b = .65f * t + .48f;
    float u = cosf(a), v = sinf(a), w = cosf(b), q = sinf(b);
    float m[3][3] = {{u, v * q, -v * w}, {0, w, q}, {v, -u * q, u * w}};
    const float palette[6][3] = {{1, .27, .12}, {.1, .74, 1},  {.12, 1, .65},
                                 {1, .76, .14}, {.68, .37, 1}, {1, .28, .61}};
    fd_clear_color(s, 0xff1a1008);
    fd_clear(s, GL_COLOR_BUFFER_BIT);
    for (int axis = 0; axis < 3; axis++) {
        int sign = m[axis][2] > 0 ? 1 : -1;
        if (sign * m[axis][2] <= 1.f / 5)
            continue;
        const float *base = palette[2 * axis + (sign > 0)];
        float light = .55f + .4f * sign * m[axis][2] - .1f * sign * m[axis][1];
        float color[] = {light * base[0], light * base[1], light * base[2], 1};
        float pos[54 * 3];
        int n = 0;
        for (int y = 0; y < 3; y++)
            for (int x = 0; x < 3; x++)
                for (int i = 0; i < 6; i++) {
                    int k = (int[]){0, 1, 2, 2, 1, 3}[i];
                    float r[3];
                    r[axis] = sign;
                    r[(axis + 1) % 3] = (x - 1) * 2.f / 3 + ((k & 1) ? .31f : -.31f);
                    r[(axis + 2) % 3] = (y - 1) * 2.f / 3 + ((k & 2) ? .31f : -.31f);
                    float h[3] = {0};
                    for (int j = 0; j < 3; j++)
                        for (int l = 0; l < 3; l++)
                            h[j] += r[l] * m[l][j];
                    float scale = 2.55f / (5 - h[2]);
                    pos[n++] = h[0] * scale;
                    pos[n++] = h[1] * scale;
                    pos[n++] = 0;
                }
        fd_attribute_pointer(s, "aPosition", 3, 54, pos);
        fd_uniform_attach(s, "uColor", 4, 1, color);
        fd_draw_arrays(s, GL_TRIANGLES, 0, 54);
    }
    fd_flush(s);
}
int main(int argc, char **argv) {
    int test = argc > 1 && !strcmp(argv[1], "--test");
    struct fd_state *s = fd_init();
    struct fd_surface *surf = fd_surface_new(s, N, N);
    fd_make_current(s, surf);
    fd_vertex_shader_attach_asm(s, vertex_shader_asm);
    fd_fragment_shader_attach_asm(s, fragment_shader_asm);
    fd_link(s);
    int input = -1;
    if (!test) {
        input = open("/dev/input/event2", O_RDONLY | O_NONBLOCK);
        assert(input >= 0 && ioctl(input, _IOW('E', 0x90, int), 1) == 0);
        setup();
    }
    double start = now(), last = start, fps = 0;
    int frames = 0, count = 0;
    unsigned prev = 0;
    const char *duration = getenv("CUBE_BENCH");
    int seconds = duration ? atoi(duration) : 180;
    if (seconds < 1 || seconds > 180)
        seconds = 180;
    while (now() - start < seconds) {
        struct {
            int sec, usec;
            unsigned short type, code;
            int value;
        } ev;
        while (input >= 0 && read(input, &ev, sizeof ev) == sizeof ev)
            if (ev.type == 3 && ev.code == 57 && ev.value >= 0)
                goto done;
        double t0 = now();
        draw(s, test ? frames * .16 : now() - start);
        render_ms += 1000 * (now() - t0);
        unsigned *p = fd_bo_map(surf->bo);
        if (test) {
            unsigned hash = 1, pixels = 0;
            for (int y = 0; y < N; y++)
                for (int x = 0; x < N; x++) {
                    unsigned a = p[y * surf->pitch + x];
                    hash = hash * 33 + a;
                    pixels += a != p[0];
                }
            printf("%d %08x %u %08x\n", frames, p[0], pixels, hash);
            if (hash == prev || pixels < 13000 || pixels > 70000)
                return 2;
            prev = hash;
            if (frames == 23)
                break;
        } else
            present(p, surf->pitch, fps);
        frames++;
        count++;
        double time = now();
        if (time - last >= 1) {
            fps = count / (time - last);
            last = time;
            count = 0;
            fprintf(stderr, "%.1f FPS\n", fps);
        }
    }
done:
    if (!test && frames)
        fprintf(stderr, "%d frames %.2f fps, GPU+setup %.2f copy %.2f pan %.2f ms\n", frames,
                frames / (now() - start), render_ms / frames, copy_ms / frames, pan_ms / frames);
    fd_fini(s);
    return 0;
}
