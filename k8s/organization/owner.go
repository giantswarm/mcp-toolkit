package organization

import (
	"k8s.io/apimachinery/pkg/util/validation"
)

// The names of a tool's owner arguments. Every Giant Swarm manager names the
// owner of what a call acts on with these two, never with a namespace.
const (
	ArgOrganization = "organization"
	ArgPublic       = "public"
)

// The descriptions of the owner arguments, for a tool's input schema. A tool
// may add what the owner means for its own objects after them.
const (
	OrganizationDescription = "The organization's name (its Organization). Omit for the platform."
	PublicDescription       = "With organization: its public namespace, shared with every person on the installation, in place of its own (default false)."
)

// Owner is who an object belongs to: an organization, an organization's
// public namespace, or the platform, the zero value. A tool takes it as its
// organization and public arguments.
type Owner struct {
	// Organization is the name of the organization's Organization; empty for
	// the platform.
	Organization string `json:"organization,omitempty" jsonschema:"The organization's name (its Organization). Omit for the platform."`
	// Public selects the organization's public namespace in place of its own.
	// Only with Organization.
	Public bool `json:"public,omitempty" jsonschema:"With organization: its public namespace, shared with every person on the installation, in place of its own (default false)."`
}

// IsPlatform reports whether the owner is the platform.
func (o Owner) IsPlatform() bool { return o.Organization == "" }

// Validate refuses Public without Organization and an Organization that is
// not the name of an Organization, as ErrInvalid.
func (o Owner) Validate() error {
	if o.IsPlatform() {
		if o.Public {
			return errorf(ErrInvalid, "public needs organization: it chooses that organization's public namespace; without organization the call acts on the platform's objects")
		}
		return nil
	}
	if msgs := validation.IsDNS1123Subdomain(o.Organization); len(msgs) > 0 {
		return errorf(ErrInvalid, "organization %q is not the name of an Organization", o.Organization)
	}
	return nil
}

// OwnerFromArguments reads the owner arguments of a tool call, as an MCP SDK
// hands them over: organization a string, public a boolean, both optional. A
// value of another type, or an owner Validate refuses, is ErrInvalid.
func OwnerFromArguments(args map[string]any) (Owner, error) {
	var o Owner
	if v, ok := args[ArgOrganization]; ok && v != nil {
		s, ok := v.(string)
		if !ok {
			return Owner{}, errorf(ErrInvalid, "%s must be a string, not %T", ArgOrganization, v)
		}
		o.Organization = s
	}
	if v, ok := args[ArgPublic]; ok && v != nil {
		b, ok := v.(bool)
		if !ok {
			return Owner{}, errorf(ErrInvalid, "%s must be a boolean, not %T", ArgPublic, v)
		}
		o.Public = b
	}
	if err := o.Validate(); err != nil {
		return Owner{}, err
	}
	return o, nil
}
