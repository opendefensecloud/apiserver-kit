// Copyright BWI GmbH and apiserver-kit contributors
// SPDX-License-Identifier: Apache-2.0

package main_test

import (
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"go.opendefense.cloud/kit/envtest"
	"go.opendefense.cloud/kit/example/api/foo/v1alpha1"
	foov1alpha1ac "go.opendefense.cloud/kit/example/client-go/applyconfigurations/foo/v1alpha1"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

const statusManager = "status-writer"

// statusEntry returns the managedFields entry statusManager holds on the
// status subresource, or nil.
func statusEntry(bar *v1alpha1.Bar) *metav1.ManagedFieldsEntry {
	for i := range bar.ManagedFields {
		e := &bar.ManagedFields[i]
		if e.Manager == statusManager && e.Subresource == "status" && e.Operation == metav1.ManagedFieldsOperationApply {
			return e
		}
	}

	return nil
}

var _ = Describe("Bar status subresource", func() {
	var (
		ctx = envtest.Context()
		ns  = SetupTest(ctx)
	)

	createBar := func(name string) *v1alpha1.Bar {
		bar := &v1alpha1.Bar{
			Namespace: ns.Name,
			Name:      name,
			Labels:    map[string]string{"app": "bar"},
			Spec:      v1alpha1.BarSpec{Message: "hello"},
		}
		Expect(k8sClient.Create(ctx, bar)).To(Succeed())

		return bar
	}

	applyStatus := func(ac *foov1alpha1ac.BarApplyConfiguration) error {
		return k8sClient.Status().Apply(ctx, ac, client.FieldOwner(statusManager), client.ForceOwnership)
	}

	It("records managedFields for a status apply and removes a field the manager omits later", func() {
		bar := createBar("managed")

		By("applying phase and message to the status")
		Expect(applyStatus(foov1alpha1ac.Bar(bar.Name, ns.Name).
			WithStatus(foov1alpha1ac.BarStatus().WithPhase("Ready").WithMessage("all good")))).To(Succeed())

		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(bar), bar)).To(Succeed())
		Expect(bar.Status).To(Equal(v1alpha1.BarStatus{Phase: "Ready", Message: "all good"}))
		entry := statusEntry(bar)
		Expect(entry).NotTo(BeNil(), "the status apply must record a managedFields entry with subresource status")
		Expect(entry.FieldsV1.GetRawString()).To(ContainSubstring(`"f:phase"`))
		Expect(entry.FieldsV1.GetRawString()).To(ContainSubstring(`"f:message"`))

		By("applying again without the message")
		Expect(applyStatus(foov1alpha1ac.Bar(bar.Name, ns.Name).
			WithStatus(foov1alpha1ac.BarStatus().WithPhase("Ready")))).To(Succeed())

		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(bar), bar)).To(Succeed())
		Expect(bar.Status).To(Equal(v1alpha1.BarStatus{Phase: "Ready"}), "a field the manager stopped applying must be removed")
	})

	It("rejects a status apply whose uid belongs to a deleted object of the same name", func() {
		bar := createBar("recreated")
		staleUID := bar.UID

		By("re-creating the bar under the same name")
		Expect(k8sClient.Delete(ctx, bar)).To(Succeed())
		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(bar), &v1alpha1.Bar{}))
		}).Should(BeTrue())
		bar = createBar("recreated")
		Expect(bar.UID).NotTo(Equal(staleUID))

		By("applying status with the stale uid")
		err := applyStatus(foov1alpha1ac.Bar(bar.Name, ns.Name).
			WithUID(staleUID).
			WithStatus(foov1alpha1ac.BarStatus().WithPhase("Stale")))
		Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected 422 for the immutable uid, got %v", err)

		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(bar), bar)).To(Succeed())
		Expect(bar.Status.Phase).To(BeEmpty())

		By("applying status with the current uid")
		Expect(applyStatus(foov1alpha1ac.Bar(bar.Name, ns.Name).
			WithUID(bar.UID).
			WithStatus(foov1alpha1ac.BarStatus().WithPhase("Ready")))).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(bar), bar)).To(Succeed())
		Expect(bar.Status.Phase).To(Equal("Ready"))
	})

	It("ignores spec and metadata other than uid in a status apply", func() {
		bar := createBar("ignored")
		finalizers := bar.Finalizers

		Expect(applyStatus(foov1alpha1ac.Bar(bar.Name, ns.Name).
			WithLabels(map[string]string{"app": "changed", "extra": "x"}).
			WithAnnotations(map[string]string{"note": "x"}).
			WithFinalizers("example.com/blocked").
			WithSpec(foov1alpha1ac.BarSpec().WithMessage("changed")).
			WithStatus(foov1alpha1ac.BarStatus().WithPhase("Ready")))).To(Succeed())

		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(bar), bar)).To(Succeed())
		Expect(bar.Status.Phase).To(Equal("Ready"))
		Expect(bar.Spec.Message).To(Equal("hello"))
		Expect(bar.Labels).To(Equal(map[string]string{"app": "bar"}))
		Expect(bar.Annotations).To(BeEmpty())
		Expect(bar.Finalizers).To(Equal(finalizers))

		By("not recording ownership of the fields the status update ignored")
		entry := statusEntry(bar)
		Expect(entry).NotTo(BeNil())
		Expect(entry.FieldsV1.GetRawString()).NotTo(ContainSubstring(`"f:spec"`))
		Expect(entry.FieldsV1.GetRawString()).NotTo(ContainSubstring(`"f:metadata"`))

		By("letting the main resource keep owning and changing the spec without a conflict")
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(bar), bar)).To(Succeed())
		bar.Spec.Message = "updated"
		Expect(k8sClient.Update(ctx, bar)).To(Succeed())
		Expect(bar.Status.Phase).To(Equal("Ready"))
	})

	It("rejects a status update for an object that no longer exists", func() {
		bar := createBar("gone")
		Expect(k8sClient.Delete(ctx, bar)).To(Succeed())
		Eventually(func() bool {
			return apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(bar), &v1alpha1.Bar{}))
		}).Should(BeTrue())

		err := applyStatus(foov1alpha1ac.Bar(bar.Name, ns.Name).
			WithUID(bar.UID).
			WithStatus(foov1alpha1ac.BarStatus().WithPhase("Ready")))
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsNotFound(err) || apierrors.IsConflict(err)).To(BeTrue(), "got %v", err)
	})
})
