package text

// What the tests of the lists of system fonts, which do not run in a
// browser, need to compile.

func (runeSet) Add(rune) {}

func (runeSet) Len() int { return 0 }
