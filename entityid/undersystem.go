package entityid

import (
	"strings"

	semtypes "github.com/c360studio/semengine/pkg/types"
)

// UnderSystem returns the IDs Build can have stored, under a system at least as
// long as id's own, for the symbol that has this id and title (its name as
// written). whole is the one when id's instance is the full text. cut is the
// one when id was itself shortened, and is empty when it cannot have been.
//
// At most one of them is stored, and a caller looks for whole first.
func UnderSystem(id, title, system string) (whole, cut string) {
	parts := strings.SplitN(id, ".", 6)
	if len(parts) != 6 {
		return "", ""
	}
	instance := parts[5]
	parts[2], parts[5] = system, ""
	prefix := strings.Join(parts, ".")
	if len(prefix)+len(instance) <= semtypes.MaxEntityIDBytes {
		return prefix + instance, ""
	}
	whole = prefix + boundInstance(len(prefix), instance)
	if EndsInHash(instance) && !endsInTitle(instance, title) {
		text, hash := instance[:max(len(instance)-9, 0)], instance[len(instance)-8:]
		cut = prefix + cutInstance(len(prefix), text, hash)
	}
	return whole, cut
}

// EndsInHash reports that an instance ends as a shortened one does: in a hash
// that is all of it or follows a hyphen. A whole instance ends so too when
// SanitizeSegment altered its name.
func EndsInHash(instance string) bool {
	at := len(instance) - 8
	return at >= 0 && strings.Trim(instance[at:], "0123456789abcdef") == "" && (at == 0 || instance[at-1] == '-')
}

// endsInTitle reports that the hash an instance ends in belongs to its sanitized
// title, so the instance is whole. A parser may add an ending to the title
// before sanitizing ("$" to "$-static"), which changes the hash; the ending is
// read off the instance, so no parser's endings are listed here.
func endsInTitle(instance, title string) bool {
	ends := func(name string) bool {
		segment := SanitizeSegment(name)
		return EndsInHash(segment) && strings.HasSuffix("-"+instance, "-"+segment)
	}
	if ends(title) {
		return true
	}
	text := instance[:max(len(instance)-9, 0)]
	for i := range len(text) {
		if text[i] == '-' && ends(title+text[i:]) {
			return true
		}
	}
	return false
}
