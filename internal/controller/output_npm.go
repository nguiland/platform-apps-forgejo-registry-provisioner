package controller

import (
	"fmt"
	"net/url"
	"strings"

	registryv1alpha1 "github.com/nguiland/platform-apps-forgejo-registry-provisioner/api/v1alpha1"
	"github.com/nguiland/platform-apps-forgejo-registry-provisioner/internal/config"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func npmSecret(
	resource *registryv1alpha1.ForgejoRegistryCredentials,
	identity namespaceIdentity,
	pat string,
	endpoints []config.Endpoint,
	sharedOrganizations []string,
) (*corev1.Secret, error) {
	var lines []string
	seenLines := make(map[string]struct{})
	for _, endpoint := range endpoints {
		parsed, _ := url.Parse(endpoint.URL)
		host := strings.ToLower(parsed.Host)
		owners := []string{identity.Organization}
		for _, owner := range sharedOrganizations {
			if strings.EqualFold(owner, identity.Organization) {
				continue
			}
			owners = append(owners, owner)
		}
		for _, owner := range owners {
			line := fmt.Sprintf("//%s/api/packages/%s/npm/:_authToken=%s", host, owner, pat)
			if _, exists := seenLines[line]; exists {
				continue
			}
			seenLines[line] = struct{}{}
			lines = append(lines, line)
		}
	}
	name := resource.Spec.Outputs.NPM.SecretName
	if name == "" {
		name = npmSecretName
	}
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: resource.Namespace,
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{".npmrc": []byte(strings.Join(lines, "\n") + "\n")},
	}, nil
}
