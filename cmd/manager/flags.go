// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package manager

import (
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	kubeadmconstants "k8s.io/kubernetes/cmd/kubeadm/app/constants"
	"k8s.io/utils/ptr"
)

// checkCertificateValidityPeriods validates the certificate and CA validity flags, where zero stands for the kubeadm default:
// a certificate must outlive the renewal deadline, otherwise it would be rotated at every reconciliation,
// and must not outlive the CA signing it.
func checkCertificateValidityPeriods(certificate, ca, expirationDeadline time.Duration) error {
	if certificate < 0 || ca < 0 {
		return fmt.Errorf("certificate validity periods cannot be negative")
	}

	if certificate == 0 {
		certificate = kubeadmconstants.CertificateValidityPeriod
	}

	if ca == 0 {
		ca = kubeadmconstants.CACertificateValidityPeriod
	}

	if certificate <= expirationDeadline {
		return fmt.Errorf("certificate validity period (%s) must be greater than the certificate expiration deadline (%s)", certificate, expirationDeadline)
	}

	if certificate > ca {
		return fmt.Errorf("certificate validity period (%s) cannot be greater than the CA one (%s)", certificate, ca)
	}

	return nil
}

// checkControlPlaneDeploymentFlags validates the flags customizing the Tenant Control Plane Deployment.
func checkControlPlaneDeploymentFlags(terminationGracePeriod time.Duration, apiServerLivenessProbePath, imagePullPolicy string) error {
	if terminationGracePeriod < 0 || terminationGracePeriod%time.Second != 0 {
		return fmt.Errorf("control plane termination grace period must be a non-negative number of whole seconds, got %s", terminationGracePeriod)
	}

	if !strings.HasPrefix(apiServerLivenessProbePath, "/") {
		return fmt.Errorf("kube-apiserver liveness probe path must start with a slash, got %q", apiServerLivenessProbePath)
	}

	switch corev1.PullPolicy(imagePullPolicy) {
	case corev1.PullAlways, corev1.PullIfNotPresent, corev1.PullNever:
		return nil
	default:
		return fmt.Errorf("control plane image pull policy must be one of Always, IfNotPresent, or Never, got %q", imagePullPolicy)
	}
}

func gracePeriodSeconds(period time.Duration) *int64 {
	return ptr.To(int64(period / time.Second))
}
