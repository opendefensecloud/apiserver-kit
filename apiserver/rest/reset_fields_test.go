// Copyright BWI GmbH and apiserver-kit contributors
// SPDX-License-Identifier: Apache-2.0

package rest

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/structured-merge-diff/v6/fieldpath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// versionedStatusObj stands in for a versioned API type with a status subresource.
type versionedStatusObj struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   string `json:"spec,omitempty"`
	Extra  string `json:"extra,omitempty"`
	Status string `json:"status,omitempty"`
	hidden string //nolint:unused // proves unexported fields are skipped
	Opaque string `json:"-"`
}

func (v *versionedStatusObj) DeepCopyObject() runtime.Object {
	clone := *v

	return &clone
}

var _ = Describe("StatusResetFields", func() {
	internal := schema.GroupVersion{Group: "arc", Version: runtime.APIVersionInternal}
	v1 := schema.GroupVersion{Group: "arc", Version: "v1"}
	v2 := schema.GroupVersion{Group: "arc", Version: "v2"}

	newScheme := func() *runtime.Scheme {
		scheme := runtime.NewScheme()
		scheme.AddKnownTypeWithName(internal.WithKind("Thing"), &testObj{})
		scheme.AddKnownTypeWithName(v1.WithKind("Thing"), &versionedStatusObj{})
		scheme.AddKnownTypeWithName(v2.WithKind("Thing"), &versionedStatusObj{})

		return scheme
	}

	It("resets metadata and every top-level field except status, per group version", func() {
		fields, err := StatusResetFields(newScheme(), &testObj{}, v1, v2)
		Expect(err).NotTo(HaveOccurred())
		Expect(fields).To(HaveLen(2))

		want := fieldpath.NewSet(
			fieldpath.MakePathOrDie("metadata"),
			fieldpath.MakePathOrDie("spec"),
			fieldpath.MakePathOrDie("extra"),
		)
		for _, gv := range []schema.GroupVersion{v1, v2} {
			set := fields.GetResetFields()[fieldpath.APIVersion(gv.String())]
			Expect(set).NotTo(BeNil())
			Expect(set.Equals(want)).To(BeTrue(), "got %s for %s", set.String(), gv)
		}
	})

	It("fails for a version that does not register the kind", func() {
		_, err := StatusResetFields(newScheme(), &testObj{}, schema.GroupVersion{Group: "arc", Version: "v3"})
		Expect(err).To(HaveOccurred())
	})

	It("fails for an object the scheme does not know", func() {
		_, err := StatusResetFields(newScheme(), &plainObj{}, v1)
		Expect(err).To(HaveOccurred())
	})
})
