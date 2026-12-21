// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package addons

import (
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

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
