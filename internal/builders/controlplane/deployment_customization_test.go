// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package controlplane

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	appsv1defaults "k8s.io/kubernetes/pkg/apis/apps/v1"
	pointer "k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	kamajiv1alpha1 "github.com/clastix/kamaji/api/v1alpha1"
)

var _ = Describe("Controlplane Deployment customization", func() {
	var (
		d   Deployment
		tcp kamajiv1alpha1.TenantControlPlane
	)

	BeforeEach(func() {
		scheme := runtime.NewScheme()
		utilruntime.Must(clientgoscheme.AddToScheme(scheme))
		utilruntime.Must(appsv1defaults.RegisterDefaults(scheme))

		d = Deployment{
			Client:    fake.NewClientBuilder().WithScheme(scheme).Build(),
			DataStore: kamajiv1alpha1.DataStore{Spec: kamajiv1alpha1.DataStoreSpec{Driver: kamajiv1alpha1.KineMySQLDriver}},
		}

		tcp = kamajiv1alpha1.TenantControlPlane{}
		tcp.Spec.Kubernetes.Version = "v1.36.4"
		tcp.Spec.NetworkProfile.Port = 6443
		tcp.Spec.ControlPlane.Deployment.Replicas = pointer.To(int32(3))
		tcp.Spec.Addons.Konnectivity = &kamajiv1alpha1.KonnectivitySpec{}
	})

	build := func(deployment *appsv1.Deployment) *corev1.PodSpec {
		d.Build(context.Background(), deployment, tcp)

		return &deployment.Spec.Template.Spec
	}

	containerByName := func(spec *corev1.PodSpec, name string) corev1.Container {
		for _, c := range spec.Containers {
			if c.Name == name {
				return c
			}
		}
		Fail("container not found: " + name)

		return corev1.Container{}
	}

	It("keeps the upstream behavior with the zero values", func() {
		spec := build(&appsv1.Deployment{})

		Expect(spec.TerminationGracePeriodSeconds).To(HaveValue(BeEquivalentTo(corev1.DefaultTerminationGracePeriodSeconds)))

		apiServer := containerByName(spec, apiServerContainerName)
		Expect(apiServer.LivenessProbe.HTTPGet.Path).To(Equal("/livez"))
		Expect(apiServer.StartupProbe.HTTPGet.Path).To(Equal("/livez"))
		Expect(apiServer.ReadinessProbe.HTTPGet.Path).To(Equal("/readyz"))

		for _, name := range []string{apiServerContainerName, kineContainerName, konnectivityServerName} {
			Expect(containerByName(spec, name).ImagePullPolicy).To(Equal(corev1.PullAlways), name)
		}
	})

	It("applies the configured values", func() {
		d.TerminationGracePeriodSeconds = pointer.To(int64(135))
		d.APIServerLivenessProbePath = "/livez?exclude=etcd"
		d.ImagePullPolicy = corev1.PullIfNotPresent

		spec := build(&appsv1.Deployment{})

		Expect(spec.TerminationGracePeriodSeconds).To(HaveValue(BeEquivalentTo(135)))

		apiServer := containerByName(spec, apiServerContainerName)
		Expect(apiServer.LivenessProbe.HTTPGet.Path).To(Equal("/livez?exclude=etcd"))
		// The startup and readiness probes still require the DataStore.
		Expect(apiServer.StartupProbe.HTTPGet.Path).To(Equal("/livez"))
		Expect(apiServer.ReadinessProbe.HTTPGet.Path).To(Equal("/readyz"))

		for _, name := range []string{apiServerContainerName, kineContainerName, konnectivityServerName} {
			Expect(containerByName(spec, name).ImagePullPolicy).To(Equal(corev1.PullIfNotPresent), name)
		}
	})

	It("keeps the probe overrides along with the liveness probe path", func() {
		d.APIServerLivenessProbePath = "/livez?exclude=etcd"
		tcp.Spec.ControlPlane.Deployment.Probes = &kamajiv1alpha1.ControlPlaneProbes{
			APIServer: &kamajiv1alpha1.ProbeSet{Liveness: &kamajiv1alpha1.ProbeSpec{PeriodSeconds: pointer.To(int32(60))}},
		}

		apiServer := containerByName(build(&appsv1.Deployment{}), apiServerContainerName)
		Expect(apiServer.LivenessProbe.HTTPGet.Path).To(Equal("/livez?exclude=etcd"))
		Expect(apiServer.LivenessProbe.PeriodSeconds).To(BeEquivalentTo(60))
	})

	It("keeps the current grace period of an existing Deployment when unset, as upstream does", func() {
		deployment := &appsv1.Deployment{}
		d.TerminationGracePeriodSeconds = pointer.To(int64(135))
		build(deployment)

		d.TerminationGracePeriodSeconds = nil
		Expect(build(deployment).TerminationGracePeriodSeconds).To(HaveValue(BeEquivalentTo(135)))
	})

	It("restores the configured grace period on an existing Deployment", func() {
		deployment := &appsv1.Deployment{}
		d.TerminationGracePeriodSeconds = pointer.To(int64(135))
		build(deployment)

		d.TerminationGracePeriodSeconds = pointer.To(int64(corev1.DefaultTerminationGracePeriodSeconds))
		Expect(build(deployment).TerminationGracePeriodSeconds).To(HaveValue(BeEquivalentTo(corev1.DefaultTerminationGracePeriodSeconds)))
	})
})
