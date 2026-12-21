// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package kubeadm

import (
	"fmt"

	"github.com/blang/semver"
	kubeproxyconfig "k8s.io/kube-proxy/config/v1alpha1"
	"k8s.io/kubernetes/cmd/kubeadm/app/componentconfigs"

	kamajiv1alpha1 "github.com/clastix/kamaji/api/v1alpha1"
)

const (
	KubeProxyModeIPTables = "iptables"
	KubeProxyModeIPVS     = "ipvs"
	KubeProxyModeNFTables = "nftables"

	// kubeProxyNFTablesMinimumVersion is the first kube-proxy release where the
	// nftables mode is accepted without enabling an alpha feature gate. The
	// feature became alpha (gate default off) in v1.29, beta (gate default on)
	// in v1.31 and GA in v1.33. kube-proxy's default mode remains iptables.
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

// KubeProxyVersionForTCP resolves the effective kube-proxy version for the
// TenantControlPlane: an explicit kube-proxy image tag takes precedence when
// the addon is enabled, otherwise the tenant Kubernetes version is used.
func KubeProxyVersionForTCP(tcp *kamajiv1alpha1.TenantControlPlane) string {
	if tcp.Spec.Addons.KubeProxy != nil && tcp.Spec.Addons.KubeProxy.ImageTag != "" {
		return tcp.Spec.Addons.KubeProxy.ImageTag
	}

	return tcp.Spec.Kubernetes.Version
}

// ValidateKubeProxyModeForVersion rejects kube-proxy modes that the effective
// kube-proxy version cannot run. Only nftables requires a minimum version: it
// is accepted without enabling the alpha feature gate starting with v1.31.
func ValidateKubeProxyModeForVersion(mode kubeproxyconfig.ProxyMode, kubeProxyVersion string) error {
	if mode != kubeproxyconfig.ProxyMode(KubeProxyModeNFTables) {
		return nil
	}

	version, err := semver.ParseTolerant(kubeProxyVersion)
	if err != nil {
		return fmt.Errorf("unable to parse kube-proxy version %q to validate %s=%s: %w",
			kubeProxyVersion, kamajiv1alpha1.KubeProxyModeAnnotation, mode, err)
	}

	minimum := semver.MustParse(kubeProxyNFTablesMinimumVersion)
	if version.Major < minimum.Major || (version.Major == minimum.Major && version.Minor < minimum.Minor) {
		return fmt.Errorf("invalid %s annotation value %q: nftables mode requires kube-proxy v%d.%d or later (got %s)",
			kamajiv1alpha1.KubeProxyModeAnnotation, mode, minimum.Major, minimum.Minor, kubeProxyVersion)
	}

	return nil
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
