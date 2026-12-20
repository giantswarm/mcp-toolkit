package k8s

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apiserver/pkg/authentication/user"
	"k8s.io/apiserver/pkg/authorization/authorizer"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// reservedPrefix starts the users and groups Kubernetes assigns itself:
// ServiceAccounts, nodes, system:masters. Impersonation RBAC cannot exclude
// them by name, so a person never maps to one.
const reservedPrefix = "system:"

// ErrReservedIdentity is returned when claims map to a user or group that
// Kubernetes reserves for itself.
var ErrReservedIdentity = errors.New("the claims map to a user or group reserved for Kubernetes")

// ClaimMappings is the part of a structured authentication issuer's
// claimMappings (apiserver.config.k8s.io/v1 AuthenticationConfiguration
// jwt[].claimMappings) that maps a username and groups claim, with the same
// JSON names, so an API server's mapping is copied as it is written there.
// Expressions, uid and extra have no field: decode with unknown fields
// refused, so a mapping cannot silently differ from the API server's.
type ClaimMappings struct {
	Username PrefixedClaim `json:"username"`
	Groups   PrefixedClaim `json:"groups"`
}

// PrefixedClaim is a claim and the prefix put before its value. As in the
// API server, a mapped claim needs a prefix; "" is none.
type PrefixedClaim struct {
	Claim  string  `json:"claim"`
	Prefix *string `json:"prefix,omitempty"`
}

// ValidateClaimMappings needs a username claim with a prefix, and a prefix
// beside a groups claim.
func ValidateClaimMappings(mappings ClaimMappings) error {
	switch {
	case mappings.Username.Claim == "":
		return errors.New("claimMappings.username.claim is required")
	case mappings.Username.Prefix == nil:
		return errors.New("claimMappings.username.prefix is required; set it to \"\" for none")
	case mappings.Groups.Claim != "" && mappings.Groups.Prefix == nil:
		return errors.New("claimMappings.groups.prefix is required with a groups claim; set it to \"\" for none")
	case mappings.Groups.Claim == "" && mappings.Groups.Prefix != nil && *mappings.Groups.Prefix != "":
		return errors.New("claimMappings.groups.prefix needs claimMappings.groups.claim")
	}
	return nil
}

// UserFromClaims returns the user a Kubernetes API server's JWT authenticator
// gives a token with these claims under mappings, with system:authenticated
// added as the API server adds it. The caller verifies the token first. A
// username claim of email needs email_verified true, stricter than the API
// server, which also accepts a token without email_verified. Claims that map
// to a user or group starting with system: return ErrReservedIdentity.
func UserFromClaims(mappings ClaimMappings, claims map[string]any) (user.Info, error) {
	if err := ValidateClaimMappings(mappings); err != nil {
		return nil, err
	}
	name, _ := claims[mappings.Username.Claim].(string)
	if name == "" {
		return nil, fmt.Errorf("the token has no %q claim", mappings.Username.Claim)
	}
	if mappings.Username.Claim == "email" {
		if verified, _ := claims["email_verified"].(bool); !verified {
			return nil, errors.New("the token's email is not verified")
		}
	}
	info := &user.DefaultInfo{Name: *mappings.Username.Prefix + name}
	if strings.HasPrefix(info.Name, reservedPrefix) {
		return nil, ErrReservedIdentity
	}
	if mappings.Groups.Claim != "" {
		groups, err := groupsClaim(claims[mappings.Groups.Claim], mappings.Groups.Claim)
		if err != nil {
			return nil, err
		}
		for _, group := range groups {
			group = *mappings.Groups.Prefix + group
			if strings.HasPrefix(group, reservedPrefix) {
				return nil, ErrReservedIdentity
			}
			info.Groups = append(info.Groups, group)
		}
	}
	slices.Sort(info.Groups)
	info.Groups = append(slices.Compact(info.Groups), user.AllAuthenticated)
	return info, nil
}

// groupsClaim reads a groups claim the way the API server does: a string or a
// list of strings.
func groupsClaim(value any, claim string) ([]string, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case string:
		return []string{typed}, nil
	case []string:
		return typed, nil
	case []any:
		groups := make([]string, 0, len(typed))
		for _, item := range typed {
			group, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("the %q claim holds a group that is not a string", claim)
			}
			groups = append(groups, group)
		}
		return groups, nil
	}
	return nil, fmt.Errorf("the %q claim is neither a string nor a list of strings", claim)
}

// ImpersonatedConfig is a copy of base, which keeps the application's own
// credentials, that impersonates info: its name, UID, groups and extra. The
// groups system:authenticated and system:unauthenticated are not sent, as the
// API server adds the first to every impersonated user itself. With
// constrained impersonation (Kubernetes 1.36 and later) the application needs
// impersonate:user-info on the users and groups, plus impersonate-on:user-info
// rules for what it may do as them.
func ImpersonatedConfig(base *rest.Config, info user.Info) (*rest.Config, error) {
	if base == nil || base.Host == "" {
		return nil, errors.New("kubernetes endpoint configuration is required")
	}
	if info == nil || info.GetName() == "" {
		return nil, errors.New("a user to impersonate is required")
	}
	config := rest.CopyConfig(base)
	config.Impersonate = rest.ImpersonationConfig{
		UserName: info.GetName(),
		UID:      info.GetUID(),
		Groups:   slices.DeleteFunc(slices.Clone(info.GetGroups()), func(group string) bool { return group == user.AllAuthenticated || group == user.AllUnauthenticated }),
		Extra:    info.GetExtra(),
	}
	return config, nil
}

// SubjectAuthorizer decides for info through a SubjectAccessReview the client
// creates, so the client needs create on subjectaccessreviews. Attributes
// that name another user are refused. Field and label selectors are not sent,
// so the decision is for the broader request. Decisions are not cached.
func SubjectAuthorizer(client kubernetes.Interface, info user.Info) authorizer.Authorizer {
	return authorizer.AuthorizerFunc(func(ctx context.Context, attributes authorizer.Attributes) (authorizer.Decision, string, error) {
		if client == nil || info == nil || info.GetName() == "" {
			return authorizer.DecisionNoOpinion, "", errors.New("a kubernetes client and a user are required")
		}
		if attributes == nil {
			return authorizer.DecisionNoOpinion, "", errors.New("authorization attributes are required")
		}
		if named := attributes.GetUser(); named != nil && named.GetName() != info.GetName() {
			return authorizer.DecisionNoOpinion, "", errors.New("attributes name another user")
		}
		spec := authorizationv1.SubjectAccessReviewSpec{User: info.GetName(), UID: info.GetUID(), Groups: info.GetGroups()}
		if extra := info.GetExtra(); len(extra) > 0 {
			spec.Extra = make(map[string]authorizationv1.ExtraValue, len(extra))
			for key, values := range extra {
				spec.Extra[key] = authorizationv1.ExtraValue(values)
			}
		}
		spec.ResourceAttributes, spec.NonResourceAttributes = reviewAttributes(attributes)
		ctx, cancel := context.WithTimeout(ctx, reviewTimeout)
		defer cancel()
		review, err := client.AuthorizationV1().SubjectAccessReviews().Create(ctx, &authorizationv1.SubjectAccessReview{Spec: spec}, metav1.CreateOptions{})
		if err != nil {
			return authorizer.DecisionNoOpinion, "", fmt.Errorf("subject access review: %w", err)
		}
		return ReviewDecision(review.Status)
	})
}
