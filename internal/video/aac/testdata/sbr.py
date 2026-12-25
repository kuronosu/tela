"""sbr.py IN OUT: makes HE-AAC of an ADTS file of AAC-LC, for the lack of a free encoder:
each frame gets a fill element with the header and the data of SBR, whose zeros are an
envelope of almost nothing above the half of the rate."""
import sys
src,dst=sys.argv[1:3]
b=open(src,'rb').read(); out=b''; i=0
hdr='1'+'0'+'0101'+'0101'+'000'+'00'+'0'+'0'   # header flag, amp_res, start, stop, xover, reserved, extras
while i<len(b):
    n=(b[i+3]&3)<<11|b[i+4]<<3|b[i+5]>>5
    h=bytearray(b[i:i+7]); pay=b[i+7:i+n]; i+=n
    bits=''.join(f'{c:08b}' for c in pay).rstrip('0')
    assert bits.endswith('111')
    ext='1101'+hdr; cnt=40
    ext+='0'*(cnt*8-len(ext))
    bits=bits[:-3]+'110'+'1111'+f'{cnt-14:08b}'+ext+'111'
    bits+='0'*(-len(bits)%8)
    pay=bytes(int(bits[k:k+8],2) for k in range(0,len(bits),8))
    n=len(pay)+7
    h[3]=h[3]&0xfc|n>>11; h[4]=n>>3&255; h[5]=h[5]&0x1f|(n&7)<<5
    out+=bytes(h)+pay
open(dst,'wb').write(out)
