// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package kubeadm

import (
	"fmt"

	kubeproxyconfig "k8s.io/kube-proxy/config/v1alpha1"
	"k8s.io/kubernetes/cmd/kubeadm/app/componentconfigs"

	kamajiv1alpha1 "github.com/clastix/kamaji/api/v1alpha1"
)

const (
	KubeProxyModeIPTables = "iptables"
	KubeProxyModeIPVS     = "ipvs"
	KubeProxyModeNFTables = "nftables"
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
