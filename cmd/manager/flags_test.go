// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package manager

import (
	"testing"
	"time"
)

func TestCheckCertificateValidityPeriods(t *testing.T) {
	const day = 24 * time.Hour

	testCases := []struct {
		name        string
		certificate time.Duration
		ca          time.Duration
		wantErr     bool
	}{
		{name: "kubeadm defaults"},
		{name: "ten years", certificate: 3650 * day, ca: 3650 * day},
		{name: "certificate only, within the default CA", certificate: 3650 * day},
		{name: "negative", certificate: -day, wantErr: true},
		{name: "not greater than the deadline", certificate: day, wantErr: true},
		{name: "outliving the CA", certificate: 3650 * day, ca: 365 * day, wantErr: true},
		{name: "outliving the default CA", certificate: 3651 * day, wantErr: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkCertificateValidityPeriods(tc.certificate, tc.ca, day)
			if (err != nil) != tc.wantErr {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
