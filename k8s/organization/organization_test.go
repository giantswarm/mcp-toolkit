package organization

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apiserver/pkg/authorization/authorizer"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
)

const acme = "acme"

var modelConfigs = schema.GroupResource{Group: "kagent.dev", Resource: "modelconfigs"}

func org(t *testing.T, name string, uid types.UID, enabled bool, ns, publicNS string) *unstructured.Unstructured {
	o := &unstructured.Unstructured{}
	o.SetAPIVersion("security.giantswarm.io/v1alpha1")
	o.SetKind("Organization")
	o.SetName(name)
	o.SetUID(uid)
	entries := []any{
		map[string]any{"capability": "other", "name": "org-" + name},
		map[string]any{"capability": capabilityAgentPlatform, "name": ns},
	}
	require.NoError(t, unstructured.SetNestedField(o.Object, enabled, "spec", "capabilities", capabilityAgentPlatform, "enabled"))
	require.NoError(t, unstructured.SetNestedSlice(o.Object, entries, "status", "namespaces"))
	require.NoError(t, unstructured.SetNestedField(o.Object, publicNS, "status", "capabilities", capabilityAgentPlatform, "publicNamespace"))
	return o
}

func namespace(name string, labels map[string]string) *corev1.Namespace {
	return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels}}
}

func kept(org string, uid types.UID, public bool) map[string]string {
	l := map[string]string{OrganizationLabel: org, OrganizationUIDLabel: string(uid)}
	if public {
		l[SpaceLabel] = SpacePublic
	}
	return l
}

func resolver(t *testing.T, objects []runtime.Object, namespaces ...runtime.Object) *Resolver {
	t.Helper()
	scheme := runtime.NewScheme()
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{GVR: "OrganizationList"}, objects...)
	return &Resolver{Dynamic: dyn, Clientset: fake.NewClientset(namespaces...), Member: modelConfigs, Reserved: []string{"public-agents"}}
}

// allow admits the attributes match accepts.
func allow(match func(authorizer.Attributes) bool) authorizer.Authorizer {
	return authorizer.AuthorizerFunc(func(_ context.Context, a authorizer.Attributes) (authorizer.Decision, string, error) {
		if match(a) {
			return authorizer.DecisionAllow, "", nil
		}
		return authorizer.DecisionNoOpinion, "", nil
	})
}

var (
	member = allow(func(a authorizer.Attributes) bool {
		return a.GetVerb() == "list" && a.GetResource() == "modelconfigs" && a.GetAPIGroup() == "kagent.dev"
	})
	manager = allow(func(a authorizer.Attributes) bool {
		return a.GetVerb() == "update" && a.GetResource() == "organizations" && a.GetName() == acme
	})
	stranger = allow(func(authorizer.Attributes) bool { return false })
)

func TestResolve(t *testing.T) {
	const uid types.UID = "u-1"
	acmeOrg := org(t, acme, uid, true, "agents-"+acme, "public-agents-"+acme)
	nsPrivate := namespace("agents-"+acme, kept(acme, uid, false))
	nsPublic := namespace("public-agents-"+acme, kept(acme, uid, true))

	tests := []struct {
		name      string
		objects   []runtime.Object
		ns        []runtime.Object
		caller    authorizer.Authorizer
		owner     Owner
		want      string
		wantError error
	}{
		{name: "member, organization namespace", objects: []runtime.Object{acmeOrg}, ns: []runtime.Object{nsPrivate}, caller: member, owner: Owner{Organization: acme}, want: "agents-" + acme},
		{name: "member, public namespace", objects: []runtime.Object{acmeOrg}, ns: []runtime.Object{nsPublic}, caller: member, owner: Owner{Organization: acme, Public: true}, want: "public-agents-" + acme},
		{name: "manager of the Organization", objects: []runtime.Object{acmeOrg}, ns: []runtime.Object{nsPrivate}, caller: manager, owner: Owner{Organization: acme}, want: "agents-" + acme},
		{name: "stranger answers not found", objects: []runtime.Object{acmeOrg}, ns: []runtime.Object{nsPrivate}, caller: stranger, owner: Owner{Organization: acme}, wantError: ErrNotFound},
		{name: "no Organization", ns: []runtime.Object{nsPrivate}, caller: member, owner: Owner{Organization: acme}, wantError: ErrNotFound},
		{name: "public without organization", caller: member, owner: Owner{Public: true}, wantError: ErrInvalid},
		{name: "no organization", caller: member, owner: Owner{}, wantError: ErrInvalid},
		{name: "not a name", caller: member, owner: Owner{Organization: "Acme Corp"}, wantError: ErrInvalid},
		{name: "Agent Platform off", objects: []runtime.Object{org(t, acme, uid, false, "agents-"+acme, "")}, ns: []runtime.Object{nsPrivate}, caller: member, owner: Owner{Organization: acme}, wantError: ErrConflict},
		{name: "namespace not reported", objects: []runtime.Object{org(t, acme, uid, true, "", "")}, caller: manager, owner: Owner{Organization: acme}, wantError: ErrConflict},
		{name: "namespace missing", objects: []runtime.Object{acmeOrg}, caller: member, owner: Owner{Organization: acme}, wantError: ErrConflict},
		{name: "reserved namespace", objects: []runtime.Object{org(t, acme, uid, true, "public-agents", "")}, ns: []runtime.Object{namespace("public-agents", kept(acme, uid, false))}, caller: member, owner: Owner{Organization: acme}, wantError: ErrConflict},
		{name: "earlier Organization's UID", objects: []runtime.Object{acmeOrg}, ns: []runtime.Object{namespace("agents-"+acme, kept(acme, "u-0", false))}, caller: member, owner: Owner{Organization: acme}, wantError: ErrConflict},
		{name: "no UID label", objects: []runtime.Object{acmeOrg}, ns: []runtime.Object{namespace("agents-"+acme, map[string]string{OrganizationLabel: acme})}, caller: member, owner: Owner{Organization: acme}, wantError: ErrConflict},
		{name: "public label on the organization namespace", objects: []runtime.Object{acmeOrg}, ns: []runtime.Object{namespace("agents-"+acme, kept(acme, uid, true))}, caller: member, owner: Owner{Organization: acme}, wantError: ErrConflict},
		{name: "public namespace without the public label", objects: []runtime.Object{acmeOrg}, ns: []runtime.Object{namespace("public-agents-"+acme, kept(acme, uid, false))}, caller: member, owner: Owner{Organization: acme, Public: true}, wantError: ErrConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ns, err := resolver(t, tt.objects, tt.ns...).Resolve(t.Context(), tt.caller, tt.owner)
			if tt.wantError != nil {
				require.ErrorIs(t, err, tt.wantError)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, ns.Name)
		})
	}
}

func TestResolveFailedReview(t *testing.T) {
	acmeOrg := org(t, acme, "u-1", true, "agents-"+acme, "")
	failing := authorizer.AuthorizerFunc(func(context.Context, authorizer.Attributes) (authorizer.Decision, string, error) {
		return authorizer.DecisionNoOpinion, "", errors.New("review timed out")
	})
	_, err := resolver(t, []runtime.Object{acmeOrg}).Resolve(t.Context(), failing, Owner{Organization: acme})
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestKeptForTerminating(t *testing.T) {
	acmeOrg := org(t, acme, "u-1", true, "agents-"+acme, "")
	ns := namespace("agents-"+acme, kept(acme, "u-1", false))
	require.True(t, KeptFor(ns, acmeOrg, false))
	ns.Status.Phase = corev1.NamespaceTerminating
	require.False(t, KeptFor(ns, acmeOrg, false))
}
