package matroska_test

import (
	"bytes"
	"encoding/binary"
	"math"
	"sort"
)

// A small Matroska writer for the tests: elements, blocks of every
// lacing, Cues, a SeekHead, Tags, and sizes known or not.

// Element IDs, as in the demuxer.
const (
	idEBML        = 0x1A45DFA3
	idDocType     = 0x4282
	idSegment     = 0x18538067
	idSeekHead    = 0x114D9B74
	idSeek        = 0x4DBB
	idSeekID      = 0x53AB
	idSeekPos     = 0x53AC
	idInfo        = 0x1549A966
	idTimescale   = 0x2AD7B1
	idDuration    = 0x4489
	idTitle       = 0x7BA9
	idTracks      = 0x1654AE6B
	idTrackEntry  = 0xAE
	idTrackNumber = 0xD7
	idTrackUID    = 0x73C5
	idTrackType   = 0x83
	idFlagDefault = 0x88
	idDefaultDur  = 0x23E383
	idLanguage    = 0x22B59C
	idCodecID     = 0x86
	idCodecPriv   = 0x63A2
	idCodecDelay  = 0x56AA
	idVideo       = 0xE0
	idPixelW      = 0xB0
	idPixelH      = 0xBA
	idDisplayW    = 0x54B0
	idDisplayH    = 0x54BA
	idDisplayUnit = 0x54B2
	idProjection  = 0x7670
	idProjType    = 0x7671
	idProjYaw     = 0x7673
	idProjPitch   = 0x7674
	idProjRoll    = 0x7675
	idAudio       = 0xE1
	idSampleRate  = 0xB5
	idChannels    = 0x9F
	idEncodings   = 0x6D80
	idEncoding    = 0x6240
	idEncScope    = 0x5032
	idCompression = 0x5034
	idCompAlgo    = 0x4254
	idCompSetting = 0x4255
	idCluster     = 0x1F43B675
	idTimestamp   = 0xE7
	idSimpleBlock = 0xA3
	idBlockGroup  = 0xA0
	idBlock       = 0xA1
	idBlockDur    = 0x9B
	idRefBlock    = 0xFB
	idCues        = 0x1C53BB6B
	idCuePoint    = 0xBB
	idCueTime     = 0xB3
	idCuePos      = 0xB7
	idCueTrack    = 0xF7
	idCueCluster  = 0xF1
	idTags        = 0x1254C367
	idTag         = 0x7373
	idTargets     = 0x63C0
	idTagTrackUID = 0x63C5
	idSimpleTag   = 0x67C8
	idTagName     = 0x45A3
	idTagString   = 0x4487
	idVoid        = 0xEC
)

