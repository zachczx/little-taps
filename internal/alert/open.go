package alert

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// openScheme is the link a toast opens to bring up the desktop app.
const openScheme = "little-taps:"

const openURL = openScheme + "open"

// IsOpenLink reports whether arg is the link Windows passes to the desktop app
// when a toast is clicked.
func IsOpenLink(arg string) bool {
	return strings.HasPrefix(strings.ToLower(arg), openScheme)
}

// maxTitle is about what a toast shows of its title in two lines.
const maxTitle = 90

// splitMessage breaks a message after its first clause, so "Attendance
// stopped: no device" gets a title and a line under it. A message without a
// short first clause has the app's name as its title.
func splitMessage(message string) (title, detail string) {
	message = strings.TrimSpace(message)
	end, next := len(message), len(message)
	for _, stop := range []string{": ", ". ", "? ", "\n"} {
		if i := strings.Index(message, stop); i > 0 && i < end {
			end, next = i, i+len(stop)
			if stop == "? " {
				end++
			}
		}
	}
	if end > maxTitle {
		return "Little Taps", message
	}
	detail = strings.TrimSpace(message[next:])
	if detail != "" {
		first, size := utf8.DecodeRuneInString(detail)
		detail = string(unicode.ToUpper(first)) + detail[size:]
	}
	return strings.TrimSuffix(message[:end], "."), detail
}
