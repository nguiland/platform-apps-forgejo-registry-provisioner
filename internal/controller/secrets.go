package controller

import (
	"context"
	"fmt"

	registryv1alpha1 "github.com/nguiland/platform-apps-forgejo-registry-provisioner/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *RegistryReconciler) reconcileSecrets(
	ctx context.Context,
	resource *registryv1alpha1.ForgejoRegistryCredentials,
	identity namespaceIdentity,
	pat string,
	sharedOrganizations []string,
) error {
	if err := r.reconcileCanonicalCredentialsSecret(ctx, resource, identity, pat); err != nil {
		return err
	}
	if err := r.reconcileDockerSecret(ctx, resource, identity, pat); err != nil {
		return err
	}
	if err := r.reconcileMavenSecret(ctx, resource, identity, pat, sharedOrganizations); err != nil {
		return err
	}
	if err := r.reconcileNPMSecret(ctx, resource, identity, pat, sharedOrganizations); err != nil {
		return err
	}

	return r.cleanupObsoleteSecrets(ctx, resource, desiredSecretNames(resource))
}

func (r *RegistryReconciler) reconcileCanonicalCredentialsSecret(
	ctx context.Context,
	resource *registryv1alpha1.ForgejoRegistryCredentials,
	identity namespaceIdentity,
	pat string,
) error {
	canonicalName := resource.Spec.CredentialsSecret.Name
	if canonicalName == "" {
		canonicalName = canonicalSecretName
	}
	canonical := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{
			Name:      canonicalName,
			Namespace: resource.Namespace,
			Labels:    map[string]string{ManagedOutputLabel: "credentials"},
		},
		Type: corev1.SecretTypeBasicAuth,
		Data: map[string][]byte{
			usernameKey: []byte(identity.Account),
			passwordKey: []byte(pat),
		},
	}
	if err := r.createOrUpdateSecret(ctx, resource, canonical); err != nil {
		return fmt.Errorf("Could not reconcile canonical credentials Secret: %w", err)
	}
	return nil
}

func (r *RegistryReconciler) reconcileDockerSecret(
	ctx context.Context,
	resource *registryv1alpha1.ForgejoRegistryCredentials,
	identity namespaceIdentity,
	pat string,
) error {
	if resource.OutputEnabled(resource.Spec.Outputs.Docker.Enabled) {
		secret, err := dockerSecret(resource, identity, pat, r.Config.Registry.Endpoints)
		if err != nil {
			return err
		}
		secret.Labels = map[string]string{ManagedOutputLabel: "docker"}
		if err := r.createOrUpdateSecret(ctx, resource, secret); err != nil {
			return fmt.Errorf("Could not reconcile Docker Secret: %w", err)
		}
	} else if err := r.deleteOwnedOutput(ctx, resource, resource.Spec.Outputs.Docker.SecretName, dockerSecretName); err != nil {
		return err
	}
	return nil
}

func (r *RegistryReconciler) reconcileMavenSecret(
	ctx context.Context,
	resource *registryv1alpha1.ForgejoRegistryCredentials,
	identity namespaceIdentity,
	pat string,
	sharedOrganizations []string,
) error {
	if resource.OutputEnabled(resource.Spec.Outputs.Maven.Enabled) {
		secret, err := mavenSecret(resource, identity, pat, r.Config, sharedOrganizations)
		if err != nil {
			return err
		}
		secret.Labels = map[string]string{ManagedOutputLabel: "maven"}
		if err := r.createOrUpdateSecret(ctx, resource, secret); err != nil {
			return fmt.Errorf("Could not reconcile Maven Secret: %w", err)
		}
	} else if err := r.deleteOwnedOutput(ctx, resource, resource.Spec.Outputs.Maven.SecretName, mavenSecretName); err != nil {
		return err
	}
	return nil
}

func (r *RegistryReconciler) reconcileNPMSecret(
	ctx context.Context,
	resource *registryv1alpha1.ForgejoRegistryCredentials,
	identity namespaceIdentity,
	pat string,
	sharedOrganizations []string,
) error {
	if resource.OutputEnabled(resource.Spec.Outputs.NPM.Enabled) {
		secret, err := npmSecret(resource, identity, pat, r.Config.Registry.Endpoints, sharedOrganizations)
		if err != nil {
			return err
		}
		secret.Labels = map[string]string{ManagedOutputLabel: "npm"}
		if err := r.createOrUpdateSecret(ctx, resource, secret); err != nil {
			return fmt.Errorf("Could not reconcile npm Secret: %w", err)
		}
	} else if err := r.deleteOwnedOutput(ctx, resource, resource.Spec.Outputs.NPM.SecretName, npmSecretName); err != nil {
		return err
	}
	return nil
}

func desiredSecretNames(resource *registryv1alpha1.ForgejoRegistryCredentials) map[string]struct{} {
	canonicalName := resource.Spec.CredentialsSecret.Name
	if canonicalName == "" {
		canonicalName = canonicalSecretName
	}
	desiredNames := map[string]struct{}{canonicalName: {}}
	if resource.OutputEnabled(resource.Spec.Outputs.Docker.Enabled) {
		name := resource.Spec.Outputs.Docker.SecretName
		if name == "" {
			name = dockerSecretName
		}
		desiredNames[name] = struct{}{}
	}
	if resource.OutputEnabled(resource.Spec.Outputs.Maven.Enabled) {
		name := resource.Spec.Outputs.Maven.SecretName
		if name == "" {
			name = mavenSecretName
		}
		desiredNames[name] = struct{}{}
	}
	if resource.OutputEnabled(resource.Spec.Outputs.NPM.Enabled) {
		name := resource.Spec.Outputs.NPM.SecretName
		if name == "" {
			name = npmSecretName
		}
		desiredNames[name] = struct{}{}
	}
	return desiredNames
}

func (r *RegistryReconciler) cleanupObsoleteSecrets(
	ctx context.Context,
	owner *registryv1alpha1.ForgejoRegistryCredentials,
	desiredNames map[string]struct{},
) error {
	secrets := &corev1.SecretList{}
	if err := r.APIReader.List(ctx, secrets, client.InNamespace(owner.Namespace)); err != nil {
		return fmt.Errorf("Could not list namespace Secrets for output cleanup: %w", err)
	}
	for i := range secrets.Items {
		secret := &secrets.Items[i]
		if secret.Labels[ManagedOutputLabel] == "" || !metav1.IsControlledBy(secret, owner) {
			continue
		}
		if _, desired := desiredNames[secret.Name]; desired {
			continue
		}
		if err := r.Delete(ctx, secret); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("Could not remove obsolete generated Secret %s/%s: %w", secret.Namespace, secret.Name, err)
		}
	}
	return nil
}

func (r *RegistryReconciler) deleteOwnedOutput(
	ctx context.Context,
	owner *registryv1alpha1.ForgejoRegistryCredentials,
	configured string,
	fallback string,
) error {
	name := configured
	if name == "" {
		name = fallback
	}
	secret := &corev1.Secret{}
	err := r.Get(ctx, types.NamespacedName{
		Namespace: owner.Namespace,
		Name:      name,
	}, secret)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !metav1.IsControlledBy(secret, owner) {
		return fmt.Errorf("Refusing to delete Secret %s/%s because it is not owned by this resource", owner.Namespace, name)
	}
	return r.Delete(ctx, secret)
}
