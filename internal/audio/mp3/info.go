// Ported from minimp3 (https://github.com/lieff/minimp3, minimp3.h, commit
// 71eb11b5cd7c22f33204188610ace5fdcb92e6c3), whose notice is:
//
//	To the extent possible under law, the author(s) have dedicated all
//	copyright and related and neighboring rights to this software to the
//	public domain worldwide.
//	This software is distributed without any warranty.
//	See <http://creativecommons.org/publicdomain/zero/1.0/>.

package mp3

import (
	"encoding/binary"
	"strconv"
	"strings"
)

// infoFrame is what the first frame of a file says of the others: the Xing
// tag (named Info when the bit rate is constant), which LAME extends, and
// Fraunhofer's VBRI.
type infoFrame struct {
	// frames is how many follow, 0 if not said.
	frames int64
	// bytes is the length of all of them with this one, 0 if not said.
	bytes int64
	// skip and pad are the samples that the encoder and the decoder added at
	// the start and the end, 0 if not said.
	skip, pad int64
	// exact is whether an encoder known to count right wrote it.
	exact bool
}

// decoderDelay is how many samples late a decoder gives those of an encoder
// without delay: what LAME's numbers leave out.
const decoderDelay = 528 + 1

// readInfo reports whether a frame holds no audio but an infoFrame, and reads
// it.
func readInfo(frame []byte) (info infoFrame, ok bool) {
	h := header(frame)
	if !h.layer3() {
		return info, false
	}
	// The VBRI tag is always 32 bytes after the header.
	if len(frame) >= 4+32+18 && string(frame[36:40]) == "VBRI" {
		b := frame[36:]
		// Its delay is not the encoder's alone; nobody trims by it.
		info.bytes = int64(binary.BigEndian.Uint32(b[10:]))
		info.frames = int64(binary.BigEndian.Uint32(b[14:]))
		return info, true
	}
	b := frame[min(h.mainData(), len(frame)):]
	if len(b) < 8 || string(b[:4]) != "Xing" && string(b[:4]) != "Info" {
		// Some writers leave out the CRC that the header announces.
		at := headerSize + h.sideInfoSize()
		if !h.crc() || len(frame) < at+8 {
			return info, false
		}
		if b = frame[at:]; string(b[:4]) != "Xing" && string(b[:4]) != "Info" {
			return info, false
		}
	}
	flags := b[7]
	b = b[8:]
	field := func(flag byte, size int) []byte {
		if flags&flag == 0 || len(b) < size {
			if flags&flag != 0 {
				b = nil // cut
			}
			return nil
		}
		f := b[:size]
		b = b[size:]
		return f
	}
	if f := field(1, 4); f != nil {
		info.frames = int64(binary.BigEndian.Uint32(f))
	}
	if f := field(2, 4); f != nil {
		info.bytes = int64(binary.BigEndian.Uint32(f))
	}
	field(4, 100) // the seek table
	field(8, 4)   // the quality
	// LAME's extension, which others (Lavc) write too: 9 bytes of name, 12
	// of other things, then 12 bits of delay and 12 of padding.
	if len(b) < 24 || b[0] == 0 {
		return info, true
	}
	delay := int64(b[21])<<4 | int64(b[22])>>4
	pad := int64(b[22]&15)<<8 | int64(b[23])
	if delay != 0 || pad != 0 {
		info.skip = delay + decoderDelay
		info.pad = max(0, pad-decoderDelay)
		info.exact = true
	}
	return info, true
}

// readSMPB reads what Apple's encoders, which write no tag of LAME, say in a
// comment of ID3 instead. size is how many samples a frame has. The delay
// counts as LAME's, as Rockbox has it: the signal cannot come out of a decoder
// before its own delay. (FFmpeg takes it for both, 11 ms early.)
func readSMPB(s string, size int64) infoFrame {
	f := strings.Fields(s)
	if len(f) < 4 {
		return infoFrame{}
	}
	var v [4]int64
	for i := range v {
		n, err := strconv.ParseInt(f[i], 16, 64)
		if err != nil || n < 0 || n > 1<<40 {
			return infoFrame{}
		}
		v[i] = n
	}
	delay, pad, total := v[1], v[2], v[1]+v[2]+v[3]
	if v[3] == 0 || delay > 1<<14 || pad > 1<<14 || total%size != 0 {
		return infoFrame{}
	}
	return infoFrame{
		frames: total / size,
		skip:   delay + decoderDelay,
		pad:    max(0, pad-decoderDelay),
	}
}
