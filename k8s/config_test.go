package k8s

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/client-go/rest"
)

func TestLoadRESTConfig(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "kubeconfig")
	require.NoError(t, os.WriteFile(path, []byte(`
apiVersion: v1
kind: Config
clusters:
- name: first
  cluster: {server: https://first.example.test}
- name: second
  cluster: {server: https://second.example.test}
contexts:
- name: first
  context: {cluster: first, user: test}
- name: second
  context: {cluster: second, user: test}
current-context: first
users:
- name: test
  user: {token: test-token}
`), 0o600))
	t.Setenv("KUBECONFIG", path)

	config, err := LoadRESTConfig(RESTConfigOptions{})
	require.NoError(t, err)
	require.Equal(t, "https://first.example.test", config.Host)

	contextsPath := filepath.Join(directory, "contexts")
	require.NoError(t, os.WriteFile(contextsPath, []byte(`
apiVersion: v1
kind: Config
contexts:
- name: merged
  context: {cluster: second, user: test}
`), 0o600))
	t.Setenv("KUBECONFIG", path+string(os.PathListSeparator)+contextsPath)
	config, err = LoadRESTConfig(RESTConfigOptions{ContextName: "merged"})
	require.NoError(t, err)
	require.Equal(t, "https://second.example.test", config.Host)
	require.Equal(t, "test-token", config.BearerToken)

	config, err = LoadRESTConfig(RESTConfigOptions{KubeconfigPath: path, ContextName: "second"})
	require.NoError(t, err)
	require.Equal(t, "https://second.example.test", config.Host)
	require.Equal(t, "test-token", config.BearerToken)

	_, err = LoadRESTConfig(RESTConfigOptions{KubeconfigPath: path, ContextName: "merged"})
	require.ErrorContains(t, err, "merged")

	_, err = LoadRESTConfig(RESTConfigOptions{ContextName: "unknown"})
	require.ErrorContains(t, err, "unknown")
	_, err = LoadRESTConfig(RESTConfigOptions{KubeconfigPath: path + ".missing"})
	require.ErrorContains(t, err, ".missing")

	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	_, err = LoadRESTConfig(RESTConfigOptions{KubeconfigPath: path, InCluster: true})
	require.ErrorIs(t, err, rest.ErrNotInCluster)
}
