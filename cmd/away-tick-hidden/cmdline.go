package main

import "strings"

// joinCommandLine builds the Windows command line for argv: element 0
// is the program, the rest its arguments, each quoted as needed so
// CommandLineToArgvW parses the line back into the same argv.
func joinCommandLine(argv []string) string {
	var b strings.Builder
	for i, arg := range argv {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(quoteArg(arg))
	}
	return b.String()
}

// quoteArg quotes one argument: nothing to quote needs no quotes, an
// empty argument becomes "", and otherwise quotes protect the spaces
// while backslashes before a quote (or before the closing quote) are
// doubled, which is the CommandLineToArgvW rule.
func quoteArg(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\n\v\"") {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for _, r := range s {
		switch r {
		case '\\':
			backslashes++
		case '"':
			b.WriteString(strings.Repeat("\\", backslashes*2+1))
			b.WriteByte('"')
			backslashes = 0
		default:
			b.WriteString(strings.Repeat("\\", backslashes))
			backslashes = 0
			b.WriteRune(r)
		}
	}
	b.WriteString(strings.Repeat("\\", backslashes*2))
	b.WriteByte('"')
	return b.String()
}
