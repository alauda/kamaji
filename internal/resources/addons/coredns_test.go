// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package addons

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestCoreDNSDeploymentPlacement(t *testing.T) {
	ctx := t.Context()
	c := &CoreDNS{}
	if err := c.Define(ctx, nil); err != nil {
		t.Fatal(err)
	}
	c.deployment.Spec.Template.Spec.Affinity = &corev1.Affinity{
		NodeAffinity: &corev1.NodeAffinity{},
		PodAntiAffinity: &corev1.PodAntiAffinity{
			PreferredDuringSchedulingIgnoredDuringExecution: []corev1.WeightedPodAffinityTerm{{Weight: 100}},
		},
	}
	tenant := fake.NewClientBuilder().Build()
	if _, err := c.mutateDeployment(ctx, tenant); err != nil {
		t.Fatal(err)
	}

	got := &appsv1.Deployment{}
	if err := tenant.Get(ctx, client.ObjectKeyFromObject(c.deployment), got); err != nil {
		t.Fatal(err)
	}
	affinity := got.Spec.Template.Spec.Affinity
	if affinity == nil || affinity.NodeAffinity == nil || affinity.PodAntiAffinity == nil {
		t.Fatalf("missing pod anti-affinity or lost node affinity: %+v", affinity)
	}
	anti := affinity.PodAntiAffinity
	preferred := anti.PreferredDuringSchedulingIgnoredDuringExecution
	required := anti.RequiredDuringSchedulingIgnoredDuringExecution
	if len(required) != 0 || len(preferred) != 1 || preferred[0].Weight != 100 ||
		preferred[0].PodAffinityTerm.TopologyKey != corev1.LabelHostname || preferred[0].PodAffinityTerm.LabelSelector == nil ||
		preferred[0].PodAffinityTerm.LabelSelector.MatchLabels["k8s-app"] != "kube-dns" {
		t.Errorf("unexpected CoreDNS anti-affinity: %+v", anti)
	}
	rolling := got.Spec.Strategy.RollingUpdate
	if got.Spec.Strategy.Type != appsv1.RollingUpdateDeploymentStrategyType || rolling == nil ||
		rolling.MaxSurge == nil || *rolling.MaxSurge != intstr.FromInt32(0) ||
		rolling.MaxUnavailable == nil || *rolling.MaxUnavailable != intstr.FromInt32(1) {
		t.Errorf("unexpected CoreDNS strategy: %+v", got.Spec.Strategy)
	}
}
