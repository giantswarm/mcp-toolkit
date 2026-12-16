package k8s

import (
	"context"
	"errors"
	"fmt"

	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
)

// DiscoverResourceVersion returns the version of resource served by the API
// server. It checks the group's preferred version before its other advertised
// versions. Failed version lookups are returned if none of the remaining
// versions serves the resource.
func DiscoverResourceVersion(ctx context.Context, client discovery.DiscoveryInterface, resource schema.GroupResource) (string, error) {
	if client == nil || resource.Resource == "" {
		return "", fmt.Errorf("discovery client and resource name are required")
	}
	discoveryClient := discovery.ToDiscoveryInterfaceWithContext(client)
	groups, err := discoveryClient.ServerGroupsWithContext(ctx)
	if err != nil {
		return "", fmt.Errorf("discover API groups: %w", err)
	}

	for _, group := range groups.Groups {
		if group.Name != resource.Group {
			continue
		}
		preferred := group.PreferredVersion.Version
		var versions []string
		if preferred != "" {
			versions = append(versions, preferred)
		}
		for _, candidate := range group.Versions {
			if candidate.Version != preferred {
				versions = append(versions, candidate.Version)
			}
		}

		var lookupErrors []error
		for _, version := range versions {
			groupVersion := schema.GroupVersion{Group: group.Name, Version: version}
			resources, err := discoveryClient.ServerResourcesForGroupVersionWithContext(ctx, groupVersion.String())
			if err != nil {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				lookupErrors = append(lookupErrors, fmt.Errorf("discover %s: %w", groupVersion, err))
				continue
			}
			for _, served := range resources.APIResources {
				if served.Name == resource.Resource {
					return version, nil
				}
			}
		}
		if err := errors.Join(lookupErrors...); err != nil {
			return "", fmt.Errorf("discover %s: %w", resource, err)
		}
		break
	}
	return "", &meta.NoResourceMatchError{PartialResource: resource.WithVersion("")}
}
