// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package addons

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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

func kubeProxyConfigData(mode string) map[string]string {
	modeLine := ""
	if mode != "" {
		modeLine = "mode: " + mode + "\n"
	}

	return map[string]string{
		"config.conf": "apiVersion: kubeproxy.config.k8s.io/v1alpha1\nkind: KubeProxyConfiguration\n" + modeLine,
	}
}

func TestKubeProxyValidateModeUnchanged(t *testing.T) {
	ctx := t.Context()

	newKubeProxy := func(mode string) *KubeProxy {
		return &KubeProxy{
			configMap: &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "kube-proxy",
					Namespace: "kube-system",
				},
				Data: kubeProxyConfigData(mode),
			},
		}
	}

	t.Run("first deployment", func(t *testing.T) {
		tenant := fake.NewClientBuilder().Build()

		if err := newKubeProxy("ipvs").validateKubeProxyModeUnchanged(ctx, tenant); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("same mode", func(t *testing.T) {
		existing := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "kube-proxy", Namespace: "kube-system"},
			Data:       kubeProxyConfigData("ipvs"),
		}
		tenant := fake.NewClientBuilder().WithObjects(existing).Build()

		if err := newKubeProxy("ipvs").validateKubeProxyModeUnchanged(ctx, tenant); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("empty existing mode equals iptables", func(t *testing.T) {
		existing := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "kube-proxy", Namespace: "kube-system"},
			Data:       kubeProxyConfigData(""),
		}
		tenant := fake.NewClientBuilder().WithObjects(existing).Build()

		if err := newKubeProxy("iptables").validateKubeProxyModeUnchanged(ctx, tenant); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("changed mode", func(t *testing.T) {
		existing := &corev1.ConfigMap{
			ObjectMeta: metav1.ObjectMeta{Name: "kube-proxy", Namespace: "kube-system"},
			Data:       kubeProxyConfigData("iptables"),
		}
		tenant := fake.NewClientBuilder().WithObjects(existing).Build()

		err := newKubeProxy("ipvs").validateKubeProxyModeUnchanged(ctx, tenant)
		if err == nil {
			t.Fatal("expected an error when changing the deployed kube-proxy mode")
		}

		if !strings.Contains(err.Error(), "immutable") || !strings.Contains(err.Error(), kamajiv1alpha1.KubeProxyModeAnnotation) {
			t.Fatalf("error should explain the immutability and name the annotation, got: %v", err)
		}
	})
}
