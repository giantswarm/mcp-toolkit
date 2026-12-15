package k8s

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

const connectorName = "github"

var connectors = schema.GroupResource{Group: "agents.giantswarm.io", Resource: "connectors"}

func etagObject(uid types.UID, generation int64, resourceVersion, phase string) *corev1.Namespace {
	return &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: connectorName, UID: uid, Generation: generation, ResourceVersion: resourceVersion},
		Status:     corev1.NamespaceStatus{Phase: corev1.NamespacePhase(phase)},
	}
}

func TestETag(t *testing.T) {
	original := etagObject("uid-1", 3, "100", "Active")
	etag := ETag(original)
	require.True(t, strings.HasPrefix(etag, "W/"), "etag %q is not weak", etag)
	require.Greater(t, len(etag), len("W/"))
	require.Equal(t, etag, ETag(etagObject("uid-1", 3, "100", "Active")), "same unchanged object")

	for _, test := range []struct {
		name    string
		object  *corev1.Namespace
		changes bool
	}{
		{name: "status and resourceVersion changed, generation did not", object: etagObject("uid-1", 3, "250", "Terminating"), changes: false},
		{name: "generation changed", object: etagObject("uid-1", 4, "100", "Active"), changes: true},
		{name: "deleted and created again with the same name and generation", object: etagObject("uid-2", 3, "100", "Active"), changes: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.changes {
				require.NotEqual(t, etag, ETag(test.object))
			} else {
				require.Equal(t, etag, ETag(test.object))
			}
		})
	}
}

func TestCheckETag(t *testing.T) {
	current := etagObject("uid-1", 3, "100", "Active")
	for _, test := range []struct {
		name  string
		etag  string
		stale bool
	}{
		{name: "no etag", etag: ""},
		{name: "current etag", etag: ETag(current)},
		{name: "etag of an older generation", etag: ETag(etagObject("uid-1", 2, "90", "Active")), stale: true},
		{name: "etag of a deleted object with the same name", etag: ETag(etagObject("uid-0", 3, "100", "Active")), stale: true},
		{name: "unknown value", etag: "W/not-an-etag", stale: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := CheckETag(connectors, connectorName, current, test.etag)
			if !test.stale {
				require.NoError(t, err)
				return
			}
			require.True(t, apierrors.IsConflict(err), "error %v is not a conflict", err)
			require.Contains(t, err.Error(), `connectors.agents.giantswarm.io "github"`)
			require.Contains(t, err.Error(), "read it again")
		})
	}
}
