package text

// go-text's fontscan stays out of a program for the web, which has no system
// fonts (hasSystemFonts): its tables are made when the program starts, 5 ms
// before the first frame.

type runeSet struct{}

func (runeSet) Contains(rune) bool { return false }

func (s *systemFonts) loadIndex() {}
