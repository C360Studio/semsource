package entityid

import (
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	semtypes "github.com/c360studio/semengine/pkg/types"
)

// decodeInstance is the test-owned inverse, written from the encoding rules
// in the requirement, not from EncodeInstance: "0" is empty, a leading "0_"
// drops its '0', and each "_xx" is one byte.
func decodeInstance(t *testing.T, s string) string {
	t.Helper()
	if s == "0" {
		return ""
	}
	if strings.HasPrefix(s, "0") {
		if !strings.HasPrefix(s, "0_") {
			t.Fatalf("output %q starts with 0 but not 0_", s)
		}
		s = s[1:]
	}
	var out []byte
	for i := 0; i < len(s); i++ {
		if s[i] != '_' {
			out = append(out, s[i])
			continue
		}
		b, err := hex.DecodeString(s[i+1 : i+3])
		if err != nil {
			t.Fatalf("bad escape in %q: %v", s, err)
		}
		out = append(out, b[0])
		i += 2
	}
	return string(out)
}

// spec: entity-identity-safety / Name-derived instance segments use a reversible encoding
func TestEncodeInstance(t *testing.T) {
	cases := map[string]string{
		"main":               "main",
		"feature/x":          "feature_2fx",
		"feature-x-217d2bf5": "feature-x-217d2bf5",
		"feature_2fx":        "feature_5f2fx",
		"docs/a.md":          "docs_2fa_2emd",
		".github/a.md":       "0_2egithub_2fa_2emd",
		"0-intro.md":         "0_30-intro_2emd",
		"-x":                 "0_2dx",
		"_x":                 "0_5fx",
		"":                   "0",
		"a b":                "a_20b",
		"é":                  "0_c3_a9",
	}
	for raw, want := range cases {
		got := EncodeInstance(raw)
		if got != want {
			t.Errorf("EncodeInstance(%q) = %q, want %q", raw, got, want)
		}
		if back := decodeInstance(t, got); back != raw {
			t.Errorf("decode(%q) = %q, want %q", got, back, raw)
		}
		if err := semtypes.ValidateEntityID("o.p.s.d.t." + got); err != nil {
			t.Errorf("EncodeInstance(%q) = %q is not a valid segment: %v", raw, got, err)
		}
	}
}

// spec: entity-identity-safety / Name-derived instance segments use a reversible encoding
func TestEncodeInstanceDistinguishesFoldingNames(t *testing.T) {
	// Every pair here folded onto one instance under the retired lossy
	// instance sanitizer or SanitizeSegment (#455, and the PR #492 judge ruling's literal pair).
	groups := [][]string{
		{"docs/a-b.md", "docs/a/b.md", "docs/a.b.md", "docs/a b.md"},
		{"2024.01/r.md", "2024-01/r.md"},
		{"a.b@x.com", "a-b@x.com"},
		{"feature/x", "feature-x", "feature-x-217d2bf5"},
	}
	for _, g := range groups {
		seen := map[string]string{}
		for _, raw := range g {
			enc := EncodeInstance(raw)
			if prev, ok := seen[enc]; ok {
				t.Errorf("%q and %q both encode to %q", prev, raw, enc)
			}
			seen[enc] = raw
		}
	}
}

// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestBuildEncodedSizeBoundary(t *testing.T) {
	const org, platform, system, domain, typ = "acme", "plat", "sys", "web", "doc"
	prefixLen := len(org + "." + platform + "." + system + "." + domain + "." + typ + ".")

	// Exactly at the limit: the encoded form is kept.
	exact := strings.Repeat("a", semtypes.MaxEntityIDBytes-prefixLen)
	id, err := BuildEncoded(org, platform, system, domain, typ, exact)
	if err != nil || len(id) != semtypes.MaxEntityIDBytes || !strings.HasSuffix(id, "."+exact) {
		t.Fatalf("at the limit: id %q (len %d), err %v; want the encoded instance", id, len(id), err)
	}

	// One byte over: the hashed form, which no encoded instance can produce.
	over := exact + "a"
	id, err = BuildEncoded(org, platform, system, domain, typ, over)
	if err != nil {
		t.Fatalf("one over the limit: %v", err)
	}
	if !strings.HasPrefix(id[prefixLen:], "0h") || len(id[prefixLen:]) != 66 {
		t.Fatalf("one over the limit: instance %q, want 0h + 64 hex", id[prefixLen:])
	}

	// Two long paths sharing their first 300 bytes stay distinct.
	shared := strings.Repeat("d/", 150)
	a, errA := BuildEncoded(org, platform, system, domain, typ, shared+"a.md")
	b, errB := BuildEncoded(org, platform, system, domain, typ, shared+"b.md")
	if errA != nil || errB != nil || a == b {
		t.Fatalf("long paths: %q, %q (errs %v, %v); want two distinct IDs", a, b, errA, errB)
	}
	for _, x := range []string{a, b} {
		if len(x) > semtypes.MaxEntityIDBytes {
			t.Fatalf("%q is %d bytes, over the limit", x, len(x))
		}
	}

	// An authority too long for even the hashed form refuses the item.
	longSystem := strings.Repeat("s", semtypes.MaxEntityIDBytes)
	if _, err := BuildEncoded(org, platform, longSystem, domain, typ, "a.md"); !errors.Is(err, ErrInstanceTooLong) {
		t.Fatalf("oversized authority: err %v, want ErrInstanceTooLong", err)
	}
}

// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestMaxAuthorityLeavesRoomForTheHashedForm(t *testing.T) {
	// The widest authority Validate accepts, the widest system SystemSlug
	// emits (80 bytes), a 10-byte domain and a 12-byte type: a name too long to
	// encode must still get the 66-byte hashed form, never ErrInstanceTooLong
	// (#516). 256 = pair + 1 + 80 + 1 + 10 + 1 + 12 + 1 + 66 ⇒ pair ≤ 84 - 1 = 83.
	if MaxAuthorityPairLen != 83 {
		t.Fatalf("MaxAuthorityPairLen = %d, want 83", MaxAuthorityPairLen)
	}
	authority := Authority{Org: strings.Repeat("o", MaxOrgLen), Platform: strings.Repeat("p", MaxAuthorityPairLen-MaxOrgLen)}
	if err := authority.Validate(); err != nil {
		t.Fatalf("widest authority refused: %v", err)
	}
	system := strings.Repeat("s", maxSystemSlugLen)
	id, err := authority.BuildEncoded(system, strings.Repeat("d", 10), strings.Repeat("t", 12), strings.Repeat("img/", 100)+"a.png")
	if err != nil {
		t.Fatalf("long name under the widest authority: %v, want the hashed form", err)
	}
	if len(id) != semtypes.MaxEntityIDBytes || !strings.Contains(id, "."+digestPrefix) {
		t.Fatalf("id %q (len %d), want a 256-byte hashed-form ID", id, len(id))
	}
	if err := (Authority{Org: authority.Org, Platform: authority.Platform + "p"}).Validate(); err == nil {
		t.Fatal("an authority one byte past the budget validated")
	}
}
