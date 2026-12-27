package ipa

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// The parts of a Mach-O that a signature changes or states
// (<mach-o/loader.h>). iPhones are little endian; the signature is not.
const (
	machoMagic   = 0xfeedfacf
	cpuARM64     = 0x0100000c
	typeExecute  = 2
	cmdSegment64 = 0x19
	cmdSignature = 0x1d // LC_CODE_SIGNATURE

	machoHeader      = 32
	segment64Size    = 72
	section64Size    = 80
	signatureCmdSize = 16

	// The size of a page on every iPhone and iPad with iOS 15.
	machoPage = 16384
)

var le, be = binary.LittleEndian, binary.BigEndian

type segment struct {
	cmd                     int // offset of its load command
	addr, vmsize, off, size uint64
}

func (s *segment) end() uint64 { return s.off + s.size }

// macho is an arm64 executable cut where its signature goes.
type macho struct {
	data      []byte // the file
	text      segment
	linkedit  segment
	signature int // offset of LC_CODE_SIGNATURE, 0 when there is none
	codeEnd   int // the end of what is signed, before padding
	cmdsEnd   int // the end of the load commands
	room      int // the bytes free after them
}

// parseMachO finds the parts of an executable. Its errors read after the
// name of the file.
func parseMachO(data []byte) (*macho, error) {
	const rebuild = "; it has to be a 64-bit arm64 Mach-O, as Go builds for GOOS=ios GOARCH=arm64"
	if len(data) < machoHeader {
		return nil, errors.New("is not a Mach-O" + rebuild)
	}
	switch m := be.Uint32(data); m {
	case 0xcafebabe, 0xcafebabf:
		return nil, errors.New("is a universal (fat) Mach-O; keep only its arm64 part, with: lipo -thin arm64")
	}
	switch m := le.Uint32(data); {
	case m == 0xfeedface:
		return nil, errors.New("is a 32-bit Mach-O" + rebuild)
	case m != machoMagic:
		return nil, errors.New("is not a Mach-O" + rebuild)
	case le.Uint32(data[4:]) != cpuARM64:
		return nil, errors.New("is a Mach-O for another processor" + rebuild)
	case le.Uint32(data[12:]) != typeExecute:
		return nil, errors.New("is a Mach-O library or object, not an executable")
	case uint64(len(data)) > math.MaxUint32-1<<24:
		return nil, errors.New("is too large to be signed: it is close to 4 GiB")
	}
	broken := func(what string) (*macho, error) {
		return nil, fmt.Errorf("is a damaged Mach-O: %s", what)
	}
	m := &macho{data: data}
	count, size := int(le.Uint32(data[16:])), uint64(le.Uint32(data[20:]))
	if machoHeader+size > uint64(len(data)) {
		return broken("its load commands pass the end of the file")
	}
	m.cmdsEnd = machoHeader + int(size)
	first := uint64(len(data)) // the first byte used after the commands
	var sigOff, sigSize, lastOff, lastAddr uint64
	at := machoHeader
	for range count {
		if at+8 > m.cmdsEnd {
			return broken("its load commands are cut")
		}
		cmd, n := le.Uint32(data[at:]), int(le.Uint32(data[at+4:]))
		if n < 8 || n > m.cmdsEnd-at {
			return broken("a load command has a wrong size")
		}
		c := data[at : at+n]
		switch cmd {
		case cmdSignature:
			if n != signatureCmdSize || m.signature != 0 {
				return broken("its LC_CODE_SIGNATURE is wrong")
			}
			m.signature = at
			sigOff, sigSize = uint64(le.Uint32(c[8:])), uint64(le.Uint32(c[12:]))
		case cmdSegment64:
			if n < segment64Size {
				return broken("a segment has a wrong size")
			}
			s := segment{cmd: at, addr: le.Uint64(c[24:]), vmsize: le.Uint64(c[32:]), off: le.Uint64(c[40:]), size: le.Uint64(c[48:])}
			if s.off > uint64(len(data)) || s.size > uint64(len(data))-s.off {
				return broken("a segment passes the end of the file")
			}
			switch name := string(bytes.TrimRight(c[8:24], "\x00")); name {
			case "__TEXT":
				m.text = s
			case "__LINKEDIT":
				m.linkedit = s
			default:
				lastOff, lastAddr = max(lastOff, s.end()), max(lastAddr, s.addr)
			}
			sections := int(le.Uint32(c[64:]))
			if sections > (n-segment64Size)/section64Size {
				return broken("a segment has a wrong number of sections")
			}
			for i := range sections {
				// The offset of a section without contents is 0.
				if off := uint64(le.Uint32(c[segment64Size+i*section64Size+48:])); off != 0 {
					first = min(first, off)
				}
			}
			if s.off != 0 && s.size != 0 {
				first = min(first, s.off)
			}
		}
		at += n
	}
	if m.text.cmd == 0 || m.linkedit.cmd == 0 {
		return broken("it has no __TEXT or no __LINKEDIT")
	}
	l := &m.linkedit
	if l.end() != uint64(len(data)) || l.off < lastOff || l.off < m.text.end() || l.addr < lastAddr || l.addr < m.text.addr {
		return broken("its __LINKEDIT is not at the end")
	}
	m.codeEnd = len(data)
	if m.signature != 0 {
		if sigOff < l.off || sigOff+sigSize > uint64(len(data)) || uint64(len(data))-(sigOff+sigSize) >= 16 {
			return broken("its signature is not at the end")
		}
		m.codeEnd = int(sigOff)
	}
	if first > uint64(m.cmdsEnd) {
		m.room = int(first) - m.cmdsEnd
	}
	return m, nil
}

func align(n, to int) int { return (n + to - 1) / to * to }

// codeLimit is where the signature starts: the bytes before it are signed.
func (m *macho) codeLimit() int { return align(m.codeEnd, 16) }

// prepare returns the bytes that are signed, with the load commands of a
// signature of size bytes after them.
func (m *macho) prepare(size int) ([]byte, error) {
	limit := m.codeLimit()
	out := make([]byte, limit, limit+size)
	copy(out, m.data[:m.codeEnd])
	at := m.signature
	if at == 0 {
		at = m.cmdsEnd
		if m.room < signatureCmdSize || len(bytes.Trim(out[at:at+signatureCmdSize], "\x00")) != 0 {
			return nil, errors.New("has no room for a signature after its load commands; link it with ld64.lld -adhoc_codesign")
		}
		le.PutUint32(out[16:], le.Uint32(out[16:])+1)
		le.PutUint32(out[20:], le.Uint32(out[20:])+signatureCmdSize)
	}
	le.PutUint32(out[at:], cmdSignature)
	le.PutUint32(out[at+4:], signatureCmdSize)
	le.PutUint32(out[at+8:], uint32(limit))
	le.PutUint32(out[at+12:], uint32(size))

	l := m.linkedit
	filesize := uint64(limit+size) - l.off
	le.PutUint64(out[l.cmd+48:], filesize)
	le.PutUint64(out[l.cmd+32:], (filesize+machoPage-1)/machoPage*machoPage)
	return out, nil
}
