package organization

import (
	"context"
	"errors"
	"testing"

	apov1alpha1 "github.com/giantswarm/agent-platform-operator/api/v1alpha1"
	orgv1alpha1 "github.com/giantswarm/organization-operator/api/v1alpha1"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apiserver/pkg/authorization/authorizer"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
)

const (
	acme               = "acme"
	acmeUID  types.UID = "u-1"
	private            = "agents-acme"
	public             = "public-agents-acme"
	reserved           = "public-agents"
)

var modelConfigs = schema.GroupResource{Group: "kagent.dev", Resource: "modelconfigs"}

type orgOption func(*orgv1alpha1.Organization)

func disabled(o *orgv1alpha1.Organization) { o.Spec.Capabilities.AgentPlatform.Enabled = false }

func reporting(ns, publicNS string) orgOption {
	return func(o *orgv1alpha1.Organization) {
		o.Status.Namespaces[1].Name = ns
		o.Status.Capabilities.AgentPlatform.PublicNamespace = publicNS
	}
}

func organization(t *testing.T, opts ...orgOption) *unstructured.Unstructured {
	t.Helper()
	o := &orgv1alpha1.Organization{
		TypeMeta:   metav1.TypeMeta{APIVersion: orgv1alpha1.GroupVersion.String(), Kind: "Organization"},
		ObjectMeta: metav1.ObjectMeta{Name: acme, UID: acmeUID},
		Spec: orgv1alpha1.OrganizationSpec{Capabilities: orgv1alpha1.OrganizationCapabilities{
			AgentPlatform: &orgv1alpha1.AgentPlatformSpec{Enabled: true},
		}},
		Status: orgv1alpha1.OrganizationStatus{
			Namespaces: []orgv1alpha1.OrganizationNamespace{
				{Name: "org-acme", Capability: orgv1alpha1.CapabilityKaaS},
				{Name: private, Capability: orgv1alpha1.CapabilityAgentPlatform},
			},
			Capabilities: orgv1alpha1.OrganizationCapabilitiesStatus{
				AgentPlatform: &orgv1alpha1.AgentPlatformStatus{PublicNamespace: public},
			},
		},
	}
	for _, opt := range opts {
		opt(o)
	}
	u, err := runtime.DefaultUnstructuredConverter.ToUnstructured(o)
	require.NoError(t, err)
	return &unstructured.Unstructured{Object: u}
}

func namespace(name string, labels map[string]string) *corev1.Namespace {
	return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels}}
}

func labelled(uid types.UID, isPublic bool) map[string]string {
	l := map[string]string{apov1alpha1.OrganizationLabel: acme, apov1alpha1.OrganizationUIDLabel: string(uid)}
	if isPublic {
		l[apov1alpha1.SpaceLabel] = apov1alpha1.SpacePublic
	}
	return l
}

func resolver(objects []runtime.Object, namespaces ...runtime.Object) *Resolver {
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{organizations: "OrganizationList"}, objects...)
	return &Resolver{Dynamic: dyn, Clientset: fake.NewClientset(namespaces...), MemberResource: modelConfigs, ReservedNamespaces: []string{reserved}}
}

// allow allows the attributes match accepts.
func allow(match func(authorizer.Attributes) bool) authorizer.UnconditionalAuthorizer {
	return authorizer.AuthorizerFunc(func(_ context.Context, a authorizer.Attributes) (authorizer.Decision, string, error) {
		if match(a) {
			return authorizer.DecisionAllow, "", nil
		}
		return authorizer.DecisionNoOpinion, "", nil
	})
}

// memberOf may list modelconfigs in namespace only.
func memberOf(namespace string) authorizer.UnconditionalAuthorizer {
	return allow(func(a authorizer.Attributes) bool {
		return a.GetVerb() == "list" && a.GetAPIGroup() == "kagent.dev" && a.GetResource() == "modelconfigs" && a.GetNamespace() == namespace
	})
}