func cat(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func idBytes(id uint32) []byte {
	b := binary.BigEndian.AppendUint32(nil, id)
	for len(b) > 1 && b[0] == 0 {
		b = b[1:]
	}
	return b
}

// size is the shortest variable-length size of v.
func size(v uint64) []byte {
	for n := 1; n <= 8; n++ {
		if v < 1<<(7*n)-1 {
			b := make([]byte, n)
			for i := n - 1; i >= 0; i-- {
				b[i] = byte(v)
				v >>= 8
			}
			b[0] |= 0x80 >> (n - 1)
			return b
		}
	}
	panic("size")
}

var unknown = []byte{0x01, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}

func el(id uint32, parts ...[]byte) []byte {
	body := cat(parts...)
	return cat(idBytes(id), size(uint64(len(body))), body)
}

func elUnknown(id uint32, parts ...[]byte) []byte {
	return cat(idBytes(id), unknown, cat(parts...))
}

func uintEl(id uint32, v uint64) []byte {
	b := binary.BigEndian.AppendUint64(nil, v)
	for len(b) > 1 && b[0] == 0 {
		b = b[1:]
	}
	return el(id, b)
}

// uint8El is an unsigned integer of 8 bytes whatever its value, so that
// positions do not change the size of what holds them.
func uint8El(id uint32, v uint64) []byte { return el(id, binary.BigEndian.AppendUint64(nil, v)) }

func strEl(id uint32, s string) []byte { return el(id, []byte(s)) }

func floatEl(id uint32, v float64) []byte {
	return el(id, binary.BigEndian.AppendUint64(nil, math.Float64bits(v)))
}

// Lacings.
const (
	noLacing = 0
	xiph     = 1
	fixed    = 2
	ebml     = 3
)

// blockBody is the content of a Block or SimpleBlock.
func blockBody(track uint64, rel int16, flags byte, lacing int, frames [][]byte) []byte {
	b := cat(size(track), binary.BigEndian.AppendUint16(nil, uint16(rel)), []byte{flags | byte(lacing<<1)})
	if lacing == noLacing {
		return cat(b, frames[0])
	}
	b = append(b, byte(len(frames)-1))
	switch lacing {
	case xiph:
		for _, f := range frames[:len(frames)-1] {
			n := len(f)
			for n >= 255 {
				b = append(b, 255)
				n -= 255
			}
			b = append(b, byte(n))
		}
	case ebml:
		b = append(b, size(uint64(len(frames[0])))...)
		for i := 1; i < len(frames)-1; i++ {
			diff := int64(len(frames[i]) - len(frames[i-1]))
			// A signed size in two bytes: the value plus 2^13-1.
			v := uint64(diff + (1<<13 - 1))
			b = append(b, 0x40|byte(v>>8), byte(v))
		}
	}
	for _, f := range frames {
		b = append(b, f...)
	}
	return b
}

func simpleBlock(track uint64, rel int16, key bool, lacing int, frames ...[]byte) []byte {
	var flags byte
	if key {
		flags = 0x80
	}
	return el(idSimpleBlock, blockBody(track, rel, flags, lacing, frames))
}

// blockGroup is a BlockGroup: dur < 0 for none, ref for a ReferenceBlock.
func blockGroup(track uint64, rel int16, dur int64, ref bool, lacing int, frames ...[]byte) []byte {
	parts := [][]byte{el(idBlock, blockBody(track, rel, 0, lacing, frames))}
	if dur >= 0 {
		parts = append(parts, uintEl(idBlockDur, uint64(dur)))
	}
	if ref {
		parts = append(parts, el(idRefBlock, []byte{0xd8}))
	}
	return el(idBlockGroup, parts...)
}

type cluster struct {
	time    uint64
	blocks  [][]byte
	unknown bool
}

type cue struct {
	time    uint64
	track   uint64
	cluster int
}

// file is a Matroska file to write.
type file struct {
	docType    string
	scale      uint64 // 0: the default
	duration   float64
	title      string
	tracks     [][]byte
	clusters   []cluster
	cues       []cue
	tags       []byte
	tagsAtEnd  bool
	cuesFirst  bool
	unknownSeg bool
}

func (f *file) bytes() []byte {
	doc := f.docType
	if doc == "" {
		doc = "webm"
	}
	header := el(idEBML, uintEl(0x4286, 1), strEl(idDocType, doc), uintEl(0x4285, 2))
	info := [][]byte{}
	if f.scale != 0 {
		info = append(info, uintEl(idTimescale, f.scale))
	}
	if f.duration != 0 {
		info = append(info, floatEl(idDuration, f.duration))
	}
	if f.title != "" {
		info = append(info, strEl(idTitle, f.title))
	}
	infoEl := el(idInfo, info...)
	tracksEl := el(idTracks, f.tracks...)
	var clusters [][]byte
	for _, c := range f.clusters {
		parts := append([][]byte{uintEl(idTimestamp, c.time)}, c.blocks...)
		if c.unknown {
			clusters = append(clusters, elUnknown(idCluster, parts...))
		} else {
			clusters = append(clusters, el(idCluster, parts...))
		}
	}
	// The SeekHead's size does not depend on the positions it holds.
	seekHead := func(pos map[uint32]uint64) []byte {
		var ids []uint32
		for id := range pos {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		var seeks [][]byte
		for _, id := range ids {
			seeks = append(seeks, el(idSeek, el(idSeekID, idBytes(id)), uint8El(idSeekPos, pos[id])))
		}
		return el(idSeekHead, seeks...)
	}
	cuesEl := func(clusterPos []uint64) []byte {
		var points [][]byte
		for _, c := range f.cues {
			points = append(points, el(idCuePoint, uintEl(idCueTime, c.time),
				el(idCuePos, uintEl(idCueTrack, c.track), uint8El(idCueCluster, clusterPos[c.cluster]))))
		}
		return el(idCues, points...)
	}
	layout := func(sh []byte, cues []byte) (body []byte, pos map[uint32]uint64, clusterPos []uint64) {
		pos = map[uint32]uint64{}
		add := func(id uint32, b []byte) {
			if id != 0 {
				pos[id] = uint64(len(body))
			}
			body = append(body, b...)
		}
		add(0, sh)
		add(idInfo, infoEl)
		add(idTracks, tracksEl)
		if f.tags != nil && !f.tagsAtEnd {
			add(idTags, f.tags)
		}
		if f.cues != nil && f.cuesFirst {
			add(idCues, cues)
		}
		for _, c := range clusters {
			clusterPos = append(clusterPos, uint64(len(body)))
			body = append(body, c...)
		}
		if f.cues != nil && !f.cuesFirst {
			add(idCues, cues)
		}
		if f.tags != nil && f.tagsAtEnd {
			add(idTags, f.tags)
		}
		return body, pos, clusterPos
	}
	// Twice: the second time with the positions the first found.
	ids := map[uint32]uint64{idInfo: 0, idTracks: 0}
	if f.tags != nil {
		ids[idTags] = 0
	}
	if f.cues != nil {
		ids[idCues] = 0
	}
	_, pos, cp := layout(seekHead(ids), cuesEl(make([]uint64, len(f.clusters))))
	body, _, _ := layout(seekHead(pos), cuesEl(cp))
	if f.unknownSeg {
		return cat(header, elUnknown(idSegment, body))
	}
	return cat(header, el(idSegment, body))
}

func videoTrack(num uint64, codec string, w, h uint64, extra ...[]byte) []byte {
	return el(idTrackEntry, append([][]byte{uintEl(idTrackNumber, num), uintEl(idTrackUID, 100+num),
		uintEl(idTrackType, 1), strEl(idCodecID, codec),
		el(idVideo, uintEl(idPixelW, w), uintEl(idPixelH, h))}, extra...)...)
}

func audioTrack(num uint64, codec string, rate float64, ch uint64, extra ...[]byte) []byte {
	return el(idTrackEntry, append([][]byte{uintEl(idTrackNumber, num), uintEl(idTrackUID, 100+num),
		uintEl(idTrackType, 2), strEl(idCodecID, codec),
		el(idAudio, floatEl(idSampleRate, rate), uintEl(idChannels, ch))}, extra...)...)
}

func opusHead(ch byte, preSkip uint16) []byte {
	b := cat([]byte("OpusHead"), []byte{1, ch}, binary.LittleEndian.AppendUint16(nil, preSkip),
		binary.LittleEndian.AppendUint32(nil, 48000), []byte{0, 0, 0})
	return b
}

func tags(global map[string]string, trackUID uint64, trackTags map[string]string) []byte {
	simple := func(m map[string]string) [][]byte {
		var keys []string
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var out [][]byte
		for _, k := range keys {
			out = append(out, el(idSimpleTag, strEl(idTagName, k), strEl(idTagString, m[k])))
		}
		return out
	}
	return el(idTags,
		el(idTag, append([][]byte{el(idTargets)}, simple(global)...)...),
		el(idTag, append([][]byte{el(idTargets, uintEl(idTagTrackUID, trackUID))}, simple(trackTags)...)...))
}
