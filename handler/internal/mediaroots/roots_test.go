package mediaroots

import "testing"

// A blob key is the kind, the lowercase hex SHA-256 of the whole entity ID
// and the suffix, so IDs that differ only in case get keys that differ in
// more than case. The digests are `printf %s <ID> | shasum -a 256`.
//
// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestBlobKeyHashesTheWholeID(t *testing.T) {
	tests := []struct{ kind, id, suffix, want string }{
		{"images", "a", "original", "images/ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb/original"},
		{"videos", "acme.test-platform.clips.media.video.v_2emp4", "original",
			"videos/3e9c57dda83e8bd21568b1e683e38ae8c40b106c96c03ffcf3ec6ef68aa0b2f9/original"},
	}
	for _, tt := range tests {
		if got := BlobKey(tt.kind, tt.id, tt.suffix); got != tt.want {
			t.Errorf("BlobKey(%q, %q, %q) = %q, want %q", tt.kind, tt.id, tt.suffix, got, tt.want)
		}
	}
}
