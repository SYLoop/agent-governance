// Package v1alpha1 is the API schema for the AgentFleet operator.
// +kubebuilder:object:generate=true
// +groupName=fleet.agent-governance.dev
package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// GroupVersion is the API group of the fleet CRDs.
var GroupVersion = schema.GroupVersion{Group: "fleet.agent-governance.dev", Version: "v1alpha1"}

// Builder registers the fleet types without pulling in controller-runtime.
type Builder struct {
	runtime.SchemeBuilder
}

// Register adds objects to the scheme builder.
func (b *Builder) Register(objs ...runtime.Object) {
	b.SchemeBuilder = append(b.SchemeBuilder, func(s *runtime.Scheme) error {
		s.AddKnownTypes(GroupVersion, objs...)
		return nil
	})
}

// AddToScheme adds the registered fleet types to s.
func (b *Builder) AddToScheme(s *runtime.Scheme) error {
	metav1.AddToGroupVersion(s, GroupVersion)
	return b.SchemeBuilder.AddToScheme(s)
}

var (
	// SchemeBuilder registers the fleet types.
	SchemeBuilder = &Builder{}

	// AddToScheme adds the fleet types to a scheme.
	AddToScheme = SchemeBuilder.AddToScheme
)
