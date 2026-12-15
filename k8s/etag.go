package k8s

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"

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
// built from the object's uid and generation only: it changes when the spec
// changes or the object is deleted and created again, and stays the same when
// only the status or the resourceVersion changes. Callers must read nothing
// into its value.
func ETag(object metav1.Object) string {
	sum := sha256.Sum256([]byte(string(object.GetUID()) + "/" + strconv.FormatInt(object.GetGeneration(), 10)))
	return weakPrefix + base64.RawURLEncoding.EncodeToString(sum[:etagBytes])
}

// CheckETag checks the etag a caller sent against object, the current state
// the manager just read. An empty etag is no check and passes, as does
// object's current ETag. Any other value is a Conflict error for resource and
// name, so apierrors.IsConflict holds, telling the caller to read the object
// again.
//
// CheckETag does not write. After it passes, the manager writes the object of
// the same read with that read's resourceVersion, so a write another writer
// made between the read and the write still gets the API server's own
// conflict.
func CheckETag(resource schema.GroupResource, name string, object metav1.Object, etag string) error {
	if etag == "" || etag == ETag(object) {
		return nil
	}
	return apierrors.NewConflict(resource, name, errors.New("the object changed since you read it: read it again and make the change on what it holds now"))
}
