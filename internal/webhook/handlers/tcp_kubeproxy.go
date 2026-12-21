// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package handlers

import (
	"context"
	"fmt"

	"gomodules.xyz/jsonpatch/v2"
	"k8s.io/apimachinery/pkg/runtime"
	kubeproxyconfig "k8s.io/kube-proxy/config/v1alpha1"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	kamajiv1alpha1 "github.com/clastix/kamaji/api/v1alpha1"
	"github.com/clastix/kamaji/internal/kubeadm"
	"github.com/clastix/kamaji/internal/webhook/utils"
)

// TenantControlPlaneKubeProxyMode validates the kube-proxy mode annotation.
// The mode is only configurable when the TenantControlPlane is created: it is
// rendered into the tenant kube-proxy ConfigMap and cannot be changed later.
type TenantControlPlaneKubeProxyMode struct{}

func (t TenantControlPlaneKubeProxyMode) OnCreate(object runtime.Object) AdmissionResponse {
	return func(context.Context, admission.Request) ([]jsonpatch.JsonPatchOperation, error) {
		tcp := object.(*kamajiv1alpha1.TenantControlPlane) //nolint:forcetypeassert

		_, err := validateKubeProxyMode(tcp)

		return nil, err
	}
}

func (t TenantControlPlaneKubeProxyMode) OnDelete(runtime.Object) AdmissionResponse {
	return utils.NilOp()
}

func (t TenantControlPlaneKubeProxyMode) OnUpdate(newObject, oldObject runtime.Object) AdmissionResponse {
	return func(context.Context, admission.Request) ([]jsonpatch.JsonPatchOperation, error) {
		tcp, previousTCP := newObject.(*kamajiv1alpha1.TenantControlPlane), oldObject.(*kamajiv1alpha1.TenantControlPlane) //nolint:forcetypeassert

		if tcp.DeletionTimestamp != nil {
			return nil, nil
		}

		mode, err := validateKubeProxyMode(tcp)
		if err != nil {
			return nil, err
		}

		previousMode, err := validateKubeProxyMode(previousTCP)
		if err != nil {
			// The previous annotation was invalid or unsupported for the
			// previous kube-proxy version, so it was never applied and the
			// effective mode is the default, iptables. Only allow repairing it
			// to that default.
			if mode != kubeproxyconfig.ProxyMode(kubeadm.KubeProxyModeIPTables) {
				return nil, fmt.Errorf("%s: kube-proxy mode is immutable after creation, cannot change from default %q to %q",
					kamajiv1alpha1.KubeProxyModeAnnotation, kubeadm.KubeProxyModeIPTables, mode)
			}

			return nil, nil
		}

		if previousMode != mode {
			return nil, fmt.Errorf("%s: kube-proxy mode is immutable after creation, cannot change %q to %q",
				kamajiv1alpha1.KubeProxyModeAnnotation, previousMode, mode)
		}

		return nil, nil
	}
}

func validateKubeProxyMode(tcp *kamajiv1alpha1.TenantControlPlane) (kubeproxyconfig.ProxyMode, error) {
	mode, err := kubeadm.KubeProxyModeFromAnnotations(tcp.GetAnnotations())
	if err != nil {
		return "", err
	}

	if err = kubeadm.ValidateKubeProxyModeForVersion(mode, kubeProxyVersion(tcp)); err != nil {
		return "", err
	}

	return mode, nil
}

func kubeProxyVersion(tcp *kamajiv1alpha1.TenantControlPlane) string {
	imageTag := ""
	if tcp.Spec.Addons.KubeProxy != nil {
		imageTag = tcp.Spec.Addons.KubeProxy.ImageTag
	}

	return kubeadm.KubeProxyVersion(tcp.Spec.Kubernetes.Version, imageTag)
}
