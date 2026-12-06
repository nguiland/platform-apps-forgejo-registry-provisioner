package config

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/yaml"
)

const (
	configFilePath    = "/etc/forgejo-registry-provisioner/config.yaml"
	podNamespaceEnv   = "POD_NAMESPACE"
	tenantKey         = "capsule.clastix.io/tenant"
	retryInterval     = time.Minute
	reconcileInterval = 10 * time.Minute
)

type Config struct {
	MetricsBindAddress     string      `json:"-"`
	HealthProbeBindAddress string      `json:"-"`
	LeaderElection         bool        `json:"-"`
	Namespace              string      `json:"-"`
	ConfigFile             string      `json:"-"`
	Controller             Controller  `json:"controller"`
	Forgejo                Forgejo     `json:"forgejo"`
	NamespaceConfig        Namespace   `json:"namespace"`
	Registry               Registry    `json:"registry"`
	Zap                    zap.Options `json:"-"`
}

type Controller struct {
	RetryInterval     metav1.Duration `json:"retryInterval"`
	ReconcileInterval metav1.Duration `json:"reconcileInterval"`
}

type Forgejo struct {
	APIURL                         string                 `json:"apiURL"`
	AdministratorCredentialsSecret corev1.SecretReference `json:"administratorCredentialsSecret"`
}

type Namespace struct {
	TenantKey string `json:"tenantKey"`
}

type Registry struct {
	Endpoints          []Endpoint `json:"endpoints"`
	SharedOrganization string     `json:"sharedOrganization"`
	SharedReaderTeam   string     `json:"sharedReaderTeam"`
	PublisherTeam      string     `json:"publisherTeam"`
}

type Endpoint struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

