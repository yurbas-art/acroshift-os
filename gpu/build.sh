#!/bin/bash
# Arguments: downloaded Freedreno source archive, Sony KGSL header, Alpine armv7 usr directory.
set -euo pipefail
src=$(realpath "$1")
header=$(realpath "$2")
usr=$(realpath "$3")
here=$(cd "$(dirname "$0")" && pwd)
out=$here/../build
mkdir -p "$out"
stage=$(mktemp -d "$out/gpu.XXXXXX")
echo "5057b41602d3215519b873a5e53467eff2199bdd45825e42c59af5aa1c300394  $src" | sha256sum -c
echo "bcae9d69aed51dc2d44ed926950fc86cc26e5637e64042fcb09f1fd99b12bd4c  $header" | sha256sum -c
tar xzf "$src" -C "$stage" --strip-components=1
cd "$stage/fdre-a2xx"
cp "$here"/{kg.c,freedreno_drmif.h,freedreno_ringbuffer.h} .
touch config.h
cat >msm_kgsl.h <<'HEADER'
#include <sys/ioctl.h>
#define __user
#include <stdint.h>
#include <stddef.h>
#define __u32 uint32_t
#define __u64 uint64_t
HEADER
sed '/^#include/d' "$header" >>msm_kgsl.h
sed '/redump.h/d;/RD_START/d;/RD_END/d;/fd_swap_buffers/d;s/fd_dump_bmp(surface, "quad-flat.bmp");/verify(surface);/; /#include "freedreno.h"/a void verify(struct fd_surface*);' tests/quad-flat.c >quad.c
cc=${CC:-arm-linux-gnueabihf-gcc}
lib=$usr/lib
bison -p asm_yy -d -o parser.c asm/parser.y
flex -o lexer.c asm/lexer.l
$cc -std=gnu99 -O1 -ffunction-sections -fdata-sections -march=armv7-a -mfpu=vfpv3-d16 -mfloat-abi=hard -nostdlib -static -I. -Iasm -I../includes -isystem $usr/include -include assert.h -Wl,--gc-sections${KGSL_LD_EXTRA:-} $lib/crt1.o $lib/crti.o kg.c freedreno.c program.c asm/ir.c parser.c lexer.c quad.c -Wl,--start-group $lib/libc.a -lgcc -Wl,--end-group $lib/crtn.o -o testgpu
"${STRIP:-arm-linux-gnueabihf-strip}" testgpu
cp testgpu "$out/gpu-test"
cp "$here/cube.c" .
sed -n '/const char \*vertex_shader_asm =/,/^#endif/{ /^#endif/!p; }' tests/quad-flat.c >shaders.h
$cc -std=gnu99 -O1 -ffunction-sections -fdata-sections -march=armv7-a -mfpu=vfpv3-d16 -mfloat-abi=hard -nostdlib -static -I. -Iasm -I../includes -isystem $usr/include -include assert.h -Wl,--gc-sections${KGSL_LD_EXTRA:-} $lib/crt1.o $lib/crti.o kg.c freedreno.c program.c asm/ir.c parser.c lexer.c cube.c -Wl,--start-group $lib/libc.a -lgcc -Wl,--end-group $lib/crtn.o -o cube-render
"${STRIP:-arm-linux-gnueabihf-strip}" cube-render
cp cube-render "$out/cube-render"
cp "$here/glyphs.c" .
$cc -std=gnu99 -O1 -ffunction-sections -fdata-sections -march=armv7-a -mfpu=vfpv3-d16 -mfloat-abi=hard -nostdlib -static -I. -Iasm -I../includes -isystem $usr/include -include assert.h -Wl,--gc-sections${KGSL_LD_EXTRA:-} $lib/crt1.o $lib/crti.o kg.c freedreno.c program.c asm/ir.c parser.c lexer.c glyphs.c -Wl,--start-group $lib/libc.a -lgcc -Wl,--end-group $lib/crtn.o -o gpu-glyphs
"${STRIP:-arm-linux-gnueabihf-strip}" gpu-glyphs
cp gpu-glyphs "$out/gpu-glyphs"
