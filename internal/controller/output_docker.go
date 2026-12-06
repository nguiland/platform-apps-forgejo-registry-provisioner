package controller

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	registryv1alpha1 "github.com/nguiland/platform-apps-forgejo-registry-provisioner/api/v1alpha1"
	"github.com/nguiland/platform-apps-forgejo-registry-provisioner/internal/config"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type dockerConfig struct {
	Auths map[string]dockerAuth `json:"auths"`
}
type dockerAuth struct {
	Auth string `json:"auth"`
}

func dockerSecret(
	resource *registryv1alpha1.ForgejoRegistryCredentials,
	identity namespaceIdentity,
	pat string,
	endpoints []config.Endpoint,
) (*corev1.Secret, error) {
	auths := make(map[string]dockerAuth, len(endpoints))
	encoded := base64.StdEncoding.EncodeToString([]byte(identity.Account + ":" + pat))
	for _, endpoint := range endpoints {
		parsed, _ := url.Parse(endpoint.URL)
		host := strings.ToLower(parsed.Host)
		auths[host] = dockerAuth{Auth: encoded}
	}
	data, err := json.Marshal(dockerConfig{Auths: auths})
	if err != nil {
		return nil, fmt.Errorf("Could not encode Docker config: %w", err)
	}
	name := resource.Spec.Outputs.Docker.SecretName
	if name == "" {
		name = dockerSecretName
	}
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: resource.Namespace,
		},
		Type: corev1.SecretTypeDockerConfigJson,
		Data: map[string][]byte{corev1.DockerConfigJsonKey: data},
	}, nil
}
