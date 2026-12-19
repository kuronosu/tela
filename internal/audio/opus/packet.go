package opus

// duration returns how many frames a packet gives, and 0 for one that is
// not valid (RFC 6716, 3.1 and 3.2). For a packet of several streams it is
// the first one's, which all have.
func duration(packet []byte) int {
	if len(packet) == 0 {
		return 0
	}
	toc := packet[0]
	size := 0
	switch config := toc >> 3; {
	case config < 12: // SILK: 10, 20, 40 and 60 ms
		size = [4]int{480, 960, 1920, 2880}[config&3]
	case config < 16: // both: 10 and 20 ms
		size = 480 << (config & 1)
	default: // CELT: 2.5, 5, 10 and 20 ms
		size = 120 << (config & 3)
	}
	count := 1
	switch toc & 3 {
	case 1, 2:
		count = 2
	case 3:
		if len(packet) < 2 {
			return 0
		}
		count = int(packet[1] & 63)
	}
	if size*count > maxFrames {
		return 0
	}
	return size * count
}

// undelimit takes the first packet of b, in the framing that says where it
// ends (RFC 6716, appendix B), and returns it in the ordinary one with what
// follows it. They differ in the length of the last frame, or of all of them
// if they are equal, which is written after the other lengths: the packet
// is the same without it, so the bytes before are moved over it. It returns
// nil for both if b is not valid.
func undelimit(b []byte) (packet, rest []byte) {
	at := 1              // where the length is
	size := 0            // of the frames before the last, and of the padding
	times := 1           // how many frames the length is of
	ok := true           // nothing was read past the end
	read := func() int { // a length, at at
		n, k := 0, 1
		switch {
		case at < len(b) && b[at] < 252:
			n = int(b[at])
		case at+1 < len(b):
			n, k = int(b[at])+4*int(b[at+1]), 2
		default:
			ok = false
		}
		at += k
		return n
	}
	if len(b) == 0 {
		return nil, nil
	}
	switch b[0] & 3 {
	case 1:
		times = 2
	case 2:
		size = read()
	case 3:
		if len(b) < 2 {
			return nil, nil
		}
		count := int(b[1] & 63)
		at = 2
		for more := b[1]&0x40 != 0; more; at++ { // padding
			if at >= len(b) {
				return nil, nil
			}
			if more = b[at] == 255; more {
				size += 254
			} else {
				size += int(b[at])
			}
		}
		if b[1]&0x80 == 0 {
			times = count
			break
		}
		for range count - 1 {
			size += read()
		}
	}
	head := at
	size += read() * times
	if !ok || size > len(b)-at {
		return nil, nil
	}
	start := at - head
	copy(b[start:at], b[:head])
	return b[start : at+size], b[at+size:]
}
