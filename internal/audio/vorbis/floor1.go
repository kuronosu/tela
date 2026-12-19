// Copyright (c) 2016 Johann Freymuth
// SPDX-License-Identifier: MIT
//
// Ported from github.com/jfreymuth/vorbis, see THIRD_PARTY.md.

package vorbis

import "slices"

// maxPosts is the most points a floor of type 1 has (Vorbis I, 7.2.2).
const maxPosts = 65

// floor1 is a floor of line segments (Vorbis I, 7).
type floor1 struct {
	partitionClassList []uint8
	classes            []floor1Class
	multiplier         int
	xList              []int
	sort               []uint8 // the indices of xList by its values
	low, high          []uint8 // for every point, its neighbors among the ones before
}

type floor1Class struct {
	dimension     int
	subclass      uint
	masterbook    uint8
	subclassBooks []uint8 // 255: none
}

func (f *floor1) readFrom(r *bitReader, d *stream) error {
	f.partitionClassList = make([]uint8, r.read(5))
	classes := 0
	for i := range f.partitionClassList {
		f.partitionClassList[i] = uint8(r.read(4))
		classes = max(classes, int(f.partitionClassList[i])+1)
	}

	f.classes = make([]floor1Class, classes)
	for i := range f.classes {
		class := &f.classes[i]
		class.dimension = r.int(3) + 1
		class.subclass = uint(r.read(2))
		if class.subclass != 0 {
			class.masterbook = uint8(r.read(8))
			if int(class.masterbook) >= len(d.codebooks) {
				return errSetup
			}
		}
		class.subclassBooks = make([]uint8, 1<<class.subclass)
		for i := range class.subclassBooks {
			book := uint8(r.read(8)) - 1
			if book != 255 && int(book) >= len(d.codebooks) {
				return errSetup
			}
			class.subclassBooks[i] = book
		}
	}

	f.multiplier = r.int(2) + 1
	rangebits := uint(r.read(4))
	f.xList = append(f.xList, 0, 1<<rangebits)
	for _, class := range f.partitionClassList {
		for range f.classes[class].dimension {
			f.xList = append(f.xList, r.int(rangebits))
		}
	}
	if len(f.xList) > maxPosts || r.eof {
		return errSetup
	}

	f.sort = make([]uint8, len(f.xList))
	for i := range f.sort {
		f.sort[i] = uint8(i)
	}
	slices.SortFunc(f.sort, func(a, b uint8) int { return f.xList[a] - f.xList[b] })
	for i := 1; i < len(f.sort); i++ {
		if f.xList[f.sort[i]] == f.xList[f.sort[i-1]] {
			return errSetup // no line goes between them
		}
	}
	f.low = make([]uint8, len(f.xList))
	f.high = make([]uint8, len(f.xList))
	for i := 2; i < len(f.xList); i++ {
		low, high := 0, 1
		for j := 2; j < i; j++ {
			switch x := f.xList[j]; {
			case x < f.xList[i] && x > f.xList[low]:
				low = j
			case x > f.xList[i] && x < f.xList[high]:
				high = j
			}
		}
		f.low[i], f.high[i] = uint8(low), uint8(high)
	}
	return nil
}

// floor1Range is the number of values of a point for every multiplier.
var floor1Range = [4]int{256, 128, 86, 64}

func (f *floor1) decode(r *bitReader, books []codebook, data *floorData) bool {
	if !r.bool() {
		return false
	}
	bits := ilog(floor1Range[f.multiplier-1] - 1)
	data.y[0], data.y[1] = r.int(bits), r.int(bits)
	i := 2
	for _, classIndex := range f.partitionClassList {
		class := &f.classes[classIndex]
		subclass := 0
		if class.subclass > 0 {
			subclass = books[class.masterbook].scalar(r)
		}
		for range class.dimension {
			book := class.subclassBooks[subclass&(1<<class.subclass-1)]
			subclass >>= class.subclass
			data.y[i] = 0
			if book != 255 {
				data.y[i] = books[book].scalar(r)
			}
			i++
		}
	}
	return !r.eof
}

func (f *floor1) apply(out []float32, _ int, data *floorData) {
	limit := floor1Range[f.multiplier-1]
	var used [maxPosts]bool
	used[0], used[1] = true, true
	y := data.y[:len(f.xList)]
	for i := 2; i < len(y); i++ {
		low, high := f.low[i], f.high[i]
		predicted := renderPoint(f.xList[low], y[low], f.xList[high], y[high], f.xList[i])
		val := y[i]
		if val == 0 {
			y[i] = predicted
			continue
		}
		used[low], used[high], used[i] = true, true, true
		highRoom, lowRoom := limit-predicted, predicted
		switch {
		case val >= 2*min(highRoom, lowRoom):
			if highRoom > lowRoom {
				y[i] = val - lowRoom + predicted
			} else {
				y[i] = predicted - val + highRoom - 1
			}
		case val%2 == 1:
			y[i] = predicted - (val+1)/2
		default:
			y[i] = predicted + val/2
		}
		// Only a stream that is not valid leaves the range.
		y[i] = min(max(y[i], 0), limit-1)
	}

	lx, ly := 0, min(y[0]*f.multiplier, 255)
	for _, i := range f.sort[1:] {
		if used[i] {
			hx, hy := f.xList[i], min(y[i]*f.multiplier, 255)
			renderLine(lx, ly, hx, hy, out)
			lx, ly = hx, hy
		}
	}
	for i := lx; i < len(out); i++ {
		out[i] *= inverseDBTable[ly]
	}
}

// renderPoint returns the value at x of the line from (x0, y0) to (x1, y1)
// (Vorbis I, 9.2.6).
func renderPoint(x0, y0, x1, y1, x int) int {
	return y0 + (y1-y0)*(x-x0)/(x1-x0)
}

// renderLine multiplies out by the line from (x0, y0) to (x1, y1), without
// its end (Vorbis I, 9.2.7). It may go past the end of out.
func renderLine(x0, y0, x1, y1 int, out []float32) {
	if x0 >= len(out) {
		return
	}
	dy, adx := y1-y0, x1-x0
	base := dy / adx
	step, rest := 1, dy-base*adx
	if dy < 0 {
		step, rest = -1, -rest
	}
	y, err := y0, 0
	out = out[x0:min(x1, len(out))]
	for i := range out {
		out[i] *= inverseDBTable[uint8(y)]
		y += base
		if err += rest; err >= adx {
			err -= adx
			y += step
		}
	}
}
