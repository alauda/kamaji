// Copyright 2022 Clastix Labs
// SPDX-License-Identifier: Apache-2.0

package handlers_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"

	kamajiv1alpha1 "github.com/clastix/kamaji/api/v1alpha1"
	"github.com/clastix/kamaji/internal/webhook/handlers"
)

var _ = Describe("TCP kube-proxy mode Validation Webhook", func() {
	var (
		ctx     context.Context
		handler handlers.TenantControlPlaneKubeProxyMode
		tcp     *kamajiv1alpha1.TenantControlPlane
	)

	BeforeEach(func() {
		ctx = context.Background()

		handler = handlers.TenantControlPlaneKubeProxyMode{}

		tcp = &kamajiv1alpha1.TenantControlPlane{
			ObjectMeta: metav1.ObjectMeta{
				Name:      "test-tcp",
				Namespace: "default",
			},
		}
		tcp.Spec.Kubernetes.Version = "v1.36.4"
	})

	setMode := func(target *kamajiv1alpha1.TenantControlPlane, mode string) {
		if target.Annotations == nil {
			target.Annotations = map[string]string{}
		}

		target.Annotations[kamajiv1alpha1.KubeProxyModeAnnotation] = mode
	}

	Context("on creation", func() {
		It("should allow a TenantControlPlane without the annotation", func() {
			_, err := handler.OnCreate(tcp)(ctx, admission.Request{})
			Expect(err).ToNot(HaveOccurred())
		})

		DescribeTable("should allow supported modes",
			func(mode string) {
				setMode(tcp, mode)

				_, err := handler.OnCreate(tcp)(ctx, admission.Request{})
				Expect(err).ToNot(HaveOccurred())
			},
			Entry("iptables", "iptables"),
			Entry("ipvs", "ipvs"),
			Entry("nftables", "nftables"),
		)

		It("should deny an invalid mode", func() {
			setMode(tcp, "ntfs")

			_, err := handler.OnCreate(tcp)(ctx, admission.Request{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring(kamajiv1alpha1.KubeProxyModeAnnotation))
			Expect(err.Error()).To(ContainSubstring("nftables"))
		})

		It("should deny nftables on a Kubernetes version older than v1.31", func() {
			setMode(tcp, "nftables")
			tcp.Spec.Kubernetes.Version = "v1.30.9"

			_, err := handler.OnCreate(tcp)(ctx, admission.Request{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("v1.31"))
		})

		It("should deny nftables when the kube-proxy image tag is older than v1.31", func() {
			setMode(tcp, "nftables")
			tcp.Spec.Addons.KubeProxy = &kamajiv1alpha1.AddonSpec{ImageTag: "v1.30.9"}

			_, err := handler.OnCreate(tcp)(ctx, admission.Request{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("v1.31"))
		})

		It("should allow nftables when the kube-proxy image tag supports it", func() {
			setMode(tcp, "nftables")
			tcp.Spec.Kubernetes.Version = "v1.30.9"
			tcp.Spec.Addons.KubeProxy = &kamajiv1alpha1.AddonSpec{ImageTag: "v1.31.0"}

			_, err := handler.OnCreate(tcp)(ctx, admission.Request{})
			Expect(err).ToNot(HaveOccurred())
		})
	})

	Context("on update", func() {
		It("should allow updates that keep the annotation unchanged", func() {
			setMode(tcp, "ipvs")
			oldTCP := tcp.DeepCopy()
			replicas := int32(3)
			tcp.Spec.ControlPlane.Deployment.Replicas = &replicas

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).ToNot(HaveOccurred())
		})

		It("should deny changing the mode", func() {
			setMode(tcp, "iptables")
			oldTCP := tcp.DeepCopy()
			setMode(tcp, "ipvs")

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("immutable"))
			Expect(err.Error()).To(ContainSubstring(kamajiv1alpha1.KubeProxyModeAnnotation))
		})

		It("should deny removing the annotation when the deployed mode is not the default", func() {
			setMode(tcp, "ipvs")
			oldTCP := tcp.DeepCopy()
			delete(tcp.Annotations, kamajiv1alpha1.KubeProxyModeAnnotation)

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("immutable"))
		})

		It("should deny an invalid mode even before checking immutability", func() {
			setMode(tcp, "ipvs")
			oldTCP := tcp.DeepCopy()
			setMode(tcp, "ntfs")

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("nftables"))
		})

		It("should allow explicitly setting iptables when the annotation was absent", func() {
			oldTCP := tcp.DeepCopy()
			setMode(tcp, "iptables")

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).ToNot(HaveOccurred())
		})

		It("should allow removing the annotation when it was iptables", func() {
			setMode(tcp, "iptables")
			oldTCP := tcp.DeepCopy()
			delete(tcp.Annotations, kamajiv1alpha1.KubeProxyModeAnnotation)

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).ToNot(HaveOccurred())
		})

		It("should allow fixing a legacy invalid annotation to iptables", func() {
			setMode(tcp, "ntfs")
			oldTCP := tcp.DeepCopy()
			setMode(tcp, "iptables")

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).ToNot(HaveOccurred())
		})

		It("should deny fixing a legacy invalid annotation to a non-default mode", func() {
			setMode(tcp, "ntfs")
			oldTCP := tcp.DeepCopy()
			setMode(tcp, "ipvs")

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("immutable"))
			Expect(err.Error()).To(ContainSubstring("iptables"))
		})

		It("should allow fixing an nftables annotation unsupported by the previous version to iptables", func() {
			setMode(tcp, "nftables")
			tcp.Spec.Kubernetes.Version = "v1.30.9"
			oldTCP := tcp.DeepCopy()
			setMode(tcp, "iptables")

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).ToNot(HaveOccurred())
		})

		It("should deny enabling a previously unsupported nftables annotation by upgrading the version", func() {
			setMode(tcp, "nftables")
			tcp.Spec.Kubernetes.Version = "v1.30.9"
			oldTCP := tcp.DeepCopy()
			tcp.Spec.Kubernetes.Version = "v1.31.0"

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("immutable"))
		})

		It("should deny changing the kube-proxy image tag to an unsupported version for nftables", func() {
			setMode(tcp, "nftables")
			tcp.Spec.Addons.KubeProxy = &kamajiv1alpha1.AddonSpec{ImageTag: "v1.31.0"}
			oldTCP := tcp.DeepCopy()
			tcp.Spec.Addons.KubeProxy.ImageTag = "v1.30.9"

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring("v1.31"))
		})

		It("should allow changing an unrelated field while nftables and its version stay valid", func() {
			setMode(tcp, "nftables")
			tcp.Spec.Addons.KubeProxy = &kamajiv1alpha1.AddonSpec{ImageTag: "v1.31.0"}
			oldTCP := tcp.DeepCopy()
			replicas := int32(3)
			tcp.Spec.ControlPlane.Deployment.Replicas = &replicas

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).ToNot(HaveOccurred())
		})

		It("should allow explicitly switching from iptables to removing the annotation", func() {
			setMode(tcp, "iptables")
			oldTCP := tcp.DeepCopy()
			delete(tcp.Annotations, kamajiv1alpha1.KubeProxyModeAnnotation)

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).ToNot(HaveOccurred())
		})

		It("should allow updates while the TenantControlPlane is being deleted", func() {
			setMode(tcp, "iptables")
			oldTCP := tcp.DeepCopy()
			setMode(tcp, "ipvs")
			now := metav1.Now()
			tcp.DeletionTimestamp = &now

			_, err := handler.OnUpdate(tcp, oldTCP)(ctx, admission.Request{})
			Expect(err).ToNot(HaveOccurred())
		})
	})

	Context("on deletion", func() {
		It("should always allow delete operations", func() {
			setMode(tcp, "ntfs")

			_, err := handler.OnDelete(tcp)(ctx, admission.Request{})
			Expect(err).ToNot(HaveOccurred())
		})
	})
})
