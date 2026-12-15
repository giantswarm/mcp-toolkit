// Package organization resolves the namespace of an Agent Platform
// organization as the Giant Swarm managers address one: by the name of its
// Organization (organization-operator's security.giantswarm.io/v1alpha1
// kind) and whether the call goes to its public namespace, never by a
// namespace name.
//
// The Organization and the namespace are read with the manager's own
// clients. The caller is authorized when its authorizer allows it to list the
// manager's member resource in that namespace, or to update the
// Organization. The namespace must carry the labels agent-platform-operator
// puts on the namespace it keeps for that very Organization
// (agent-platform-operator api/v1alpha1).
package organization

import (
	"context"
	"errors"
	"fmt"
	"slices"

	apov1alpha1 "github.com/giantswarm/agent-platform-operator/api/v1alpha1"
	orgv1alpha1 "github.com/giantswarm/organization-operator/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apiserver/pkg/authorization/authorizer"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"

	"github.com/giantswarm/mcp-toolkit/k8s"
)

// organizations is the cluster-scoped Organization resource.
var organizations = orgv1alpha1.GroupVersion.WithResource("organizations")

// The kinds of Resolve's errors, for errors.Is. An error's text is only its
// detail, written for the person calling the manager's tool.
var (
	// ErrInvalid: the arguments do not name an Organization.
	ErrInvalid = errors.New("invalid organization")
	// ErrNotFound: no such Organization, or the caller is not authorized for
	// it. The two are not told apart, so an answer never reveals an
	// organization the caller may not see. Resolve decides authorization
	// before anything else it checks, so every other answer, ErrConflict
	// included, goes only to an authorized caller.
	ErrNotFound = errors.New("organization not found")
	// ErrConflict: the Agent Platform is off for the organization, its
	// namespace is not reported yet or does not carry its labels, or the
	// reported namespace is reserved.
	ErrConflict = errors.New("organization not ready")
	// ErrUnavailable: the Organization, the namespace or an access review
	// could not be read.
	ErrUnavailable = errors.New("organization unavailable")
)

// Resolver resolves the namespace of an organization.
type Resolver struct {
	// Dynamic and Clientset are the manager's own clients: they read the
	// Organization and the namespace.
	Dynamic   dynamic.Interface
	Clientset kubernetes.Interface
	// MemberResource is the manager's resource that a member of the
	// organization may list in its namespace, such as kagent's agents,
	// modelconfigs or muster's mcpservers.
	MemberResource schema.GroupResource
	// ReservedNamespaces are never an organization's, such as the platform's
	// own; an Organization that reports one is not resolved.
	ReservedNamespaces []string
}

// Resolve is the namespace of the Organization named organization, its
// public namespace when public is true: the namespace the Organization's
// status reports (ReportedNamespace) and that carries its labels
// (IsNamespaceOf). caller decides for the person calling.
func (r *Resolver) Resolve(ctx context.Context, caller authorizer.UnconditionalAuthorizer, organization string, public bool) (*corev1.Namespace, error) {
	if caller == nil {
		return nil, errors.New("organization: the caller's authorizer is required")
	}
	if organization == "" {
		return nil, errorf(ErrInvalid, "organization (the name of its Organization) is required")
	}
	if msgs := validation.IsDNS1123Subdomain(organization); len(msgs) > 0 {
		return nil, errorf(ErrInvalid, "organization %q is not the name of an Organization", organization)
	}
	org, err := r.organization(ctx, organization)
	if err != nil {
		return nil, err
	}
	reported := ReportedNamespace(org, public)
	authorized, err := r.authorized(ctx, caller, organization, reported)
	if err != nil {
		return nil, err
	}
	if !authorized {
		return nil, notFound(organization)
	}
	if ap := org.Spec.Capabilities.AgentPlatform; ap == nil || !ap.Enabled {
		return nil, errorf(ErrConflict, "the Agent Platform is not enabled for organization %s (its Organization's spec.capabilities.agentPlatform.enabled is not true); nothing was read or written", organization)
	}
	if reported == "" {
		return nil, errorf(ErrConflict, "organization %s is not ready yet: agent-platform-operator has not reported its %s (%s); nothing was read or written, try again shortly", organization, space(public), reportedField(public))
	}
	if slices.Contains(r.ReservedNamespaces, reported) {
		return nil, errorf(ErrConflict, "organization %s reports namespace %s, which is reserved for the platform; nothing was read or written", organization, reported)
	}
	notLabelled := errorf(ErrConflict, "organization %s is not ready yet: its %s %s does not exist yet or does not carry the organization's labels; nothing was read or written, try again shortly", organization, space(public), reported)
	ns, err := r.Clientset.CoreV1().Namespaces().Get(ctx, reported, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, notLabelled
	}
	if err != nil {
		return nil, errorf(ErrUnavailable, "read namespace %s: %w", reported, err)
	}
	if !IsNamespaceOf(ns, org, public) {
		return nil, notLabelled
	}
	return ns, nil
}

