// Copyright BWI GmbH and apiserver-kit contributors
// SPDX-License-Identifier: Apache-2.0

package rest

import (
	"fmt"
	"reflect"
	"strings"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apiserver/pkg/registry/rest"
	"sigs.k8s.io/structured-merge-diff/v6/fieldpath"
)

// ResetFields is a static rest.ResetFieldsStrategy: the fields, per API
// version, that a strategy resets and that the field manager must therefore
// neither record as owned nor report conflicts on.
type ResetFields map[fieldpath.APIVersion]*fieldpath.Set

var _ rest.ResetFieldsStrategy = ResetFields{}

// GetResetFields implements rest.ResetFieldsStrategy.
func (r ResetFields) GetResetFields() map[fieldpath.APIVersion]*fieldpath.Set {
	return r
}

// StatusResetFields returns the fields a status subresource update resets for
// obj in each of gvs: metadata and every top-level field of the versioned type
// other than status, apiVersion and kind (typically spec). It mirrors the reset
// fields of the built-in and custom resource status strategies, so a status
// apply records ownership of status fields only.
//
// obj is the internal type; the top-level fields are read from the versioned
// type the scheme registers for its kind in each group version.
func StatusResetFields(scheme *runtime.Scheme, obj runtime.Object, gvs ...schema.GroupVersion) (ResetFields, error) {
	kinds, _, err := scheme.ObjectKinds(obj)
	if err != nil {
		return nil, err
	}
	if len(kinds) == 0 {
		return nil, fmt.Errorf("no kind registered for %T", obj)
	}
	kind := kinds[0].Kind

	fields := ResetFields{}
	for _, gv := range gvs {
		versioned, err := scheme.New(gv.WithKind(kind))
		if err != nil {
			return nil, err
		}
		set := fieldpath.NewSet(fieldpath.MakePathOrDie("metadata"))
		for _, name := range topLevelJSONFields(reflect.TypeOf(versioned)) {
			switch name {
			case "apiVersion", "kind", "metadata", "status":
				continue
			}
			set.Insert(fieldpath.MakePathOrDie(name))
		}
		fields[fieldpath.APIVersion(gv.String())] = set
	}

	return fields, nil
}

// topLevelJSONFields lists the JSON names of t's fields, descending into
// inlined embedded structs (such as metav1.TypeMeta, which contributes kind
// and apiVersion).
func topLevelJSONFields(t reflect.Type) []string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}

	var names []string
	for f := range t.Fields() {
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && (name == "" || strings.Contains(","+opts+",", ",inline,")) {
			names = append(names, topLevelJSONFields(f.Type)...)
			continue
		}
		if name == "" {
			name = f.Name
		}
		names = append(names, name)
	}

	return names
}
