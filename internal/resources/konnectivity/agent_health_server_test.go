// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package konnectivity

import (
	"slices"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	kamajiv1alpha1 "github.com/clastix/kamaji/api/v1alpha1"
)

func TestAgentHealthServer(t *testing.T) {
	tests := []struct {
		name        string
		hostNetwork bool
		extraArgs   kamajiv1alpha1.ExtraArgs
		wantHost    string
		wantPort    intstr.IntOrString
		wantProbe   string
	}{
		{
			name:     "pod network keeps every interface of the Pod",
			wantPort: intstr.FromInt32(8134),
		},
		{
			name:        "host network binds to loopback",
			hostNetwork: true,
			wantHost:    "127.0.0.1",
			wantPort:    intstr.FromInt32(8134),
			wantProbe:   "127.0.0.1",
		},
		{
			name:        "every interface requested through extraArgs",
			hostNetwork: true,
			extraArgs:   kamajiv1alpha1.ExtraArgs{"--health-server-host=0.0.0.0"},
			wantHost:    "0.0.0.0",
			wantPort:    intstr.FromInt32(8134),
		},
		{
			name:        "address and port overridden through extraArgs",
			hostNetwork: true,
			extraArgs:   kamajiv1alpha1.ExtraArgs{"--health-server-host=10.0.0.10", "--health-server-port=9134"},
			wantHost:    "10.0.0.10",
			wantPort:    intstr.FromInt32(9134),
			wantProbe:   "10.0.0.10",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tcp := agentTCP(nil)
			tcp.Spec.Addons.Konnectivity.KonnectivityAgentSpec.HostNetwork = tt.hostNetwork
			tcp.Spec.Addons.Konnectivity.KonnectivityAgentSpec.ExtraArgs = tt.extraArgs

			ds := &appsv1.DaemonSet{}
			if err := (&Agent{resource: ds}).mutate(t.Context(), tcp)(); err != nil {
				t.Fatalf("mutate: %v", err)
			}

			container := ds.Spec.Template.Spec.Containers[0]

			host, set := "", false
			for _, arg := range container.Args {
				if value, found := strings.CutPrefix(arg, "--health-server-host="); found {
					host, set = value, true
				}
			}

			if host != tt.wantHost || set != (tt.wantHost != "") {
				t.Errorf("--health-server-host = %q (set: %t), want %q", host, set, tt.wantHost)
			}

			if !slices.Contains(container.Args, "-v=3") {
				t.Errorf("missing default log level: %v", container.Args)
			}

			if slices.Contains(container.Args, "--admin-bind-address=127.0.0.1") != tt.hostNetwork {
				t.Errorf("unexpected admin bind address: %v", container.Args)
			}

			for _, p := range []struct {
				name             string
				probe            *corev1.Probe
				path             string
				period, failures int32
			}{
				{"startup", container.StartupProbe, "/healthz", 5, 60},
				{"readiness", container.ReadinessProbe, "/readyz", 30, 1},
				{"liveness", container.LivenessProbe, "/healthz", 30, 6},
			} {
				probe := p.probe
				if probe == nil || probe.HTTPGet == nil || probe.HTTPGet.Host != tt.wantProbe ||
					probe.HTTPGet.Port != tt.wantPort || probe.HTTPGet.Path != p.path ||
					probe.TimeoutSeconds != 5 || probe.PeriodSeconds != p.period || probe.FailureThreshold != p.failures {
					t.Errorf("unexpected %s probe: %+v", p.name, probe)
				}
			}
		})
	}
}

func TestAgentDaemonSetRollout(t *testing.T) {
	tcp := agentTCP(nil)
	agent := &tcp.Spec.Addons.Konnectivity.KonnectivityAgentSpec
	agent.HostNetwork = true
	agent.ExtraArgs = kamajiv1alpha1.ExtraArgs{"-v=5"}
	ds := &appsv1.DaemonSet{}
	mutate := (&Agent{resource: ds}).mutate(t.Context(), tcp)
	if err := mutate(); err != nil {
		t.Fatal(err)
	}
	spec := &ds.Spec.Template.Spec
	if !spec.HostNetwork || spec.DNSPolicy != corev1.DNSDefault || spec.PriorityClassName != "system-node-critical" {
		t.Errorf("hostNetwork=%t, DNS=%s, priority=%s", spec.HostNetwork, spec.DNSPolicy, spec.PriorityClassName)
	}
	if !slices.Contains(spec.Containers[0].Args, "-v=5") {
		t.Errorf("lost log level override: %v", spec.Containers[0].Args)
	}
	rolling := ds.Spec.UpdateStrategy.RollingUpdate
	if ds.Spec.UpdateStrategy.Type != appsv1.RollingUpdateDaemonSetStrategyType || rolling == nil ||
		rolling.MaxUnavailable == nil || *rolling.MaxUnavailable != intstr.FromString("10%") ||
		rolling.MaxSurge == nil || *rolling.MaxSurge != intstr.FromInt32(0) {
		t.Errorf("unexpected update strategy: %+v", ds.Spec.UpdateStrategy)
	}

	agent.HostNetwork = false
	if err := mutate(); err != nil {
		t.Fatal(err)
	}
	if spec.HostNetwork || spec.DNSPolicy != corev1.DNSClusterFirst || spec.Containers[0].ReadinessProbe.HTTPGet.Host != "" {
		t.Error("switching off hostNetwork must restore pod network DNS and probes")
	}
}
