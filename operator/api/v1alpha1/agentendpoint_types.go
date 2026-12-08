package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// AgentEndpointSpec identifies an endpoint the operator created.
// Humans do not author these. Desired version is not a spec field.
type AgentEndpointSpec struct {
	// Fleet is the AgentFleet that owns this endpoint.
	Fleet string `json:"fleet"`
}

// AgentEndpointStatus is the endpoint's observed version, health, and heartbeat.
type AgentEndpointStatus struct {
	Hostname      string       `json:"hostname,omitempty"`
	Version       string       `json:"version,omitempty"`
	Release       string       `json:"release,omitempty"`
	Since         *metav1.Time `json:"since,omitempty"`
	LastHeartbeat *metav1.Time `json:"lastHeartbeat,omitempty"`
	Healthy       *bool        `json:"healthy,omitempty"`
	Ring          string       `json:"ring,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced,shortName=aep
// +kubebuilder:printcolumn:name="Version",type=string,JSONPath=`.status.version`
// +kubebuilder:printcolumn:name="Since",type=date,JSONPath=`.status.since`
// +kubebuilder:printcolumn:name="Healthy",type=boolean,JSONPath=`.status.healthy`

// AgentEndpoint is one endpoint in a fleet. The operator owns the object.
type AgentEndpoint struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AgentEndpointSpec   `json:"spec,omitempty"`
	Status AgentEndpointStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AgentEndpointList lists AgentEndpoint resources.
type AgentEndpointList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AgentEndpoint `json:"items"`
}

func init() {
	SchemeBuilder.Register(&AgentEndpoint{}, &AgentEndpointList{})
}
