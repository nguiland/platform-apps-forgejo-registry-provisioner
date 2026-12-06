package controller

import (
	"context"
	"reflect"
	"testing"

	"github.com/nguiland/platform-apps-forgejo-registry-provisioner/internal/config"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestSharedOrganizations_OptedInTenantNamespacesExist_ReturnOrganizations(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	kubeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name: "java", Labels: map[string]string{"tenant": "engineering"},
			Annotations: map[string]string{sharedOrganizationAnnotation: "true"},
		}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name: "platform", Labels: map[string]string{"tenant": "platform"},
			Annotations: map[string]string{sharedOrganizationAnnotation: "true"},
		}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name: "npm", Labels: map[string]string{"tenant": "frontend"},
			Annotations: map[string]string{sharedOrganizationAnnotation: "false"},
		}},
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name: "not-a-tenant", Annotations: map[string]string{sharedOrganizationAnnotation: "true"},
		}},
	).Build()
	reconciler := &RegistryReconciler{
		APIReader: kubeClient,
		Config: config.Config{
			NamespaceConfig: config.Namespace{TenantKey: "tenant"},
		},
	}

	got, err := reconciler.sharedOrganizations(context.Background())
	if err != nil {
		t.Fatalf("sharedOrganizations() error = %v", err)
	}
	want := []string{"java", "platform"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sharedOrganizations() = %v, want %v", got, want)
	}
}

func TestSharedOrganizations_AnnotationIsInvalid_ReturnError(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	kubeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{
			Name: "java", Labels: map[string]string{"tenant": "engineering"},
			Annotations: map[string]string{sharedOrganizationAnnotation: "yes"},
		}},
	).Build()
	reconciler := &RegistryReconciler{
		APIReader: kubeClient,
		Config: config.Config{
			NamespaceConfig: config.Namespace{TenantKey: "tenant"},
		},
	}

	if _, err := reconciler.sharedOrganizations(context.Background()); err == nil {
		t.Fatal("sharedOrganizations() error = nil, want invalid annotation error")
	}
}
