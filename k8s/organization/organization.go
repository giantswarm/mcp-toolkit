// Package organization resolves the namespace of an Agent Platform
// organization, as the Giant Swarm managers address one: by the name of its
// Organization (organization-operator's security.giantswarm.io/v1alpha1
// kind) and whether the call goes to its public namespace, never by a
// namespace.
//
// The Organization and the namespace are read with the manager's own
// clients. The caller must be admitted to the namespace, asked as the caller
// through an authorizer: it may list the manager's member resource there, or
// it may update the Organization. The namespace must carry the labels
// agent-platform-operator puts on the one it keeps for that very
// Organization.
package organization

import (
	"context"
	"errors"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/apiserver/pkg/authorization/authorizer"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
)

// GVR is organization-operator's Organization, cluster-scoped.
var GVR = schema.GroupVersionResource{Group: "security.giantswarm.io", Version: "v1alpha1", Resource: "organizations"}

// The labels agent-platform-operator puts on an organization's namespaces:
// its Organization's name and UID, and SpaceLabel set to SpacePublic on its
// public namespace only.
const (
	OrganizationLabel    = "agent-platform.giantswarm.io/organization"
	OrganizationUIDLabel = "agent-platform.giantswarm.io/organization-uid"
	SpaceLabel           = "agent-platform.giantswarm.io/space"
	SpacePublic          = "public"
)

// capabilityAgentPlatform is the capability of the organization namespace's
// entry in an Organization's status.namespaces.
const capabilityAgentPlatform = "agentPlatform"

// The kinds of Resolve's errors, for errors.Is. Each error's text is written
// for the caller of the tool.
var (
	// ErrInvalid: the arguments do not name an organization's namespace.
	ErrInvalid = errors.New("invalid organization")
	// ErrNotFound: no such Organization, or the caller is not admitted to
	// it. The two are not told apart, so an answer never reveals an
	// organization the caller may not see.
	ErrNotFound = errors.New("organization not found")
	// ErrConflict: the Agent Platform is off for the organization, or its
	// namespace is not reported yet or does not carry its labels.
	ErrConflict = errors.New("organization not ready")
	// ErrUnavailable: the Organization, the namespace or an access review
	// could not be read.
	ErrUnavailable = errors.New("organization unavailable")
)

// Owner names an organization's namespace: the organization namespace, or
// with Public its public namespace. The zero Organization names no
// organization; what it means (the platform's own namespace) is the
// manager's.
type Owner struct {
	Organization string
	Public       bool
}

// Validate refuses Public without an Organization: the public namespace is
// an organization's.
func (o Owner) Validate() error {
	if o.Public && o.Organization == "" {
		return fmt.Errorf("%w: public needs organization: public: true names the public namespace of the organization the organization argument names", ErrInvalid)
	}
	return nil
}

func (o Owner) space() string {
	if o.Public {
		return "public namespace"
	}
	return "namespace"
}

// Resolver resolves an Owner's namespace.
type Resolver struct {
	// Dynamic and Clientset are the manager's own clients: they read the
	// Organization and the namespace.
	Dynamic   dynamic.Interface
	Clientset kubernetes.Interface
	// Member is the resource a member of the organization may list in its
	// namespace, the manager's own: Agents, ModelConfigs, MCPServers.
	Member schema.GroupResource
	// Reserved are namespaces that are never an organization's, such as the
	// platform's own; one reported by an Organization is not resolved.
	Reserved []string
}

