package grammar

import "strings"

const zAnchorReplacement = `$(?!\n)(?<!\n)`

// rewriteZAnchor rewrites \z to $(?!\n)(?<!\n), as vscode-textmate does before it
// compiles a pattern. The Oniguruma \z is the absolute end of the string, which never
// fires on a line that carries its trailing newline. An escaped backslash followed by
// z is left untouched.
func rewriteZAnchor(pattern string) string {
	if !strings.Contains(pattern, `\z`) {
		return pattern
	}
	var out strings.Builder
	out.Grow(len(pattern) + len(zAnchorReplacement))
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		if c != '\\' || i+1 == len(pattern) {
			out.WriteByte(c)
			continue
		}
		i++
		if pattern[i] == 'z' {
			out.WriteString(zAnchorReplacement)
			continue
		}
		out.WriteByte('\\')
		out.WriteByte(pattern[i])
	}
	return out.String()
}
