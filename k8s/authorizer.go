package k8s

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apiserver/pkg/authorization/authorizer"
)

const (
	reviewTimeout              = 5 * time.Second
	namespaceReviewConcurrency = 8
)

// Authorizer decides for the identity the clients authenticate as, through a
// SelfSubjectAccessReview: the caller for clients from UserClients.ForToken.
// It refuses attributes that name a user, because the review cannot answer
// for anyone else. Field and label selectors in the attributes are not sent,
// so the decision is for the broader request. Decisions are not cached.
func (c *Clients) Authorizer() authorizer.Authorizer {
	return authorizer.AuthorizerFunc(c.authorize)
}

func (c *Clients) authorize(ctx context.Context, attributes authorizer.Attributes) (authorizer.Decision, string, error) {
	if c == nil || c.Clientset == nil {
		return authorizer.DecisionNoOpinion, "", errors.New("kubernetes client is required")
	}
	if attributes == nil {
		return authorizer.DecisionNoOpinion, "", errors.New("authorization attributes are required")
	}
	if attributes.GetUser() != nil {
		return authorizer.DecisionNoOpinion, "", errors.New("attributes name a user: a self-subject access review decides only for the client's own identity")
	}
	spec := authorizationv1.SelfSubjectAccessReviewSpec{}
	spec.ResourceAttributes, spec.NonResourceAttributes = reviewAttributes(attributes)
	ctx, cancel := context.WithTimeout(ctx, reviewTimeout)
	defer cancel()
	review, err := c.Clientset.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, &authorizationv1.SelfSubjectAccessReview{Spec: spec}, metav1.CreateOptions{})
	if err != nil {
		return authorizer.DecisionNoOpinion, "", fmt.Errorf("self-subject access review: %w", err)
	}
	return ReviewDecision(review.Status)
}

// reviewAttributes are the attributes an access review asks about. Field and
// label selectors are not sent.
func reviewAttributes(attributes authorizer.Attributes) (*authorizationv1.ResourceAttributes, *authorizationv1.NonResourceAttributes) {
	if attributes.IsResourceRequest() {
		return &authorizationv1.ResourceAttributes{
			Namespace:   attributes.GetNamespace(),
			Verb:        attributes.GetVerb(),
			Group:       attributes.GetAPIGroup(),
			Version:     attributes.GetAPIVersion(),
			Resource:    attributes.GetResource(),
			Subresource: attributes.GetSubresource(),
			Name:        attributes.GetName(),
		}, nil
	}
	return nil, &authorizationv1.NonResourceAttributes{Path: attributes.GetPath(), Verb: attributes.GetVerb()}
}

// ReviewDecision is the decision a SubjectAccessReview status states, mapped as
// the API server maps a webhook authorizer's answer. An evaluation error is
// returned beside the decision; as in the API server, it does not undo Allow.
func ReviewDecision(status authorizationv1.SubjectAccessReviewStatus) (authorizer.Decision, string, error) {
	var evaluation error
	if status.EvaluationError != "" {
		evaluation = fmt.Errorf("access review evaluation error: %s", status.EvaluationError)
	}
	switch {
	case status.Allowed && status.Denied:
		return authorizer.DecisionDeny, status.Reason, errors.Join(errors.New("access review returned both allow and deny"), evaluation)
	case status.Denied:
		return authorizer.DecisionDeny, status.Reason, evaluation
	case status.Allowed:
		return authorizer.DecisionAllow, status.Reason, evaluation
	default:
		return authorizer.DecisionNoOpinion, status.Reason, evaluation
	}
}

