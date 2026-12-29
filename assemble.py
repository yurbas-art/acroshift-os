from pathlib import Path
import gzip, hashlib, stat
base=Path(__file__).resolve().parent
def parse(src):
    off=0
    files={}
    while off<len(src):
        if not any(src[off:off+4]):
            off+=4
            continue
        assert src[off:off+6] in (b'070701',b'070702')
        h=[int(src[j:j+8],16) for j in range(off+6,off+110,8)]
        off+=110
        name=src[off:off+h[11]-1].decode().removeprefix('./')
        off=(off+h[11]+3)&~3
        data=src[off:off+h[6]]
        assert len(data)==h[6]
        off=(off+h[6]+3)&~3
        if name=='TRAILER!!!':continue
        assert name not in files and not name.startswith('/') and '..' not in name.split('/')
        files[name]=(h[1],data)
    return files
import struct,sys
from inspect_sony_elf import inspect
stock=(base/'build/kernel-MEA.elf').read_bytes()
assert hashlib.sha256(stock).hexdigest()=='154577d01e3ba876c9c12e1a8aed0a1de2533bbb923525e8886356b54ce5c98f'
ph=struct.Struct('<8I')
def data(buf,i):
 t,p,v,a,n,m,f,l=ph.unpack_from(buf,52+i*32)
 assert v==a and n==m and t==1
 return buf[p:p+n]
rd=gzip.decompress(data(stock,1))
extra=gzip.decompress((base/'build/sd-extra.gz').read_bytes())
origin=parse(rd)
pos=rd.index(b'0000000500000000init\0')+16
combined=rd[:pos]+b'sony'+rd[pos+4:]+extra
items=parse(combined)
assert items['sony']==origin['init']
assert all(items[k]==v for k,v in origin.items() if k!='init')
assert items['sbin/ueventd'][1]==b'../init'
assert stat.S_ISDIR(items['dual/alpine'][0]) and not any(k.startswith('dual/alpine/') for k in items)
assert items['init'][1][:4]==b'\x7fELF'
assert all(k=='init' or k.split('/')[0]=='dual' for k in parse(extra))
elf=bytearray(stock[:52])+bytearray(4096-52)
struct.pack_into('<H',elf,44,3)
for i in range(3):
 t,p,v,a,n,m,f,l=ph.unpack_from(stock,52+i*32)
 part=gzip.compress(combined,mtime=0) if i==1 else data(stock,i)
 if i==1:assert a==0x41300000 and a+len(part)<0x42e00000
 ph.pack_into(elf,52+i*32,t,len(elf),v,a,len(part),len(part),f,l)
 elf.extend(part)
assert all(data(elf,i)==data(stock,i) for i in [0,2])
assert gzip.decompress(data(elf,1))==combined
assert len(elf)<15*1024**2
print(inspect(elf))
print(len(origin),'stock entries retained. Original init stored as sony. Kernel and RPM identical.')
(base/'build/Alpine-SD.elf').write_bytes(elf)
