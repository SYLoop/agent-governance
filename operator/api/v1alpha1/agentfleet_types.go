package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	// FinalizerDrain blocks AgentFleet deletion until endpoints are removed.
	FinalizerDrain = "fleet.agent-governance.dev/drain"

	// ConditionAvailable is true when every ring is on the desired version.
	ConditionAvailable = "Available"
	// ConditionProgressing is true while a rollout still has work to do.
	ConditionProgressing = "Progressing"
	// ConditionDegraded is true when a ring rolled back or policy could not be read.
	ConditionDegraded = "Degraded"

	// LabelFleet selects objects for one AgentFleet.
	LabelFleet = "fleet.agent-governance.dev/fleet"
	// LabelEndpoint is the endpoint id.
	LabelEndpoint = "fleet.agent-governance.dev/endpoint"
	// LabelVersion is the agent version on a workload.
	LabelVersion = "fleet.agent-governance.dev/version"
	// LabelRelease is the control-plane release id on a workload.
	LabelRelease = "fleet.agent-governance.dev/release"

	// AnnotationHeartbeat is an RFC3339 timestamp reported for an endpoint.
	AnnotationHeartbeat = "fleet.agent-governance.dev/last-heartbeat"

	// DefaultImage is the endpoint workload image when spec.image is empty.
	DefaultImage = "ghcr.io/yansigit/agent-governance/endpoint:latest"
)

// RingPolicy is one ring as written by the control plane.
type RingPolicy struct {
	// Name is the ring name the control plane uses in rollout events.
	// +kubebuilder:validation:MinLength=1
	Name string `json:"name"`
	// IDs selects those endpoint ids. Empty means Percent is used.
	IDs []string `json:"ids,omitempty"`
	// Percent selects that share of endpoints not yet on the desired version.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	Percent int `json:"percent,omitempty"`
}

// RolloutPolicy is the rollout document stored on the fleet.
// The operator passes it to the control-plane rollout package.
type RolloutPolicy struct {
	// HealthWindow is how old a heartbeat may be before the control plane fails the ring.
	HealthWindow metav1.Duration `json:"healthWindow"`
	// PauseBetweenRings is how long execution waits after a healthy ring before the next one.
	PauseBetweenRings metav1.Duration `json:"pauseBetweenRings,omitempty"`
	// Rings run in order.
	// +kubebuilder:validation:MinItems=1
	Rings []RingPolicy `json:"rings"`
}

// AgentFleetSpec is the desired fleet. Policy fields are written by the control plane.
type AgentFleetSpec struct {
	// DesiredVersion is the agent version the control plane wants this fleet to run.
	// +kubebuilder:validation:MinLength=1
	DesiredVersion string `json:"desiredVersion"`
	// Release is the control-plane release id for DesiredVersion.
	// +kubebuilder:validation:MinLength=1
	Release string `json:"release"`
	// BaselineVersion is the version endpoints start on before the first ring.
	BaselineVersion string `json:"baselineVersion,omitempty"`
	// BaselineRelease is the release id that matches BaselineVersion.
	BaselineRelease string `json:"baselineRelease,omitempty"`
	// Replicas is how many endpoints the operator creates.
	// +kubebuilder:validation:Minimum=1
	Replicas int32 `json:"replicas"`
	// Image is the endpoint container image. Empty uses DefaultImage.
	Image string `json:"image,omitempty"`
	// FleetSelector is copied onto endpoint workloads.
	FleetSelector map[string]string `json:"fleetSelector,omitempty"`
	// PolicyURL, when set, is fetched for the rollout policy.
	// A failed read leaves the last applied workloads in place and sets Degraded.
	// The response is a JSON document with release, desiredVersion, healthWindow,
	// pauseBetweenRings, and rings. It is not a second policy implementation.
	PolicyURL string `json:"policyURL,omitempty"`
	// Rollout is the policy document. Ignored when PolicyURL is set and the read succeeds.
	Rollout RolloutPolicy `json:"rollout,omitempty"`
}

// RingStatus is the execution record for one ring.
type RingStatus struct {
	Name      string       `json:"name"`
	Version   string       `json:"version,omitempty"`
	Phase     string       `json:"phase,omitempty"`
	Since     *metav1.Time `json:"since,omitempty"`
	Endpoints []string     `json:"endpoints,omitempty"`
}

// EndpointInventory is one row of "which endpoint runs which version, since when".
type EndpointInventory struct {
	ID              string       `json:"id"`
	Hostname        string       `json:"hostname"`
	Version         string       `json:"version,omitempty"`
	Release         string       `json:"release,omitempty"`
	Since           *metav1.Time `json:"since,omitempty"`
	PreviousVersion string       `json:"previousVersion,omitempty"`
	PreviousRelease string       `json:"previousRelease,omitempty"`
	Ring            string       `json:"ring,omitempty"`
	LastHeartbeat   *metav1.Time `json:"lastHeartbeat,omitempty"`
	Healthy         *bool        `json:"healthy,omitempty"`
}

// AbandonedRollout records a rollout replaced before it finished.
type AbandonedRollout struct {
	Version string      `json:"version"`
	Release string      `json:"release,omitempty"`
	Ring    string      `json:"ring,omitempty"`
	At      metav1.Time `json:"at"`
	Reason  string      `json:"reason"`
}

// FleetEvent is one deploy, health, rollback, or abandoned-rollout record.
type FleetEvent struct {
	At     metav1.Time `json:"at"`
	Kind   string      `json:"kind"`
	Ring   string      `json:"ring,omitempty"`
	Detail string      `json:"detail,omitempty"`
}

// AgentFleetStatus is the deployment inventory and rollout cursor.
type AgentFleetStatus struct {
	ObservedGeneration int64               `json:"observedGeneration,omitempty"`
	Phase              string              `json:"phase,omitempty"`
	Reason             string              `json:"reason,omitempty"`
	TargetVersion      string              `json:"targetVersion,omitempty"`
	Release            string              `json:"release,omitempty"`
	ConfirmedRings     int                 `json:"confirmedRings,omitempty"`
	Holding            bool                `json:"holding,omitempty"`
	HoldIndex          int                 `json:"holdIndex,omitempty"`
	HoldUntil          *metav1.Time        `json:"holdUntil,omitempty"`
	PolicySource       string              `json:"policySource,omitempty"`
	Conditions         []metav1.Condition  `json:"conditions,omitempty"`
	Rings              []RingStatus        `json:"rings,omitempty"`
	Endpoints          []EndpointInventory `json:"endpoints,omitempty"`
	Abandoned          []AbandonedRollout  `json:"abandoned,omitempty"`
	Events             []FleetEvent        `json:"events,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced,shortName=afleet
// +kubebuilder:printcolumn:name="Version",type=string,JSONPath=`.spec.desiredVersion`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// AgentFleet is a set of endpoint agents rolled out by ring.
type AgentFleet struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   AgentFleetSpec   `json:"spec,omitempty"`
	Status AgentFleetStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AgentFleetList lists AgentFleet resources.
type AgentFleetList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AgentFleet `json:"items"`
}

func init() {
	SchemeBuilder.Register(&AgentFleet{}, &AgentFleetList{})
}
