package config

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestValidate_EndpointIDsAreDuplicated_ReturnError(t *testing.T) {
	cfg := validConfig()
	cfg.Registry.Endpoints[1].ID = cfg.Registry.Endpoints[0].ID
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want duplicate endpoint ID error")
	}
}

func TestValidate_EndpointHasPath_ReturnError(t *testing.T) {
	cfg := validConfig()
	cfg.Registry.Endpoints[0].URL = "https://forgejo.example.com/api/v1"
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want invalid origin error")
	}
}

func TestValidate_TenantKeyIsBlank_ReturnError(t *testing.T) {
	cfg := validConfig()
	cfg.NamespaceConfig.TenantKey = ""
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate() error = nil, want invalid label key error")
	}
}

func validConfig() Config {
	return Config{
		Controller: Controller{
			RetryInterval:     metav1.Duration{Duration: retryInterval},
			ReconcileInterval: metav1.Duration{Duration: reconcileInterval},
		},
		Forgejo: Forgejo{
			APIURL: "http://forgejo-http.local:3000",
			AdministratorCredentialsSecret: corev1.SecretReference{
				Name:      "forgejo-admin",
				Namespace: "local",
			},
		},
		NamespaceConfig: Namespace{TenantKey: "capsule.clastix.io/tenant"},
		Registry: Registry{
			Endpoints: []Endpoint{
				{
					ID:  "external",
					URL: "https://forgejo.example.com",
				},
				{
					ID:  "internal",
					URL: "http://forgejo-http.local:3000",
				},
			},
			SharedReaderTeam: "package-readers",
			PublisherTeam:    "package-publishers",
		},
	}
}
