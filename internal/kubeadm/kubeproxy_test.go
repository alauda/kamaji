// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package kubeadm

import (
	"bytes"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	kubeproxyconfig "k8s.io/kube-proxy/config/v1alpha1"
	"sigs.k8s.io/yaml"

	kamajiv1alpha1 "github.com/clastix/kamaji/api/v1alpha1"
	"github.com/clastix/kamaji/internal/utilities"
)

func TestKubeProxyModeFromAnnotations(t *testing.T) {
	testCases := []struct {
		name        string
		annotations map[string]string
		expected    kubeproxyconfig.ProxyMode
		wantErr     bool
	}{
		{name: "no annotations", expected: KubeProxyModeIPTables},
		{name: "missing annotation", annotations: map[string]string{"example.com/key": "value"}, expected: KubeProxyModeIPTables},
		{name: "empty annotation", annotations: map[string]string{kamajiv1alpha1.KubeProxyModeAnnotation: ""}, expected: KubeProxyModeIPTables},
		{name: "iptables", annotations: map[string]string{kamajiv1alpha1.KubeProxyModeAnnotation: "iptables"}, expected: KubeProxyModeIPTables},
		{name: "ipvs", annotations: map[string]string{kamajiv1alpha1.KubeProxyModeAnnotation: "ipvs"}, expected: KubeProxyModeIPVS},
		{name: "nftables", annotations: map[string]string{kamajiv1alpha1.KubeProxyModeAnnotation: "nftables"}, expected: KubeProxyModeNFTables},
		{name: "ntfs is not a kube-proxy mode", annotations: map[string]string{kamajiv1alpha1.KubeProxyModeAnnotation: "ntfs"}, wantErr: true},
		{name: "unsupported mode", annotations: map[string]string{kamajiv1alpha1.KubeProxyModeAnnotation: "kernelspace"}, wantErr: true},
		{name: "uppercase mode", annotations: map[string]string{kamajiv1alpha1.KubeProxyModeAnnotation: "IPVS"}, wantErr: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			mode, err := KubeProxyModeFromAnnotations(testCase.annotations)
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got mode %q", mode)
				}

				if !strings.Contains(err.Error(), kamajiv1alpha1.KubeProxyModeAnnotation) ||
					!strings.Contains(err.Error(), "nftables") {
					t.Fatalf("error should name the annotation and the supported modes, got: %v", err)
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if string(mode) != string(testCase.expected) {
				t.Fatalf("expected mode %q, got %q", testCase.expected, mode)
			}
		})
	}
}

func TestAddKubeProxyRendersConfiguredMode(t *testing.T) {
	for _, mode := range []kubeproxyconfig.ProxyMode{KubeProxyModeIPTables, KubeProxyModeIPVS, KubeProxyModeNFTables} {
		t.Run(string(mode), func(t *testing.T) {
			created, err := CreateKubeadmInitConfiguration(Parameters{
				TenantControlPlaneName:          "tenant",
				TenantControlPlaneNamespace:     "default",
				TenantControlPlaneAddress:       "192.0.2.1",
				TenantControlPlanePort:          6443,
				TenantControlPlaneClusterDomain: "cluster.local",
				TenantControlPlanePodCIDR:       []string{"10.244.0.0/16"},
				TenantControlPlaneServiceCIDR:   []string{"10.96.0.0/12"},
				TenantControlPlaneVersion:       "v1.37.0",
				ETCDs:                           []string{"http://etcd.default.svc:2379"},
			})
			if err != nil {
				t.Fatal(err)
			}

			stored, err := GetKubeadmInitConfigurationMap(*created)
			if err != nil {
				t.Fatal(err)
			}

			restored, err := GetKubeadmInitConfigurationFromMap(stored)
			if err != nil {
				t.Fatal(err)
			}

			if err = SetKubeProxyMode(restored, mode); err != nil {
				t.Fatal(err)
			}

			restored.Parameters.KubeProxyOptions = &AddonOptions{Repository: "registry.k8s.io", Tag: "v1.37.0"}

			manifests, err := AddKubeProxy(nil, restored)
			if err != nil {
				t.Fatal(err)
			}

			parts := bytes.Split(manifests, []byte("---"))
			if len(parts) < 6 {
				t.Fatalf("expected at least 6 manifest parts, got %d", len(parts))
			}

			configMap := &corev1.ConfigMap{}
			if err = utilities.DecodeFromYAML(string(parts[5]), configMap); err != nil {
				t.Fatal(err)
			}

			proxyConfig := &kubeproxyconfig.KubeProxyConfiguration{}
			if err = yaml.Unmarshal([]byte(configMap.Data["config.conf"]), proxyConfig); err != nil {
				t.Fatal(err)
			}

			if string(proxyConfig.Mode) != string(mode) {
				t.Fatalf("expected rendered kube-proxy mode %q, got %q", mode, proxyConfig.Mode)
			}
		})
	}
}

