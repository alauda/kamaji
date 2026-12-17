// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package manager

import (
	"fmt"
	"time"

	kubeadmconstants "k8s.io/kubernetes/cmd/kubeadm/app/constants"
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
