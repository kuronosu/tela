package ipa

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/kuronosu/tela/internal/plist"
)

// The blobs of a signature, all big endian: Apple's xnu,
// osfmk/kern/cs_blobs.h.
const (
	magicRequirement     = 0xfade0c00
	magicRequirements    = 0xfade0c01
	magicCodeDirectory   = 0xfade0c02
	magicSignature       = 0xfade0cc0
	magicEntitlements    = 0xfade7171
	magicDEREntitlements = 0xfade7172
	magicCMS             = 0xfade0b01

	slotCodeDirectory   = 0
	slotInfo            = 1
	slotRequirements    = 2
	slotResources       = 3
	slotEntitlements    = 5
	slotDEREntitlements = 7
	slotCMS             = 0x10000

	directoryVersion = 0x20400 // the first with the executable segment
	directoryHeader  = 88
	hashSHA256       = 2

	// codesign hashes arm64 code by these pages, except for the Apple TV:
	// a quarter of the hashes to keep in memory that 4 KiB pages need.
	pageShift = 14

	// What the kernel lets the executable segment do.
	execMainBinary    = 1
	execAllowUnsigned = 0x10
	execJIT           = 0x40
)

// Sign signs the app folder in place, for its phone to accept it: it adds the
// profile and the list of the files, and replaces the signature of the
// executable. now is the signing time, and what has expired is told by it.
func Sign(appDir string, id *Identity, now time.Time) error {
	info, bundleID, executable, err := readInfo(appDir)
	if err != nil {
		return err
	}
	if err := id.Profile.check(bundleID, now); err != nil {
		return err
	}
	if c := id.Cert; now.After(c.NotAfter) {
		return fmt.Errorf("ipa: the certificate %q expired on %s; make a new one, and a provisioning profile with it, in Xcode or Apple's developer site", c.Subject.CommonName, day(c.NotAfter))
	} else if now.Before(c.NotBefore) {
		return fmt.Errorf("ipa: the certificate %q is not valid until %s; check the clock of this computer", c.Subject.CommonName, day(c.NotBefore))
	}
	path := filepath.Join(appDir, executable)
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("ipa: the executable: %w", err)
	}
	m, err := parseMachO(data)
	if err != nil {
		return fmt.Errorf("ipa: the executable %s %w", path, err)
	}
	entitlements, err := id.Profile.entitlements(bundleID)
	if err != nil {
		return err
	}

	// The list of files has the profile in it.
	if err := writeBytes(filepath.Join(appDir, profileName), 0o644, id.Profile.Raw); err != nil {
		return err
	}
	resources, err := codeResources(appDir, executable)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(appDir, signatureDir), 0o755); err != nil {
		return fmt.Errorf("ipa: %w", err)
	}
	if err := writeBytes(filepath.Join(appDir, filepath.FromSlash(resourcesName)), 0o644, resources); err != nil {
		return err
	}
	signed, err := signMachO(m, id, bundleID, entitlements, info, resources, now)
	if err != nil {
		return err
	}
	return writeBytes(path, 0o755, signed)
}

// blob is the form of every part of a signature: its magic, its whole length
// and its contents.
func blob(magic uint32, data []byte) []byte {
	b := be.AppendUint32(make([]byte, 0, 8+len(data)), magic)
	b = be.AppendUint32(b, uint32(8+len(data)))
	return append(b, data...)
}

type slot struct {
	id   uint32
	data []byte
}

// superBlob is a blob of blobs, each with the slot it is for.
func superBlob(magic uint32, slots ...slot) []byte {
	index := be.AppendUint32(nil, uint32(len(slots)))
	var data []byte
	for _, s := range slots {
		index = be.AppendUint32(index, s.id)
		index = be.AppendUint32(index, uint32(12+8*len(slots)+len(data)))
		data = append(data, s.data...)
	}
	return blob(magic, append(index, data...))
}

