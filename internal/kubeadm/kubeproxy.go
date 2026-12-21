// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package kubeadm

import (
	"fmt"
	"strings"

	"github.com/blang/semver"
	kubeproxyconfig "k8s.io/kube-proxy/config/v1alpha1"
	"k8s.io/kubernetes/cmd/kubeadm/app/componentconfigs"
	"sigs.k8s.io/yaml"

	kamajiv1alpha1 "github.com/clastix/kamaji/api/v1alpha1"
)

const (
	KubeProxyModeIPTables = "iptables"
	KubeProxyModeIPVS     = "ipvs"
	KubeProxyModeNFTables = "nftables"

	// kubeProxyNFTablesMinimumVersion is the first Kubernetes release where the
	// nftables kube-proxy mode is enabled by default. It became alpha (default
	// disabled) in v1.29, beta (default enabled) in v1.31 and GA in v1.33.
	kubeProxyNFTablesMinimumVersion = "1.31.0"
)

// KubeProxyModeFromAnnotations resolves the kube-proxy mode from the
// TenantControlPlane annotations. An unset or empty annotation keeps the
// ACP default, iptables.
func KubeProxyModeFromAnnotations(annotations map[string]string) (kubeproxyconfig.ProxyMode, error) {
	value := annotations[kamajiv1alpha1.KubeProxyModeAnnotation]
	if value == "" {
		return kubeproxyconfig.ProxyMode(KubeProxyModeIPTables), nil
	}

	switch value {
	case KubeProxyModeIPTables, KubeProxyModeIPVS, KubeProxyModeNFTables:
		return kubeproxyconfig.ProxyMode(value), nil
	default:
		return "", fmt.Errorf("invalid %s annotation value %q: must be one of %s, %s, %s",
			kamajiv1alpha1.KubeProxyModeAnnotation, value, KubeProxyModeIPTables, KubeProxyModeIPVS, KubeProxyModeNFTables)
	}
}

// ValidateKubeProxyModeForVersion rejects kube-proxy modes that the target
// Kubernetes version cannot run. Only nftables requires a minimum version:
// it is only enabled by default starting with Kubernetes v1.31.
func ValidateKubeProxyModeForVersion(mode kubeproxyconfig.ProxyMode, kubernetesVersion string) error {
	if mode != kubeproxyconfig.ProxyMode(KubeProxyModeNFTables) {
		return nil
	}

	version, err := semver.ParseTolerant(kubernetesVersion)
	if err != nil {
		return fmt.Errorf("unable to parse Kubernetes version %q to validate %s=%s: %w",
			kubernetesVersion, kamajiv1alpha1.KubeProxyModeAnnotation, mode, err)
	}

	minimum := semver.MustParse(kubeProxyNFTablesMinimumVersion)
	if version.Major < minimum.Major || (version.Major == minimum.Major && version.Minor < minimum.Minor) {
		return fmt.Errorf("invalid %s annotation value %q: nftables mode requires Kubernetes v%d.%d or later (got %s)",
			kamajiv1alpha1.KubeProxyModeAnnotation, mode, minimum.Major, minimum.Minor, kubernetesVersion)
	}

	return nil
}

// KubeProxyModeFromConfigMapData returns the effective proxy mode from the
// kube-proxy ConfigMap data. An empty mode is reported as iptables, matching
// kubeadm's defaulting and kube-proxy behaviour.
func KubeProxyModeFromConfigMapData(data map[string]string) (kubeproxyconfig.ProxyMode, error) {
	raw, ok := data[KubeProxyConfigMapKey]
	if !ok || strings.TrimSpace(raw) == "" {
		return "", fmt.Errorf("kube-proxy configuration key %q is missing", KubeProxyConfigMapKey)
	}

	proxyConfig := &kubeproxyconfig.KubeProxyConfiguration{}
	if err := yaml.Unmarshal([]byte(raw), proxyConfig); err != nil {
		return "", fmt.Errorf("unable to decode kube-proxy configuration: %w", err)
	}

	if proxyConfig.Mode == "" {
		return kubeproxyconfig.ProxyMode(KubeProxyModeIPTables), nil
	}

	return proxyConfig.Mode, nil
}

// SetKubeProxyMode writes the proxy mode into the kubeadm kube-proxy component
// configuration before the addon manifests are rendered.
func SetKubeProxyMode(config *Configuration, mode kubeproxyconfig.ProxyMode) error {
	componentConfig, ok := config.InitConfiguration.ClusterConfiguration.ComponentConfigs[componentconfigs.KubeProxyGroup]
	if !ok {
		return fmt.Errorf("kube-proxy component configuration %q not found in kubeadm configuration", componentconfigs.KubeProxyGroup)
	}

	proxyConfig, ok := componentConfig.Get().(*kubeproxyconfig.KubeProxyConfiguration)
	if !ok {
		return fmt.Errorf("unexpected kube-proxy component configuration type %T", componentConfig.Get())
	}

	proxyConfig.Mode = mode
	componentConfig.Set(proxyConfig)

	return nil
}