// RequireAllowed passes only when every decision is Allow. Refusals are joined
// Forbidden errors, so apierrors.IsForbidden holds. A failed review, or an
// error beside Deny or NoOpinion, is returned as a failure instead, which the
// API server would answer with an internal error. An error beside Allow is
// logged and does not refuse.
func RequireAllowed(ctx context.Context, authz authorizer.UnconditionalAuthorizer, attributes ...authorizer.Attributes) error {
	if authz == nil {
		return errors.New("authorizer is required")
	}
	if len(attributes) == 0 {
		return errors.New("authorization attributes are required")
	}
	var refusals, failures []error
	for _, attribute := range attributes {
		if attribute == nil {
			failures = append(failures, errors.New("authorization attributes are required"))
			continue
		}
		allowed, reason, err := decide(ctx, authz, attribute)
		switch {
		case err != nil:
			failures = append(failures, err)
		case !allowed:
			refusals = append(refusals, forbidden(attribute, reason))
		}
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	return errors.Join(refusals...)
}

// NamespaceScope is where a request is allowed: everywhere, or only in the
// listed namespaces. The zero value allows nothing.
type NamespaceScope struct {
	All        bool
	Namespaces []string
}

// AuthorizedNamespaces decides attributes once cluster-wide, then, if that is
// not allowed, once per namespace. attributes' own namespace is ignored.
// Namespaces keep the order of namespaces.
func AuthorizedNamespaces(ctx context.Context, authz authorizer.UnconditionalAuthorizer, attributes authorizer.AttributesRecord, namespaces []string) (NamespaceScope, error) {
	if authz == nil {
		return NamespaceScope{}, errors.New("authorizer is required")
	}
	attributes.Namespace = ""
	allowed, _, err := decide(ctx, authz, attributes)
	if err != nil {
		return NamespaceScope{}, err
	}
	if allowed {
		return NamespaceScope{All: true}, nil
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	permitted := make([]bool, len(namespaces))
	limit := make(chan struct{}, namespaceReviewConcurrency)
	var wait sync.WaitGroup
	for i, namespace := range namespaces {
		namespaced := attributes
		namespaced.Namespace = namespace
		limit <- struct{}{}
		wait.Go(func() {
			defer func() { <-limit }()
			if ctx.Err() != nil {
				return
			}
			allowed, _, err := decide(ctx, authz, namespaced)
			if err != nil {
				cancel(err)
				return
			}
			permitted[i] = allowed
		})
	}
	wait.Wait()
	if err := context.Cause(ctx); err != nil {
		return NamespaceScope{}, err
	}
	var scope NamespaceScope
	for i, namespace := range namespaces {
		if permitted[i] {
			scope.Namespaces = append(scope.Namespaces, namespace)
		}
	}
	return scope, nil
}

// decide reports whether attributes are allowed. err is non-nil only when the
// decision is not Allow and the authorizer could not decide.
func decide(ctx context.Context, authz authorizer.UnconditionalAuthorizer, attributes authorizer.Attributes) (bool, string, error) {
	decision, reason, err := authz.Authorize(ctx, attributes)
	if decision == authorizer.DecisionAllow {
		if err != nil {
			slog.WarnContext(ctx, "authorization allowed beside an error", "request", describe(attributes), "error", err)
		}
		return true, reason, nil
	}
	if err != nil {
		return false, reason, fmt.Errorf("authorize %s: %w", describe(attributes), err)
	}
	return false, reason, nil
}

func forbidden(attributes authorizer.Attributes, reason string) error {
	message := "cannot " + describe(attributes)
	if reason != "" {
		message += ": " + reason
	}
	if !attributes.IsResourceRequest() {
		return apierrors.NewForbidden(schema.GroupResource{}, attributes.GetPath(), errors.New(message))
	}
	resource := attributes.GetResource()
	if attributes.GetSubresource() != "" {
		resource += "/" + attributes.GetSubresource()
	}
	return apierrors.NewForbidden(schema.GroupResource{Group: attributes.GetAPIGroup(), Resource: resource}, attributes.GetName(), errors.New(message))
}

func describe(attributes authorizer.Attributes) string {
	if !attributes.IsResourceRequest() {
		return fmt.Sprintf("%s path %q", attributes.GetVerb(), attributes.GetPath())
	}
	var description strings.Builder
	description.WriteString(attributes.GetVerb())
	description.WriteString(" ")
	description.WriteString(attributes.GetResource())
	if attributes.GetSubresource() != "" {
		description.WriteString("/" + attributes.GetSubresource())
	}
	if attributes.GetAPIGroup() != "" {
		description.WriteString("." + attributes.GetAPIGroup())
	}
	if attributes.GetName() != "" {
		fmt.Fprintf(&description, " %q", attributes.GetName())
	}
	if attributes.GetNamespace() != "" {
		fmt.Fprintf(&description, " in namespace %q", attributes.GetNamespace())
	}
	return description.String()
}