// signMachO returns the executable with its signature. info and resources are
// the files that the signature covers besides it.
func signMachO(m *macho, id *Identity, bundleID string, entitlements plist.Dict, info, resources []byte, now time.Time) ([]byte, error) {
	xml, err := plist.Marshal(entitlements)
	if err != nil {
		return nil, fmt.Errorf("ipa: the entitlements: %w", err)
	}
	der, err := derEntitlements(entitlements)
	if err != nil {
		return nil, err
	}
	d := directory{
		id: bundleID, team: id.Profile.TeamID,
		text: m.text, flags: execMainBinary,
	}
	// A debugger writes its breakpoints in the code.
	if on, _ := entitlements["get-task-allow"].(bool); on {
		d.flags |= execAllowUnsigned
	}
	if on, _ := entitlements["dynamic-codesigning"].(bool); on {
		d.flags |= execJIT
	}
	slots := []slot{
		{slotRequirements, requirements(bundleID, id.Cert.Subject.CommonName)},
		{slotEntitlements, blob(magicEntitlements, xml)},
		{slotDEREntitlements, blob(magicDEREntitlements, der)},
	}
	for _, s := range append(slots, slot{slotInfo, info}, slot{slotResources, resources}) {
		d.special[s.id-1] = sha256.Sum256(s.data)
	}

	// The code that is signed says how long the signature is, so the room
	// for it is taken before: what is over stays zero, as codesign does.
	size := 12 + 8*(len(slots)+2) + d.size(m.codeLimit())
	for _, s := range slots {
		size += len(s.data)
	}
	for _, c := range id.chain {
		size += len(c.Raw)
	}
	size = align(size+4096, 16)
	code, err := m.prepare(size)
	if err != nil {
		return nil, fmt.Errorf("ipa: the executable %w", err)
	}

	cd := d.build(code)
	cms, err := cmsSignature(id, cd, now)
	if err != nil {
		return nil, err
	}
	all := append([]slot{{slotCodeDirectory, cd}}, slots...)
	signature := superBlob(magicSignature, append(all, slot{slotCMS, blob(magicCMS, cms)})...)
	if len(signature) > size {
		return nil, errors.New("ipa: the signature does not fit in the executable; this is a bug in Tela")
	}
	return append(append(code, signature...), make([]byte, size-len(signature))...), nil
}

// directory is a CodeDirectory: what the signature says of the code, with
// the hashes of its pages and of the other parts of the app.
type directory struct {
	id, team string
	text     segment
	flags    uint64
	special  [slotDEREntitlements][sha256.Size]byte // by slot, from 1
}

func pages(n int) int { return align(n, 1<<pageShift) >> pageShift }

func (d *directory) hashOffset() int {
	return directoryHeader + len(d.id) + 1 + len(d.team) + 1 + len(d.special)*sha256.Size
}

func (d *directory) size(codeLimit int) int {
	return d.hashOffset() + pages(codeLimit)*sha256.Size
}

func (d *directory) build(code []byte) []byte {
	size := d.size(len(code))
	b := make([]byte, 0, size)
	for _, v := range []int{
		magicCodeDirectory, size, directoryVersion, 0, // flags: none
		d.hashOffset(), directoryHeader, len(d.special), pages(len(code)), len(code),
	} {
		b = be.AppendUint32(b, uint32(v))
	}
	b = append(b, sha256.Size, hashSHA256, 0, pageShift)
	b = append(b, make([]byte, 8)...) // spare, scatter
	b = be.AppendUint32(b, uint32(directoryHeader+len(d.id)+1))
	b = append(b, make([]byte, 12)...) // spare, the limit as 64 bits
	b = be.AppendUint64(b, d.text.off)
	b = be.AppendUint64(b, d.text.size)
	b = be.AppendUint64(b, d.flags)
	b = append(append(b, d.id...), 0)
	b = append(append(b, d.team...), 0)
	// The special slots go backwards, before that of the first page.
	for i := len(d.special) - 1; i >= 0; i-- {
		b = append(b, d.special[i][:]...)
	}
	for len(code) > 0 {
		n := min(len(code), 1<<pageShift)
		hash := sha256.Sum256(code[:n])
		b = append(b, hash[:]...)
		code = code[n:]
	}
	return b
}

// requirements says who a new version of the app has to be signed by, in the
// words that codesign uses for a developer's certificate:
//
//	identifier "<id>" and anchor apple generic and
//	certificate leaf[subject.CN] = "<name>" and
//	certificate 1[field.1.2.840.113635.100.6.2.1] exists
func requirements(bundleID, commonName string) []byte {
	const (
		form = 1 // an expression

		opIdent         = 2
		opAnd           = 6
		opCertField     = 11
		opCertGeneric   = 14
		opAppleGeneric  = 15
		matchExists     = 0
		matchEqual      = 1
		typeDesignated  = 3
		leaf, issuer    = 0, 1
		developerIssuer = "\x2a\x86\x48\x86\xf7\x63\x64\x06\x02\x01"
	)
	var b []byte
	num := func(v ...uint32) {
		for _, v := range v {
			b = be.AppendUint32(b, v)
		}
	}
	text := func(s string) {
		num(uint32(len(s)))
		b = append(b, s...)
		b = append(b, make([]byte, align(len(s), 4)-len(s))...)
	}
	num(form, opAnd, opIdent)
	text(bundleID)
	num(opAnd, opAppleGeneric, opAnd, opCertField, leaf)
	text("subject.CN")
	num(matchEqual)
	text(commonName)
	num(opCertGeneric, issuer)
	text(developerIssuer)
	num(matchExists)
	return superBlob(magicRequirements, slot{typeDesignated, blob(magicRequirement, b)})
}