var (
	endpointIDPattern      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	forgejoTeamNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,254}$`)
)

func Parse(args []string) (Config, error) {
	cfg := Config{
		MetricsBindAddress:     ":8080",
		HealthProbeBindAddress: ":8081",
		LeaderElection:         true,
		Namespace:              os.Getenv(podNamespaceEnv),
		ConfigFile:             configFilePath,
		Controller: Controller{
			RetryInterval:     metav1.Duration{Duration: retryInterval},
			ReconcileInterval: metav1.Duration{Duration: reconcileInterval},
		},
		NamespaceConfig: Namespace{TenantKey: tenantKey},
		Zap:             zap.Options{Development: false},
	}

	flags := flag.NewFlagSet("forgejo-registry-provisioner", flag.ContinueOnError)
	flags.StringVar(&cfg.MetricsBindAddress, "metrics-bind-address", cfg.MetricsBindAddress, "Metrics endpoint address.")
	flags.StringVar(&cfg.HealthProbeBindAddress, "health-probe-bind-address", cfg.HealthProbeBindAddress, "Health probe endpoint address.")
	flags.BoolVar(&cfg.LeaderElection, "leader-elect", cfg.LeaderElection, "Enable leader election.")
	flags.StringVar(&cfg.Namespace, "namespace", cfg.Namespace, "Namespace where the controller runs.")
	flags.StringVar(&cfg.ConfigFile, "config-file", cfg.ConfigFile, "Path to controller configuration YAML.")
	cfg.Zap.BindFlags(flags)

	if err := flags.Parse(args); err != nil {
		return Config{}, fmt.Errorf("Could not parse command-line flags: %w", err)
	}
	cfg.Namespace = strings.TrimSpace(cfg.Namespace)
	if cfg.Namespace == "" {
		return Config{}, errors.New("Namespace is required")
	}

	data, err := os.ReadFile(cfg.ConfigFile)
	if err != nil {
		return Config{}, fmt.Errorf("Could not read configuration file %q: %w", cfg.ConfigFile, err)
	}
	if err := yaml.UnmarshalStrict(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("Could not decode configuration file %q: %w", cfg.ConfigFile, err)
	}
	if strings.TrimSpace(cfg.NamespaceConfig.TenantKey) == "" {
		cfg.NamespaceConfig.TenantKey = tenantKey
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func (c Config) Validate() error {
	if c.Controller.RetryInterval.Duration <= 0 {
		return errors.New("controller.retryInterval must be greater than zero")
	}
	if c.Controller.ReconcileInterval.Duration <= 0 {
		return errors.New("controller.reconcileInterval must be greater than zero")
	}
	if err := c.validateForgejo(); err != nil {
		return err
	}
	if err := validateQualifiedName("namespace.tenantKey", c.NamespaceConfig.TenantKey); err != nil {
		return err
	}

	return c.validateRegistry()
}

func (c Config) validateForgejo() error {
	if err := validateOrigin(c.Forgejo.APIURL); err != nil {
		return fmt.Errorf("forgejo.apiURL: %w", err)
	}

	secret := c.Forgejo.AdministratorCredentialsSecret

	if err := validateRequiredString("forgejo.administratorCredentialsSecret.name", secret.Name); err != nil {
		return err
	}
	if err := validateRequiredString("forgejo.administratorCredentialsSecret.namespace", secret.Namespace); err != nil {
		return err
	}

	return nil
}

func (c Config) validateRegistry() error {
	if len(c.Registry.Endpoints) == 0 {
		return errors.New("At least one registry endpoint is required")
	}
	if err := validateRequiredString("registry.sharedOrganization", c.Registry.SharedOrganization); err != nil {
		return err
	}
	if err := validateRequiredString("registry.sharedReaderTeam", c.Registry.SharedReaderTeam); err != nil {
		return err
	}
	if err := validateRequiredString("registry.publisherTeam", c.Registry.PublisherTeam); err != nil {
		return err
	}
	if err := validateSharedOrganization(c.Registry.SharedOrganization); err != nil {
		return err
	}
	if err := validateTeamName("sharedReaderTeam", c.Registry.SharedReaderTeam); err != nil {
		return err
	}
	if err := validateTeamName("publisherTeam", c.Registry.PublisherTeam); err != nil {
		return err
	}

	return validateEndpoints(c.Registry.Endpoints)
}

func validateRequiredString(field, value string) error {
	if value != strings.TrimSpace(value) {
		return fmt.Errorf("%s must not contain leading or trailing whitespace", field)
	}
	if value == "" {
		return fmt.Errorf("%s is required", field)
	}

	return nil
}

func validateQualifiedName(field, value string) error {
	if err := validateRequiredString(field, value); err != nil {
		return err
	}

	if problems := validation.IsQualifiedName(value); len(problems) > 0 {
		return fmt.Errorf("%s is invalid: %s", field, strings.Join(problems, "; "))
	}

	return nil
}

func validateSharedOrganization(name string) error {
	if name != strings.ToLower(name) ||
		len(name) > 40 ||
		len(validation.IsDNS1123Label(name)) > 0 {
		return fmt.Errorf(
			"registry.sharedOrganization %q must be a lowercase Forgejo organization name of at most 40 characters",
			name,
		)
	}

	return nil
}

func validateTeamName(field, name string) error {
	if !forgejoTeamNamePattern.MatchString(name) {
		return fmt.Errorf("registry.%s %q is not a valid Forgejo team name", field, name)
	}

	return nil
}

func validateEndpoints(endpoints []Endpoint) error {
	ids := make(map[string]struct{}, len(endpoints))

	for _, endpoint := range endpoints {
		if err := validateEndpoint(endpoint, ids); err != nil {
			return err
		}
	}

	return nil
}

func validateEndpoint(endpoint Endpoint, ids map[string]struct{}) error {
	if err := validateRequiredString("registry endpoint ID", endpoint.ID); err != nil {
		return err
	}
	if !endpointIDPattern.MatchString(endpoint.ID) {
		return fmt.Errorf("Registry endpoint ID %q must match %s", endpoint.ID, endpointIDPattern)
	}
	if _, exists := ids[endpoint.ID]; exists {
		return fmt.Errorf("Duplicate registry endpoint ID %q", endpoint.ID)
	}
	ids[endpoint.ID] = struct{}{}

	if err := validateOrigin(endpoint.URL); err != nil {
		return fmt.Errorf("Registry endpoint %q: %w", endpoint.ID, err)
	}

	return nil
}

func validateOrigin(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return fmt.Errorf("%q must be an HTTP(S) origin URL without credentials, path, query, or fragment", raw)
	}

	return nil
}
