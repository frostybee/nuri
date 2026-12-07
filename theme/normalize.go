package theme

import "strings"

func normalize(t *Theme) {
	if t.DefaultForeground == "" {
		t.DefaultForeground = t.Colors["editor.foreground"]
	}
	if t.DefaultBackground == "" {
		t.DefaultBackground = t.Colors["editor.background"]
	}
	// Shiki's fallback editor colors, chosen by the theme type.
	light := t.Type == "light"
	if !isValidColor(t.DefaultForeground) {
		t.DefaultForeground = "#bbbbbb"
		if light {
			t.DefaultForeground = "#333333"
		}
	}
	if !isValidColor(t.DefaultBackground) {
		t.DefaultBackground = "#1e1e1e"
		if light {
			t.DefaultBackground = "#fffffe"
		}
	}
}

func isValidColor(c string) bool {
	c = strings.TrimSpace(c)
	if !strings.HasPrefix(c, "#") {
		return false
	}
	hex := c[1:]
	switch len(hex) {
	case 3, 4, 6, 8:
	default:
		return false
	}
	for _, r := range hex {
		if !isHexDigit(r) {
			return false
		}
	}
	return true
}

func isHexDigit(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
}
