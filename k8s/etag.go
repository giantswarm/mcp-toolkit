package k8s

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"slices"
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
// built from the object's uid and generation and from the values of the
// annotations named: it changes when the spec or one of those annotations
// changes, or the object is deleted and created again, and stays the same
// when only the status, the resourceVersion or any other metadata changes.
// Name the annotations a manager lets callers write (display.Annotations),
// since metadata changes do not raise a custom resource's generation. An
// annotation the object does not hold adds nothing, so naming one leaves the
// etag of an object without it as it was. Callers must read nothing into its
// value.
func ETag(object metav1.Object, annotations ...string) string {
	var b strings.Builder
	b.WriteString(string(object.GetUID()) + "/" + strconv.FormatInt(object.GetGeneration(), 10))
	keys := slices.Clone(annotations)
	slices.Sort(keys)
	stored := object.GetAnnotations()
	for _, key := range slices.Compact(keys) {
		if value, ok := stored[key]; ok {
			// Each value is prefixed with its length, so no value can run
			// into the next key.
			b.WriteString("\x00" + key + "\x00" + strconv.Itoa(len(value)) + ":" + value)
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return weakPrefix + base64.RawURLEncoding.EncodeToString(sum[:etagBytes])
}

// CheckETag checks the etag a caller sent against object, the current state
// the manager just read, its ETag built with the same annotations. An empty
// etag is no check and passes, as does object's current ETag. Any other
// value is a Conflict error for resource and name, so apierrors.IsConflict
// holds, telling the caller to read the object again.
//
// CheckETag does not write. After it passes, the manager writes the object of
// the same read with that read's resourceVersion, so a write another writer
// made between the read and the write still gets the API server's own
// conflict.
func CheckETag(resource schema.GroupResource, name string, object metav1.Object, etag string, annotations ...string) error {
	if etag == "" || etag == ETag(object, annotations...) {
		return nil
	}
	return apierrors.NewConflict(resource, name, errors.New("the object changed since you read it: read it again and make the change on what it holds now"))
}
