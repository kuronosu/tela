// Package audiotoolbox decodes AAC with the AudioConverter of an iPhone or a
// Mac (ADR-387). Importing it on such a system gives its decoders to package
// aac; elsewhere it is empty but for what its tests need.
package audiotoolbox

// cookie is the magic cookie of AAC: an ES_Descriptor (ISO/IEC 14496-1, 7.2.6.5)
// with the AudioSpecificConfig in it, as the esds box of an MP4 has it. FFmpeg
// and Chromium give the converter the same.
func cookie(config []byte) []byte {
	// Every length takes four bytes.
	put := func(b []byte, tag byte, n int) []byte {
		return append(b, tag, byte(n>>21)|0x80, byte(n>>14)|0x80, byte(n>>7)|0x80, byte(n&0x7f))
	}
	var b []byte
	b = put(b, 3, 3+5+13+5+len(config))
	b = append(b, 0, 0, 0) // the ES_ID and the flags
	b = put(b, 4, 13+5+len(config))
	b = append(b, 0x40, 0x15)          // MPEG-4 audio, an audio stream
	b = append(b, make([]byte, 11)...) // the buffer and the bit rates, unknown
	b = put(b, 5, len(config))
	return append(b, config...)
}