// Resolve is the namespace of o, which must name an organization: the one
// its Organization reports, the agentPlatform entry of status.namespaces, or
// with Public status.capabilities.agentPlatform.publicNamespace. caller
// decides for the person calling. An Organization that does not exist and
// one the caller is not admitted to are ErrNotFound; one with the Agent
// Platform off, one whose namespace is not reported yet or is reserved, and
// one whose namespace does not carry its labels are ErrConflict.
func (r *Resolver) Resolve(ctx context.Context, caller authorizer.Authorizer, o Owner) (*corev1.Namespace, error) {
	if err := o.Validate(); err != nil {
		return nil, err
	}
	name := o.Organization
	if name == "" {
		return nil, fmt.Errorf("%w: organization (the name of its Organization) is required", ErrInvalid)
	}
	if msgs := validation.IsDNS1123Subdomain(name); len(msgs) > 0 {
		return nil, fmt.Errorf("%w: organization %q is not the name of an Organization", ErrInvalid, name)
	}
	if caller == nil {
		return nil, fmt.Errorf("%w: the caller's authorizer is required", ErrUnavailable)
	}
	org, err := r.Dynamic.Resource(GVR).Get(ctx, name, metav1.GetOptions{})
	// Without the Organization CRD the API server answers not found too: an
	// installation without organizations has none to find.
	if apierrors.IsNotFound(err) {
		return nil, notFound(name)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: read Organization %s: %v", ErrUnavailable, name, err)
	}
	reported := namespaceIn(org, o.Public)
	admitted, err := r.admitted(ctx, caller, name, reported)
	if err != nil {
		return nil, err
	}
	if !admitted {
		return nil, notFound(name)
	}
	if enabled, _, _ := unstructured.NestedBool(org.Object, "spec", "capabilities", "agentPlatform", "enabled"); !enabled {
		return nil, fmt.Errorf("%w: the Agent Platform is not enabled for organization %s (its Organization's spec.capabilities.agentPlatform.enabled is not true); nothing was read or written", ErrConflict, name)
	}
	notReady := fmt.Errorf("%w: organization %s is not ready yet: agent-platform-operator has not reported its %s, or it does not carry the organization's labels; nothing was read or written, try again shortly", ErrConflict, name, o.space())
	if reported == "" || r.reserved(reported) {
		return nil, notReady
	}
	ns, err := r.Clientset.CoreV1().Namespaces().Get(ctx, reported, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nil, notReady
	}
	if err != nil {
		return nil, fmt.Errorf("%w: read namespace %s: %v", ErrUnavailable, reported, err)
	}
	if !KeptFor(ns, org, o.Public) {
		return nil, notReady
	}
	return ns, nil
}

func notFound(name string) error {
	return fmt.Errorf("%w: organization %s not found", ErrNotFound, name)
}

func (r *Resolver) reserved(ns string) bool {
	for _, n := range r.Reserved {
		if n == ns {
			return true
		}
	}
	return false
}

// namespaceIn is org's namespace of the space public chooses as its status
// reports it, empty until agent-platform-operator did.
func namespaceIn(org *unstructured.Unstructured, public bool) string {
	if public {
		ns, _, _ := unstructured.NestedString(org.Object, "status", "capabilities", "agentPlatform", "publicNamespace")
		return ns
	}
	entries, _, _ := unstructured.NestedSlice(org.Object, "status", "namespaces")
	for _, e := range entries {
		entry, _ := e.(map[string]any)
		if entry["capability"] == capabilityAgentPlatform {
			ns, _ := entry["name"].(string)
			return ns
		}
	}
	return ""
}

// KeptFor reports whether ns is the namespace agent-platform-operator keeps
// for org in the space public chooses: it carries org's name and UID, and
// SpaceLabel set to SpacePublic on the public namespace and absent on the
// organization namespace. A namespace being deleted is none, and so is one
// without the UID label: the operator writes only namespaces that carry
// their Organization's UID, so one left by an earlier Organization of the
// same name is never kept.
func KeptFor(ns *corev1.Namespace, org metav1.Object, public bool) bool {
	if ns.DeletionTimestamp != nil || ns.Status.Phase == corev1.NamespaceTerminating {
		return false
	}
	labels := ns.Labels
	if name, ok := labels[OrganizationLabel]; !ok || name != org.GetName() {
		return false
	}
	if uid := labels[OrganizationUIDLabel]; uid == "" || uid != string(org.GetUID()) {
		return false
	}
	space, spaced := labels[SpaceLabel]
	if public {
		return space == SpacePublic
	}
	return !spaced
}

// admitted reports whether the caller may list Member in the reported
// namespace, or may update the Organization. A person who reads a public
// namespace needs no right on the cluster-scoped Organization.
func (r *Resolver) admitted(ctx context.Context, caller authorizer.Authorizer, organization, reported string) (bool, error) {
	if reported != "" {
		member, err := allowed(ctx, caller, authorizer.AttributesRecord{
			Namespace: reported, Verb: "list", APIGroup: r.Member.Group, Resource: r.Member.Resource, ResourceRequest: true,
		})
		if err != nil || member {
			return member, err
		}
	}
	return allowed(ctx, caller, authorizer.AttributesRecord{
		Verb: "update", APIGroup: GVR.Group, Resource: GVR.Resource, Name: organization, ResourceRequest: true,
	})
}

// allowed is true only for Allow. An error beside Allow does not undo it, as
// in the API server; beside any other decision it is a failure to decide.
func allowed(ctx context.Context, caller authorizer.Authorizer, attributes authorizer.Attributes) (bool, error) {
	decision, _, err := caller.Authorize(ctx, attributes)
	if decision == authorizer.DecisionAllow {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("%w: access review: %v", ErrUnavailable, err)
	}
	return false, nil
}
