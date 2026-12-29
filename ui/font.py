"""Generate the glyph atlas used by touchui and the GPU demos."""

from itertools import chain

from PIL import Image, ImageDraw, ImageFont

# Keep the ASCII and Cyrillic blocks in the order expected by framebuffer.go.
ASCII = range(32, 127)
CYRILLIC = range(0x400, 0x460)


def main():
    font = ImageFont.truetype("/usr/share/fonts/noto/NotoSansMono-Regular.ttf", 24)
    with open("glyphs", "wb") as atlas:
        for code in chain(ASCII, CYRILLIC):
            cell = Image.new("L", (16, 32))
            ImageDraw.Draw(cell).text(
                (1, 24), chr(code), font=font, fill=255, anchor="ls"
            )
            atlas.write(cell.tobytes())


if __name__ == "__main__":
    main()
