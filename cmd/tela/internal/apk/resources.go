package apk

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"unicode/utf16"
)

const (
	// iconID is the id of @mipmap/icon: package 0x7f, type 1, entry 0.
	iconID = 0x7f010000
	// iconPath is the icon's entry in the package.
	iconPath = "res/mipmap/icon.png"
	// iconSize is the side of a launcher icon on the densest screens
	// (48 dp at xxxhdpi); larger sources are scaled down to it.
	iconSize = 192
	// iconDensity is xxxhdpi, the density of those screens.
	iconDensity = 640
	// maxIconSide bounds the source that is decoded.
	maxIconSide = 8192
)

// launcherIcon checks the icon and returns the PNG of the package: the source
// itself, or scaled down to iconSize.
func launcherIcon(src []byte) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("apk: the icon is not a PNG (%v); give a square PNG", err)
	}
	if cfg.Width != cfg.Height {
		return nil, fmt.Errorf("apk: the icon is %dx%d; crop or pad it to a square", cfg.Width, cfg.Height)
	}
	if cfg.Width > maxIconSide {
		return nil, fmt.Errorf("apk: the icon is %dx%d; scale it to %dx%d or less (512x512 is plenty)", cfg.Width, cfg.Height, maxIconSide, maxIconSide)
	}
	img, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, errors.New("apk: the icon is a damaged PNG; export it again")
	}
	if cfg.Width <= iconSize {
		return src, nil
	}
	var out bytes.Buffer
	if err := png.Encode(&out, scaleDown(img, iconSize)); err != nil {
		return nil, fmt.Errorf("apk: the icon: %w", err)
	}
	return out.Bytes(), nil
}

// scaleDown averages the pixels of a square image that each pixel of the
// smaller one covers, with premultiplied alpha and in integers, so that every
// machine gives the same bytes.
func scaleDown(img image.Image, size int) *image.RGBA {
	side := img.Bounds().Dx()
	src := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(src, src.Bounds(), img, img.Bounds().Min, draw.Src)

	// In units of 1/size of a source pixel, destination pixel d covers
	// [d*side, (d+1)*side) and source pixel s [s*size, (s+1)*size).
	overlap := func(d, s int) uint64 {
		return uint64(min((d+1)*side, (s+1)*size) - max(d*side, s*size))
	}
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	total := uint64(side) * uint64(side)
	for y := range size {
		for x := range size {
			var sum [4]uint64
			for sy := y * side / size; sy*size < (y+1)*side; sy++ {
				for sx := x * side / size; sx*size < (x+1)*side; sx++ {
					w := overlap(x, sx) * overlap(y, sy)
					p := src.Pix[src.PixOffset(sx, sy):]
					for c := range sum {
						sum[c] += w * uint64(p[c])
					}
				}
			}
			p := dst.Pix[dst.PixOffset(x, y):]
			for c := range sum {
				p[c] = uint8((sum[c] + total/2) / total)
			}
		}
	}
	return dst
}

// resourceTable is the resources.arsc of the package id: empty, or with
// @mipmap/icon.
func resourceTable(id string, icon bool) []byte {
	var values pool
	if !icon {
		return chunk(chunkTable, words(nil, 0), values.chunk())
	}
	values.add(iconPath)
	var types, keys pool
	types.add("mipmap")
	keys.add("icon")

	// One type, with one entry that no configuration varies.
	spec := chunk(chunkTypeSpec, words([]byte{1, 0, 1, 0}, 1), words(nil, 0))

	// The configuration (ResTable_config) is its size and zeros for "any",
	// but for the density.
	const configSize = 64
	config := make([]byte, configSize)
	le.PutUint32(config, configSize)
	le.PutUint16(config[14:], iconDensity)
	// The header: type id, entry count, where the entries start and the
	// configuration.
	const typeHeader = 20 + configSize
	header := words([]byte{1, 0, 0, 0}, 1, typeHeader+4)
	header = append(header, config...)
	entry := words(nil, 0)            // offset of the only entry
	entry = append(entry, 8, 0, 0, 0) // size, flags
	entry = words(entry, 0)           // key "icon"
	entry = value(entry, typeString, 0)
	typ := chunk(chunkType, header, entry)

	// The package: id, name, and where the names of types and keys are.
	const packageHeader = 8 + 4 + 256 + 5*4
	name := make([]byte, 256)
	for i, c := range utf16.Encode([]rune(id)) {
		le.PutUint16(name[2*i:], c)
	}
	typePool, keyPool := types.chunk(), keys.chunk()
	pkgHeader := append(words(nil, iconID>>24), name...)
	pkgHeader = words(pkgHeader, packageHeader, 0, uint32(packageHeader+len(typePool)), 0, 0)
	pkg := chunk(chunkPackage, pkgHeader, bytes.Join([][]byte{typePool, keyPool, spec, typ}, nil))

	return chunk(chunkTable, words(nil, 1), append(values.chunk(), pkg...))
}
