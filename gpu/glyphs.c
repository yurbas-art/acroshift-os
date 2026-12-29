// Fixed 16 x 8 batch of 16 x 32 glyphs. RGB bytes follow the fb0 order.
#include "freedreno.h"
#include "freedreno_ringbuffer.h"
#include "ws.h"
#include <unistd.h>
#include <stdint.h>
static const char *vs =
    "@varying(R0) uv\n@varying(R1) delta\n@varying(R2) background\n"
    "@attribute(R1) posUV\n@attribute(R2) diff\n@attribute(R3) base\n"
    "@const(C0) 0.000000, 0.000000, 0.000000, 1.000000\n"
    "EXEC\n"
    " (S)FETCH: VERTEX R1.xyzw = R0.x FMT_32_32_32_32_FLOAT SIGNED STRIDE(16) CONST(20, 0)\n"
    " FETCH: VERTEX R2.xyz1 = R0.x FMT_32_32_32_FLOAT SIGNED STRIDE(12) CONST(20, 1)\n"
    " FETCH: VERTEX R3.xyz1 = R0.x FMT_32_32_32_FLOAT SIGNED STRIDE(12) CONST(20, 2)\n"
    "ALLOC POSITION SIZE(0x0)\nEXEC\n"
    " (S)ALU: MAXv export62.xy__ = R1, R1\n"
    " ALU: MAXv export62.__zw = C0, C0\n"
    "ALLOC PARAM/PIXEL SIZE(0x2)\nEXEC_END\n"
    " ALU: MAXv export0 = R1.zwzw, R1.zwzw\n"
    " ALU: MAXv export1 = R2, R2\n"
    " ALU: MAXv export2 = R3, R3\n";
static const char *fs = "@varying(R0) uv\n@varying(R1) delta\n@varying(R2) background\n"
                        "@sampler(0) atlas\nEXEC\n"
                        " (S)FETCH: SAMPLE R0.xyzw = R0.xyx CONST(0)\n"
                        "ALLOC PARAM/PIXEL SIZE(0x0)\nEXEC_END\n"
                        " (S)ALU: MULADDv export0 = R2, R0, R1\nNOP\n";
static unsigned atlas[512][256], out[256][256];
static float positions[768][4], delta[768][3], base[768][3];
struct cell {
    uint32_t glyph, fg, bg;
};
int main(void) {
    FILE *reply = fdopen(dup(1), "wb");
    if (!reply || dup2(2, 1) < 0)
        return 1;
    unsigned char mask[191][512];
    if (fread(mask, 1, sizeof mask, stdin) != sizeof mask)
        return 2;
    for (int n = 0; n < 191; n++)
        for (int j = 0; j < 512; j++)
            atlas[n / 16 * 32 + j / 16][n % 16 * 16 + j % 16] = mask[n][j] * 0x010101u | 0xff000000;
    struct fd_state *s = fd_init();
    struct fd_surface *target = fd_surface_new(s, 256, 256);
    struct fd_surface *tex = fd_surface_new(s, 256, 512);
    fd_surface_upload(tex, atlas);
    fd_make_current(s, target);
    fd_vertex_shader_attach_asm(s, vs);
    fd_fragment_shader_attach_asm(s, fs);
    fd_link(s);
    fd_tex_param(s, GL_TEXTURE_MAG_FILTER, GL_NEAREST);
    fd_tex_param(s, GL_TEXTURE_MIN_FILTER, GL_NEAREST);
    fd_set_texture(s, "atlas", tex);
    uint32_t count;
    while (fread(&count, sizeof count, 1, stdin) == 1) {
        struct cell cells[128];
        if (!count || count > 128 || fread(cells, sizeof *cells, count, stdin) != count)
            return 3;
        for (unsigned i = 0; i < count; i++) {
            unsigned n = cells[i].glyph;
            if (n >= 191)
                return 4;
            for (int j = 0; j < 6; j++) {
                int k = (int[]){0, 1, 2, 2, 1, 3}[j], x = k & 1, y = k >> 1, v = 6 * i + j;
                positions[v][0] = (int)(i % 16 + x) / 8.f - 1;
                positions[v][1] = 1 - (int)(i / 16 + y) / 4.f;
                positions[v][2] = (n % 16 + x) / 16.f;
                positions[v][3] = (n / 16 + y) / 16.f;
                for (int c = 0; c < 3; c++) {
                    int b = (cells[i].bg >> (8 * c)) & 255;
                    base[v][c] = b / 255.f;
                    delta[v][c] = ((int)((cells[i].fg >> (8 * c)) & 255) - b) / 255.f;
                }
            }
        }
        fd_clear_color(s, 0xff000000);
        fd_clear(s, GL_COLOR_BUFFER_BIT);
        fd_attribute_pointer(s, "posUV", 4, count * 6, positions);
        fd_attribute_pointer(s, "diff", 3, count * 6, delta);
        fd_attribute_pointer(s, "base", 3, count * 6, base);
        fd_draw_arrays(s, GL_TRIANGLES, 0, count * 6);
        fd_flush(s);
        size_t bytes = ((count + 15) / 16) * 32 * sizeof out[0];
        memcpy(out, fd_bo_map(target->bo), bytes);
        if (fwrite(out, 1, bytes, reply) != bytes || fflush(reply))
            return 5;
    }
    fd_fini(s);
    return 0;
}
