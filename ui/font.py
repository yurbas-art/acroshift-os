from PIL import Image,ImageFont,ImageDraw
font=ImageFont.truetype('/usr/share/fonts/noto/NotoSansMono-Regular.ttf',24)
with open('glyphs','wb') as f:
 for c in ''.join(chr(i) for i in range(32,127))+''.join(chr(i) for i in range(0x400,0x460)):
  im=Image.new('L',(16,32))
  ImageDraw.Draw(im).text((1,24),c,font=font,fill=255,anchor='ls')
  f.write(im.tobytes())
