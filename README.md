# Forgejo Registry Provisioner

A Kubernetes controller that provisions namespace-isolated Forgejo package registries and distributes package-manager credentials.

## Design

- A namespace opts in by carrying the configured `namespace.tenantKey` label (default: `capsule.clastix.io/tenant`). The controller has no Capsule dependency.
- The controller creates a namespaced `ForgejoRegistryCredentials` resource named `registry`.
- Each namespace gets a private Forgejo organization named after the namespace and a bot account named `<namespace>-bot`. The namespace annotation determines whether its organization is shared with other tenants.
- Each bot is an ordinary member of its namespace organization and a member of `package-publishers` with package-write permission.
- A namespace can opt its organization into package sharing with `registry.nguiland.org/shared-organization: "true"`. The controller creates its package-only `package-readers` team and adds tenant bots to every shared organization's reader team. A shared organization's own bot uses its publisher team there.
- One namespace-specific PAT is distributed through a canonical basic-auth Secret and enabled Docker, Maven, and npm output Secrets.
- Every configured registry endpoint is included in generated outputs. Maven IDs are endpoint-specific.
- The Helm chart is maintained separately; this repository owns the Go API types and generated CRD source.

## Configuration

The controller reads YAML from `--config-file` (default `/etc/forgejo-registry-provisioner/config.yaml`):

```yaml
controller:
  retryInterval: 1m
  reconcileInterval: 10m

forgejo:
  apiURL: http://forgejo-http.local:3000
  administratorCredentialsSecret:
    name: forgejo-admin

namespace:
  tenantKey: capsule.clastix.io/tenant

registry:
  endpoints:
    - id: external
      url: https://forgejo.example.com
    - id: internal
      url: http://forgejo-http.local:3000
  sharedReaderTeam: package-readers
  publisherTeam: package-publishers
```

If `administratorCredentialsSecret.namespace` is omitted, the Secret is read
from the namespace where the controller runs. Set it explicitly only when the
Secret is in another namespace.

Controller intervals use Go duration syntax. Both default to the values shown above when omitted and must be greater than zero. Updating them requires restarting the controller.

The administrator Secret contains `username` and `password`. It is read directly from the API server and is never copied to tenant namespaces. The administrator account must be able to create scoped access tokens, administer users, organizations, and teams, and impersonate users through Forgejo's `Sudo` API header. Each organization opted in through its namespace annotation is created as private if absent. If it already exists, it must be private; the controller does not require a management marker on an existing shared organization. The controller creates each shared reader team if absent.

## Namespace Output Selection

Flux should manage the namespace labels and annotations, not the `ForgejoRegistryCredentials` resource. The `NamespaceReconciler` creates and owns that resource, and translates these annotations into its output settings:

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: maven
  labels:
    capsule.clastix.io/tenant: maven
  annotations:
    registry.nguiland.org/output.maven: "false"
    registry.nguiland.org/shared-organization: "true"
```

Supported annotations are `registry.nguiland.org/output.docker`, `registry.nguiland.org/output.maven`, and `registry.nguiland.org/output.npm`. Values must be the strings `"true"` or `"false"`. An omitted annotation defaults that output to enabled. Changing an annotation updates the generated `ForgejoRegistryCredentials`; disabling an output removes its generated Secret, and enabling it again recreates the Secret.

`registry.nguiland.org/shared-organization` accepts `"true"` or `"false"`. Set it to `"true"` on a tenant namespace to make that namespace's Forgejo organization readable by all tenant bots. This annotation is the source of truth for shared organizations. The controller refreshes other tenants' memberships and generated Maven/npm settings when namespace annotations change.

Endpoint URLs must be HTTP(S) origins with no path, query, or fragment, and all endpoints must address the same Forgejo instance. Endpoint IDs must be unique and are used in Maven server/repository IDs; different IDs may point to the same URL. Docker and npm outputs collapse repeated authentication targets. Maven retains endpoint-specific server IDs for publishing, while emitting each repository URL only once.

## Generated Secrets

- `forgejo-package-registry`: `kubernetes.io/basic-auth`, keys `username` and `password`.
- Docker: `kubernetes.io/dockerconfigjson`, `.dockerconfigjson` key; each endpoint uses an `auth`-only entry.
- Maven: `Opaque`, `settings.xml`; all endpoints receive tenant/shared servers, repositories, and plugin repositories. The tenant server ID for endpoint `internal` is `forgejo-internal` when `serverId` is `forgejo`; use that ID for CI publishing with `-DaltDeploymentRepository=forgejo-internal::http://forgejo-http.local:3000/api/packages/<namespace>/maven`. Projects do not need repository declarations in their POMs. Maven `distributionManagement` itself cannot be placed in `settings.xml`, so CI supplies the deploy destination.
- npm: `Opaque`, `.npmrc`; all endpoints receive tenant/shared path-scoped tokens. The generated file supplies authentication only; projects still map their own npm scopes to the tenant registry URL, so the controller does not override the default public npm registry.

Defaults and output names are declared in the API. The generated Docker config uses Base64 `username:PAT`; it is not encryption.

## PAT provisioning

Forgejo returns a PAT in plaintext only when it is created. When the canonical Secret is missing, the controller uses the administrator's Basic Auth credentials and `Sudo` header with Forgejo's user token API to list, replace, or create the namespace bot's PAT. This uses the `Sudo` API supported by Forgejo 15.0 and does not require the admin token-management routes added in Forgejo 16. The controller does not retain bot passwords or create a separate bootstrap Secret.

The namespace PAT has the `write:package` scope. Forgejo organization/team membership remains the authorization boundary: namespace bots can write only to their own organization and read opted-in shared organizations through their reader teams. The `platform` namespace opts in to sharing; its bot writes through its publisher team and does not need reader-team membership.

## Development

```sh
go mod tidy
make generate
make manifests
make test
make build
```

The CRD is generated into `config/crd/bases`. The Helm chart is separate and must be synchronized when the API changes. Helm does not upgrade or delete CRDs from its `crds/` directory automatically; CRD upgrades must be applied separately.

## Important operational notes

- Do not grant tenant users permission to edit the `registry` resource or controller-owned Secrets.
- The controller writes management markers when it creates tenant organizations, bot accounts, and publisher teams, and refuses to adopt existing same-named resources without the expected marker. A pre-existing shared organization is checked for private visibility but not for a management marker. An existing unmarked shared reader team is accepted only if it already has package-only read permission; a marked team is reconciled to that permission without broadening access.
- Namespace-label removal does not delete Forgejo identities or revoke tokens. Deletion/revocation policy is intentionally non-destructive in this initial implementation and must be designed before enabling automatic cleanup.
- Kubernetes RBAC cannot restrict Secret list/watch by label. The ServiceAccount therefore has cluster-wide Secret get/list/watch permissions; the informer cache is filtered to Secrets carrying `registry.nguiland.org/managed-output`. Protect namespace labels, generated CRs, and the controller namespace accordingly.
- Validate this controller against the exact deployed Forgejo 15.0.11 instance before production use, especially the `Sudo` behavior on the user token API and team `units_map` behavior.
