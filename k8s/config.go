package k8s

import (
	"fmt"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// RESTConfigOptions selects where to load a Kubernetes REST configuration.
type RESTConfigOptions struct {
	// KubeconfigPath overrides client-go's default kubeconfig search.
	KubeconfigPath string
	// ContextName overrides the kubeconfig's current context.
	ContextName string
	// InCluster selects the pod's ServiceAccount credentials.
	InCluster bool
}

// LoadRESTConfig uses client-go's default loading rules and in-cluster
// fallback. An explicit path or context is loaded without that fallback.
// InCluster overrides kubeconfig loading entirely.
func LoadRESTConfig(options RESTConfigOptions) (*rest.Config, error) {
	if options.InCluster {
		config, err := rest.InClusterConfig()
		if err != nil {
			return nil, fmt.Errorf("in-cluster config: %w", err)
		}
		return config, nil
	}

	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = options.KubeconfigPath
	overrides := &clientcmd.ConfigOverrides{}
	implicit := options.KubeconfigPath == "" && options.ContextName == ""
	var loader clientcmd.ClientConfig
	if implicit {
		loader = clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, overrides)
	} else {
		config, err := rules.Load()
		if err != nil {
			return nil, fmt.Errorf("kubeconfig: %w", err)
		}
		loader = clientcmd.NewNonInteractiveClientConfig(*config, options.ContextName, overrides, rules)
	}
	config, err := loader.ClientConfig()
	if err == nil {
		return config, nil
	}
	if implicit {
		if inCluster, fallbackErr := rest.InClusterConfig(); fallbackErr == nil {
			return inCluster, nil
		}
	}
	return nil, fmt.Errorf("kubeconfig: %w", err)
}
