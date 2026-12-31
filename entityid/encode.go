package entityid

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	semtypes "github.com/c360studio/semengine/pkg/types"
)

// ErrInstanceTooLong reports a name whose ID cannot fit the entity-ID byte
// limit even in its hashed form. The producer refuses the item.
var ErrInstanceTooLong = errors.New("entity ID exceeds the byte limit even in hashed form")

// digestPrefix marks the hashed form BuildEncoded falls back to past the size
// limit. No EncodeInstance output starts with it: every non-empty output that
// starts with '0' starts with "0_".
const digestPrefix = "0h"

// EncodeInstance encodes raw as an instance segment, reversibly, so distinct
// names never share an instance (entity-identity-safety, "Name-derived
// instance segments use a reversible encoding"). Bytes in [A-Za-z0-9-] pass
// through; every other byte, the escape marker '_' included, becomes '_' and
// two lowercase hex digits. A segment must start with an alphanumeric, so when
// the first byte is not one, or is '0', it is escaped too and the output gets
// a leading '0'. That leaves every output starting with '0' as either "0"
// (the empty input) or "0_...", so a decoder knows to strip it.
func EncodeInstance(raw string) string {
	if raw == "" {
		return "0"
	}
	var b strings.Builder
	b.Grow(len(raw) + 8)
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		lead := i == 0 && (c == '0' || !isASCIIAlnum(rune(c)))
		if lead {
			b.WriteByte('0')
		}
		if lead || !(isASCIIAlnum(rune(c)) || c == '-') {
			b.WriteByte('_')
			b.WriteString(hex.EncodeToString([]byte{c}))
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// PassageName is the name a document passage's ID encodes: its document's path
// and its ordinal. handler/doc mints the ID from it, and the MCP gateway
// rebuilds the ID from a short one.
func PassageName(filePath string, ordinal int) string {
	return fmt.Sprintf("%s#%04d", filePath, ordinal)
}

// BuildEncoded builds a 6-part ID whose instance is EncodeInstance(raw). When
// that ID exceeds the byte limit, the instance becomes digestPrefix plus the
// full SHA-256 of raw; if even that does not fit, it returns
// ErrInstanceTooLong and the caller publishes and stores nothing for raw.
// Unlike Build it never truncates, so two names cannot fold onto one ID.
func BuildEncoded(org, platform, system, domain, entityType, raw string) (string, error) {
	prefix := fmt.Sprintf("%s.%s.%s.%s.%s.", org, platform, system, domain, entityType)
	if id := prefix + EncodeInstance(raw); len(id) <= semtypes.MaxEntityIDBytes {
		return id, nil
	}
	sum := sha256.Sum256([]byte(raw))
	id := prefix + digestPrefix + hex.EncodeToString(sum[:])
	if len(id) > semtypes.MaxEntityIDBytes {
		return "", fmt.Errorf("%w: %d bytes for %q", ErrInstanceTooLong, len(id), raw)
	}
	return id, nil
}

// BuildEncoded is the package-level BuildEncoded under this authority.
func (a Authority) BuildEncoded(system, domain, entityType, raw string) (string, error) {
	return BuildEncoded(a.Org, a.Platform, system, domain, entityType, raw)
}