var (
	manager = allow(func(a authorizer.Attributes) bool {
		return a.GetVerb() == "update" && a.GetAPIGroup() == "security.giantswarm.io" && a.GetResource() == "organizations" && a.GetName() == acme && a.GetNamespace() == ""
	})
	stranger = allow(func(authorizer.Attributes) bool { return false })
)

func TestResolve(t *testing.T) {
	nsPrivate := namespace(private, labelled(acmeUID, false))
	nsPublic := namespace(public, labelled(acmeUID, true))

	tests := []struct {
		name      string
		objects   []runtime.Object
		ns        []runtime.Object
		caller    authorizer.UnconditionalAuthorizer
		org       string
		public    bool
		want      string
		wantError error
	}{
		{name: "member, organization namespace", objects: []runtime.Object{organization(t)}, ns: []runtime.Object{nsPrivate}, caller: memberOf(private), org: acme, want: private},
		{name: "member, public namespace", objects: []runtime.Object{organization(t)}, ns: []runtime.Object{nsPublic}, caller: memberOf(public), org: acme, public: true, want: public},
		{name: "manager of the Organization", objects: []runtime.Object{organization(t)}, ns: []runtime.Object{nsPrivate}, caller: manager, org: acme, want: private},
		{name: "member of the public namespace only is not authorized for the organization namespace", objects: []runtime.Object{organization(t)}, ns: []runtime.Object{nsPrivate}, caller: memberOf(public), org: acme, wantError: ErrNotFound},
		{name: "stranger answers not found", objects: []runtime.Object{organization(t)}, ns: []runtime.Object{nsPrivate}, caller: stranger, org: acme, wantError: ErrNotFound},
		{name: "no Organization", ns: []runtime.Object{nsPrivate}, caller: memberOf(private), org: acme, wantError: ErrNotFound},
		{name: "no organization", caller: manager, wantError: ErrInvalid},
		{name: "not a name", caller: manager, org: "Acme Corp", wantError: ErrInvalid},
		{name: "public without organization", caller: manager, public: true, wantError: ErrInvalid},
		{name: "Agent Platform off", objects: []runtime.Object{organization(t, disabled)}, ns: []runtime.Object{nsPrivate}, caller: memberOf(private), org: acme, wantError: ErrConflict},
		{name: "namespace not reported", objects: []runtime.Object{organization(t, reporting("", ""))}, caller: manager, org: acme, wantError: ErrConflict},
		{name: "namespace missing", objects: []runtime.Object{organization(t)}, caller: memberOf(private), org: acme, wantError: ErrConflict},
		{name: "reserved namespace", objects: []runtime.Object{organization(t, reporting(reserved, ""))}, ns: []runtime.Object{namespace(reserved, labelled(acmeUID, false))}, caller: memberOf(reserved), org: acme, wantError: ErrConflict},
		{name: "earlier Organization's UID", objects: []runtime.Object{organization(t)}, ns: []runtime.Object{namespace(private, labelled("u-0", false))}, caller: memberOf(private), org: acme, wantError: ErrConflict},
		{name: "no UID label", objects: []runtime.Object{organization(t)}, ns: []runtime.Object{namespace(private, map[string]string{apov1alpha1.OrganizationLabel: acme})}, caller: memberOf(private), org: acme, wantError: ErrConflict},
		{name: "public label on the organization namespace", objects: []runtime.Object{organization(t)}, ns: []runtime.Object{namespace(private, labelled(acmeUID, true))}, caller: memberOf(private), org: acme, wantError: ErrConflict},
		{name: "public namespace without the public label", objects: []runtime.Object{organization(t)}, ns: []runtime.Object{namespace(public, labelled(acmeUID, false))}, caller: memberOf(public), org: acme, public: true, wantError: ErrConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ns, err := resolver(tt.objects, tt.ns...).Resolve(t.Context(), tt.caller, Owner{Organization: tt.org, Public: tt.public})
			if tt.wantError != nil {
				require.ErrorIs(t, err, tt.wantError)
				require.NotContains(t, err.Error(), tt.wantError.Error(), "the text is only the detail")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, ns.Name)
		})
	}
}

