package k8s

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	authenticationv1 "k8s.io/api/authentication/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apiserver/pkg/authentication/user"
	"k8s.io/apiserver/pkg/authorization/authorizer"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	clienttesting "k8s.io/client-go/testing"
)

const (
	claimEmail      = "email"
	claimGroups     = "groups"
	claimSubject    = "sub"
	teamA           = "team-a"
	teamB           = "team-b"
	aliceEmail      = "alice@example.test"
	resourceSecrets = "secrets"
	teamSecrets     = "team-a-secrets"
)

func emailMappings(groupsPrefix string) ClaimMappings {
	return ClaimMappings{
		Username: PrefixedClaim{Claim: claimEmail, Prefix: new("")},
		Groups:   PrefixedClaim{Claim: claimGroups, Prefix: new(groupsPrefix)},
	}
}

func TestUserFromClaimsMapsAsTheAPIServer(t *testing.T) {
	claims := func() map[string]any {
		return map[string]any{claimSubject: "CgVhbGljZQ", "email": aliceEmail, "email_verified": true, claimGroups: []any{teamB, teamA, teamB}}
	}
	subject := ClaimMappings{
		Username: PrefixedClaim{Claim: claimSubject, Prefix: new("oidc:")},
		Groups:   PrefixedClaim{Claim: claimGroups, Prefix: new("oidc:")},
	}
	for name, test := range map[string]struct {
		mappings ClaimMappings
		change   func(map[string]any)
		want     *user.DefaultInfo
		err      error
	}{
		"email and groups without prefixes": {mappings: emailMappings(""), want: &user.DefaultInfo{Name: aliceEmail, Groups: []string{teamA, teamB, user.AllAuthenticated}}},
		"subject and prefixed groups":       {mappings: subject, want: &user.DefaultInfo{Name: "oidc:CgVhbGljZQ", Groups: []string{"oidc:team-a", "oidc:team-b", user.AllAuthenticated}}},
		"one group as a string":             {mappings: emailMappings(""), change: func(c map[string]any) { c[claimGroups] = teamA }, want: &user.DefaultInfo{Name: aliceEmail, Groups: []string{teamA, user.AllAuthenticated}}},
		"no groups claim mapped": {mappings: ClaimMappings{Username: PrefixedClaim{Claim: claimEmail, Prefix: new("")}},
			want: &user.DefaultInfo{Name: aliceEmail, Groups: []string{user.AllAuthenticated}}},
		"unverified email":                 {mappings: emailMappings(""), change: func(c map[string]any) { c["email_verified"] = false }},
		"email without email_verified":     {mappings: emailMappings(""), change: func(c map[string]any) { delete(c, "email_verified") }},
		"no username claim":                {mappings: emailMappings(""), change: func(c map[string]any) { delete(c, "email") }},
		"a group that is not a string":     {mappings: emailMappings(""), change: func(c map[string]any) { c[claimGroups] = []any{teamA, 7} }},
		"a reserved group":                 {mappings: emailMappings(""), change: func(c map[string]any) { c[claimGroups] = []any{"system:masters"} }, err: ErrReservedIdentity},
		"a prefix making a reserved group": {mappings: emailMappings("system:"), err: ErrReservedIdentity},
	} {
		t.Run(name, func(t *testing.T) {
			token := claims()
			if test.change != nil {
				test.change(token)
			}
			info, err := UserFromClaims(test.mappings, token)
			if test.want == nil {
				require.Error(t, err)
				if test.err != nil {
					require.ErrorIs(t, err, test.err)
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.want, info)
		})
	}
	_, err := UserFromClaims(ClaimMappings{Username: PrefixedClaim{Claim: claimSubject, Prefix: new("")}}, map[string]any{claimSubject: "system:admin"})
	require.ErrorIs(t, err, ErrReservedIdentity)
}

func TestValidateClaimMappingsNeedsPrefixes(t *testing.T) {
	require.NoError(t, ValidateClaimMappings(emailMappings("")))
	for name, change := range map[string]func(*ClaimMappings){
		"no username claim":            func(m *ClaimMappings) { m.Username.Claim = "" },
		"no username prefix":           func(m *ClaimMappings) { m.Username.Prefix = nil },
		"no groups prefix":             func(m *ClaimMappings) { m.Groups.Prefix = nil },
		"a groups prefix but no claim": func(m *ClaimMappings) { m.Groups.Claim = ""; m.Groups.Prefix = new("oidc:") },
	} {
		t.Run(name, func(t *testing.T) {
			mappings := emailMappings("")
			change(&mappings)
			require.Error(t, ValidateClaimMappings(mappings))
		})
	}
}

func TestClaimMappingsDecodeAsTheAPIServerWritesThem(t *testing.T) {
	var mappings ClaimMappings
	decoder := json.NewDecoder(strings.NewReader(`{"username":{"claim":"email","prefix":""},"groups":{"claim":"groups","prefix":"oidc:"}}`))
	decoder.DisallowUnknownFields()
	require.NoError(t, decoder.Decode(&mappings))
	require.Equal(t, ClaimMappings{Username: PrefixedClaim{Claim: claimEmail, Prefix: new("")}, Groups: PrefixedClaim{Claim: claimGroups, Prefix: new("oidc:")}}, mappings)
	decoder = json.NewDecoder(strings.NewReader(`{"username":{"expression":"claims.email"}}`))
	decoder.DisallowUnknownFields()
	require.Error(t, decoder.Decode(&mappings), "an expression is refused, not ignored")
}

func TestImpersonatedConfigSendsThePersonOnTheApplicationsCredentials(t *testing.T) {
	headers := make(chan http.Header, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		headers <- request.Header.Clone()
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"kind":"Secret","apiVersion":"v1","metadata":{"name":"probe","namespace":"tenant"}}`))
	}))
	defer server.Close()
	base := &rest.Config{Host: server.URL, BearerToken: "application-token"}
	info := &user.DefaultInfo{Name: aliceEmail, Groups: []string{teamA, user.AllAuthenticated}, Extra: map[string][]string{"example.test/trace": {"t1"}}}

	config, err := ImpersonatedConfig(base, info)
	require.NoError(t, err)
	require.Empty(t, base.Impersonate.UserName, "base is not changed")
	clientset, err := kubernetes.NewForConfig(config)
	require.NoError(t, err)
	_, err = clientset.CoreV1().Secrets("tenant").Create(t.Context(), &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "probe"}}, metav1.CreateOptions{})
	require.NoError(t, err)
	sent := <-headers
	require.Equal(t, "Bearer application-token", sent.Get("Authorization"))
	require.Equal(t, aliceEmail, sent.Get("Impersonate-User"))
	require.Equal(t, []string{teamA}, sent.Values("Impersonate-Group"), "the API server adds system:authenticated itself")
	require.Equal(t, "t1", sent.Get("Impersonate-Extra-Example.test%2ftrace"))

	_, err = ImpersonatedConfig(base, &user.DefaultInfo{})
	require.Error(t, err)
	_, err = ImpersonatedConfig(nil, info)
	require.Error(t, err)
}

func TestSubjectAuthorizerReviewsTheUser(t *testing.T) {
	client := fake.NewClientset()
	var spec authorizationv1.SubjectAccessReviewSpec
	client.PrependReactor("create", "subjectaccessreviews", func(action clienttesting.Action) (bool, runtime.Object, error) {
		review := action.(clienttesting.CreateAction).GetObject().(*authorizationv1.SubjectAccessReview)
		spec = review.Spec
		review.Status.Allowed = true
		return true, review, nil
	})
	info := &user.DefaultInfo{Name: aliceEmail, UID: "u1", Groups: []string{teamA, user.AllAuthenticated}, Extra: map[string][]string{"k": {"v"}}}
	decision, _, err := SubjectAuthorizer(client, info).Authorize(t.Context(), authorizer.AttributesRecord{Verb: verbUpdate, Namespace: "tenant", APIVersion: "v1", Resource: resourceSecrets, Name: "key", ResourceRequest: true})
	require.NoError(t, err)
	require.Equal(t, authorizer.DecisionAllow, decision)
	require.Equal(t, authorizationv1.SubjectAccessReviewSpec{
		User: aliceEmail, UID: "u1", Groups: []string{teamA, user.AllAuthenticated}, Extra: map[string]authorizationv1.ExtraValue{"k": {"v"}},
		ResourceAttributes: &authorizationv1.ResourceAttributes{Namespace: "tenant", Verb: verbUpdate, Version: "v1", Resource: resourceSecrets, Name: "key"},
	}, spec)

	_, _, err = SubjectAuthorizer(client, info).Authorize(t.Context(), authorizer.AttributesRecord{User: &user.DefaultInfo{Name: "mallory"}, Verb: "get", ResourceRequest: true})
	require.Error(t, err, "attributes naming another user are refused")
}

// TestEnvtestConstrainedImpersonationWritesOnlyWhatTheRulesAllow proves the
// impersonation helpers against a real API server: an application with
// impersonate:user-info on users and groups, and impersonate-on:user-info
// create on Secrets in one namespace, writes a Secret there as a person whose
// group RBAC allows it, and is refused a read, another namespace, and a person
// without rights.
func TestEnvtestConstrainedImpersonationWritesOnlyWhatTheRulesAllow(t *testing.T) {
	cluster := requireAPIServer(t)
	admin, err := kubernetes.NewForConfig(cluster.admin)
	require.NoError(t, err)
	ctx := t.Context()
	const app, writable, other = "impersonator", "impersonation-writable", "impersonation-other"
	// envtest runs no controller manager, so the aggregated edit role is empty.
	_, err = admin.RbacV1().ClusterRoles().Create(ctx, &rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: teamSecrets}, Rules: []rbacv1.PolicyRule{
		{APIGroups: []string{""}, Resources: []string{resourceSecrets}, Verbs: []string{verbGet, verbCreate, verbUpdate}},
	}}, metav1.CreateOptions{})
	require.NoError(t, err)
	for _, namespace := range []string{writable, other} {
		_, err := admin.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: namespace}}, metav1.CreateOptions{})
		require.NoError(t, err)
		_, err = admin.RbacV1().RoleBindings(namespace).Create(ctx, &rbacv1.RoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: teamSecrets},
			RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: kindClusterRole, Name: teamSecrets},
			Subjects:   []rbacv1.Subject{{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "oidc:team-a"}},
		}, metav1.CreateOptions{})
		require.NoError(t, err)
	}
	_, err = admin.CoreV1().ServiceAccounts(envtestNamespace).Create(ctx, &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: app}}, metav1.CreateOptions{})
	require.NoError(t, err)
	subject := rbacv1.Subject{Kind: rbacv1.ServiceAccountKind, Name: app, Namespace: envtestNamespace}
	_, err = admin.RbacV1().ClusterRoles().Create(ctx, &rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: app}, Rules: []rbacv1.PolicyRule{
		{APIGroups: []string{"authentication.k8s.io"}, Resources: []string{"users", "groups"}, Verbs: []string{"impersonate:user-info"}},
		{APIGroups: []string{"authorization.k8s.io"}, Resources: []string{"subjectaccessreviews"}, Verbs: []string{"create"}},
	}}, metav1.CreateOptions{})
	require.NoError(t, err)
	_, err = admin.RbacV1().ClusterRoleBindings().Create(ctx, &rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: app}, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: kindClusterRole, Name: app}, Subjects: []rbacv1.Subject{subject}}, metav1.CreateOptions{})
	require.NoError(t, err)
	_, err = admin.RbacV1().ClusterRoles().Create(ctx, &rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: app + "-writer"}, Rules: []rbacv1.PolicyRule{
		{APIGroups: []string{""}, Resources: []string{resourceSecrets}, Verbs: []string{"impersonate-on:user-info:create"}},
	}}, metav1.CreateOptions{})
	require.NoError(t, err)
	_, err = admin.RbacV1().RoleBindings(writable).Create(ctx, &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: app + "-writer"}, RoleRef: rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: kindClusterRole, Name: app + "-writer"}, Subjects: []rbacv1.Subject{subject}}, metav1.CreateOptions{})
	require.NoError(t, err)
	expiration := int64(time.Hour / time.Second)
	token, err := admin.CoreV1().ServiceAccounts(envtestNamespace).CreateToken(ctx, app, &authenticationv1.TokenRequest{Spec: authenticationv1.TokenRequestSpec{ExpirationSeconds: &expiration}}, metav1.CreateOptions{})
	require.NoError(t, err)
	base := rest.AnonymousClientConfig(cluster.admin)
	base.BearerToken = token.Status.Token
	application, err := kubernetes.NewForConfig(base)
	require.NoError(t, err)

	person, err := UserFromClaims(ClaimMappings{
		Username: PrefixedClaim{Claim: claimSubject, Prefix: new("oidc:")},
		Groups:   PrefixedClaim{Claim: claimGroups, Prefix: new("oidc:")},
	}, map[string]any{claimSubject: "alice", claimGroups: []any{teamA}})
	require.NoError(t, err)
	secret := func(namespace string) *corev1.Secret {
		return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "impersonated", Namespace: namespace}, Type: corev1.SecretTypeOpaque}
	}
	asPerson := func(t *testing.T, info user.Info) kubernetes.Interface {
		t.Helper()
		config, err := ImpersonatedConfig(base, info)
		require.NoError(t, err)
		clientset, err := kubernetes.NewForConfig(config)
		require.NoError(t, err)
		return clientset
	}

	require.Eventually(t, func() bool {
		_, err := asPerson(t, person).CoreV1().Secrets(writable).Create(ctx, secret(writable), metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}})
		return err == nil
	}, 30*time.Second, 100*time.Millisecond, "the person writes where the application may act as them")
	decision, _, err := SubjectAuthorizer(application, person).Authorize(ctx, authorizer.AttributesRecord{Verb: verbCreate, Namespace: writable, APIVersion: "v1", Resource: resourceSecrets, ResourceRequest: true})
	require.NoError(t, err)
	require.Equal(t, authorizer.DecisionAllow, decision)

	_, err = asPerson(t, person).CoreV1().Secrets(writable).Create(ctx, secret(writable), metav1.CreateOptions{})
	require.NoError(t, err)
	_, err = asPerson(t, person).CoreV1().Secrets(writable).Get(ctx, "impersonated", metav1.GetOptions{})
	require.True(t, apierrors.IsForbidden(err), "no read as the person, though the person may read: %v", err)
	_, err = asPerson(t, person).CoreV1().Secrets(other).Create(ctx, secret(other), metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}})
	require.True(t, apierrors.IsForbidden(err), "no write where the application is not bound: %v", err)
	nobody := &user.DefaultInfo{Name: "oidc:mallory", Groups: []string{user.AllAuthenticated}}
	_, err = asPerson(t, nobody).CoreV1().Secrets(writable).Create(ctx, secret(writable), metav1.CreateOptions{DryRun: []string{metav1.DryRunAll}})
	require.True(t, apierrors.IsForbidden(err), "the person's own RBAC still decides: %v", err)
	decision, _, err = SubjectAuthorizer(application, nobody).Authorize(ctx, authorizer.AttributesRecord{Verb: verbCreate, Namespace: writable, APIVersion: "v1", Resource: resourceSecrets, ResourceRequest: true})
	require.NoError(t, err)
	require.NotEqual(t, authorizer.DecisionAllow, decision)
}
