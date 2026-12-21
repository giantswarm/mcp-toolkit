package k8s

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// etagBytes is how much of the SHA-256 digest an etag keeps.
const etagBytes = 18

// weakPrefix marks an etag as weakly validated, as AIP-154 asks.
const weakPrefix = "W/"

// ETag returns the opaque etag a tool returns with object, for a caller to
// send back on update. It is weak ("W/" followed by an opaque value) and is
// built from the object's uid and generation and from values, in order: it
// changes when the spec or one of the values changes, or the object is
// deleted and created again, and stays the same when only the status or the
// resourceVersion changes. A manager passes every value it serves and lets
// callers change that the generation does not track, such as DisplayName and
// Tags: metadata changes do not raise a custom resource's generation. Without
// values the etag is built from the uid and generation alone. Callers must
// read nothing into its value.
func ETag(object metav1.Object, values ...string) string {
	var b strings.Builder
	b.WriteString(string(object.GetUID()) + "/" + strconv.FormatInt(object.GetGeneration(), 10))
	for _, value := range values {
		// Each value is prefixed with its length, so no value runs into the
		// next.
		b.WriteString("\x00" + strconv.Itoa(len(value)) + ":" + value)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return weakPrefix + base64.RawURLEncoding.EncodeToString(sum[:etagBytes])
}

// CheckETag checks the etag a caller sent against object, the current state
// the manager just read: CheckETagValue with ETag(object) as the current
// etag. A manager whose etag covers values passes its own to CheckETagValue.
func CheckETag(resource schema.GroupResource, name string, object metav1.Object, etag string) error {
	return CheckETagValue(resource, name, ETag(object), etag)
}

// CheckETagValue checks the etag a caller sent against current, the etag of
// the state the manager just read. An empty sent etag is no check and
// passes, as does current. Any other value is a Conflict error for resource
// and name, so apierrors.IsConflict holds, telling the caller to read the
// object again.
//
// CheckETagValue does not write. After it passes, the manager writes the
// object of the same read with that read's resourceVersion, so a write
// another writer made between the read and the write still gets the API
// server's own conflict.
func CheckETagValue(resource schema.GroupResource, name, current, sent string) error {
	if sent == "" || sent == current {
		return nil
	}
	return apierrors.NewConflict(resource, name, errors.New("the object changed since you read it: read it again and make the change on what it holds now"))
}
