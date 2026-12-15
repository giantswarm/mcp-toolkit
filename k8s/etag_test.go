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

func TestETagIsWeakAndStable(t *testing.T) {
	etag := ETag(etagObject("uid-1", 3, "100", "Active"))
	require.True(t, strings.HasPrefix(etag, "W/"), "etag %q is not weak", etag)
	require.Greater(t, len(etag), len("W/"))
	require.Equal(t, etag, ETag(etagObject("uid-1", 3, "100", "Active")))
	// base64url of the first 18 bytes of SHA-256("uid-27/3"), with "-" and "_"
	// where standard base64 has "+" and "/": the encoding connector-manager
	// issues, so etags stay valid when a manager adopts this helper.
	require.Equal(t, "W/nOKZ40-8vADwUn_CSdq3nVR4", ETag(etagObject("uid-27", 3, "100", "Active")))
}

func TestETagChangesWithGeneration(t *testing.T) {
	require.NotEqual(t, ETag(etagObject("uid-1", 3, "100", "Active")), ETag(etagObject("uid-1", 4, "100", "Active")))
}

func TestETagIgnoresStatusAndResourceVersion(t *testing.T) {
	require.Equal(t, ETag(etagObject("uid-1", 3, "100", "Active")), ETag(etagObject("uid-1", 3, "250", "Terminating")))
}

func TestETagChangesWhenRecreated(t *testing.T) {
	require.NotEqual(t, ETag(etagObject("uid-1", 3, "100", "Active")), ETag(etagObject("uid-2", 3, "100", "Active")))
}

func TestCheckETagPassesWithoutOrWithCurrentETag(t *testing.T) {
	current := etagObject("uid-1", 3, "100", "Active")
	require.NoError(t, CheckETag(connectors, connectorName, current, ""))
	require.NoError(t, CheckETag(connectors, connectorName, current, ETag(etagObject("uid-1", 3, "250", "Terminating"))))
}

func TestCheckETagRefusesStaleETagAsConflict(t *testing.T) {
	current := etagObject("uid-1", 3, "100", "Active")
	for _, stale := range []string{
		ETag(etagObject("uid-1", 2, "90", "Active")),  // older generation
		ETag(etagObject("uid-0", 3, "100", "Active")), // deleted object with the same name
		"W/not-an-etag",
	} {
		err := CheckETag(connectors, connectorName, current, stale)
		require.True(t, apierrors.IsConflict(err), "etag %q: error %v is not a conflict", stale, err)
		require.Contains(t, err.Error(), `connectors.agents.giantswarm.io "github"`)
		require.Contains(t, err.Error(), "read it again")
	}
}
