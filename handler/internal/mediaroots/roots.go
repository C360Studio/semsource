// Package mediaroots holds what the image, audio and video handlers share
// about their roots and identities.
package mediaroots

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/c360studio/semsource/entityid"
)

// CheckSystems refuses roots of which two distinct ones share a system. A
// media entity's ID is its system and its path within the root, so two roots
// with one base name would give cover.png in each one ID and one blob key
// (entity-identity-safety, D3). One root listed twice is one root.
func CheckSystems(kind string, roots []string) error {
	bySystem := make(map[string]string, len(roots))
	for _, root := range roots {
		system := entityid.SystemSlug(root)
		other, seen := bySystem[system]
		if !seen {
			bySystem[system] = root
			continue
		}
		if absolute(other) != absolute(root) {
			return fmt.Errorf("%s handler: roots %s and %s share entity-ID system %q; give each root a distinct directory name",
				kind, other, root, system)
		}
	}
	return nil
}

// ID builds the entity ID of the media file at relPath within its root and
// returns it with its instance segment. The instance is the encoded
// slash-separated path, so distinct files never share an ID or a blob key.
// It errors when the ID cannot fit even in hashed form; the caller then
// stores and publishes nothing for the file.
func ID(authority entityid.Authority, system, entityType, relPath string) (id, instance string, err error) {
	id, err = authority.BuildEncoded(system, "media", entityType, filepath.ToSlash(relPath))
	if err != nil {
		return "", "", err
	}
	// The instance is the last segment: an encoded instance carries no dot.
	return id, id[strings.LastIndexByte(id, '.')+1:], nil
}

// BlobKey returns the store key of one blob of the media entity id:
// kind, the lowercase hex SHA-256 of the complete entity ID, and suffix. The
// hash covers every part of the identity, system and instance included, and
// is all lowercase, so a store that folds key case (a case-insensitive
// filesystem) cannot give two entities one blob: systems photos and Photos,
// or files Cover.png and cover.png, differ in their IDs and so in their keys.
// Distinct keys rest on SHA-256, as the hashed ID form does.
func BlobKey(kind, id, suffix string) string {
	sum := sha256.Sum256([]byte(id))
	return kind + "/" + hex.EncodeToString(sum[:]) + "/" + suffix
}

func absolute(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}