func TestSetKubeProxyModeRequiresComponentConfig(t *testing.T) {
	if err := SetKubeProxyMode(&Configuration{}, KubeProxyModeIPVS); err == nil {
		t.Fatal("expected an error when the kube-proxy component config is missing")
	}
}

func TestValidateKubeProxyModeForVersion(t *testing.T) {
	testCases := []struct {
		name    string
		mode    kubeproxyconfig.ProxyMode
		version string
		wantErr bool
	}{
		{name: "iptables without version", mode: KubeProxyModeIPTables},
		{name: "ipvs on older version", mode: KubeProxyModeIPVS, version: "v1.28.15"},
		{name: "nftables without version", mode: KubeProxyModeNFTables, wantErr: true},
		{name: "nftables below v1.31", mode: KubeProxyModeNFTables, version: "v1.30.9", wantErr: true},
		{name: "nftables alpha version", mode: KubeProxyModeNFTables, version: "v1.29.0", wantErr: true},
		{name: "nftables v1.31 minor only", mode: KubeProxyModeNFTables, version: "v1.31"},
		{name: "nftables beta default on", mode: KubeProxyModeNFTables, version: "v1.31.0"},
		{name: "nftables v1.31 prerelease", mode: KubeProxyModeNFTables, version: "v1.31.0-acp.1"},
		{name: "nftables release candidate", mode: KubeProxyModeNFTables, version: "v1.31.0-rc.1"},
		{name: "nftables with build metadata", mode: KubeProxyModeNFTables, version: "v1.31.0+build.1"},
		{name: "nftables GA", mode: KubeProxyModeNFTables, version: "v1.33.0"},
		{name: "nftables with ACP version", mode: KubeProxyModeNFTables, version: "v1.36.4-acp.4"},
		{name: "nftables future major", mode: KubeProxyModeNFTables, version: "v2.0.0"},
		{name: "nftables with unparsable version", mode: KubeProxyModeNFTables, version: "latest", wantErr: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := ValidateKubeProxyModeForVersion(testCase.mode, testCase.version)
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("expected an error for mode %q and version %q", testCase.mode, testCase.version)
				}

				if !strings.Contains(err.Error(), kamajiv1alpha1.KubeProxyModeAnnotation) {
					t.Fatalf("error should name the annotation, got: %v", err)
				}

				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestKubeProxyVersionForTCP(t *testing.T) {
	testCases := []struct {
		name       string
		kubernetes string
		kubeProxy  *kamajiv1alpha1.AddonSpec
		expected   string
	}{
		{name: "disabled addon falls back to kubernetes version", kubernetes: "v1.36.4", expected: "v1.36.4"},
		{name: "empty image tag falls back to kubernetes version", kubernetes: "v1.36.4", kubeProxy: &kamajiv1alpha1.AddonSpec{}, expected: "v1.36.4"},
		{name: "explicit image tag wins", kubernetes: "v1.36.4", kubeProxy: &kamajiv1alpha1.AddonSpec{ImageTag: "v1.31.0"}, expected: "v1.31.0"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tcp := &kamajiv1alpha1.TenantControlPlane{}
			tcp.Spec.Kubernetes.Version = testCase.kubernetes
			tcp.Spec.Addons.KubeProxy = testCase.kubeProxy

			if actual := KubeProxyVersionForTCP(tcp); actual != testCase.expected {
				t.Fatalf("expected version %q, got %q", testCase.expected, actual)
			}
		})
	}
}
