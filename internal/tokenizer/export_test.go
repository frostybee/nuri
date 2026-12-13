package tokenizer

// SetInjectionCaches turns the injection caches on or off and returns the previous
// setting. Off selects the direct one by one algorithm.
func SetInjectionCaches(on bool) bool {
	previous := !disableInjectionCaches
	disableInjectionCaches = !on
	return previous
}
