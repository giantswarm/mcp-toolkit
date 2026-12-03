package k8s

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apiserver/pkg/authentication/user"
	"k8s.io/apiserver/pkg/authorization/authorizer"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
)

const (
	denied            = "denied"
	evaluationFailure = "webhook down"
	appsGroup         = "apps"
	teamNamespace     = "team"
	verbCreate        = "create"
	verbDelete        = "delete"
	deployments       = "deployments"
	deploymentName    = "web"
	scaleSubresource  = "scale"
	verbUpdate        = "update"
)

func TestReviewDecision(t *testing.T) {
	for _, test := range []struct {
		name     string
		status   authorizationv1.SubjectAccessReviewStatus
		decision authorizer.Decision
		failed   bool
	}{
		{name: "allowed", status: authorizationv1.SubjectAccessReviewStatus{Allowed: true}, decision: authorizer.DecisionAllow},
		{name: denied, status: authorizationv1.SubjectAccessReviewStatus{Denied: true}, decision: authorizer.DecisionDeny},
		{name: "no opinion", decision: authorizer.DecisionNoOpinion},
		{name: "allowed and denied", status: authorizationv1.SubjectAccessReviewStatus{Allowed: true, Denied: true}, decision: authorizer.DecisionDeny, failed: true},
		{name: "allowed beside evaluation error", status: authorizationv1.SubjectAccessReviewStatus{Allowed: true, EvaluationError: evaluationFailure}, decision: authorizer.DecisionAllow, failed: true},
		{name: "denied beside evaluation error", status: authorizationv1.SubjectAccessReviewStatus{Denied: true, EvaluationError: evaluationFailure}, decision: authorizer.DecisionDeny, failed: true},
		{name: "no opinion beside evaluation error", status: authorizationv1.SubjectAccessReviewStatus{EvaluationError: evaluationFailure}, decision: authorizer.DecisionNoOpinion, failed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.status.Reason = "because"
			decision, reason, err := ReviewDecision(test.status)
			require.Equal(t, test.decision, decision)
			require.Equal(t, "because", reason)
			if test.failed {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func selfReviewClients(t *testing.T, status authorizationv1.SubjectAccessReviewStatus, apiErr error) (*Clients, *[]authorizationv1.SelfSubjectAccessReviewSpec) {
	t.Helper()
	clientset := fake.NewClientset()
	var specs []authorizationv1.SelfSubjectAccessReviewSpec
	clientset.PrependReactor(verbCreate, "selfsubjectaccessreviews", func(action clienttesting.Action) (bool, runtime.Object, error) {
		review := action.(clienttesting.CreateAction).GetObject().(*authorizationv1.SelfSubjectAccessReview)
		specs = append(specs, review.Spec)
		if apiErr != nil {
			return true, nil, apiErr
		}
		review = review.DeepCopy()
		review.Status = status
		return true, review, nil
	})
	return &Clients{Clientset: clientset}, &specs
}

func TestClientsAuthorizerSendsSelfReview(t *testing.T) {
	clients, specs := selfReviewClients(t, authorizationv1.SubjectAccessReviewStatus{Allowed: true, Reason: "bound"}, nil)
	authz := clients.Authorizer()

	decision, reason, err := authz.Authorize(t.Context(), authorizer.AttributesRecord{
		Verb: verbUpdate, APIGroup: appsGroup, APIVersion: "v1", Resource: deployments, Subresource: scaleSubresource,
		Namespace: teamNamespace, Name: deploymentName, ResourceRequest: true,
	})
	require.NoError(t, err)
	require.Equal(t, authorizer.DecisionAllow, decision)
	require.Equal(t, "bound", reason)

	decision, _, err = authz.Authorize(t.Context(), authorizer.AttributesRecord{Verb: verbGet, Path: "/healthz"})
	require.NoError(t, err)
	require.Equal(t, authorizer.DecisionAllow, decision)

	require.Equal(t, []authorizationv1.SelfSubjectAccessReviewSpec{
		{ResourceAttributes: &authorizationv1.ResourceAttributes{Verb: verbUpdate, Group: appsGroup, Version: "v1", Resource: deployments, Subresource: scaleSubresource, Namespace: teamNamespace, Name: deploymentName}},
		{NonResourceAttributes: &authorizationv1.NonResourceAttributes{Verb: verbGet, Path: "/healthz"}},
	}, *specs)
}

func TestClientsAuthorizerRefusesWithoutReview(t *testing.T) {
	clients, specs := selfReviewClients(t, authorizationv1.SubjectAccessReviewStatus{Allowed: true}, nil)
	for name, test := range map[string]struct {
		clients    *Clients
		attributes authorizer.Attributes
	}{
		"attributes name a user": {clients: clients, attributes: authorizer.AttributesRecord{User: &user.DefaultInfo{Name: "someone-else"}, Verb: verbGet, Resource: configMaps, ResourceRequest: true}},
		"nil attributes":         {clients: clients},
		"nil clients":            {attributes: authorizer.AttributesRecord{Verb: verbGet, Resource: configMaps, ResourceRequest: true}},
		"no clientset":           {clients: &Clients{}, attributes: authorizer.AttributesRecord{Verb: verbGet, Resource: configMaps, ResourceRequest: true}},
	} {
		t.Run(name, func(t *testing.T) {
			decision, _, err := test.clients.Authorizer().Authorize(t.Context(), test.attributes)
			require.Error(t, err)
			require.NotEqual(t, authorizer.DecisionAllow, decision)
		})
	}
	require.Empty(t, *specs)
}

func TestClientsAuthorizerFailedReview(t *testing.T) {
	clients, _ := selfReviewClients(t, authorizationv1.SubjectAccessReviewStatus{}, apierrors.NewServiceUnavailable("down"))
	decision, _, err := clients.Authorizer().Authorize(t.Context(), authorizer.AttributesRecord{Verb: verbGet, Resource: configMaps, ResourceRequest: true})
	require.Error(t, err)
	require.Equal(t, authorizer.DecisionNoOpinion, decision)
}

func TestClientsAuthorizerMapsStatus(t *testing.T) {
	for _, test := range []struct {
		name     string
		status   authorizationv1.SubjectAccessReviewStatus
		decision authorizer.Decision
		failed   bool
	}{
		{name: denied, status: authorizationv1.SubjectAccessReviewStatus{Denied: true}, decision: authorizer.DecisionDeny},
		{name: "no opinion", decision: authorizer.DecisionNoOpinion},
		{name: "contradictory", status: authorizationv1.SubjectAccessReviewStatus{Allowed: true, Denied: true}, decision: authorizer.DecisionDeny, failed: true},
		{name: "allowed beside evaluation error", status: authorizationv1.SubjectAccessReviewStatus{Allowed: true, EvaluationError: "partial"}, decision: authorizer.DecisionAllow, failed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			clients, _ := selfReviewClients(t, test.status, nil)
			decision, _, err := clients.Authorizer().Authorize(t.Context(), authorizer.AttributesRecord{Verb: verbGet, Resource: configMaps, ResourceRequest: true})
			require.Equal(t, test.decision, decision)
			require.Equal(t, test.failed, err != nil, "error: %v", err)
		})
	}
}

type answer struct {
	decision authorizer.Decision
	reason   string
	err      error
}

func answers(byNamespace map[string]answer) authorizer.AuthorizerFunc {
	return func(_ context.Context, attributes authorizer.Attributes) (authorizer.Decision, string, error) {
		found, ok := byNamespace[attributes.GetNamespace()]
		if !ok {
			return authorizer.DecisionNoOpinion, "", nil
		}
		return found.decision, found.reason, found.err
	}
}

func inNamespace(namespace string) authorizer.AttributesRecord {
	return authorizer.AttributesRecord{Verb: verbCreate, APIVersion: "v1", Resource: configMaps, Namespace: namespace, ResourceRequest: true}
}

func TestRequireAllowed(t *testing.T) {
	authz := answers(map[string]answer{
		"allowed":         {decision: authorizer.DecisionAllow},
		"allowed-errored": {decision: authorizer.DecisionAllow, err: errors.New("partial evaluation")},
		denied:            {decision: authorizer.DecisionDeny, reason: "policy says no"},
		"denied-errored":  {decision: authorizer.DecisionDeny, err: errors.New("review failed")},
		"failed":          {decision: authorizer.DecisionNoOpinion, err: errors.New("review failed")},
	})

	require.NoError(t, RequireAllowed(t.Context(), authz, inNamespace("allowed"), inNamespace("allowed-errored")))

	err := RequireAllowed(t.Context(), authz, inNamespace("allowed"), inNamespace(denied), inNamespace("unbound"))
	require.True(t, apierrors.IsForbidden(err), "refusal: %v", err)
	require.ErrorContains(t, err, `create configmaps in namespace "denied": policy says no`)
	require.ErrorContains(t, err, `create configmaps in namespace "unbound"`)

	for _, failed := range []string{"failed", "denied-errored"} {
		err = RequireAllowed(t.Context(), authz, inNamespace(denied), inNamespace(failed))
		require.Error(t, err)
		require.False(t, apierrors.IsForbidden(err), "a failed review is not a refusal: %v", err)
	}

	require.Error(t, RequireAllowed(t.Context(), authz))
	require.Error(t, RequireAllowed(t.Context(), authz, nil))
	require.Error(t, RequireAllowed(t.Context(), nil, inNamespace("allowed")))
}

func TestRequireAllowedForbiddenNamesResource(t *testing.T) {
	authz := authorizer.AuthorizerFunc(func(context.Context, authorizer.Attributes) (authorizer.Decision, string, error) {
		return authorizer.DecisionDeny, "", nil
	})
	err := RequireAllowed(t.Context(), authz, authorizer.AttributesRecord{Verb: verbUpdate, APIGroup: appsGroup, Resource: deployments, Subresource: scaleSubresource, Name: deploymentName, Namespace: teamNamespace, ResourceRequest: true})
	var status apierrors.APIStatus
	require.ErrorAs(t, err, &status)
	require.Equal(t, &metav1.StatusDetails{Group: appsGroup, Kind: "deployments/scale", Name: deploymentName}, status.Status().Details)
}

func TestAuthorizedNamespaces(t *testing.T) {
	list := authorizer.AttributesRecord{Verb: "list", APIVersion: "v1", Resource: configMaps, Namespace: "ignored", ResourceRequest: true}
	namespaces := []string{"c", "a", "b", "d"}

	scope, err := AuthorizedNamespaces(t.Context(), answers(map[string]answer{"": {decision: authorizer.DecisionAllow}}), list, namespaces)
	require.NoError(t, err)
	require.Equal(t, NamespaceScope{All: true}, scope)

	var reviews atomic.Int32
	partial := answers(map[string]answer{
		"":  {decision: authorizer.DecisionDeny},
		"a": {decision: authorizer.DecisionAllow},
		"b": {decision: authorizer.DecisionDeny},
		"d": {decision: authorizer.DecisionAllow, err: errors.New("partial evaluation")},
	})
	counted := authorizer.AuthorizerFunc(func(ctx context.Context, attributes authorizer.Attributes) (authorizer.Decision, string, error) {
		reviews.Add(1)
		return partial(ctx, attributes)
	})
	scope, err = AuthorizedNamespaces(t.Context(), counted, list, namespaces)
	require.NoError(t, err)
	require.Equal(t, NamespaceScope{Namespaces: []string{"a", "d"}}, scope)
	require.EqualValues(t, 1+len(namespaces), reviews.Load())

	scope, err = AuthorizedNamespaces(t.Context(), partial, list, nil)
	require.NoError(t, err)
	require.Equal(t, NamespaceScope{}, scope)

	_, err = AuthorizedNamespaces(t.Context(), answers(map[string]answer{"": {err: errors.New("review failed")}}), list, namespaces)
	require.Error(t, err)

	_, err = AuthorizedNamespaces(t.Context(), answers(map[string]answer{"b": {err: errors.New("review failed")}}), list, namespaces)
	require.Error(t, err)

	_, err = AuthorizedNamespaces(t.Context(), nil, list, namespaces)
	require.Error(t, err)
}

func TestAuthorizedNamespacesBoundsConcurrency(t *testing.T) {
	var inFlight, peak atomic.Int32
	authz := authorizer.AuthorizerFunc(func(context.Context, authorizer.Attributes) (authorizer.Decision, string, error) {
		now := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			seen := peak.Load()
			if now <= seen || peak.CompareAndSwap(seen, now) {
				break
			}
		}
		return authorizer.DecisionNoOpinion, "", nil
	})
	namespaces := make([]string, 64)
	for i := range namespaces {
		namespaces[i] = fmt.Sprintf("team-%d", i)
	}
	scope, err := AuthorizedNamespaces(t.Context(), authz, authorizer.AttributesRecord{Verb: "list", Resource: configMaps, ResourceRequest: true}, namespaces)
	require.NoError(t, err)
	require.Equal(t, NamespaceScope{}, scope)
	require.LessOrEqual(t, peak.Load(), int32(namespaceReviewConcurrency))
}
