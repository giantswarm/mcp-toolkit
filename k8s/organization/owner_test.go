package organization

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOwnerFromArguments(t *testing.T) {
	tests := []struct {
		name      string
		args      map[string]any
		want      Owner
		wantError bool
	}{
		{name: "no arguments: the platform", args: map[string]any{}, want: Owner{}},
		{name: "nil arguments: the platform", args: nil, want: Owner{}},
		{name: "null values: the platform", args: map[string]any{ArgOrganization: nil, ArgPublic: nil}, want: Owner{}},
		{name: "an organization", args: map[string]any{ArgOrganization: acme}, want: Owner{Organization: acme}},
		{name: "an organization's public namespace", args: map[string]any{ArgOrganization: acme, ArgPublic: true}, want: Owner{Organization: acme, Public: true}},
		{name: "public false", args: map[string]any{ArgOrganization: acme, ArgPublic: false}, want: Owner{Organization: acme}},
		{name: "public without organization", args: map[string]any{ArgPublic: true}, wantError: true},
		{name: "organization not a string", args: map[string]any{ArgOrganization: 3}, wantError: true},
		{name: "public not a boolean", args: map[string]any{ArgOrganization: acme, ArgPublic: "true"}, wantError: true},
		{name: "organization not a name", args: map[string]any{ArgOrganization: "Acme Corp"}, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := OwnerFromArguments(tt.args)
			if tt.wantError {
				require.ErrorIs(t, err, ErrInvalid)
				require.NotContains(t, err.Error(), ErrInvalid.Error(), "the text is only the detail")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestOwnerIsPlatform(t *testing.T) {
	require.True(t, Owner{}.IsPlatform())
	require.False(t, Owner{Organization: acme}.IsPlatform())
	require.False(t, Owner{Organization: acme, Public: true}.IsPlatform())
}

func TestOwnerJSONUsesTheArgumentNames(t *testing.T) {
	data, err := json.Marshal(Owner{Organization: acme, Public: true})
	require.NoError(t, err)
	require.JSONEq(t, `{"`+ArgOrganization+`":"`+acme+`","`+ArgPublic+`":true}`, string(data))

	data, err = json.Marshal(Owner{})
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(data), "the platform names no owner arguments")
}

func TestOwnerSchemaTagsAreTheDescriptions(t *testing.T) {
	typ := reflect.TypeFor[Owner]()
	organization, _ := typ.FieldByName("Organization")
	public, _ := typ.FieldByName("Public")
	require.Equal(t, OrganizationDescription, organization.Tag.Get("jsonschema"))
	require.Equal(t, PublicDescription, public.Tag.Get("jsonschema"))
}
