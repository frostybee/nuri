package oniguruma

// SetPatternCache turns the scanner's per-pattern result cache on or off and
// returns the previous setting.
func SetPatternCache(on bool) bool {
	previous := !disablePatternCache
	disablePatternCache = !on
	return previous
}