func TestResolveReservedIsNotRetryable(t *testing.T) {
	_, err := resolver([]runtime.Object{organization(t, reporting(reserved, ""))}).Resolve(t.Context(), manager, Owner{Organization: acme})
	require.ErrorIs(t, err, ErrConflict)
	require.ErrorContains(t, err, "reserved for the platform")
	require.NotContains(t, err.Error(), "try again")
}

func TestResolveNotReportedWithEmptyReservedNamespace(t *testing.T) {
	r := resolver([]runtime.Object{organization(t, reporting("", ""))})
	r.ReservedNamespaces = append(r.ReservedNamespaces, "")
	_, err := r.Resolve(t.Context(), manager, Owner{Organization: acme, Public: true})
	require.ErrorIs(t, err, ErrConflict)
	require.ErrorContains(t, err, "try again")
}

func TestResolveDecidesAuthorizationFirst(t *testing.T) {
	_, err := resolver([]runtime.Object{organization(t, disabled)}).Resolve(t.Context(), stranger, Owner{Organization: acme})
	require.ErrorIs(t, err, ErrNotFound, "a stranger never learns the organization is off")
	_, err = resolver([]runtime.Object{organization(t, reporting("", ""))}).Resolve(t.Context(), stranger, Owner{Organization: acme})
	require.ErrorIs(t, err, ErrNotFound, "a stranger never learns the organization is not ready")
}

func TestResolveFailedReview(t *testing.T) {
	failing := authorizer.AuthorizerFunc(func(context.Context, authorizer.Attributes) (authorizer.Decision, string, error) {
		return authorizer.DecisionNoOpinion, "", errors.New("review timed out")
	})
	_, err := resolver([]runtime.Object{organization(t)}).Resolve(t.Context(), failing, Owner{Organization: acme})
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestResolveKeepsTheCause(t *testing.T) {
	refused := apierrors.NewUnauthorized("token expired")
	failing := authorizer.AuthorizerFunc(func(context.Context, authorizer.Attributes) (authorizer.Decision, string, error) {
		return authorizer.DecisionNoOpinion, "", refused
	})
	_, err := resolver([]runtime.Object{organization(t)}).Resolve(t.Context(), failing, Owner{Organization: acme})
	require.ErrorIs(t, err, ErrUnavailable)
	require.True(t, apierrors.IsUnauthorized(err), "the API server's refusal stays in the chain")
}

func TestResolveAllowBesideError(t *testing.T) {
	allowing := authorizer.AuthorizerFunc(func(context.Context, authorizer.Attributes) (authorizer.Decision, string, error) {
		return authorizer.DecisionAllow, "", errors.New("evaluation error")
	})
	ns, err := resolver([]runtime.Object{organization(t)}, namespace(private, labelled(acmeUID, false))).Resolve(t.Context(), allowing, Owner{Organization: acme})
	require.NoError(t, err)
	require.Equal(t, private, ns.Name)
}

func TestResolveNilCaller(t *testing.T) {
	_, err := resolver(nil).Resolve(t.Context(), nil, Owner{Organization: acme})
	require.Error(t, err)
	for _, kind := range []error{ErrInvalid, ErrNotFound, ErrConflict, ErrUnavailable} {
		require.NotErrorIs(t, err, kind)
	}
}

func TestIsNamespaceOfBeingDeleted(t *testing.T) {
	org := &metav1.ObjectMeta{Name: acme, UID: acmeUID}
	ns := namespace(private, labelled(acmeUID, false))
	require.True(t, IsNamespaceOf(ns, org, false))

	terminating := ns.DeepCopy()
	terminating.Status.Phase = corev1.NamespaceTerminating
	require.False(t, IsNamespaceOf(terminating, org, false))

	deleted := ns.DeepCopy()
	now := metav1.Now()
	deleted.DeletionTimestamp = &now
	require.False(t, IsNamespaceOf(deleted, org, false))
}
