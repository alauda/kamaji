// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package addons

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	kamajiv1alpha1 "github.com/clastix/kamaji/api/v1alpha1"
)

func TestKubeProxyDecodeManifestsRejectsInvalidMode(t *testing.T) {
	tcp := &kamajiv1alpha1.TenantControlPlane{
		ObjectMeta: metav1.ObjectMeta{
			Annotations: map[string]string{kamajiv1alpha1.KubeProxyModeAnnotation: "ntfs"},
		},
	}

	err := (&KubeProxy{}).decodeManifests(t.Context(), tcp)
	if err == nil {
		t.Fatal("expected an error for an invalid kube-proxy mode annotation")
	}

	if !strings.Contains(err.Error(), kamajiv1alpha1.KubeProxyModeAnnotation) || !strings.Contains(err.Error(), "nftables") {
		t.Fatalf("error should name the annotation and the supported modes, got: %v", err)
	}
}

func TestKubeProxyDecodeManifestsRejectsUnsupportedNFTablesVersion(t *testing.T) {
	tcp := &kamajiv1alpha1.TenantControlPlane{
		ObjectMeta: metav1.ObjectMeta{
			Annotations: map[string]string{kamajiv1alpha1.KubeProxyModeAnnotation: "nftables"},
		},
	}
	tcp.Spec.Kubernetes.Version = "v1.30.0"

	err := (&KubeProxy{}).decodeManifests(t.Context(), tcp)
	if err == nil {
		t.Fatal("expected an error for nftables on an unsupported Kubernetes version")
	}

	if !strings.Contains(err.Error(), "v1.31") {
		t.Fatalf("error should mention the minimum Kubernetes version, got: %v", err)
	}
}

func TestKubeProxyDecodeManifestsUsesEffectiveKubeProxyImageVersion(t *testing.T) {
	newTCP := func(kubernetesVersion, imageTag string) *kamajiv1alpha1.TenantControlPlane {
		tcp := &kamajiv1alpha1.TenantControlPlane{
			ObjectMeta: metav1.ObjectMeta{
				Annotations: map[string]string{kamajiv1alpha1.KubeProxyModeAnnotation: "nftables"},
			},
		}
		tcp.Spec.Kubernetes.Version = kubernetesVersion
		tcp.Spec.Addons.KubeProxy = &kamajiv1alpha1.AddonSpec{
			ImageTag: imageTag,
		}

		return tcp
	}

	t.Run("rejects an older kube-proxy image tag", func(t *testing.T) {
		tcp := newTCP("v1.36.4", "v1.30.9")

		err := (&KubeProxy{}).decodeManifests(t.Context(), tcp)
		if err == nil {
			t.Fatal("expected an error when the kube-proxy image tag does not support nftables")
		}

		if !strings.Contains(err.Error(), "v1.31") {
			t.Fatalf("error should mention the minimum kube-proxy version, got: %v", err)
		}
	})
}

func TestKubeProxyMutateConfigMapOverwritesDriftedData(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatalf("adding corev1 to scheme: %v", err)
	}

	existing := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "kube-proxy", Namespace: "kube-system"},
		Data:       map[string]string{"config.conf": "mode: iptables\n"},
	}
	tenant := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing).Build()

	k := &KubeProxy{
		configMap: &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "kube-proxy",
				Namespace: "kube-system",
			},
			Data: map[string]string{"config.conf": "mode: ipvs\n"},
		},
	}

	if _, err := k.mutateConfigMap(t.Context(), tenant); err != nil {
		t.Fatalf("mutateConfigMap: %v", err)
	}

	updated := &corev1.ConfigMap{}
	if err := tenant.Get(t.Context(), types.NamespacedName{Name: "kube-proxy", Namespace: "kube-system"}, updated); err != nil {
		t.Fatalf("getting reconciled ConfigMap: %v", err)
	}

	if got := updated.Data["config.conf"]; got != "mode: ipvs\n" {
		t.Fatalf("expected drifted ConfigMap data to be restored, got %q", got)
	}
}
