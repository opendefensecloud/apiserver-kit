// Copyright BWI GmbH and apiserver-kit contributors
// SPDX-License-Identifier: Apache-2.0

package apiserver

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"k8s.io/apiserver/pkg/server"

	"go.opendefense.cloud/kit/apiserver/resource"
	"go.opendefense.cloud/kit/apiserver/rest"
)

// ResourceHandler holds the configuration for registering a resource with the API server.
type ResourceHandler struct {
	groupVersions []schema.GroupVersion
	apiGroupFn    APIGroupFn
}

// Resource registers a Kubernetes resource with the API server.
//
// The type parameters are:
//   - E: the internal resource type implementing resource.Object
//   - T: the typed resource (e.g., *Bar) that also implements resource.ObjectWithDeepCopy[E]
//
// The gvs parameter specifies which group versions to register.
//
// To customize the resource's short names or singular name in kubectl, implement
// ShortNamesProvider or SingularNameProvider on the resource type T:
//
//	func (b *Bar) ShortNames() []string {
//	    return []string{"br"}
//	}
//
//	func (b *Bar) GetSingularName() string {
//	    return "bar"
//	}
func Resource[E resource.Object, T resource.ObjectWithDeepCopy[E]](obj T, gvs ...schema.GroupVersion) ResourceHandler {
	return ResourceHandler{
		groupVersions: gvs,
		apiGroupFn: func(scheme *runtime.Scheme, codecs serializer.CodecFactory, c *server.CompletedConfig) server.APIGroupInfo {
			gr := obj.GetGroupResource()
			strategy := rest.NewDefaultStrategy(obj, scheme, gr)
			store, err := rest.NewStore(scheme, obj.New, obj.NewList, gr, strategy, c.RESTOptionsGetter)
			if err != nil {
				panic(err)
			}

			// If the resource advertises additional field selectors (e.g. spec
			// fields), register pass-through field-label conversions so the
			// apiserver accepts those selectors during list-options conversion.
			// Registration happens on the internal GVK and every versioned GVK.
			//
			// The advertised keys default to those emitted by
			// SelectableFieldsProvider, with SupportedFieldSelectorsProvider as
			// an explicit override. See rest.FieldSelectorKeys.
			keys := rest.FieldSelectorKeys(any(obj))
			if len(keys) > 0 {
				kinds, _, kerr := scheme.ObjectKinds(obj)
				if kerr != nil {
					panic(kerr)
				}
				for _, internalGVK := range kinds {
					// Internal GVK (unversioned).
					if err := rest.RegisterFieldLabelConversions(scheme, internalGVK, keys); err != nil {
						panic(err)
					}
					// Versioned GVKs (same group+kind, each requested version).
					for _, gv := range gvs {
						versionedGVK := gv.WithKind(internalGVK.Kind)
						if err := rest.RegisterFieldLabelConversions(scheme, versionedGVK, keys); err != nil {
							panic(err)
						}
					}
				}
			}

			storage := map[string]rest.Storage{}
			storage[gr.Resource] = store

			if _, ok := any(obj).(resource.ObjectWithStatusSubResource); ok {
				resetFields, err := rest.StatusResetFields(scheme, obj, gvs...)
				if err != nil {
					panic(err)
				}
				// We need to access the underlying *registry.Store for status subresource.
				// Use rest.Unwrap to handle both wrapped (storeWithShortNames) and unwrapped cases.
				// Make a value copy so we can modify only the status copy's UpdateStrategy.
				statusStore := *rest.Unwrap(store)
				statusStore.UpdateStrategy = &rest.PrepareForUpdaterStrategy{
					RESTUpdateStrategy: statusStore.UpdateStrategy,
					OverrideFn:         prepareForStatusUpdate[E, T],
				}
				// Tell the field manager which fields a status update resets, so a
				// status apply only records (and only conflicts on) status fields.
				statusStore.ResetFieldsStrategy = resetFields
				storage[gr.Resource+"/status"] = &statusStore
			}

			apiGroupInfo := server.NewDefaultAPIGroupInfo(gr.Group, scheme, metav1.ParameterCodec, codecs)

			for _, gv := range gvs {
				if gv.Group != gr.Group {
					panic("unexpected group mismatch")
				}
				apiGroupInfo.VersionedResourcesStorageMap[gv.Version] = storage
			}

			return apiGroupInfo
		},
	}
}

// prepareForStatusUpdate is the PrepareForUpdate of a /status subresource. It
// keeps only the request's status and resets everything else to old, the way
// the status strategies of built-in resources and of custom resources do.
//
// Two metadata fields are kept from the request:
//   - metadata.managedFields: the field manager has already computed it for
//     this request. Resetting it would drop the status manager's entry, so
//     server-side apply could never remove a status field it stopped applying.
//   - metadata.uid: BeforeUpdate validates it against old ("field is
//     immutable"), which is what makes a uid precondition in the request
//     work. Resetting it would let an update meant for a deleted object land
//     on a re-created one of the same name. An empty uid is filled in from old
//     by BeforeUpdate.
//
// All other metadata (labels, annotations, finalizers, owner references, ...)
// and the spec are taken from old, so a status update never changes them.
// old is not modified: ValidateUpdate and admission still see the stored
// object.
func prepareForStatusUpdate[E resource.Object, T resource.ObjectWithDeepCopy[E]](_ context.Context, obj, old runtime.Object) {
	newObj := any(obj).(E)
	reqMeta := newObj.GetObjectMeta()
	managedFields, uid := reqMeta.ManagedFields, reqMeta.UID

	// Park the request's status on a fresh object, since the copy below
	// overwrites all of obj.
	status := newObj.New()
	any(obj).(resource.ObjectWithStatusSubResource).CopyStatusTo(status)

	any(old).(T).DeepCopyInto(newObj)

	status.(resource.ObjectWithStatusSubResource).CopyStatusTo(obj)
	newMeta := newObj.GetObjectMeta()
	newMeta.ManagedFields = managedFields
	newMeta.UID = uid
}
