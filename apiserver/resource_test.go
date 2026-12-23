// Copyright BWI GmbH and apiserver-kit contributors
// SPDX-License-Identifier: Apache-2.0

package apiserver

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// statusObj is a resource with a spec and a status subresource.
type statusObj struct {
	metav1.TypeMeta
	metav1.ObjectMeta
	Spec   string
	Status []string
}

func (s *statusObj) GetObjectMeta() *metav1.ObjectMeta { return &s.ObjectMeta }
func (s *statusObj) NamespaceScoped() bool             { return true }
func (s *statusObj) New() runtime.Object               { return &statusObj{} }
func (s *statusObj) NewList() runtime.Object           { return &mockResourceList{} }

func (s *statusObj) GetGroupResource() schema.GroupResource {
	return schema.GroupResource{Group: "test.example.com", Resource: "statusobjs"}
}

func (s *statusObj) CopyStatusTo(obj runtime.Object) {
	if o, ok := obj.(*statusObj); ok {
		o.Status = s.Status
	}
}

func (s *statusObj) DeepCopyInto(out *statusObj) {
	*out = *s
	s.ObjectMeta.DeepCopyInto(&out.ObjectMeta)
	out.Status = append([]string(nil), s.Status...)
}

func (s *statusObj) DeepCopyObject() runtime.Object {
	out := &statusObj{}
	s.DeepCopyInto(out)

	return out
}

var _ = Describe("prepareForStatusUpdate", func() {
	var old, req *statusObj

	BeforeEach(func() {
		old = &statusObj{
			Name:            "obj",
			UID:             types.UID("stored-uid"),
			ResourceVersion: "7",
			Labels:          map[string]string{"app": "stored"},
			Annotations:     map[string]string{"note": "stored"},
			Finalizers:      []string{"example.com/stored"},
			OwnerReferences: []metav1.OwnerReference{{Name: "owner", UID: "owner-uid"}},
			ManagedFields:   []metav1.ManagedFieldsEntry{{Manager: "stored"}},
			Spec:            "stored-spec",
			Status:          []string{"stored-status"},
		}
		req = &statusObj{
			Name:            "obj",
			UID:             types.UID("request-uid"),
			ResourceVersion: "7",
			Labels:          map[string]string{"app": "request"},
			Annotations:     map[string]string{"note": "request"},
			Finalizers:      []string{"example.com/request"},
			ManagedFields: []metav1.ManagedFieldsEntry{
				{Manager: "stored"},
				{Manager: "status-writer", Subresource: "status"},
			},
			Spec:   "request-spec",
			Status: []string{"request-status"},
		}
	})

	It("keeps the request's status, managedFields and uid", func() {
		prepareForStatusUpdate[*statusObj, *statusObj](context.Background(), req, old)

		Expect(req.Status).To(Equal([]string{"request-status"}))
		Expect(req.ManagedFields).To(Equal([]metav1.ManagedFieldsEntry{
			{Manager: "stored"},
			{Manager: "status-writer", Subresource: "status"},
		}))
		Expect(req.UID).To(Equal(types.UID("request-uid")))
	})

	It("resets the spec and all other metadata to the stored object", func() {
		prepareForStatusUpdate[*statusObj, *statusObj](context.Background(), req, old)

		Expect(req.Spec).To(Equal("stored-spec"))
		Expect(req.Labels).To(Equal(map[string]string{"app": "stored"}))
		Expect(req.Annotations).To(Equal(map[string]string{"note": "stored"}))
		Expect(req.Finalizers).To(Equal([]string{"example.com/stored"}))
		Expect(req.OwnerReferences).To(Equal([]metav1.OwnerReference{{Name: "owner", UID: "owner-uid"}}))
	})

	It("leaves the stored object untouched", func() {
		want := old.DeepCopyObject()

		prepareForStatusUpdate[*statusObj, *statusObj](context.Background(), req, old)

		Expect(old).To(Equal(want))
	})

	It("does not alias the stored object's metadata", func() {
		prepareForStatusUpdate[*statusObj, *statusObj](context.Background(), req, old)

		req.Labels["app"] = "mutated"
		Expect(old.Labels).To(Equal(map[string]string{"app": "stored"}))
	})
})
