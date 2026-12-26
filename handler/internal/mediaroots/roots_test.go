package mediaroots

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/c360studio/semsource/entityid"
)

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

var testAuthority = entityid.Authority{Org: "acme", Platform: "test-platform"}

// The prefix "acme.test-platform.photos.media.image." is 38 bytes, so an ID
// fits the 256-byte limit while its instance is at most 218 bytes. Expected
// instances are hand-encoded: '/' is _2f and '.' is _2e. The hashed form is
// "0h" plus `printf 'd/%s' "$(printf 'a%.0s' $(seq 250))" | shasum -a 256`,
// the SHA-256 of the raw path, not of its encoding.
//
// spec: entity-identity-safety / Media entity identity is the file's path within its root
// spec: entity-identity-safety / Name-derived instance segments use a reversible encoding
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestIDInstanceIsTheEncodedOrHashedPath(t *testing.T) {
	const prefix = "acme.test-platform.photos.media.image."
	tests := []struct {
		name, relPath, wantInstance string
	}{
		{"plain path", "img/a.png", "img_2fa_2epng"},
		{"exactly at the limit stays encoded", strings.Repeat("a", 218), strings.Repeat("a", 218)},
		{"over the limit is hashed", "d/" + strings.Repeat("a", 250),
			"0h67c59bea5e24ad987ed01cc1f0c64c150ed4871b84801d045cf77bd49de2d512"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, instance, err := ID(testAuthority, "photos", "image", tt.relPath)
			if err != nil {
				t.Fatalf("ID(%q): %v", tt.relPath, err)
			}
			if instance != tt.wantInstance {
				t.Errorf("instance = %q, want %q", instance, tt.wantInstance)
			}
			if want := prefix + tt.wantInstance; id != want {
				t.Errorf("id = %q, want %q", id, want)
			}
			if len(id) > 256 {
				t.Errorf("id is %d bytes, over the 256-byte limit", len(id))
			}
		})
	}
}

// With a 200-byte system the prefix is 232 bytes, so neither the encoded
// instance (100 bytes) nor the 66-byte hashed form fits: ID must refuse with
// ErrInstanceTooLong and return no ID or instance, so the caller stores and
// publishes nothing. Handlers cap systems at 80 bytes and authorities so that
// the hashed form always fits; this pins ID's own contract, not a reachable
// handler input.
//
// spec: entity-identity-safety / Name-derived IDs over the size limit are hashed or refused, never truncated
func TestIDRefusesWhenEvenTheHashedFormDoesNotFit(t *testing.T) {
	id, instance, err := ID(testAuthority, strings.Repeat("s", 200), "image", strings.Repeat("a", 100))
	if !errors.Is(err, entityid.ErrInstanceTooLong) {
		t.Fatalf("err = %v, want ErrInstanceTooLong", err)
	}
	if id != "" || instance != "" {
		t.Errorf("ID returned id %q, instance %q on refusal; want both empty", id, instance)
	}
}

// spec: entity-identity-safety / Sources that would share an entity-ID system are refused
// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestCheckSystemsAdmitsOneRootListedTwice(t *testing.T) {
	if err := CheckSystems("image", []string{"/a/photos", "/a/photos"}); err != nil {
		t.Errorf("one root listed twice: %v, want nil", err)
	}
}

// "./photos" and the absolute path of the same directory are one root: both
// mint system "photos" and both resolve to the one directory.
//
// spec: entity-identity-safety / Sources that would share an entity-ID system are refused
// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestCheckSystemsAdmitsRelativeAndAbsoluteSpellingsOfOneRoot(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	roots := []string{"./photos", filepath.Join(dir, "photos")}
	if err := CheckSystems("image", roots); err != nil {
		t.Errorf("CheckSystems(%q): %v, want nil", roots, err)
	}
}

// spec: entity-identity-safety / Sources that would share an entity-ID system are refused
// spec: entity-identity-safety / Media entity identity is the file's path within its root
func TestCheckSystemsRefusesDistinctRootsSharingABaseName(t *testing.T) {
	err := CheckSystems("image", []string{"/a/photos", "/b/photos"})
	if err == nil {
		t.Fatal("CheckSystems(/a/photos, /b/photos) = nil, want a refusal")
	}
	for _, want := range []string{"image handler", "/a/photos", "/b/photos", `"photos"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %s", err, want)
		}
	}
}
