package controller

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"

	registryv1alpha1 "github.com/nguiland/platform-apps-forgejo-registry-provisioner/api/v1alpha1"
	"github.com/nguiland/platform-apps-forgejo-registry-provisioner/internal/config"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type mavenSettings struct {
	XMLName        xml.Name            `xml:"settings"`
	XMLNS          string              `xml:"xmlns,attr"`
	Servers        mavenServers        `xml:"servers"`
	Profiles       mavenProfiles       `xml:"profiles"`
	ActiveProfiles mavenActiveProfiles `xml:"activeProfiles"`
}
type mavenServers struct {
	Items []mavenServer `xml:"server"`
}
type mavenServer struct {
	ID       string `xml:"id"`
	Username string `xml:"username"`
	Password string `xml:"password"`
}
type mavenProfiles struct {
	Items []mavenProfile `xml:"profile"`
}
type mavenProfile struct {
	ID                 string                  `xml:"id"`
	Repositories       mavenRepositories       `xml:"repositories"`
	PluginRepositories mavenPluginRepositories `xml:"pluginRepositories"`
}
type mavenRepositories struct {
	Items []mavenRepository `xml:"repository"`
}
type mavenPluginRepositories struct {
	Items []mavenRepository `xml:"pluginRepository"`
}
type mavenRepository struct {
	ID        string      `xml:"id"`
	URL       string      `xml:"url"`
	Releases  mavenPolicy `xml:"releases"`
	Snapshots mavenPolicy `xml:"snapshots"`
}
type mavenPolicy struct {
	Enabled bool `xml:"enabled"`
}
type mavenActiveProfiles struct {
	Items []string `xml:"activeProfile"`
}

func mavenSecret(
	resource *registryv1alpha1.ForgejoRegistryCredentials,
	identity namespaceIdentity,
	pat string,
	cfg config.Config,
	sharedOrganizations []string,
) (*corev1.Secret, error) {
	serverID := resource.Spec.Outputs.Maven.ServerID
	if serverID == "" {
		serverID = mavenServerID
	}
	settings := mavenSettings{XMLNS: "http://maven.apache.org/SETTINGS/1.2.0"}
	profile := mavenProfile{ID: "forgejo-registry"}
	seenRepositoryURLs := make(map[string]struct{})
	for _, endpoint := range cfg.Registry.Endpoints {
		base := strings.TrimRight(endpoint.URL, "/")
		tenantID := serverID + "-" + endpoint.ID
		settings.Servers.Items = append(settings.Servers.Items, mavenServer{ID: tenantID, Username: identity.Account, Password: pat})
		owners := []struct{ name, id string }{{identity.Organization, tenantID}}
		for _, sharedOrganization := range sharedOrganizations {
			if strings.EqualFold(sharedOrganization, identity.Organization) {
				continue
			}
			sharedID := sharedMavenServerIDPrefix + "-" + sharedOrganization + "-" + endpoint.ID
			settings.Servers.Items = append(settings.Servers.Items, mavenServer{ID: sharedID, Username: identity.Account, Password: pat})
			owners = append(owners, struct{ name, id string }{sharedOrganization, sharedID})
		}
		for _, owner := range owners {
			repositoryURL := fmt.Sprintf("%s/api/packages/%s/maven", base, owner.name)
			if _, exists := seenRepositoryURLs[repositoryURL]; exists {
				continue
			}
			seenRepositoryURLs[repositoryURL] = struct{}{}
			repository := mavenRepository{
				ID:        owner.id,
				URL:       repositoryURL,
				Releases:  mavenPolicy{Enabled: true},
				Snapshots: mavenPolicy{Enabled: true},
			}
			profile.Repositories.Items = append(profile.Repositories.Items, repository)
			profile.PluginRepositories.Items = append(profile.PluginRepositories.Items, repository)
		}
	}
	settings.Profiles.Items = []mavenProfile{profile}
	settings.ActiveProfiles.Items = []string{profile.ID}
	var buffer bytes.Buffer
	buffer.WriteString(xml.Header)
	encoder := xml.NewEncoder(&buffer)
	encoder.Indent("", "  ")
	if err := encoder.Encode(settings); err != nil {
		return nil, fmt.Errorf("Could not encode Maven settings: %w", err)
	}
	name := resource.Spec.Outputs.Maven.SecretName
	if name == "" {
		name = mavenSecretName
	}
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: resource.Namespace,
		},
		Type: corev1.SecretTypeOpaque,
		Data: map[string][]byte{"settings.xml": buffer.Bytes()},
	}, nil
}