// organization reads the Organization name.
func (r *Resolver) organization(ctx context.Context, name string) (*orgv1alpha1.Organization, error) {
	u, err := r.Dynamic.Resource(organizations).Get(ctx, name, metav1.GetOptions{})
	// Without the Organization CRD the API server answers not found too: an
	// installation without organizations has none to find.
	if apierrors.IsNotFound(err) {
		return nil, notFound(name)
	}
	if err != nil {
		return nil, errorf(ErrUnavailable, "read Organization %s: %w", name, err)
	}
	var org orgv1alpha1.Organization
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &org); err != nil {
		return nil, errorf(ErrUnavailable, "decode Organization %s: %w", name, err)
	}
	return &org, nil
}

// kindError is an error of kind whose text is only its detail: the kind is
// for errors.Is, not repeated in the text the caller reads. A cause wrapped
// with %w stays in the chain for errors.Is and errors.As.
type kindError struct {
	kind error
	err  error
}

func (e *kindError) Error() string   { return e.err.Error() }
func (e *kindError) Unwrap() []error { return []error{e.kind, e.err} }

func errorf(kind error, format string, args ...any) error {
	return &kindError{kind: kind, err: fmt.Errorf(format, args...)}
}

func notFound(name string) error {
	return errorf(ErrNotFound, "organization %s not found", name)
}

// reportedField is where org's status reports the namespace.
func reportedField(public bool) string {
	if public {
		return "status.capabilities.agentPlatform.publicNamespace"
	}
	return "the agentPlatform entry of status.namespaces"
}

func space(public bool) string {
	if public {
		return "public namespace"
	}
	return "namespace"
}

// ReportedNamespace is the namespace org's status reports, empty until
// agent-platform-operator reported it: the agentPlatform entry of
// status.namespaces, or with public
// status.capabilities.agentPlatform.publicNamespace.
func ReportedNamespace(org *orgv1alpha1.Organization, public bool) string {
	if public {
		if ap := org.Status.Capabilities.AgentPlatform; ap != nil {
			return ap.PublicNamespace
		}
		return ""
	}
	for _, entry := range org.Status.Namespaces {
		if entry.Capability == orgv1alpha1.CapabilityAgentPlatform {
			return entry.Name
		}
	}
	return ""
}

// IsNamespaceOf reports whether ns is the namespace agent-platform-operator
// keeps for org, its public namespace when public is true: it carries org's
// name and UID, and SpaceLabel set to SpacePublic on the public namespace
// only. A namespace being deleted is not, and neither is one without the
// UID label: the operator writes only namespaces that carry their
// Organization's UID, so one left by an earlier Organization of the same
// name never is.
func IsNamespaceOf(ns *corev1.Namespace, org metav1.Object, public bool) bool {
	if ns.DeletionTimestamp != nil || ns.Status.Phase == corev1.NamespaceTerminating {
		return false
	}
	labels := ns.Labels
	if name, ok := labels[apov1alpha1.OrganizationLabel]; !ok || name != org.GetName() {
		return false
	}
	if uid := labels[apov1alpha1.OrganizationUIDLabel]; uid == "" || uid != string(org.GetUID()) {
		return false
	}
	value, spaced := labels[apov1alpha1.SpaceLabel]
	if public {
		return value == apov1alpha1.SpacePublic
	}
	return !spaced
}

// authorized reports whether the caller may list MemberResource in the
// reported namespace, or may update the Organization. A person who reads a
// public namespace needs no right on the cluster-scoped Organization.
func (r *Resolver) authorized(ctx context.Context, caller authorizer.UnconditionalAuthorizer, organization, reported string) (bool, error) {
	if reported != "" {
		member, err := allowed(ctx, caller, authorizer.AttributesRecord{
			Namespace: reported, Verb: "list", APIGroup: r.MemberResource.Group, Resource: r.MemberResource.Resource, ResourceRequest: true,
		})
		if err != nil || member {
			return member, err
		}
	}
	return allowed(ctx, caller, authorizer.AttributesRecord{
		Verb: "update", APIGroup: organizations.Group, Resource: organizations.Resource, Name: organization, ResourceRequest: true,
	})
}

// allowed decides attributes as k8s.RequireAllowed does: a refusal is false,
// a failure to decide is ErrUnavailable.
func allowed(ctx context.Context, caller authorizer.UnconditionalAuthorizer, attributes authorizer.Attributes) (bool, error) {
	err := k8s.RequireAllowed(ctx, caller, attributes)
	switch {
	case err == nil:
		return true, nil
	case apierrors.IsForbidden(err):
		return false, nil
	default:
		return false, errorf(ErrUnavailable, "access review: %w", err)
	}
}
