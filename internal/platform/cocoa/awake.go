package cocoa

// awakeReason returns reason as the name of a power assertion, which has at most
// 128 characters (IOPMLib.h, which also says less than that). They are counted
// in UTF-16, as an NSString does.
func awakeReason(reason string) string {
	units := 0
	for i, r := range reason {
		units++
		if r > 0xffff {
			units++
		}
		if units > 127 {
			return reason[:i]
		}
	}
	return reason
}
