// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package manager

import (
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
)

func TestControlPlanePriorityClassFlag(t *testing.T) {
	const name = "control-plane-priority-class-name"
	flags := NewCmd(runtime.NewScheme()).Flags()
	if value, err := flags.GetString(name); err != nil || value != "" {
		t.Fatalf("default priority class = %q, error = %v", value, err)
	}
	if err := flags.Parse([]string{"--" + name + "=hcp-api-critical"}); err != nil {
		t.Fatal(err)
	}
	if value, err := flags.GetString(name); err != nil || value != "hcp-api-critical" {
		t.Fatalf("configured priority class = %q, error = %v", value, err)
	}
}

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

func TestCheckControlPlaneDeploymentFlags(t *testing.T) {
	testCases := []struct {
		name            string
		gracePeriod     time.Duration
		livenessPath    string
		imagePullPolicy string
		wantErr         bool
	}{
		{name: "defaults", gracePeriod: 30 * time.Second, livenessPath: "/livez", imagePullPolicy: "Always"},
		{name: "ACP", gracePeriod: 135 * time.Second, livenessPath: "/livez?exclude=etcd", imagePullPolicy: "IfNotPresent"},
		{name: "zero grace period", livenessPath: "/livez", imagePullPolicy: "Never"},
		{name: "negative grace period", gracePeriod: -time.Second, livenessPath: "/livez", imagePullPolicy: "Always", wantErr: true},
		{name: "fractional grace period", gracePeriod: 1500 * time.Millisecond, livenessPath: "/livez", imagePullPolicy: "Always", wantErr: true},
		{name: "relative path", gracePeriod: 30 * time.Second, livenessPath: "livez", imagePullPolicy: "Always", wantErr: true},
		{name: "unknown pull policy", gracePeriod: 30 * time.Second, livenessPath: "/livez", imagePullPolicy: "Sometimes", wantErr: true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkControlPlaneDeploymentFlags(tc.gracePeriod, tc.livenessPath, tc.imagePullPolicy)
			if (err != nil) != tc.wantErr {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
